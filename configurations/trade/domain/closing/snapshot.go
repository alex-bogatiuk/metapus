package closing

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

var (
	_digits10 = regexp.MustCompile(`^\d{10}$`)
	_digits12 = regexp.MustCompile(`^\d{12}$`)
	_digits9  = regexp.MustCompile(`^\d{9}$`)
	_digits15 = regexp.MustCompile(`^\d{15}$`)
	_digits3  = regexp.MustCompile(`^\d{3}$`)
)

// PartySnapshot is an immutable snapshot of a seller, buyer, shipper or
// consignee captured at the moment a closing document revision is issued.
type PartySnapshot struct {
	ID               id.ID  `json:"id"`
	Name             string `json:"name"`
	FullName         string `json:"fullName"`
	LegalForm        string `json:"legalForm"` // "company" | "sole_trader" | "individual" | "government"
	INN              string `json:"inn"`
	KPP              string `json:"kpp"`
	OGRN             string `json:"ogrn"`
	OGRNIPDate       string `json:"ogrnipDate"` // DD.MM.YYYY for sole traders (Decree 26 of 23.01.2026)
	Address          string `json:"address"`
	Director         string `json:"director"`
	Accountant       string `json:"accountant"`
	EDOParticipantID string `json:"edoParticipantId"`
}

// DisplayName returns the legal full name when available, falling back to Name.
func (p PartySnapshot) DisplayName() string {
	if s := strings.TrimSpace(p.FullName); s != "" {
		return s
	}
	return strings.TrimSpace(p.Name)
}

// IsSoleTrader reports whether the party is an individual entrepreneur (ИП).
func (p PartySnapshot) IsSoleTrader() bool {
	if p.LegalForm == "sole_trader" {
		return true
	}
	return p.LegalForm == "" && _digits12.MatchString(strings.TrimSpace(p.INN)) && strings.TrimSpace(p.KPP) == ""
}

// IsIndividual reports whether the party is a private individual (физлицо).
func (p PartySnapshot) IsIndividual() bool {
	return p.LegalForm == "individual"
}

// CurrencySnapshot captures the currency identity and scale at issue time.
type CurrencySnapshot struct {
	ID            id.ID  `json:"id"`
	Code          string `json:"code"`          // ISO alpha, e.g. RUB
	OKVCode       string `json:"okvCode"`       // 3-digit OKV, e.g. 643
	Name          string `json:"name"`          // Российский рубль
	DecimalPlaces int    `json:"decimalPlaces"` // e.g. 2
}

// BasisRef describes the source trade document (e.g. GoodsIssue, WorkOrder, SalesCorrection, SalesReturn).
type BasisRef struct {
	Type   string `json:"type"`
	ID     id.ID  `json:"id"`
	Number string `json:"number"`
	Date   string `json:"date"` // DD.MM.YYYY
	Label  string `json:"label"`
}

// LineSnapshot is one row of a primary tax invoice / UPD.
type LineSnapshot struct {
	LineNo           int              `json:"lineNo"`
	SourceLineNo     int              `json:"sourceLineNo"`
	SourceKind       SourceKind       `json:"sourceKind"`
	ItemID           id.ID            `json:"itemId"`
	ItemCode         string           `json:"itemCode"`
	ItemName         string           `json:"itemName"`
	Unit             string           `json:"unit"`
	OKEICode         string           `json:"okeiCode"`
	Quantity         types.Quantity   `json:"quantity"`
	PriceWithoutVAT  types.MinorUnits `json:"priceWithoutVat"`
	AmountWithoutVAT types.MinorUnits `json:"amountWithoutVat"`
	VATRateID        *id.ID           `json:"vatRateId,omitempty"`
	VATRateLabel     string           `json:"vatRateLabel"` // e.g. "22%", "10%", "7%", "5%", "0%", "без НДС"
	VATExempt        bool             `json:"vatExempt"`
	VATAmount        types.MinorUnits `json:"vatAmount"`
	Total            types.MinorUnits `json:"total"`
	CountryCode      string           `json:"countryCode,omitempty"`
	CustomsDeclNo    string           `json:"customsDeclNo,omitempty"`
	MarkingKind      string           `json:"markingKind,omitempty"`
	MarkingCodes     []string         `json:"markingCodes,omitempty"`
}

// PrimarySnapshot is the complete immutable legal content of a TaxInvoice revision.
type PrimarySnapshot struct {
	DocumentID           id.ID            `json:"documentId"`
	Number               string           `json:"number"`
	Date                 string           `json:"date"` // DD.MM.YYYY
	DocFunction          DocFunction      `json:"docFunction"`
	RevisionNo           int              `json:"revisionNo"`
	CorrectionDate       string           `json:"correctionDate,omitempty"` // DD.MM.YYYY if RevisionNo > 0
	CorrectionReason     string           `json:"correctionReason,omitempty"`
	Basis                BasisRef         `json:"basis"`
	ContractRef          string           `json:"contractRef,omitempty"`
	PaymentDocRef        string           `json:"paymentDocRef,omitempty"`     // Line 5
	AdvanceInvoiceRef    string           `json:"advanceInvoiceRef,omitempty"` // Line 5b (Decree 26 of 23.01.2026)
	StateContractID      string           `json:"stateContractId,omitempty"`   // Line 8
	VATMode              vat.Mode         `json:"vatMode"`
	SellerVATPayer       bool             `json:"sellerVatPayer"`
	Currency             CurrencySnapshot `json:"currency"`
	Seller               PartySnapshot    `json:"seller"`
	Buyer                PartySnapshot    `json:"buyer"`
	Customer             *PartySnapshot   `json:"customer,omitempty"`  // original customer when separate payer is Buyer
	Shipper              *PartySnapshot   `json:"shipper,omitempty"`   // nil means "он же"
	Consignee            *PartySnapshot   `json:"consignee,omitempty"` // nil means buyer or "—" for services
	IncludedMaterialsRef string           `json:"includedMaterialsRef,omitempty"`
	Lines                []LineSnapshot   `json:"lines"`
	AmountWithoutVAT     types.MinorUnits `json:"amountWithoutVat"`
	VATAmount            types.MinorUnits `json:"vatAmount"`
	TotalAmount          types.MinorUnits `json:"totalAmount"`
}

// CorrectionLineSnapshot holds before/after/increase/decrease values of a KSF/UKD row.
type CorrectionLineSnapshot struct {
	LineNo              int              `json:"lineNo"`
	OriginalLineNo      int              `json:"originalLineNo"`
	ItemID              id.ID            `json:"itemId"`
	ItemCode            string           `json:"itemCode"`
	ItemName            string           `json:"itemName"`
	Unit                string           `json:"unit"`
	OKEICode            string           `json:"okeiCode"`
	OldQuantity         types.Quantity   `json:"oldQuantity"`
	NewQuantity         types.Quantity   `json:"newQuantity"`
	OldPriceWithoutVAT  types.MinorUnits `json:"oldPriceWithoutVat"`
	NewPriceWithoutVAT  types.MinorUnits `json:"newPriceWithoutVat"`
	OldAmountWithoutVAT types.MinorUnits `json:"oldAmountWithoutVat"`
	NewAmountWithoutVAT types.MinorUnits `json:"newAmountWithoutVat"`
	OldVATRateID        *id.ID           `json:"oldVatRateId,omitempty"`
	OldVATRateLabel     string           `json:"oldVatRateLabel"`
	OldVATExempt        bool             `json:"oldVatExempt"`
	NewVATRateID        *id.ID           `json:"newVatRateId,omitempty"`
	NewVATRateLabel     string           `json:"newVatRateLabel"`
	NewVATExempt        bool             `json:"newVatExempt"`
	OldVATAmount        types.MinorUnits `json:"oldVatAmount"`
	NewVATAmount        types.MinorUnits `json:"newVatAmount"`
	OldTotal            types.MinorUnits `json:"oldTotal"`
	NewTotal            types.MinorUnits `json:"newTotal"`
	IncreaseWithoutVAT  types.MinorUnits `json:"increaseWithoutVat"`
	IncreaseVAT         types.MinorUnits `json:"increaseVat"`
	IncreaseTotal       types.MinorUnits `json:"increaseTotal"`
	DecreaseWithoutVAT  types.MinorUnits `json:"decreaseWithoutVat"`
	DecreaseVAT         types.MinorUnits `json:"decreaseVat"`
	DecreaseTotal       types.MinorUnits `json:"decreaseTotal"`
}

// OriginalInvoiceRef identifies the primary SF/UPD adjusted by a KSF/UKD.
type OriginalInvoiceRef struct {
	ID             id.ID  `json:"id"`
	Number         string `json:"number"`
	Date           string `json:"date"` // DD.MM.YYYY
	RevisionNo     int    `json:"revisionNo"`
	CorrectionDate string `json:"correctionDate,omitempty"`
}

// CorrectionSnapshot is the complete immutable legal content of a TaxCorrection revision.
type CorrectionSnapshot struct {
	DocumentID         id.ID                    `json:"documentId"`
	Number             string                   `json:"number"`
	Date               string                   `json:"date"` // DD.MM.YYYY
	DocFunction        DocFunction              `json:"docFunction"`
	RevisionNo         int                      `json:"revisionNo"`
	CorrectionDate     string                   `json:"correctionDate,omitempty"`
	CorrectionReason   string                   `json:"correctionReason,omitempty"`
	Basis              BasisRef                 `json:"basis"`
	Original           OriginalInvoiceRef       `json:"original"`
	PreviousNumber     string                   `json:"previousNumber,omitempty"`
	PreviousDate       string                   `json:"previousDate,omitempty"`
	ContractRef        string                   `json:"contractRef,omitempty"`
	VATMode            vat.Mode                 `json:"vatMode"`
	SellerVATPayer     bool                     `json:"sellerVatPayer"`
	Currency           CurrencySnapshot         `json:"currency"`
	Seller             PartySnapshot            `json:"seller"`
	Buyer              PartySnapshot            `json:"buyer"`
	Customer           *PartySnapshot           `json:"customer,omitempty"`
	Lines              []CorrectionLineSnapshot `json:"lines"`
	IncreaseWithoutVAT types.MinorUnits         `json:"increaseWithoutVat"`
	IncreaseVAT        types.MinorUnits         `json:"increaseVat"`
	IncreaseTotal      types.MinorUnits         `json:"increaseTotal"`
	DecreaseWithoutVAT types.MinorUnits         `json:"decreaseWithoutVat"`
	DecreaseVAT        types.MinorUnits         `json:"decreaseVat"`
	DecreaseTotal      types.MinorUnits         `json:"decreaseTotal"`
}

// RequisiteIssue describes a single missing or invalid mandatory requisite.
type RequisiteIssue struct {
	Entity   string `json:"entity"` // "organization" | "counterparty" | "currency" | "document" | "line"
	EntityID string `json:"entityId,omitempty"`
	Field    string `json:"field"`
	Message  string `json:"message"`
}

// ValidatePrimaryRequisites checks mandatory legal fields for SF/UPD before issuing.
func ValidatePrimaryRequisites(s PrimarySnapshot) []RequisiteIssue {
	var issues []RequisiteIssue
	if !s.DocFunction.IsPrimary() {
		issues = append(issues, RequisiteIssue{Entity: "document", Field: "docFunction", Message: "Укажите допустимую функцию документа (СФ, УПД статус 1 или УПД статус 2)"})
	}
	issues = append(issues, validatePartyRequisites("organization", "Продавец", s.Seller, true)...)
	issues = append(issues, validatePartyRequisites("counterparty", "Покупатель", s.Buyer, false)...)
	issues = append(issues, validateCurrencyRequisites(s.Currency)...)
	if len(s.Lines) == 0 {
		issues = append(issues, RequisiteIssue{Entity: "document", Field: "lines", Message: "В документе отсутствуют строки товаров, работ или услуг для оформления"})
	}
	for _, l := range s.Lines {
		if strings.TrimSpace(l.ItemName) == "" {
			issues = append(issues, RequisiteIssue{Entity: "line", Field: fmt.Sprintf("lines[%d].itemName", l.LineNo-1), Message: fmt.Sprintf("Строка %d: не заполнено наименование позиции", l.LineNo)})
		}
		if !l.Quantity.IsPositive() {
			issues = append(issues, RequisiteIssue{Entity: "line", Field: fmt.Sprintf("lines[%d].quantity", l.LineNo-1), Message: fmt.Sprintf("Строка %d: количество должно быть больше нуля", l.LineNo)})
		}
		if l.AmountWithoutVAT+l.VATAmount != l.Total {
			issues = append(issues, RequisiteIssue{Entity: "line", Field: fmt.Sprintf("lines[%d].total", l.LineNo-1), Message: fmt.Sprintf("Строка %d: сумма без НДС и НДС не сходятся с итогом строки", l.LineNo)})
		}
		if !isValidFNSVATLabel(l.VATRateLabel) {
			issues = append(issues, RequisiteIssue{Entity: "line", Field: fmt.Sprintf("lines[%d].vatRateLabel", l.LineNo-1), Message: fmt.Sprintf("Строка %d: ставка НДС %q не поддерживается форматом ФНС", l.LineNo, l.VATRateLabel)})
		}
	}
	return issues
}

// ValidateCorrectionRequisites checks mandatory legal fields for KSF/UKD before issuing.
func ValidateCorrectionRequisites(s CorrectionSnapshot) []RequisiteIssue {
	var issues []RequisiteIssue
	if !s.DocFunction.IsCorrective() {
		issues = append(issues, RequisiteIssue{Entity: "document", Field: "docFunction", Message: "Укажите допустимую функцию документа (КСФ, УКД статус 1 или УКД статус 2)"})
	}
	if id.IsNil(s.Original.ID) || strings.TrimSpace(s.Original.Number) == "" || strings.TrimSpace(s.Original.Date) == "" {
		issues = append(issues, RequisiteIssue{Entity: "document", Field: "taxInvoiceId", Message: "Укажите исходный выпущенный счёт-фактуру или УПД с номером и датой"})
	}
	issues = append(issues, validatePartyRequisites("organization", "Продавец", s.Seller, true)...)
	issues = append(issues, validatePartyRequisites("counterparty", "Покупатель", s.Buyer, false)...)
	issues = append(issues, validateCurrencyRequisites(s.Currency)...)
	if len(s.Lines) == 0 {
		issues = append(issues, RequisiteIssue{Entity: "document", Field: "lines", Message: "В корректировочном документе отсутствуют изменённые строки"})
	}
	for _, l := range s.Lines {
		if strings.TrimSpace(l.ItemName) == "" {
			issues = append(issues, RequisiteIssue{Entity: "line", Field: fmt.Sprintf("lines[%d].itemName", l.LineNo-1), Message: fmt.Sprintf("Строка %d: не заполнено наименование позиции", l.LineNo)})
		}
		if !isValidFNSVATLabel(l.OldVATRateLabel) || !isValidFNSVATLabel(l.NewVATRateLabel) {
			issues = append(issues, RequisiteIssue{Entity: "line", Field: fmt.Sprintf("lines[%d].vatRateLabel", l.LineNo-1), Message: fmt.Sprintf("Строка %d: неподдерживаемая ставка НДС (%q / %q)", l.LineNo, l.OldVATRateLabel, l.NewVATRateLabel)})
		}
	}
	return issues
}

func validatePartyRequisites(entityKey, roleLabel string, p PartySnapshot, seller bool) []RequisiteIssue {
	var issues []RequisiteIssue
	refID := ""
	if !id.IsNil(p.ID) {
		refID = p.ID.String()
	}
	if p.DisplayName() == "" {
		issues = append(issues, RequisiteIssue{Entity: entityKey, EntityID: refID, Field: "name", Message: roleLabel + ": не указано наименование"})
	}
	inn := strings.TrimSpace(p.INN)
	kpp := strings.TrimSpace(p.KPP)
	ogrn := strings.TrimSpace(p.OGRN)
	addr := strings.TrimSpace(p.Address)

	if p.IsIndividual() {
		if inn != "" && !_digits12.MatchString(inn) {
			issues = append(issues, RequisiteIssue{Entity: entityKey, EntityID: refID, Field: "inn", Message: roleLabel + ": ИНН физлица должен содержать 12 цифр"})
		}
		return issues
	}

	if p.IsSoleTrader() {
		if !_digits12.MatchString(inn) {
			issues = append(issues, RequisiteIssue{Entity: entityKey, EntityID: refID, Field: "inn", Message: roleLabel + " (ИП): укажите 12-значный ИНН"})
		}
		if seller {
			if !_digits15.MatchString(ogrn) {
				issues = append(issues, RequisiteIssue{Entity: entityKey, EntityID: refID, Field: "ogrn", Message: roleLabel + " (ИП): укажите 15-значный ОГРНИП (требование ПП РФ № 26 от 23.01.2026)"})
			}
			if strings.TrimSpace(p.OGRNIPDate) == "" {
				issues = append(issues, RequisiteIssue{Entity: entityKey, EntityID: refID, Field: "ogrnipDate", Message: roleLabel + " (ИП): укажите дату присвоения ОГРНИП (требование ПП РФ № 26 от 23.01.2026)"})
			}
		}
	} else {
		if !_digits10.MatchString(inn) {
			issues = append(issues, RequisiteIssue{Entity: entityKey, EntityID: refID, Field: "inn", Message: roleLabel + ": укажите 10-значный ИНН организации"})
		}
		if !_digits9.MatchString(kpp) {
			issues = append(issues, RequisiteIssue{Entity: entityKey, EntityID: refID, Field: "kpp", Message: roleLabel + ": укажите 9-значный КПП организации"})
		}
	}
	if addr == "" {
		issues = append(issues, RequisiteIssue{Entity: entityKey, EntityID: refID, Field: "legalAddress", Message: roleLabel + ": укажите юридический или фактический адрес"})
	}
	if seller && !p.IsSoleTrader() && strings.TrimSpace(p.Director) == "" {
		issues = append(issues, RequisiteIssue{Entity: entityKey, EntityID: refID, Field: "director", Message: roleLabel + ": укажите ФИО руководителя для подписания"})
	}
	return issues
}

func validateCurrencyRequisites(c CurrencySnapshot) []RequisiteIssue {
	var issues []RequisiteIssue
	refID := ""
	if !id.IsNil(c.ID) {
		refID = c.ID.String()
	}
	if !_digits3.MatchString(strings.TrimSpace(c.OKVCode)) {
		issues = append(issues, RequisiteIssue{Entity: "currency", EntityID: refID, Field: "isoNumericCode", Message: "Валюта: укажите трёхзначный цифровой код ОКВ (например, 643 для RUB)"})
	}
	if strings.TrimSpace(c.Name) == "" {
		issues = append(issues, RequisiteIssue{Entity: "currency", EntityID: refID, Field: "name", Message: "Валюта: не заполнено наименование"})
	}
	return issues
}

// ValidateEDORequisites checks EDO participant IDs before sending to an operator.
func ValidateEDORequisites(seller, buyer PartySnapshot) []RequisiteIssue {
	var issues []RequisiteIssue
	if strings.TrimSpace(seller.EDOParticipantID) == "" {
		issues = append(issues, RequisiteIssue{Entity: "organization", EntityID: seller.ID.String(), Field: "edoParticipantId", Message: "Организация: укажите идентификатор участника ЭДО"})
	}
	if strings.TrimSpace(buyer.EDOParticipantID) == "" {
		issues = append(issues, RequisiteIssue{Entity: "counterparty", EntityID: buyer.ID.String(), Field: "edoParticipantId", Message: "Покупатель: укажите идентификатор участника ЭДО"})
	}
	return issues
}

// CanonicalJSON marshals a snapshot deterministically and computes its SHA-256 hex digest.
func CanonicalJSON(snapshot any) ([]byte, string, error) {
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return nil, "", fmt.Errorf("marshal closing snapshot: %w", err)
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]), nil
}

// FormatDateRU formats a timestamp into DD.MM.YYYY in loc.
func FormatDateRU(t time.Time, loc *time.Location) string {
	if t.IsZero() {
		return ""
	}
	if loc != nil {
		t = t.In(loc)
	}
	return t.Format("02.01.2006")
}

// FormatVATRateLabel converts a trade VAT rate (percent in 1/10000 and exempt
// flag) to the official FNS 2026 string representation.
func FormatVATRateLabel(percent types.Quantity, exempt bool, mode vat.Mode) string {
	if exempt || mode == vat.None {
		return "без НДС"
	}
	whole := int64(percent) / types.QuantityScale
	frac := int64(percent) % types.QuantityScale
	if frac == 0 {
		switch whole {
		case 22:
			return "22%"
		case 20:
			return "20%"
		case 18:
			return "18%"
		case 10:
			return "10%"
		case 7:
			return "7%"
		case 5:
			return "5%"
		case 0:
			return "0%"
		}
	}
	return strings.TrimRight(strings.TrimRight(percent.String(), "0"), ".") + "%"
}

func isValidFNSVATLabel(label string) bool {
	switch label {
	case "22%", "22/122", "20%", "20/120", "18%", "18/118", "10%", "10/110",
		"7%", "7/107", "5%", "5/105", "0%", "без НДС", "НДС исчисляется налоговым агентом":
		return true
	default:
		return false
	}
}
