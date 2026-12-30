package closing

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// SupplierOwnedError explains why outgoing SF/UPD/KSF/UKD cannot be issued for
// purchase receipts, purchase returns or purchase corrections.
func SupplierOwnedError(basisType string) error {
	return apperror.NewBusinessRule(
		CodeSupplierOwned,
		"Закрывающие документы по закупкам, возвратам поставщику и корректировкам поступления выставляет сам поставщик. Оформление исходящего СФ/УПД/УКД от имени поставщика запрещено",
	).WithDetail("basisType", basisType)
}

// SourcePrimaryInput carries the normalized data from a posted GoodsIssue or a
// closed posted WorkOrder needed to build a PrimarySnapshot.
type SourcePrimaryInput struct {
	BasisType            string // "GoodsIssue" | "WorkOrder"
	BasisID              id.ID
	BasisNumber          string
	BasisDate            time.Time
	BasisLabel           string // "Расходная накладная" | "Заказ-наряд"
	Posted               bool
	WorkOrderClosed      bool // only relevant when BasisType == "WorkOrder"
	VATMode              vat.Mode
	SellerVATPayer       bool
	Currency             CurrencySnapshot
	Seller               PartySnapshot
	Buyer                PartySnapshot  // settlement party (payer if set, else customer)
	Customer             *PartySnapshot // non-nil when payer differs from customer
	Shipper              *PartySnapshot // optional explicit shipper (nil = "он же")
	Consignee            *PartySnapshot // optional explicit consignee
	ContractRef          string
	PaymentDocRef        string
	AdvanceInvoiceRef    string
	StateContractID      string
	IncludedMaterialsRef string
	Lines                []SourcePrimaryLine
}

// SourcePrimaryLine is a billable item, work or service row of a source document.
// Included workshop materials are deliberately excluded because their cost is
// absorbed into the work line price.
type SourcePrimaryLine struct {
	MarkingCodes []string
	MarkingKind  string
	SourceLineNo int
	Kind         SourceKind
	ItemID       id.ID
	ItemCode     string
	ItemName     string
	Unit         string
	OKEICode     string
	Quantity     types.Quantity
	Price        types.MinorUnits
	Amount       types.MinorUnits
	VATRateID    *id.ID
	VATPercent   types.Quantity
	VATExempt    bool
	VATAmount    types.MinorUnits
	Total        types.MinorUnits
}

// SourceCorrectionInput carries normalized before/after data from a posted
// SalesCorrection or SalesReturn (S01).
type SourceCorrectionInput struct {
	BasisType      string // "SalesCorrection" | "SalesReturn"
	BasisID        id.ID
	BasisNumber    string
	BasisDate      time.Time
	BasisLabel     string
	Posted         bool
	VATMode        vat.Mode
	SellerVATPayer bool
	Currency       CurrencySnapshot
	Seller         PartySnapshot
	Buyer          PartySnapshot
	Customer       *PartySnapshot
	ContractRef    string
	Original       OriginalInvoiceRef
	PreviousNumber string
	PreviousDate   string
	Lines          []SourceCorrectionLine
}

// SourceCorrectionLine represents one adjusted row with stored "before" and "after" states.
type SourceCorrectionLine struct {
	OriginalLineNo int
	Kind           SourceKind
	ItemID         id.ID
	ItemCode       string
	ItemName       string
	Unit           string
	OKEICode       string
	OldQuantity    types.Quantity
	NewQuantity    types.Quantity
	OldPrice       types.MinorUnits
	NewPrice       types.MinorUnits
	OldAmount      types.MinorUnits
	NewAmount      types.MinorUnits
	OldVATRateID   *id.ID
	OldVATPercent  types.Quantity
	OldVATExempt   bool
	OldVATAmount   types.MinorUnits
	OldTotal       types.MinorUnits
	NewVATRateID   *id.ID
	NewVATPercent  types.Quantity
	NewVATExempt   bool
	NewVATAmount   types.MinorUnits
	NewTotal       types.MinorUnits
}

// DefaultPrimaryFunction picks the sensible default function when the caller
// does not override it: UPD-1 for VAT-taxed sales, UPD-2 when the seller is not
// a VAT payer or the document is VAT-free.
func DefaultPrimaryFunction(orgDefault string, sellerVATPayer bool, mode vat.Mode) DocFunction {
	if f := DocFunction(strings.TrimSpace(orgDefault)); f.IsPrimary() {
		if !sellerVATPayer && mode == vat.None && f == FuncSF {
			return FuncUPD2
		}
		return f
	}
	if !sellerVATPayer || mode == vat.None {
		return FuncUPD2
	}
	return FuncUPD1
}

// DefaultCorrectionFunction matches the primary invoice's function.
func DefaultCorrectionFunction(primaryFunc DocFunction, sellerVATPayer bool, mode vat.Mode) DocFunction {
	switch primaryFunc {
	case FuncSF:
		return FuncKSF
	case FuncUPD2:
		return FuncUKD2
	case FuncUPD1:
		return FuncUKD1
	default:
		if !sellerVATPayer || mode == vat.None {
			return FuncUKD2
		}
		return FuncUKD1
	}
}

// SourceFingerprint computes a deterministic hash of a source document's
// financial content (parties, currency, VAT mode, billable lines and totals).
// Re-closing an unchanged work order produces the exact same fingerprint, while
// editing lines, sums, or parties produces a different fingerprint.
func SourceFingerprint(in SourcePrimaryInput) (string, error) {
	type fpLine struct {
		MarkingCodes []string         `json:"markingCodes,omitempty"`
		No           int              `json:"no"`
		Kind         SourceKind       `json:"kind"`
		ItemID       id.ID            `json:"itemId"`
		Qty          types.Quantity   `json:"qty"`
		VATRate      *id.ID           `json:"vatRate,omitempty"`
		VAT          types.MinorUnits `json:"vat"`
		Total        types.MinorUnits `json:"total"`
		ItemName     string           `json:"itemName"`
	}
	type fp struct {
		BasisType string   `json:"basisType"`
		BasisID   id.ID    `json:"basisId"`
		SellerID  id.ID    `json:"sellerId"`
		BuyerID   id.ID    `json:"buyerId"`
		Currency  id.ID    `json:"currency"`
		VATMode   vat.Mode `json:"vatMode"`
		Lines     []fpLine `json:"lines"`
	}
	lines := make([]fpLine, len(in.Lines))
	for i, l := range in.Lines {
		lines[i] = fpLine{
			No: l.SourceLineNo, Kind: l.Kind, ItemID: l.ItemID,
			Qty: l.Quantity, VATRate: l.VATRateID, VAT: l.VATAmount, Total: l.Total,
			ItemName: l.ItemName, MarkingCodes: slices.Clone(l.MarkingCodes),
		}
	}
	raw, err := json.Marshal(fp{
		BasisType: in.BasisType, BasisID: in.BasisID,
		SellerID: in.Seller.ID, BuyerID: in.Buyer.ID,
		Currency: in.Currency.ID, VATMode: in.VATMode, Lines: lines,
	})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// CorrectionSourceFingerprint hashes the S01 adjustment state for staleness detection.
func CorrectionSourceFingerprint(in SourceCorrectionInput) (string, error) {
	type fpLine struct {
		OrigNo int              `json:"origNo"`
		ItemID id.ID            `json:"itemId"`
		OldQty types.Quantity   `json:"oldQty"`
		NewQty types.Quantity   `json:"newQty"`
		OldVAT types.MinorUnits `json:"oldVat"`
		NewVAT types.MinorUnits `json:"newVat"`
		OldTot types.MinorUnits `json:"oldTot"`
		NewTot types.MinorUnits `json:"newTot"`
	}
	type fp struct {
		BasisType string   `json:"basisType"`
		BasisID   id.ID    `json:"basisId"`
		SellerID  id.ID    `json:"sellerId"`
		BuyerID   id.ID    `json:"buyerId"`
		Currency  id.ID    `json:"currency"`
		VATMode   vat.Mode `json:"vatMode"`
		Lines     []fpLine `json:"lines"`
	}
	lines := make([]fpLine, len(in.Lines))
	for i, l := range in.Lines {
		lines[i] = fpLine{
			OrigNo: l.OriginalLineNo, ItemID: l.ItemID,
			OldQty: l.OldQuantity, NewQty: l.NewQuantity,
			OldVAT: l.OldVATAmount, NewVAT: l.NewVATAmount,
			OldTot: l.OldTotal, NewTot: l.NewTotal,
		}
	}
	raw, err := json.Marshal(fp{
		BasisType: in.BasisType, BasisID: in.BasisID,
		SellerID: in.Seller.ID, BuyerID: in.Buyer.ID,
		Currency: in.Currency.ID, VATMode: in.VATMode, Lines: lines,
	})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// BuildPrimary constructs a PrimarySnapshot from a validated source shipment or work order.
func BuildPrimary(docID id.ID, number string, docDate time.Time, fn DocFunction, revNo int, corrDate *time.Time, corrReason string, in SourcePrimaryInput, loc *time.Location) (PrimarySnapshot, error) {
	switch in.BasisType {
	case "GoodsReceipt", "PurchaseReturn", "PurchaseCorrection":
		return PrimarySnapshot{}, SupplierOwnedError(in.BasisType)
	case "GoodsIssue":
		if !in.Posted {
			return PrimarySnapshot{}, apperror.NewBusinessRule(CodeSourceUnfit, "Проведите расходную накладную перед оформлением закрывающих документов")
		}
	case "WorkOrder":
		if !in.Posted || !in.WorkOrderClosed {
			return PrimarySnapshot{}, apperror.NewBusinessRule(CodeSourceUnfit, "Закройте и проведите заказ-наряд перед оформлением закрывающих документов")
		}
	default:
		return PrimarySnapshot{}, apperror.NewBusinessRule(CodeSourceUnfit, "Неподдерживаемый документ-основание для закрывающего документа").WithDetail("basisType", in.BasisType)
	}
	if !fn.IsPrimary() {
		return PrimarySnapshot{}, apperror.NewValidation("Выберите вид документа: Счёт-фактура, УПД (статус 1) или УПД (статус 2)")
	}
	if len(in.Lines) == 0 {
		return PrimarySnapshot{}, apperror.NewBusinessRule(CodeSourceUnfit, "В исходном документе нет оплачиваемых строк товаров, работ или услуг")
	}

	snap := PrimarySnapshot{
		DocumentID:           docID,
		Number:               number,
		Date:                 FormatDateRU(docDate, loc),
		DocFunction:          fn,
		RevisionNo:           revNo,
		CorrectionReason:     strings.TrimSpace(corrReason),
		Basis:                BasisRef{Type: in.BasisType, ID: in.BasisID, Number: in.BasisNumber, Date: FormatDateRU(in.BasisDate, loc), Label: in.BasisLabel},
		ContractRef:          strings.TrimSpace(in.ContractRef),
		PaymentDocRef:        strings.TrimSpace(in.PaymentDocRef),
		AdvanceInvoiceRef:    strings.TrimSpace(in.AdvanceInvoiceRef),
		StateContractID:      strings.TrimSpace(in.StateContractID),
		VATMode:              in.VATMode,
		SellerVATPayer:       in.SellerVATPayer,
		Currency:             in.Currency,
		Seller:               in.Seller,
		Buyer:                in.Buyer,
		Customer:             in.Customer,
		Shipper:              in.Shipper,
		Consignee:            in.Consignee,
		IncludedMaterialsRef: strings.TrimSpace(in.IncludedMaterialsRef),
		Lines:                make([]LineSnapshot, 0, len(in.Lines)),
	}
	if revNo > 0 && corrDate != nil {
		snap.CorrectionDate = FormatDateRU(*corrDate, loc)
	}

	var sumWithout, sumVAT, sumTotal int64
	for i, src := range in.Lines {
		if !src.Quantity.IsPositive() {
			return PrimarySnapshot{}, apperror.NewValidation(fmt.Sprintf("Строка %d: количество должно быть больше нуля", i+1))
		}
		if src.Total < src.VATAmount || src.VATAmount < 0 {
			return PrimarySnapshot{}, apperror.NewValidation(fmt.Sprintf("Строка %d: некорректная сумма НДС", i+1))
		}
		withoutVAT := src.Total - src.VATAmount
		priceWithout := unitPriceWithoutVAT(withoutVAT, src.Quantity)
		okei, unitName := ResolveOKEI(src.OKEICode, src.Unit, src.Kind)
		rateLabel := FormatVATRateLabel(src.VATPercent, src.VATExempt, in.VATMode)
		exempt := src.VATExempt || in.VATMode == vat.None

		line := LineSnapshot{
			MarkingCodes: slices.Clone(src.MarkingCodes), MarkingKind: src.MarkingKind,
			LineNo:           i + 1,
			SourceLineNo:     src.SourceLineNo,
			SourceKind:       src.Kind,
			ItemID:           src.ItemID,
			ItemCode:         src.ItemCode,
			ItemName:         strings.TrimSpace(src.ItemName),
			Unit:             unitName,
			OKEICode:         okei,
			Quantity:         src.Quantity,
			PriceWithoutVAT:  priceWithout,
			AmountWithoutVAT: withoutVAT,
			VATRateID:        src.VATRateID,
			VATRateLabel:     rateLabel,
			VATExempt:        exempt,
			VATAmount:        src.VATAmount,
			Total:            src.Total,
		}
		snap.Lines = append(snap.Lines, line)

		var err error
		if sumWithout, err = types.CheckedAddInt64(sumWithout, int64(withoutVAT)); err != nil {
			return PrimarySnapshot{}, apperror.NewValidation("Итог документа без НДС превышает допустимое значение")
		}
		if sumVAT, err = types.CheckedAddInt64(sumVAT, int64(src.VATAmount)); err != nil {
			return PrimarySnapshot{}, apperror.NewValidation("Итог НДС документа превышает допустимое значение")
		}
		if sumTotal, err = types.CheckedAddInt64(sumTotal, int64(src.Total)); err != nil {
			return PrimarySnapshot{}, apperror.NewValidation("Итог документа с НДС превышает допустимое значение")
		}
	}
	snap.AmountWithoutVAT = types.MinorUnits(sumWithout)
	snap.VATAmount = types.MinorUnits(sumVAT)
	snap.TotalAmount = types.MinorUnits(sumTotal)
	return snap, nil
}

// BuildCorrection constructs a CorrectionSnapshot from a posted SalesCorrection
// or SalesReturn (S01) using the stored "before" and "after" states.
func BuildCorrection(docID id.ID, number string, docDate time.Time, fn DocFunction, revNo int, corrDate *time.Time, corrReason string, in SourceCorrectionInput, loc *time.Location) (CorrectionSnapshot, error) {
	switch in.BasisType {
	case "GoodsReceipt", "PurchaseReturn", "PurchaseCorrection":
		return CorrectionSnapshot{}, SupplierOwnedError(in.BasisType)
	case "SalesCorrection", "SalesReturn":
		if !in.Posted {
			return CorrectionSnapshot{}, apperror.NewBusinessRule(CodeSourceUnfit, "Проведите документ возврата или корректировки перед оформлением КСФ/УКД")
		}
	default:
		return CorrectionSnapshot{}, apperror.NewBusinessRule(CodeSourceUnfit, "Неподдерживаемый документ-основание для корректировочного документа").WithDetail("basisType", in.BasisType)
	}
	if !fn.IsCorrective() {
		return CorrectionSnapshot{}, apperror.NewValidation("Выберите вид корректировочного документа: КСФ, УКД (статус 1) или УКД (статус 2)")
	}
	if id.IsNil(in.Original.ID) {
		return CorrectionSnapshot{}, apperror.NewBusinessRule(CodeOriginalMissing, "Сначала оформите первичный счёт-фактуру или УПД по исходной расходной накладной")
	}
	if len(in.Lines) == 0 {
		return CorrectionSnapshot{}, apperror.NewBusinessRule(CodeSourceUnfit, "В корректировке отсутствуют изменённые строки")
	}

	snap := CorrectionSnapshot{
		DocumentID:       docID,
		Number:           number,
		Date:             FormatDateRU(docDate, loc),
		DocFunction:      fn,
		RevisionNo:       revNo,
		CorrectionReason: strings.TrimSpace(corrReason),
		Basis:            BasisRef{Type: in.BasisType, ID: in.BasisID, Number: in.BasisNumber, Date: FormatDateRU(in.BasisDate, loc), Label: in.BasisLabel},
		Original:         in.Original,
		PreviousNumber:   strings.TrimSpace(in.PreviousNumber),
		PreviousDate:     strings.TrimSpace(in.PreviousDate),
		ContractRef:      strings.TrimSpace(in.ContractRef),
		VATMode:          in.VATMode,
		SellerVATPayer:   in.SellerVATPayer,
		Currency:         in.Currency,
		Seller:           in.Seller,
		Buyer:            in.Buyer,
		Customer:         in.Customer,
		Lines:            make([]CorrectionLineSnapshot, 0, len(in.Lines)),
	}
	if revNo > 0 && corrDate != nil {
		snap.CorrectionDate = FormatDateRU(*corrDate, loc)
	}

	var incW, incV, incT, decW, decV, decT int64
	for i, src := range in.Lines {
		oldWithout := src.OldTotal - src.OldVATAmount
		newWithout := src.NewTotal - src.NewVATAmount
		oldPrice := unitPriceWithoutVAT(oldWithout, src.OldQuantity)
		newPrice := unitPriceWithoutVAT(newWithout, src.NewQuantity)
		if src.NewQuantity.IsZero() {
			newPrice = oldPrice
		}
		okei, unitName := ResolveOKEI(src.OKEICode, src.Unit, src.Kind)
		oldRateLabel := FormatVATRateLabel(src.OldVATPercent, src.OldVATExempt, in.VATMode)
		newRateLabel := FormatVATRateLabel(src.NewVATPercent, src.NewVATExempt, in.VATMode)

		line := CorrectionLineSnapshot{
			LineNo:              i + 1,
			OriginalLineNo:      src.OriginalLineNo,
			ItemID:              src.ItemID,
			ItemCode:            src.ItemCode,
			ItemName:            strings.TrimSpace(src.ItemName),
			Unit:                unitName,
			OKEICode:            okei,
			OldQuantity:         src.OldQuantity,
			NewQuantity:         src.NewQuantity,
			OldPriceWithoutVAT:  oldPrice,
			NewPriceWithoutVAT:  newPrice,
			OldAmountWithoutVAT: oldWithout,
			NewAmountWithoutVAT: newWithout,
			OldVATRateID:        src.OldVATRateID,
			OldVATRateLabel:     oldRateLabel,
			OldVATExempt:        src.OldVATExempt || in.VATMode == vat.None,
			NewVATRateID:        src.NewVATRateID,
			NewVATRateLabel:     newRateLabel,
			NewVATExempt:        src.NewVATExempt || in.VATMode == vat.None,
			OldVATAmount:        src.OldVATAmount,
			NewVATAmount:        src.NewVATAmount,
			OldTotal:            src.OldTotal,
			NewTotal:            src.NewTotal,
		}

		if diff := newWithout - oldWithout; diff > 0 {
			line.IncreaseWithoutVAT = diff
		} else if diff < 0 {
			line.DecreaseWithoutVAT = -diff
		}
		if diff := src.NewVATAmount - src.OldVATAmount; diff > 0 {
			line.IncreaseVAT = diff
		} else if diff < 0 {
			line.DecreaseVAT = -diff
		}
		if diff := src.NewTotal - src.OldTotal; diff > 0 {
			line.IncreaseTotal = diff
		} else if diff < 0 {
			line.DecreaseTotal = -diff
		}

		snap.Lines = append(snap.Lines, line)
		var err error
		if incW, err = types.CheckedAddInt64(incW, int64(line.IncreaseWithoutVAT)); err != nil {
			return CorrectionSnapshot{}, apperror.NewValidation("Итог увеличения без НДС превышает допустимое значение")
		}
		if incV, err = types.CheckedAddInt64(incV, int64(line.IncreaseVAT)); err != nil {
			return CorrectionSnapshot{}, apperror.NewValidation("Итог увеличения НДС превышает допустимое значение")
		}
		if incT, err = types.CheckedAddInt64(incT, int64(line.IncreaseTotal)); err != nil {
			return CorrectionSnapshot{}, apperror.NewValidation("Итог увеличения с НДС превышает допустимое значение")
		}
		if decW, err = types.CheckedAddInt64(decW, int64(line.DecreaseWithoutVAT)); err != nil {
			return CorrectionSnapshot{}, apperror.NewValidation("Итог уменьшения без НДС превышает допустимое значение")
		}
		if decV, err = types.CheckedAddInt64(decV, int64(line.DecreaseVAT)); err != nil {
			return CorrectionSnapshot{}, apperror.NewValidation("Итог уменьшения НДС превышает допустимое значение")
		}
		if decT, err = types.CheckedAddInt64(decT, int64(line.DecreaseTotal)); err != nil {
			return CorrectionSnapshot{}, apperror.NewValidation("Итог уменьшения с НДС превышает допустимое значение")
		}
	}
	snap.IncreaseWithoutVAT = types.MinorUnits(incW)
	snap.IncreaseVAT = types.MinorUnits(incV)
	snap.IncreaseTotal = types.MinorUnits(incT)
	snap.DecreaseWithoutVAT = types.MinorUnits(decW)
	snap.DecreaseVAT = types.MinorUnits(decV)
	snap.DecreaseTotal = types.MinorUnits(decT)
	return snap, nil
}

// unitPriceWithoutVAT divides amountWithoutVAT by quantity (scaled by QuantityScale = 10000)
// using exact integer arithmetic with half-away-from-zero rounding (no float).
func unitPriceWithoutVAT(amount types.MinorUnits, qty types.Quantity) types.MinorUnits {
	if qty <= 0 || amount == 0 {
		return 0
	}
	num := new(big.Int).Mul(big.NewInt(int64(amount)), big.NewInt(types.QuantityScale))
	den := big.NewInt(int64(qty))
	q, r := new(big.Int).QuoRem(num, den, new(big.Int))
	absR := new(big.Int).Abs(r)
	twoR := new(big.Int).Lsh(absR, 1)
	if twoR.Cmp(den) >= 0 {
		if num.Sign() >= 0 {
			q.Add(q, big.NewInt(1))
		} else {
			q.Sub(q, big.NewInt(1))
		}
	}
	return types.MinorUnits(q.Int64())
}
