package content

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/adjustments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_correction"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/tax_correction"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/tax_invoice"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/edo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/adjustments_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/closing_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/marking_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/audit"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/integrations"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/operation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing/render"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type closingParams struct {
	BasisType         string              `json:"basisType,omitempty" meta:"label:Тип основания" binding:"max=40"`
	BasisID           *id.ID              `json:"basisId,omitempty" meta:"label:Документ-основание,type:id"`
	DocKind           closing.DocKind     `json:"docKind,omitempty" meta:"label:Вид закрывающего документа"`
	DocumentID        *id.ID              `json:"documentId,omitempty" meta:"label:Закрывающий документ,type:id"`
	DocFunction       closing.DocFunction `json:"docFunction,omitempty" meta:"label:Функция документа"`
	ShipperID         *id.ID              `json:"shipperId,omitempty" meta:"label:Грузоотправитель,ref:counterparty"`
	ConsigneeID       *id.ID              `json:"consigneeId,omitempty" meta:"label:Грузополучатель,ref:counterparty"`
	PaymentDocRef     string              `json:"paymentDocRef,omitempty" meta:"label:К платёжно-расчётному документу (стр. 5)" binding:"max=300"`
	AdvanceInvoiceRef string              `json:"advanceInvoiceRef,omitempty" meta:"label:К авансовому СФ (стр. 5б)" binding:"max=300"`
	StateContractID   string              `json:"stateContractId,omitempty" meta:"label:Идентификатор госконтракта (стр. 8)" binding:"max=100"`
	RevisionNo        *int                `json:"revisionNo,omitempty" meta:"label:Номер редакции" binding:"omitempty,min=0"`
	CorrectionDate    *types.Date         `json:"correctionDate,omitempty" meta:"label:Дата исправления"`
	CorrectionReason  string              `json:"correctionReason,omitempty" meta:"label:Причина исправления" binding:"max=500"`
	PrintVariant      string              `json:"printVariant,omitempty" meta:"label:Вариант печати" binding:"max=32"`
	SigningMode       closing.SigningMode `json:"signingMode,omitempty" meta:"label:Режим подписи"`
	SignatureBase64   string              `json:"signatureBase64,omitempty" meta:"label:Откреплённая подпись (Base64)" binding:"max=200000"`
	ExternalEventID   string              `json:"externalEventId,omitempty" meta:"label:Внешний ID события ЭДО" binding:"max=128"`
	EventState        closing.EDOState    `json:"eventState,omitempty" meta:"label:Статус события ЭДО"`
	EventMessage      string              `json:"eventMessage,omitempty" meta:"label:Сообщение ЭДО" binding:"max=500"`
	ClarificationText string              `json:"clarificationText,omitempty" meta:"label:Текст уточнения" binding:"max=1000"`
}

type closingStateView struct {
	BasisType           string                   `json:"basisType"`
	BasisID             id.ID                    `json:"basisId"`
	BasisNumber         string                   `json:"basisNumber"`
	BasisDate           string                   `json:"basisDate"`
	BasisLabel          string                   `json:"basisLabel"`
	BasisPosted         bool                     `json:"basisPosted"`
	BasisEligible       bool                     `json:"basisEligible"`
	BasisReason         string                   `json:"basisReason,omitempty"`
	IsCorrection        bool                     `json:"isCorrection"`
	OriginalInvoice     *originalInvoiceView     `json:"originalInvoice,omitempty"`
	Existing            *existingClosingView     `json:"existing,omitempty"`
	RecommendedFunction closing.DocFunction      `json:"recommendedFunction"`
	SourceChanged       bool                     `json:"sourceChanged"`
	RequisitesValid     bool                     `json:"requisitesValid"`
	Issues              []closing.RequisiteIssue `json:"issues"`
	EDOReady            bool                     `json:"edoReady"`
	EDOIssues           []closing.RequisiteIssue `json:"edoIssues"`
	EDOProvider         string                   `json:"edoProvider,omitempty"`
	EDOProviderLabel    string                   `json:"edoProviderLabel,omitempty"`
	EDOIsStaging        bool                     `json:"edoIsStaging"`
	EDOIsEmulator       bool                     `json:"edoIsEmulator"`
	Revisions           []revisionView           `json:"revisions"`
	Transmission        *transmissionView        `json:"transmission,omitempty"`
	Permissions         closingPermissionsView   `json:"permissions"`
}

type originalInvoiceView struct {
	ID         id.ID               `json:"id"`
	Number     string              `json:"number"`
	Date       string              `json:"date"`
	Function   closing.DocFunction `json:"function"`
	RevisionNo int                 `json:"revisionNo"`
}

type existingClosingView struct {
	DocKind           closing.DocKind     `json:"docKind"`
	ID                id.ID               `json:"id"`
	Number            string              `json:"number"`
	Date              string              `json:"date"`
	Posted            bool                `json:"posted"`
	Version           int                 `json:"version"`
	DocFunction       closing.DocFunction `json:"docFunction"`
	DocFunctionLabel  string              `json:"docFunctionLabel"`
	RevisionNo        int                 `json:"revisionNo"`
	CorrectionDate    string              `json:"correctionDate,omitempty"`
	CorrectionReason  string              `json:"correctionReason,omitempty"`
	EDOStatus         closing.EDOState    `json:"edoStatus"`
	AmountWithoutVAT  string              `json:"amountWithoutVat,omitempty"`
	VATAmount         string              `json:"vatAmount,omitempty"`
	TotalAmount       string              `json:"totalAmount,omitempty"`
	IncreaseTotal     string              `json:"increaseTotal,omitempty"`
	DecreaseTotal     string              `json:"decreaseTotal,omitempty"`
	CurrencyCode      string              `json:"currencyCode"`
	CurrencyDecimals  int                 `json:"currencyDecimals"`
	ShipperID         *id.ID              `json:"shipperId,omitempty"`
	ConsigneeID       *id.ID              `json:"consigneeId,omitempty"`
	PaymentDocRef     string              `json:"paymentDocRef,omitempty"`
	AdvanceInvoiceRef string              `json:"advanceInvoiceRef,omitempty"`
	StateContractID   string              `json:"stateContractId,omitempty"`
}

type revisionView struct {
	ID               id.ID               `json:"id"`
	RevisionNo       int                 `json:"revisionNo"`
	RevisionDate     string              `json:"revisionDate"`
	DocFunction      closing.DocFunction `json:"docFunction"`
	DocFunctionLabel string              `json:"docFunctionLabel"`
	Reason           string              `json:"reason,omitempty"`
	XMLFormat        string              `json:"xmlFormat"`
	XMLFileID        string              `json:"xmlFileId"`
	SnapshotSHA256   string              `json:"snapshotSha256"`
	XMLSHA256        string              `json:"xmlSha256"`
	IssuedAt         time.Time           `json:"issuedAt"`
	IssuedByName     string              `json:"issuedByName,omitempty"`
}

type transmissionView struct {
	ID                id.ID               `json:"id"`
	RevisionNo        int                 `json:"revisionNo"`
	Provider          string              `json:"provider"`
	ProviderLabel     string              `json:"providerLabel"`
	SenderEDOID       string              `json:"senderEdoId"`
	RecipientEDOID    string              `json:"recipientEdoId"`
	ClientMessageID   id.ID               `json:"clientMessageId"`
	OperatorMessageID string              `json:"operatorMessageId,omitempty"`
	OperatorEntityID  string              `json:"operatorEntityId,omitempty"`
	State             closing.EDOState    `json:"state"`
	SigningMode       closing.SigningMode `json:"signingMode"`
	SignatureSHA256   string              `json:"signatureSha256,omitempty"`
	LastError         string              `json:"lastError,omitempty"`
	ClarificationText string              `json:"clarificationText,omitempty"`
	AttemptCount      int                 `json:"attemptCount"`
	UpdatedAt         time.Time           `json:"updatedAt"`
	CanSend           bool                `json:"canSend"`
	CanSign           bool                `json:"canSign"`
	CanSync           bool                `json:"canSync"`
	Events            []edoEventView      `json:"events"`
}

type edoEventView struct {
	ID              id.ID            `json:"id"`
	EventType       string           `json:"eventType"`
	ExternalEventID string           `json:"externalEventId,omitempty"`
	StateBefore     closing.EDOState `json:"stateBefore"`
	StateAfter      closing.EDOState `json:"stateAfter"`
	Message         string           `json:"message"`
	CreatedAt       time.Time        `json:"createdAt"`
}

type closingPermissionsView struct {
	CanIssue       bool `json:"canIssue"`
	CanRevise      bool `json:"canRevise"`
	CanPrint       bool `json:"canPrint"`
	CanDownloadXML bool `json:"canDownloadXml"`
	CanSignEDO     bool `json:"canSignEdo"`
	CanSendEDO     bool `json:"canSendEdo"`
	CanSyncEDO     bool `json:"canSyncEdo"`
}

type issueResultView struct {
	DocKind        closing.DocKind     `json:"docKind"`
	ID             id.ID               `json:"id"`
	Number         string              `json:"number"`
	DocFunction    closing.DocFunction `json:"docFunction"`
	RevisionNo     int                 `json:"revisionNo"`
	AlreadyExisted bool                `json:"alreadyExisted"`
}

type xmlDownloadView struct {
	FileName     string `json:"fileName"`
	Format       string `json:"format"`
	SHA256       string `json:"sha256"`
	XMLBase64    string `json:"xmlBase64"`
	XSDValidated bool   `json:"xsdValidated"`
}

// ─── Source & Party Loaders (always enforce readaccess & FLS) ────────────────

func (d *closingDesk) loadPrimarySource(
	ctx context.Context,
	basis entity.TypedRef,
	shipperID, consigneeID *id.ID,
	paymentDocRef, advanceInvoiceRef, stateContractID string,
) (closing.SourcePrimaryInput, error) {
	switch basis.Type {
	case "GoodsReceipt", "PurchaseReturn", "PurchaseCorrection":
		return closing.SourcePrimaryInput{}, closing.SupplierOwnedError(basis.Type)
	case "GoodsIssue":
		if err := requireSourceAccess(ctx, goods_issue.Definition.Key, basis.ID,
			"organization_id", "customer_id", "payer_id", "contract_id", "currency_id", "vat_mode", "total_amount", "posted", "number", "date",
			"goods.marking_codes", "goods.item_id", "goods.quantity", "goods.amount", "goods.vat_rate_id", "goods.vat_amount", "goods.total"); err != nil {
			return closing.SourcePrimaryInput{}, err
		}
		gi, err := closing_repo.LoadGoodsIssue(ctx, basis.ID)
		if err != nil {
			return closing.SourcePrimaryInput{}, err
		}
		return d.buildPrimaryInputFromGoodsIssue(ctx, gi, shipperID, consigneeID, paymentDocRef, advanceInvoiceRef, stateContractID)
	case "WorkOrder":
		if d.workOrderOpt != nil {
			on, err := d.workOrderOpt(ctx)
			if err != nil {
				return closing.SourcePrimaryInput{}, err
			}
			if !on {
				return closing.SourcePrimaryInput{}, apperror.NewBusinessRule(apperror.CodeOptionDisabled, "Функциональная опция «Заказ-наряды» отключена")
			}
		}
		if err := requireSourceAccess(ctx, work_order.Definition.Key, basis.ID,
			"organization_id", "customer_id", "payer_id", "contract_id", "currency_id", "vat_mode", "total_amount", "status", "posted", "number", "date",
			"works.item_id", "works.quantity", "works.amount", "works.vat_rate_id", "works.vat_amount", "works.total",
			"goods.marking_codes", "goods.item_id", "goods.quantity", "goods.amount", "goods.vat_rate_id", "goods.vat_amount", "goods.total"); err != nil {
			return closing.SourcePrimaryInput{}, err
		}
		wo, err := closing_repo.LoadWorkOrder(ctx, basis.ID)
		if err != nil {
			return closing.SourcePrimaryInput{}, err
		}
		if marks, err := marking_repo.Invoice(ctx, "WorkOrder", wo.ID); err != nil {
			return closing.SourcePrimaryInput{}, err
		} else if len(marks) > 0 {
			return closing.SourcePrimaryInput{}, apperror.NewValidation("Маркированный товар оформите отдельной отгрузкой. В наряде поддержаны материалы услуги")
		}
		return d.buildPrimaryInputFromWorkOrder(ctx, wo, shipperID, consigneeID, paymentDocRef, advanceInvoiceRef, stateContractID)
	default:
		return closing.SourcePrimaryInput{}, apperror.NewBusinessRule(closing.CodeSourceUnfit, "Неподдерживаемый документ-основание для СФ/УПД").WithDetail("basisType", basis.Type)
	}
}

func (d *closingDesk) buildPrimaryInputFromGoodsIssue(
	ctx context.Context,
	gi *closing_repo.GoodsIssueData,
	shipperID, consigneeID *id.ID,
	paymentDocRef, advanceInvoiceRef, stateContractID string,
) (closing.SourcePrimaryInput, error) {
	if gi.OrganizationID == nil {
		return closing.SourcePrimaryInput{}, apperror.NewBusinessRule(closing.CodeRequisitesMissing, "В расходной накладной не указана организация")
	}
	parties, err := loadClosingParties(ctx, *gi.OrganizationID, gi.CustomerID, gi.PayerID, shipperID, consigneeID, gi.ContractID, gi.CurrencyID)
	if err != nil {
		return closing.SourcePrimaryInput{}, err
	}
	itemIDs := make([]id.ID, 0, len(gi.Lines))
	vatIDs := make([]id.ID, 0, len(gi.Lines))
	for _, l := range gi.Lines {
		itemIDs = append(itemIDs, l.ItemID)
		if l.VATRateID != nil {
			vatIDs = append(vatIDs, *l.VATRateID)
		}
	}
	itemsMeta, err := closing_repo.LoadItemsMeta(ctx, uniqueIDs(itemIDs))
	if err != nil {
		return closing.SourcePrimaryInput{}, err
	}
	vatMeta, err := closing_repo.LoadVATRatesMeta(ctx, uniqueIDs(vatIDs))
	if err != nil {
		return closing.SourcePrimaryInput{}, err
	}
	marks, err := marking_repo.Invoice(ctx, "GoodsIssue", gi.ID)
	if err != nil {
		return closing.SourcePrimaryInput{}, err
	}
	lines := make([]closing.SourcePrimaryLine, 0, len(gi.Lines))
	for _, l := range gi.Lines {
		im := itemsMeta[l.ItemID]
		var vm closing_repo.VATRateMeta
		if l.VATRateID != nil {
			vm = vatMeta[*l.VATRateID]
		}
		unit := l.Unit
		if unit == "" {
			unit = im.Unit
		}
		lines = append(lines, closing.SourcePrimaryLine{
			SourceLineNo: l.LineNo, MarkingCodes: marks[l.LineNo].Codes, MarkingKind: marks[l.LineNo].Group,
			Kind:       sourceKindFromItem(l.ItemKind),
			ItemID:     l.ItemID,
			ItemCode:   im.Code,
			ItemName:   im.Name,
			Unit:       unit,
			OKEICode:   im.OKEICode,
			Quantity:   l.Quantity,
			Price:      l.Price,
			Amount:     l.Amount,
			VATRateID:  l.VATRateID,
			VATPercent: vm.Percent,
			VATExempt:  vm.Exempt,
			VATAmount:  l.VATAmount,
			Total:      l.Total,
		})
	}
	return closing.SourcePrimaryInput{
		BasisType:         "GoodsIssue",
		BasisID:           gi.ID,
		BasisNumber:       gi.Number,
		BasisDate:         gi.Date,
		BasisLabel:        "Расходная накладная",
		Posted:            gi.Posted && !gi.DeletionMark,
		VATMode:           gi.VATMode,
		SellerVATPayer:    parties.sellerVATPayer,
		Currency:          parties.currency,
		Seller:            parties.seller,
		Buyer:             parties.buyer,
		Customer:          parties.customer,
		Shipper:           parties.shipper,
		Consignee:         parties.consignee,
		ContractRef:       parties.contractRef,
		PaymentDocRef:     paymentDocRef,
		AdvanceInvoiceRef: advanceInvoiceRef,
		StateContractID:   stateContractID,
		Lines:             lines,
	}, nil
}

func (d *closingDesk) buildPrimaryInputFromWorkOrder(
	ctx context.Context,
	wo *closing_repo.WorkOrderData,
	shipperID, consigneeID *id.ID,
	paymentDocRef, advanceInvoiceRef, stateContractID string,
) (closing.SourcePrimaryInput, error) {
	if wo.OrganizationID == nil {
		return closing.SourcePrimaryInput{}, apperror.NewBusinessRule(closing.CodeRequisitesMissing, "В заказ-наряде не указана организация")
	}
	parties, err := loadClosingParties(ctx, *wo.OrganizationID, wo.CustomerID, wo.PayerID, shipperID, consigneeID, wo.ContractID, wo.CurrencyID)
	if err != nil {
		return closing.SourcePrimaryInput{}, err
	}
	itemIDs := make([]id.ID, 0, len(wo.Works)+len(wo.Goods)+len(wo.Materials))
	vatIDs := make([]id.ID, 0, len(wo.Works)+len(wo.Goods))
	for _, l := range wo.Works {
		itemIDs = append(itemIDs, l.ItemID)
		if l.VATRateID != nil {
			vatIDs = append(vatIDs, *l.VATRateID)
		}
	}
	for _, l := range wo.Goods {
		itemIDs = append(itemIDs, l.ItemID)
		if l.VATRateID != nil {
			vatIDs = append(vatIDs, *l.VATRateID)
		}
	}
	for _, m := range wo.Materials {
		itemIDs = append(itemIDs, m.ItemID)
	}
	itemsMeta, err := closing_repo.LoadItemsMeta(ctx, uniqueIDs(itemIDs))
	if err != nil {
		return closing.SourcePrimaryInput{}, err
	}
	vatMeta, err := closing_repo.LoadVATRatesMeta(ctx, uniqueIDs(vatIDs))
	if err != nil {
		return closing.SourcePrimaryInput{}, err
	}
	// Billable rows = Works + separately sold Goods. Materials included in works
	// are NOT billed as separate monetary rows (no revenue duplication) and are
	// summarized in IncludedMaterialsRef for transparency on printed forms.
	lines := make([]closing.SourcePrimaryLine, 0, len(wo.Works)+len(wo.Goods))
	for _, l := range wo.Works {
		im := itemsMeta[l.ItemID]
		var vm closing_repo.VATRateMeta
		if l.VATRateID != nil {
			vm = vatMeta[*l.VATRateID]
		}
		unit := l.Unit
		if unit == "" {
			unit = im.Unit
		}
		kind := sourceKindFromItem(l.ItemKind)
		if kind == closing.SourceGoods {
			kind = closing.SourceWork
		}
		lines = append(lines, closing.SourcePrimaryLine{
			SourceLineNo: l.LineNo,
			Kind:         kind,
			ItemID:       l.ItemID,
			ItemCode:     im.Code,
			ItemName:     im.Name,
			Unit:         unit,
			OKEICode:     im.OKEICode,
			Quantity:     l.Quantity,
			Price:        l.Price,
			Amount:       l.Amount,
			VATRateID:    l.VATRateID,
			VATPercent:   vm.Percent,
			VATExempt:    vm.Exempt,
			VATAmount:    l.VATAmount,
			Total:        l.Total,
		})
	}
	offset := len(wo.Works)
	for _, l := range wo.Goods {
		im := itemsMeta[l.ItemID]
		var vm closing_repo.VATRateMeta
		if l.VATRateID != nil {
			vm = vatMeta[*l.VATRateID]
		}
		unit := l.Unit
		if unit == "" {
			unit = im.Unit
		}
		lines = append(lines, closing.SourcePrimaryLine{
			SourceLineNo: offset + l.LineNo,
			Kind:         closing.SourceGoods,
			ItemID:       l.ItemID,
			ItemCode:     im.Code,
			ItemName:     im.Name,
			Unit:         unit,
			OKEICode:     im.OKEICode,
			Quantity:     l.Quantity,
			Price:        l.Price,
			Amount:       l.Amount,
			VATRateID:    l.VATRateID,
			VATPercent:   vm.Percent,
			VATExempt:    vm.Exempt,
			VATAmount:    l.VATAmount,
			Total:        l.Total,
		})
	}
	var matParts []string
	for _, m := range wo.Materials {
		im := itemsMeta[m.ItemID]
		name := im.Name
		if name == "" {
			name = "Материал"
		}
		unit := im.Unit
		if unit == "" {
			unit = "шт."
		}
		matParts = append(matParts, name+" ("+formatQuantityShort(m.Quantity)+" "+unit+")")
	}
	includedRef := ""
	if len(matParts) > 0 {
		includedRef = "Включённые в стоимость работ материалы: " + strings.Join(matParts, ", ")
	}
	basisDate := wo.Date
	if wo.ClosedAt != nil && !wo.ClosedAt.IsZero() {
		basisDate = *wo.ClosedAt
	}
	return closing.SourcePrimaryInput{
		BasisType:            "WorkOrder",
		BasisID:              wo.ID,
		BasisNumber:          wo.Number,
		BasisDate:            basisDate,
		BasisLabel:           "Заказ-наряд",
		Posted:               wo.Posted && !wo.DeletionMark,
		WorkOrderClosed:      wo.Status == state.Closed,
		VATMode:              wo.VATMode,
		SellerVATPayer:       parties.sellerVATPayer,
		Currency:             parties.currency,
		Seller:               parties.seller,
		Buyer:                parties.buyer,
		Customer:             parties.customer,
		Shipper:              parties.shipper,
		Consignee:            parties.consignee,
		ContractRef:          parties.contractRef,
		PaymentDocRef:        paymentDocRef,
		AdvanceInvoiceRef:    advanceInvoiceRef,
		StateContractID:      stateContractID,
		IncludedMaterialsRef: includedRef,
		Lines:                lines,
	}, nil
}

func (d *closingDesk) loadCorrectionSource(
	ctx context.Context,
	basis entity.TypedRef,
	selfCorrectionID id.ID,
) (closing.SourceCorrectionInput, closing.DocFunction, *id.ID, error) {
	switch basis.Type {
	case "GoodsReceipt", "PurchaseReturn", "PurchaseCorrection":
		return closing.SourceCorrectionInput{}, "", nil, closing.SupplierOwnedError(basis.Type)
	case "SalesCorrection":
		if err := requireSourceAccess(ctx, sales_correction.Definition.Key, basis.ID,
			"goods_issue_id", "organization_id", "customer_id", "payer_id", "contract_id", "currency_id", "vat_mode", "posted", "number", "date",
			"goods.source_line", "goods.item_id", "goods.old_quantity", "goods.quantity", "goods.old_amount", "goods.amount",
			"goods.old_vat_rate_id", "goods.vat_rate_id", "goods.old_vat_amount", "goods.vat_amount", "goods.old_total", "goods.total"); err != nil {
			return closing.SourceCorrectionInput{}, "", nil, err
		}
		sc, err := closing_repo.LoadSalesCorrection(ctx, basis.ID)
		if err != nil {
			return closing.SourceCorrectionInput{}, "", nil, err
		}
		return d.buildCorrectionInputFromSalesCorrection(ctx, sc, selfCorrectionID)
	case "SalesReturn":
		if err := requireSourceAccess(ctx, sales_return.Definition.Key, basis.ID,
			"goods_issue_id", "organization_id", "customer_id", "payer_id", "contract_id", "currency_id", "vat_mode", "posted", "number", "date",
			"goods.source_line", "goods.item_id", "goods.quantity", "goods.amount", "goods.vat_rate_id", "goods.vat_amount", "goods.total"); err != nil {
			return closing.SourceCorrectionInput{}, "", nil, err
		}
		sr, err := closing_repo.LoadSalesReturn(ctx, basis.ID)
		if err != nil {
			return closing.SourceCorrectionInput{}, "", nil, err
		}
		return d.buildCorrectionInputFromSalesReturn(ctx, sr, selfCorrectionID)
	default:
		return closing.SourceCorrectionInput{}, "", nil, apperror.NewBusinessRule(closing.CodeSourceUnfit, "Неподдерживаемый документ-основание для КСФ/УКД").WithDetail("basisType", basis.Type)
	}
}

func (d *closingDesk) loadOriginalPrimary(
	ctx context.Context,
	goodsIssueID id.ID,
	selfCorrectionID id.ID,
	loc *time.Location,
) (orig closing.OriginalInvoiceRef, origFunc closing.DocFunction, lineMap map[int]int, prevID *id.ID, prevNum, prevDate string, err error) {
	marks, err := marking_repo.Invoice(ctx, "GoodsIssue", goodsIssueID)
	if err != nil {
		return orig, "", nil, nil, "", "", err
	}
	if len(marks) > 0 {
		return orig, "", nil, nil, "", "", apperror.NewValidation("Для корректировки маркированной отгрузки нужен профиль УКД с кодами")
	}
	primary, err := closing_repo.FindActivePrimaryByBasis(ctx, entity.NewTypedRef("GoodsIssue", goodsIssueID), false)
	if err != nil {
		return orig, "", nil, nil, "", "", err
	}
	if primary == nil || !primary.Posted {
		return orig, "", nil, nil, "", "", apperror.NewBusinessRule(closing.CodeOriginalMissing, "Сначала оформите и проведите первичный счёт-фактуру или УПД по исходной расходной накладной")
	}
	if err := requireSourceAccess(ctx, tax_invoice.Definition.Key, primary.ID, "number", "date", "doc_function"); err != nil {
		return orig, "", nil, nil, "", "", err
	}
	lineMap = map[int]int{}
	orig = closing.OriginalInvoiceRef{
		ID:         primary.ID,
		Number:     primary.Number,
		Date:       closing.FormatDateRU(primary.Date, loc),
		RevisionNo: primary.RevisionNo,
	}
	if primary.CorrectionDate != nil {
		orig.CorrectionDate = closing.FormatDateRU(*primary.CorrectionDate, loc)
	}
	origFunc = primary.DocFunction
	if rev, err := closing_repo.GetRevision(ctx, closing.KindTaxInvoice, primary.ID, -1); err != nil {
		return orig, "", nil, nil, "", "", err
	} else if rev != nil {
		var snap closing.PrimarySnapshot
		if err := json.Unmarshal(rev.SnapshotJSON, &snap); err == nil {
			orig.Number = snap.Number
			orig.Date = snap.Date
			orig.RevisionNo = snap.RevisionNo
			orig.CorrectionDate = snap.CorrectionDate
			origFunc = snap.DocFunction
			for _, l := range snap.Lines {
				if l.SourceLineNo > 0 {
					lineMap[l.SourceLineNo] = l.LineNo
				}
			}
		}
	}
	if prev, err := closing_repo.LastCorrectionForInvoice(ctx, primary.ID, selfCorrectionID); err != nil {
		return orig, "", nil, nil, "", "", err
	} else if prev != nil {
		prevID = new(prev.ID)
		prevNum = prev.Number
		prevDate = closing.FormatDateRU(prev.Date, loc)
	}
	return orig, origFunc, lineMap, prevID, prevNum, prevDate, nil
}

func (d *closingDesk) buildCorrectionInputFromSalesCorrection(
	ctx context.Context,
	sc *closing_repo.SalesCorrectionData,
	selfCorrectionID id.ID,
) (closing.SourceCorrectionInput, closing.DocFunction, *id.ID, error) {
	if sc.OrganizationID == nil {
		return closing.SourceCorrectionInput{}, "", nil, apperror.NewBusinessRule(closing.CodeRequisitesMissing, "В корректировке реализации не указана организация")
	}
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return closing.SourceCorrectionInput{}, "", nil, err
	}
	orig, origFunc, lineMap, prevID, prevNum, prevDate, err := d.loadOriginalPrimary(ctx, sc.GoodsIssueID, selfCorrectionID, loc)
	if err != nil {
		return closing.SourceCorrectionInput{}, "", nil, err
	}
	parties, err := loadClosingParties(ctx, *sc.OrganizationID, sc.CustomerID, sc.PayerID, nil, nil, sc.ContractID, sc.CurrencyID)
	if err != nil {
		return closing.SourceCorrectionInput{}, "", nil, err
	}
	itemIDs := make([]id.ID, 0, len(sc.Lines))
	vatIDs := make([]id.ID, 0, len(sc.Lines)*2)
	for _, l := range sc.Lines {
		itemIDs = append(itemIDs, l.ItemID)
		if l.OldVATRateID != nil {
			vatIDs = append(vatIDs, *l.OldVATRateID)
		}
		if l.VATRateID != nil {
			vatIDs = append(vatIDs, *l.VATRateID)
		}
	}
	itemsMeta, err := closing_repo.LoadItemsMeta(ctx, uniqueIDs(itemIDs))
	if err != nil {
		return closing.SourceCorrectionInput{}, "", nil, err
	}
	vatMeta, err := closing_repo.LoadVATRatesMeta(ctx, uniqueIDs(vatIDs))
	if err != nil {
		return closing.SourceCorrectionInput{}, "", nil, err
	}
	lines := make([]closing.SourceCorrectionLine, 0, len(sc.Lines))
	for _, l := range sc.Lines {
		im := itemsMeta[l.ItemID]
		var oldVM, newVM closing_repo.VATRateMeta
		if l.OldVATRateID != nil {
			oldVM = vatMeta[*l.OldVATRateID]
		}
		if l.VATRateID != nil {
			newVM = vatMeta[*l.VATRateID]
		}
		origNo := l.LineNo
		if l.SourceLine != nil {
			if mapped, ok := lineMap[*l.SourceLine]; ok {
				origNo = mapped
			} else {
				origNo = *l.SourceLine
			}
		}
		unit := l.Unit
		if unit == "" {
			unit = im.Unit
		}
		lines = append(lines, closing.SourceCorrectionLine{
			OriginalLineNo: origNo,
			Kind:           sourceKindFromItem(l.ItemKind),
			ItemID:         l.ItemID,
			ItemCode:       im.Code,
			ItemName:       im.Name,
			Unit:           unit,
			OKEICode:       im.OKEICode,
			OldQuantity:    l.OldQuantity,
			NewQuantity:    l.Quantity,
			OldPrice:       l.OldPrice,
			NewPrice:       l.Price,
			OldAmount:      l.OldAmount,
			NewAmount:      l.Amount,
			OldVATRateID:   l.OldVATRateID,
			OldVATPercent:  oldVM.Percent,
			OldVATExempt:   oldVM.Exempt,
			OldVATAmount:   l.OldVATAmount,
			OldTotal:       l.OldTotal,
			NewVATRateID:   l.VATRateID,
			NewVATPercent:  newVM.Percent,
			NewVATExempt:   newVM.Exempt,
			NewVATAmount:   l.VATAmount,
			NewTotal:       l.Total,
		})
	}
	return closing.SourceCorrectionInput{
		BasisType:      "SalesCorrection",
		BasisID:        sc.ID,
		BasisNumber:    sc.Number,
		BasisDate:      sc.Date,
		BasisLabel:     "Корректировка реализации",
		Posted:         sc.Posted && !sc.DeletionMark,
		VATMode:        sc.VATMode,
		SellerVATPayer: parties.sellerVATPayer,
		Currency:       parties.currency,
		Seller:         parties.seller,
		Buyer:          parties.buyer,
		Customer:       parties.customer,
		ContractRef:    parties.contractRef,
		Original:       orig,
		PreviousNumber: prevNum,
		PreviousDate:   prevDate,
		Lines:          lines,
	}, origFunc, prevID, nil
}

func (d *closingDesk) buildCorrectionInputFromSalesReturn(
	ctx context.Context,
	sr *closing_repo.SalesReturnData,
	selfCorrectionID id.ID,
) (closing.SourceCorrectionInput, closing.DocFunction, *id.ID, error) {
	if sr.OrganizationID == nil {
		return closing.SourceCorrectionInput{}, "", nil, apperror.NewBusinessRule(closing.CodeRequisitesMissing, "В возврате от покупателя не указана организация")
	}
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return closing.SourceCorrectionInput{}, "", nil, err
	}
	orig, origFunc, lineMap, prevID, prevNum, prevDate, err := d.loadOriginalPrimary(ctx, sr.GoodsIssueID, selfCorrectionID, loc)
	if err != nil {
		return closing.SourceCorrectionInput{}, "", nil, err
	}
	// Reconstruct the exact "before" state of each invoice line immediately
	// prior to this SalesReturn using S01's adjustments_repo.
	inv, err := (adjustments_repo.Reader{}).Invoice(ctx, entity.NewTypedRef(settlements.GoodsIssue, sr.GoodsIssueID), sr.ID, false)
	if err != nil || inv == nil {
		return closing.SourceCorrectionInput{}, "", nil, apperror.NewBusinessRule(closing.CodeSourceUnfit, "Не найдена исходная расходная накладная для возврата")
	}
	beforeByLine := map[int]adjustments.InvoiceLine{}
	for _, l := range inv.Lines {
		beforeByLine[l.Number] = l
	}
	for _, adj := range inv.Adjustments {
		// Apply only adjustments chronologically preceding this SalesReturn.
		if adj.Date.After(sr.Date) || (adj.Date.Equal(sr.Date) && adj.Ref.ID.String() > sr.ID.String()) {
			continue
		}
		for _, ch := range adj.Changes {
			cur, ok := beforeByLine[ch.Line]
			if !ok {
				continue
			}
			cur.Quantity -= ch.Off.Quantity
			cur.Amount -= ch.Off.Amount
			cur.VATAmount -= ch.Off.VATAmount
			cur.Total -= ch.Off.Total
			if adj.Correction {
				cur.Price = ch.Off.Price
				cur.RateID = ch.Off.RateID
			}
			beforeByLine[ch.Line] = cur
		}
	}

	// Aggregate return rows that reference the same source invoice line (e.g. multiple warehouse bins).
	type aggReturn struct {
		sourceLine int
		itemID     id.ID
		unit       string
		qty        types.Quantity
		amount     types.MinorUnits
		vatRateID  *id.ID
		vatAmount  types.MinorUnits
		total      types.MinorUnits
	}
	var order []int
	bySource := map[int]*aggReturn{}
	for _, l := range sr.Lines {
		srcNo := l.LineNo
		if l.SourceLine != nil {
			srcNo = *l.SourceLine
		}
		ag, ok := bySource[srcNo]
		if !ok {
			ag = &aggReturn{sourceLine: srcNo, itemID: l.ItemID, unit: l.Unit, vatRateID: l.VATRateID}
			bySource[srcNo] = ag
			order = append(order, srcNo)
		}
		ag.qty += l.Quantity
		ag.amount += l.Amount
		ag.vatAmount += l.VATAmount
		ag.total += l.Total
	}

	parties, err := loadClosingParties(ctx, *sr.OrganizationID, sr.CustomerID, sr.PayerID, nil, nil, sr.ContractID, sr.CurrencyID)
	if err != nil {
		return closing.SourceCorrectionInput{}, "", nil, err
	}
	itemIDs := make([]id.ID, 0, len(order))
	vatIDs := make([]id.ID, 0, len(order)*2)
	for _, srcNo := range order {
		ag := bySource[srcNo]
		itemIDs = append(itemIDs, ag.itemID)
		if ag.vatRateID != nil {
			vatIDs = append(vatIDs, *ag.vatRateID)
		}
		if b, ok := beforeByLine[srcNo]; ok && b.RateID != nil {
			vatIDs = append(vatIDs, *b.RateID)
		}
	}
	itemsMeta, err := closing_repo.LoadItemsMeta(ctx, uniqueIDs(itemIDs))
	if err != nil {
		return closing.SourceCorrectionInput{}, "", nil, err
	}
	vatMeta, err := closing_repo.LoadVATRatesMeta(ctx, uniqueIDs(vatIDs))
	if err != nil {
		return closing.SourceCorrectionInput{}, "", nil, err
	}

	lines := make([]closing.SourceCorrectionLine, 0, len(order))
	for _, srcNo := range order {
		ag := bySource[srcNo]
		before, ok := beforeByLine[srcNo]
		if !ok {
			return closing.SourceCorrectionInput{}, "", nil, apperror.NewBusinessRule(closing.CodeSourceUnfit, "Строка возврата не сопоставлена со строкой исходной накладной")
		}
		im := itemsMeta[ag.itemID]
		rateID := before.RateID
		if rateID == nil {
			rateID = ag.vatRateID
		}
		var vm closing_repo.VATRateMeta
		if rateID != nil {
			vm = vatMeta[*rateID]
		}
		origNo := srcNo
		if mapped, ok := lineMap[srcNo]; ok {
			origNo = mapped
		}
		unit := ag.unit
		if unit == "" {
			unit = before.Unit
		}
		if unit == "" {
			unit = im.Unit
		}
		newQty := before.Quantity - ag.qty
		newAmount := before.Amount - ag.amount
		newVAT := before.VATAmount - ag.vatAmount
		newTotal := before.Total - ag.total
		if newQty < 0 || newTotal < 0 {
			return closing.SourceCorrectionInput{}, "", nil, apperror.NewBusinessRule(closing.CodeSourceUnfit, "Количество или сумма возврата превышает остаток по строке накладной")
		}
		lines = append(lines, closing.SourceCorrectionLine{
			OriginalLineNo: origNo,
			Kind:           sourceKindFromItem(before.Kind),
			ItemID:         ag.itemID,
			ItemCode:       im.Code,
			ItemName:       im.Name,
			Unit:           unit,
			OKEICode:       im.OKEICode,
			OldQuantity:    before.Quantity,
			NewQuantity:    newQty,
			OldPrice:       before.Price,
			NewPrice:       before.Price,
			OldAmount:      before.Amount,
			NewAmount:      newAmount,
			OldVATRateID:   rateID,
			OldVATPercent:  vm.Percent,
			OldVATExempt:   vm.Exempt,
			OldVATAmount:   before.VATAmount,
			OldTotal:       before.Total,
			NewVATRateID:   rateID,
			NewVATPercent:  vm.Percent,
			NewVATExempt:   vm.Exempt,
			NewVATAmount:   newVAT,
			NewTotal:       newTotal,
		})
	}
	return closing.SourceCorrectionInput{
		BasisType:      "SalesReturn",
		BasisID:        sr.ID,
		BasisNumber:    sr.Number,
		BasisDate:      sr.Date,
		BasisLabel:     "Возврат от покупателя",
		Posted:         sr.Posted && !sr.DeletionMark,
		VATMode:        sr.VATMode,
		SellerVATPayer: parties.sellerVATPayer,
		Currency:       parties.currency,
		Seller:         parties.seller,
		Buyer:          parties.buyer,
		Customer:       parties.customer,
		ContractRef:    parties.contractRef,
		Original:       orig,
		PreviousNumber: prevNum,
		PreviousDate:   prevDate,
		Lines:          lines,
	}, origFunc, prevID, nil
}

type loadedParties struct {
	seller         closing.PartySnapshot
	sellerVATPayer bool
	buyer          closing.PartySnapshot
	customer       *closing.PartySnapshot
	shipper        *closing.PartySnapshot
	consignee      *closing.PartySnapshot
	contractRef    string
	currency       closing.CurrencySnapshot
}

func loadClosingParties(
	ctx context.Context,
	orgID, customerID id.ID,
	payerID, shipperID, consigneeID, contractID *id.ID,
	currencyID id.ID,
) (loadedParties, error) {
	var out loadedParties
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return out, apperror.NewForbidden("Служба проверки прав чтения недоступна")
	}
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return out, err
	}
	// Organization (Seller)
	if err := reads.RequireFields(ctx, "organization", "name", "inn"); err != nil {
		return out, err
	}
	orgRow, err := reads.ReadOne(ctx, "organization", orgID)
	if err != nil {
		return out, err
	}
	orgExt, err := closing_repo.OrgSettings(ctx, orgID)
	if err != nil {
		return out, err
	}
	out.seller, out.sellerVATPayer = partyFromOrgRow(orgID, orgRow.Fields, orgExt, loc)

	// Counterparty: Customer & optional separate Payer
	if err := reads.RequireFields(ctx, "counterparty", "name", "inn"); err != nil {
		return out, err
	}
	custSnap, err := loadCounterpartyParty(ctx, reads, customerID, loc)
	if err != nil {
		return out, err
	}
	if payerID != nil && !id.IsNil(*payerID) && *payerID != customerID {
		payerSnap, err := loadCounterpartyParty(ctx, reads, *payerID, loc)
		if err != nil {
			return out, err
		}
		out.buyer = payerSnap
		out.customer = &custSnap
	} else {
		out.buyer = custSnap
	}

	if shipperID != nil && !id.IsNil(*shipperID) {
		s, err := loadCounterpartyParty(ctx, reads, *shipperID, loc)
		if err != nil {
			return out, err
		}
		out.shipper = &s
	}
	if consigneeID != nil && !id.IsNil(*consigneeID) {
		c, err := loadCounterpartyParty(ctx, reads, *consigneeID, loc)
		if err != nil {
			return out, err
		}
		out.consignee = &c
	}
	if contractID != nil && !id.IsNil(*contractID) {
		cRow, err := reads.ReadOne(ctx, "contract", *contractID)
		if err != nil {
			return out, err
		}
		out.contractRef = strings.TrimSpace(stringField(cRow.Fields, "name"))
	}

	// Currency via readaccess + platform CurrencyUnits (never direct cat_currencies query).
	curRow, err := reads.ReadOne(ctx, "currency", currencyID)
	if err != nil {
		return out, err
	}
	units, err := postgres.CurrencyUnits(ctx, []id.ID{currencyID})
	if err != nil {
		return out, err
	}
	u := units[currencyID]
	okvCode, curName := closing.ResolveOKV(u.Code, stringField(curRow.Fields, "isoNumericCode"), stringField(curRow.Fields, "name"))
	if curName == "" {
		curName = u.Code
	}
	out.currency = closing.CurrencySnapshot{
		ID:            currencyID,
		Code:          u.Code,
		OKVCode:       okvCode,
		Name:          curName,
		DecimalPlaces: u.DecimalPlaces,
	}
	return out, nil
}

func partyFromOrgRow(uid id.ID, fields map[string]any, ext closing_repo.OrgClosingSettings, loc *time.Location) (closing.PartySnapshot, bool) {
	inn := strings.TrimSpace(stringField(fields, "inn"))
	kpp := strings.TrimSpace(stringField(fields, "kpp"))
	ogrn := strings.TrimSpace(stringField(fields, "ogrn"))
	addr := strings.TrimSpace(stringField(fields, "legalAddress"))
	if addr == "" {
		addr = strings.TrimSpace(stringField(fields, "actualAddress"))
	}
	legalForm := "company"
	if len(inn) == 12 || (len(ogrn) == 15 && kpp == "") {
		legalForm = "sole_trader"
	}
	ogrnipDate := ""
	if ext.OGRNIPDate != nil && !ext.OGRNIPDate.IsZero() {
		ogrnipDate = ext.OGRNIPDate.Format("02.01.2006")
	}
	vatPayer, _ := fields["vatPayer"].(bool)
	return closing.PartySnapshot{
		ID:               uid,
		Name:             strings.TrimSpace(stringField(fields, "name")),
		FullName:         strings.TrimSpace(stringField(fields, "fullName")),
		LegalForm:        legalForm,
		INN:              inn,
		KPP:              kpp,
		OGRN:             ogrn,
		OGRNIPDate:       ogrnipDate,
		Address:          addr,
		Director:         strings.TrimSpace(stringField(fields, "director")),
		Accountant:       strings.TrimSpace(stringField(fields, "accountant")),
		EDOParticipantID: strings.TrimSpace(ext.EDOParticipantID),
	}, vatPayer
}

func loadCounterpartyParty(ctx context.Context, reads *readaccess.Service, uid id.ID, loc *time.Location) (closing.PartySnapshot, error) {
	row, err := reads.ReadOne(ctx, "counterparty", uid)
	if err != nil {
		return closing.PartySnapshot{}, err
	}
	ext, err := closing_repo.CounterpartySettings(ctx, uid)
	if err != nil {
		return closing.PartySnapshot{}, err
	}
	addr := strings.TrimSpace(stringField(row.Fields, "legalAddress"))
	if addr == "" {
		addr = strings.TrimSpace(stringField(row.Fields, "actualAddress"))
	}
	ogrnipDate := ""
	if ext.OGRNIPDate != nil && !ext.OGRNIPDate.IsZero() {
		ogrnipDate = ext.OGRNIPDate.Format("02.01.2006")
	}
	return closing.PartySnapshot{
		ID:               uid,
		Name:             strings.TrimSpace(stringField(row.Fields, "name")),
		FullName:         strings.TrimSpace(stringField(row.Fields, "fullName")),
		LegalForm:        strings.TrimSpace(stringField(row.Fields, "legalForm")),
		INN:              strings.TrimSpace(stringField(row.Fields, "inn")),
		KPP:              strings.TrimSpace(stringField(row.Fields, "kpp")),
		OGRN:             strings.TrimSpace(stringField(row.Fields, "ogrn")),
		OGRNIPDate:       ogrnipDate,
		Address:          addr,
		EDOParticipantID: strings.TrimSpace(ext.EDOParticipantID),
	}, nil
}

func orgVATPayer(ctx context.Context, orgID id.ID) (bool, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return true, nil
	}
	row, err := reads.ReadOne(ctx, "organization", orgID)
	if err != nil {
		return false, err
	}
	v, _ := row.Fields["vatPayer"].(bool)
	return v, nil
}

func requireSourceAccess(ctx context.Context, entityKey string, uid id.ID, fields ...string) error {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return apperror.NewForbidden("Служба проверки прав чтения недоступна")
	}
	if err := reads.RequireFields(ctx, entityKey, fields...); err != nil {
		return err
	}
	_, err := reads.ReadOne(ctx, entityKey, uid)
	return err
}

// ─── Processing Commands ─────────────────────────────────────────────────────

func (d *closingDesk) state(ctx context.Context, p closingParams) (processing.Result, error) {
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return processing.Result{}, err
	}
	basis, docKind, docID, err := d.resolveTarget(ctx, p)
	if err != nil {
		return processing.Result{}, err
	}
	if basis.Type == "GoodsReceipt" || basis.Type == "PurchaseReturn" || basis.Type == "PurchaseCorrection" {
		return processing.Result{}, closing.SupplierOwnedError(basis.Type)
	}

	view := closingStateView{
		BasisType:   basis.Type,
		BasisID:     basis.ID,
		Issues:      []closing.RequisiteIssue{},
		EDOIssues:   []closing.RequisiteIssue{},
		Revisions:   []revisionView{},
		Permissions: d.permissionsView(ctx, basis.Type),
	}

	isCorrection := basis.Type == "SalesCorrection" || basis.Type == "SalesReturn"
	view.IsCorrection = isCorrection

	var sellerParty, buyerParty closing.PartySnapshot
	var orgID id.ID

	if !isCorrection {
		var existing *tax_invoice.TaxInvoice
		if docID != nil && !id.IsNil(*docID) && docKind == closing.KindTaxInvoice {
			existing, err = d.taxInvoices.ReadForProcessing(ctx, ClosingDocuments, *docID, false)
			if err != nil {
				return processing.Result{}, err
			}
			basis = existing.Basis
			view.BasisType, view.BasisID = basis.Type, basis.ID
		} else if found, err := closing_repo.FindActivePrimaryByBasis(ctx, basis, false); err != nil {
			return processing.Result{}, err
		} else if found != nil {
			existing, err = d.taxInvoices.ReadForProcessing(ctx, ClosingDocuments, found.ID, false)
			if err != nil {
				return processing.Result{}, err
			}
		}

		var shipID, consID *id.ID
		var payRef, advRef, stateRef string
		if existing != nil {
			shipID, consID = existing.ShipperID, existing.ConsigneeID
			payRef, advRef, stateRef = existing.PaymentDocRef, existing.AdvanceInvoiceRef, existing.StateContractID
		}
		if p.ShipperID != nil {
			shipID = p.ShipperID
		}
		if p.ConsigneeID != nil {
			consID = p.ConsigneeID
		}
		if p.PaymentDocRef != "" {
			payRef = p.PaymentDocRef
		}
		if p.AdvanceInvoiceRef != "" {
			advRef = p.AdvanceInvoiceRef
		}
		if p.StateContractID != "" {
			stateRef = p.StateContractID
		}

		src, err := d.loadPrimarySource(ctx, basis, shipID, consID, payRef, advRef, stateRef)
		if err != nil {
			return processing.Result{}, err
		}
		view.BasisNumber = src.BasisNumber
		view.BasisDate = closing.FormatDateRU(src.BasisDate, loc)
		view.BasisLabel = src.BasisLabel
		view.BasisPosted = src.Posted
		orgID = src.Seller.ID
		sellerParty, buyerParty = src.Seller, src.Buyer

		orgSettings, err := closing_repo.OrgSettings(ctx, orgID)
		if err != nil {
			return processing.Result{}, err
		}
		fn := closing.DefaultPrimaryFunction(orgSettings.DefaultClosingFunction, src.SellerVATPayer, src.VATMode)
		if p.DocFunction.IsPrimary() {
			fn = p.DocFunction
		} else if existing != nil && existing.DocFunction.IsPrimary() {
			fn = existing.DocFunction
		}
		view.RecommendedFunction = fn

		switch {
		case !src.Posted:
			view.BasisReason = "Проведите документ-основание перед оформлением закрывающих документов"
		case basis.Type == "WorkOrder" && !src.WorkOrderClosed:
			view.BasisReason = "Закройте заказ-наряд перед оформлением закрывающих документов"
		case len(src.Lines) == 0:
			view.BasisReason = "В документе-основании нет оплачиваемых строк товаров, работ или услуг"
		default:
			view.BasisEligible = true
		}

		if view.BasisEligible {
			snap, err := closing.BuildPrimary(id.Nil(), "ПРЕДПРОСМОТР", time.Now().In(loc), fn, 0, nil, "", src, loc)
			if err == nil {
				view.Issues = closing.ValidatePrimaryRequisites(snap)
				view.RequisitesValid = len(view.Issues) == 0
			}
			fp, err := closing.SourceFingerprint(src)
			if err == nil && existing != nil && existing.Posted && existing.SourceHash != "" && existing.SourceHash != fp {
				view.SourceChanged = true
			}
		}

		if existing != nil {
			exView := &existingClosingView{
				DocKind:           closing.KindTaxInvoice,
				ID:                existing.ID,
				Number:            existing.Number,
				Date:              closing.FormatDateRU(existing.Date, loc),
				Posted:            existing.Posted,
				Version:           existing.Version,
				DocFunction:       existing.DocFunction,
				DocFunctionLabel:  existing.DocFunction.Label(),
				RevisionNo:        existing.RevisionNo,
				CorrectionReason:  existing.CorrectionReason,
				EDOStatus:         existing.EDOStatus,
				AmountWithoutVAT:  strconv.FormatInt(int64(existing.AmountWithoutVAT), 10),
				VATAmount:         strconv.FormatInt(int64(existing.VATAmount), 10),
				TotalAmount:       strconv.FormatInt(int64(existing.TotalAmount), 10),
				CurrencyCode:      src.Currency.Code,
				CurrencyDecimals:  src.Currency.DecimalPlaces,
				ShipperID:         existing.ShipperID,
				ConsigneeID:       existing.ConsigneeID,
				PaymentDocRef:     existing.PaymentDocRef,
				AdvanceInvoiceRef: existing.AdvanceInvoiceRef,
				StateContractID:   existing.StateContractID,
			}
			if existing.CorrectionDate != nil {
				exView.CorrectionDate = closing.FormatDateRU(*existing.CorrectionDate, loc)
			}
			view.Existing = exView
			if err := d.populateRevisionsAndEDO(ctx, &view, closing.KindTaxInvoice, existing.ID, existing.RevisionNo, loc); err != nil {
				return processing.Result{}, err
			}
		}
	} else {
		var existing *tax_correction.TaxCorrection
		if docID != nil && !id.IsNil(*docID) && docKind == closing.KindTaxCorrection {
			existing, err = d.taxCorrections.ReadForProcessing(ctx, ClosingDocuments, *docID, false)
			if err != nil {
				return processing.Result{}, err
			}
			basis = existing.Basis
			view.BasisType, view.BasisID = basis.Type, basis.ID
		} else if found, err := closing_repo.FindActiveCorrectionByBasis(ctx, basis, false); err != nil {
			return processing.Result{}, err
		} else if found != nil {
			existing, err = d.taxCorrections.ReadForProcessing(ctx, ClosingDocuments, found.ID, false)
			if err != nil {
				return processing.Result{}, err
			}
		}

		selfID := id.Nil()
		if existing != nil {
			selfID = existing.ID
		}
		src, origFunc, _, srcErr := d.loadCorrectionSource(ctx, basis, selfID)
		if srcErr != nil {
			if appErr, ok := apperror.AsAppError(srcErr); ok && appErr.Code == closing.CodeOriginalMissing {
				view.BasisEligible = false
				view.BasisReason = srcErr.Error()
				view.RecommendedFunction = closing.FuncUKD1
				return processing.Output("Состояние закрывающих документов", view)
			}
			return processing.Result{}, srcErr
		}
		view.BasisNumber = src.BasisNumber
		view.BasisDate = closing.FormatDateRU(src.BasisDate, loc)
		view.BasisLabel = src.BasisLabel
		view.BasisPosted = src.Posted
		orgID = src.Seller.ID
		sellerParty, buyerParty = src.Seller, src.Buyer
		view.OriginalInvoice = &originalInvoiceView{
			ID:         src.Original.ID,
			Number:     src.Original.Number,
			Date:       src.Original.Date,
			Function:   origFunc,
			RevisionNo: src.Original.RevisionNo,
		}
		fn := closing.DefaultCorrectionFunction(origFunc, src.SellerVATPayer, src.VATMode)
		if p.DocFunction.IsCorrective() {
			fn = p.DocFunction
		} else if existing != nil && existing.DocFunction.IsCorrective() {
			fn = existing.DocFunction
		}
		view.RecommendedFunction = fn

		if !src.Posted {
			view.BasisReason = "Проведите корректировку или возврат перед оформлением КСФ/УКД"
		} else if len(src.Lines) == 0 {
			view.BasisReason = "В документе-основании нет изменённых строк"
		} else {
			view.BasisEligible = true
			snap, err := closing.BuildCorrection(id.Nil(), "ПРЕДПРОСМОТР", time.Now().In(loc), fn, 0, nil, "", src, loc)
			if err == nil {
				view.Issues = closing.ValidateCorrectionRequisites(snap)
				view.RequisitesValid = len(view.Issues) == 0
			}
			fp, err := closing.CorrectionSourceFingerprint(src)
			if err == nil && existing != nil && existing.Posted && existing.SourceHash != "" && existing.SourceHash != fp {
				view.SourceChanged = true
			}
		}

		if existing != nil {
			exView := &existingClosingView{
				DocKind:          closing.KindTaxCorrection,
				ID:               existing.ID,
				Number:           existing.Number,
				Date:             closing.FormatDateRU(existing.Date, loc),
				Posted:           existing.Posted,
				Version:          existing.Version,
				DocFunction:      existing.DocFunction,
				DocFunctionLabel: existing.DocFunction.Label(),
				RevisionNo:       existing.RevisionNo,
				CorrectionReason: existing.CorrectionReason,
				EDOStatus:        existing.EDOStatus,
				IncreaseTotal:    strconv.FormatInt(int64(existing.IncreaseTotal), 10),
				DecreaseTotal:    strconv.FormatInt(int64(existing.DecreaseTotal), 10),
				CurrencyCode:     src.Currency.Code,
				CurrencyDecimals: src.Currency.DecimalPlaces,
			}
			if existing.CorrectionDate != nil {
				exView.CorrectionDate = closing.FormatDateRU(*existing.CorrectionDate, loc)
			}
			view.Existing = exView
			if err := d.populateRevisionsAndEDO(ctx, &view, closing.KindTaxCorrection, existing.ID, existing.RevisionNo, loc); err != nil {
				return processing.Result{}, err
			}
		}
	}

	// EDO readiness summary (organization account + participant IDs)
	if !id.IsNil(orgID) {
		orgExt, err := closing_repo.OrgSettings(ctx, orgID)
		if err != nil {
			return processing.Result{}, err
		}
		hasAccount := false
		if orgExt.EDOAccountID != nil {
			if prov, err := edo.ValidateAccount(ctx, *orgExt.EDOAccountID, false); err == nil {
				hasAccount = true
				view.EDOProvider = string(prov)
				view.EDOProviderLabel = edoProviderLabel(prov)
				view.EDOIsStaging = prov == edo.ProviderDiadocStaging
				view.EDOIsEmulator = prov == edo.ProviderEmulator
			}
		}
		view.EDOIssues = closing.ValidateEDORequisites(sellerParty, buyerParty)
		if !hasAccount {
			view.EDOIssues = append([]closing.RequisiteIssue{{
				Entity:   "organization",
				EntityID: orgID.String(),
				Field:    "edoAccountId",
				Message:  "Организация: выберите действующий аккаунт оператора ЭДО",
			}}, view.EDOIssues...)
		}
		view.EDOReady = len(view.EDOIssues) == 0
	}

	return processing.Output("Состояние закрывающих документов", view)
}

func (d *closingDesk) populateRevisionsAndEDO(ctx context.Context, view *closingStateView, kind closing.DocKind, docID id.ID, currentRev int, loc *time.Location) error {
	revs, err := closing_repo.ListRevisions(ctx, kind, docID)
	if err != nil {
		return err
	}
	actorIDs := make([]id.ID, 0, len(revs))
	for _, r := range revs {
		if !id.IsNil(r.IssuedBy) {
			actorIDs = append(actorIDs, r.IssuedBy)
		}
	}
	userCards, _ := postgres.UserCards(ctx, uniqueIDs(actorIDs))
	view.Revisions = make([]revisionView, 0, len(revs))
	for _, r := range revs {
		name := ""
		if card, ok := userCards[r.IssuedBy]; ok {
			if card.DisplayName != "" {
				name = card.DisplayName
			} else {
				name = card.Email
			}
		}
		view.Revisions = append(view.Revisions, revisionView{
			ID:               r.ID,
			RevisionNo:       r.RevisionNo,
			RevisionDate:     closing.FormatDateRU(r.RevisionDate, loc),
			DocFunction:      r.DocFunction,
			DocFunctionLabel: r.DocFunction.Label(),
			Reason:           r.Reason,
			XMLFormat:        r.XMLFormat,
			XMLFileID:        r.XMLFileID,
			SnapshotSHA256:   r.SnapshotSHA256,
			XMLSHA256:        r.XMLSHA256,
			IssuedAt:         r.IssuedAt,
			IssuedByName:     name,
		})
	}
	tr, err := closing_repo.LoadTransmission(ctx, kind, docID, currentRev, false)
	if err != nil {
		return err
	}
	if tr == nil {
		return nil
	}
	events, err := closing_repo.ListEDOEvents(ctx, tr.ID)
	if err != nil {
		return err
	}
	evViews := make([]edoEventView, 0, len(events))
	for _, ev := range events {
		evViews = append(evViews, edoEventView{
			ID:              ev.ID,
			EventType:       ev.EventType,
			ExternalEventID: ev.ExternalEventID,
			StateBefore:     ev.StateBefore,
			StateAfter:      ev.StateAfter,
			Message:         ev.Message,
			CreatedAt:       ev.CreatedAt,
		})
	}
	canSign := tr.State == "" || tr.State == closing.EDOPrepared || tr.State == closing.EDOSignatureRequired || tr.State == closing.EDOError
	canSend := closing.CanSend(tr.State) == nil && (tr.SigningMode == closing.SignExternalDetached && len(tr.SignatureBytes) > 0 || tr.SigningMode == closing.SignStagingTestSign)
	canSync := tr.State == closing.EDOSending || tr.State == closing.EDOUnknown || tr.State == closing.EDOSent || tr.State == closing.EDODelivered || tr.State == closing.EDOClarificationRequested
	view.Transmission = &transmissionView{
		ID:                tr.ID,
		RevisionNo:        tr.RevisionNo,
		Provider:          tr.Provider,
		ProviderLabel:     edoProviderLabel(integrations.Provider(tr.Provider)),
		SenderEDOID:       tr.SenderEDOID,
		RecipientEDOID:    tr.RecipientEDOID,
		ClientMessageID:   tr.ClientMessageID,
		OperatorMessageID: tr.OperatorMessageID,
		OperatorEntityID:  tr.OperatorEntityID,
		State:             tr.State,
		SigningMode:       tr.SigningMode,
		SignatureSHA256:   tr.SignatureSHA256,
		LastError:         tr.LastError,
		ClarificationText: tr.ClarificationText,
		AttemptCount:      tr.AttemptCount,
		UpdatedAt:         tr.UpdatedAt,
		CanSend:           canSend,
		CanSign:           canSign,
		CanSync:           canSync,
		Events:            evViews,
	}
	return nil
}

// issue idempotently creates and posts a TaxInvoice or TaxCorrection for a basis.
// Concurrent requests serialize on LockSource: the second caller gets the
// existing issued document instead of creating a duplicate.
func (d *closingDesk) issue(ctx context.Context, p closingParams) (processing.Result, error) {
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return processing.Result{}, err
	}
	basis, err := parseBasis(p)
	if err != nil {
		return processing.Result{}, err
	}
	if basis.Type == "GoodsReceipt" || basis.Type == "PurchaseReturn" || basis.Type == "PurchaseCorrection" {
		return processing.Result{}, closing.SupplierOwnedError(basis.Type)
	}
	if err := closing_repo.LockSource(ctx, basis); err != nil {
		return processing.Result{}, err
	}

	if basis.Type == "GoodsIssue" || basis.Type == "WorkOrder" {
		existing, err := closing_repo.FindActivePrimaryByBasis(ctx, basis, true)
		if err != nil {
			return processing.Result{}, err
		}
		if existing != nil {
			if existing.Posted {
				if _, err := d.taxInvoices.ReadForProcessing(ctx, ClosingDocuments, existing.ID, false); err != nil {
					return processing.Result{}, err
				}
				return processing.Output("Закрывающий документ уже оформлен", issueResultView{
					DocKind:        closing.KindTaxInvoice,
					ID:             existing.ID,
					Number:         existing.Number,
					DocFunction:    existing.DocFunction,
					RevisionNo:     existing.RevisionNo,
					AlreadyExisted: true,
				})
			}
			// Post the existing draft idempotently.
			if err := d.taxInvoices.UpdateForProcessing(ctx, ClosingDocuments, existing.ID, func(doc *tax_invoice.TaxInvoice) error {
				applyPrimaryOverrides(doc, p)
				return nil
			}); err != nil {
				return processing.Result{}, err
			}
			if err := d.taxInvoices.PostForProcessing(ctx, ClosingDocuments, existing.ID); err != nil {
				return processing.Result{}, err
			}
			updated, err := d.taxInvoices.ReadForProcessing(ctx, ClosingDocuments, existing.ID, false)
			if err != nil {
				return processing.Result{}, err
			}
			return processing.Output("Закрывающий документ проведён", issueResultView{
				DocKind:        closing.KindTaxInvoice,
				ID:             updated.ID,
				Number:         updated.Number,
				DocFunction:    updated.DocFunction,
				RevisionNo:     updated.RevisionNo,
				AlreadyExisted: false,
			})
		}

		src, err := d.loadPrimarySource(ctx, basis, p.ShipperID, p.ConsigneeID, p.PaymentDocRef, p.AdvanceInvoiceRef, p.StateContractID)
		if err != nil {
			return processing.Result{}, err
		}
		orgSettings, err := closing_repo.OrgSettings(ctx, src.Seller.ID)
		if err != nil {
			return processing.Result{}, err
		}
		fn := closing.DefaultPrimaryFunction(orgSettings.DefaultClosingFunction, src.SellerVATPayer, src.VATMode)
		if p.DocFunction.IsPrimary() {
			fn = p.DocFunction
		}
		doc := &tax_invoice.TaxInvoice{
			Document:          entity.NewDocument(),
			Basis:             basis,
			DocFunction:       fn,
			ShipperID:         p.ShipperID,
			ConsigneeID:       p.ConsigneeID,
			PaymentDocRef:     strings.TrimSpace(p.PaymentDocRef),
			AdvanceInvoiceRef: strings.TrimSpace(p.AdvanceInvoiceRef),
			StateContractID:   strings.TrimSpace(p.StateContractID),
			EDOStatus:         closing.EDODraft,
		}
		doc.Date = src.BasisDate
		audit.EnrichCreatedByDirect(ctx, &doc.CreatedBy, &doc.UpdatedBy)
		if err := d.taxInvoices.CreateAndPostForProcessing(ctx, ClosingDocuments, doc); err != nil {
			return processing.Result{}, err
		}
		return processing.Output("Закрывающий документ оформлен", issueResultView{
			DocKind:        closing.KindTaxInvoice,
			ID:             doc.ID,
			Number:         doc.Number,
			DocFunction:    doc.DocFunction,
			RevisionNo:     doc.RevisionNo,
			AlreadyExisted: false,
		})
	}

	// Corrective document (SalesCorrection / SalesReturn)
	existing, err := closing_repo.FindActiveCorrectionByBasis(ctx, basis, true)
	if err != nil {
		return processing.Result{}, err
	}
	if existing != nil {
		if existing.Posted {
			if _, err := d.taxCorrections.ReadForProcessing(ctx, ClosingDocuments, existing.ID, false); err != nil {
				return processing.Result{}, err
			}
			return processing.Output("Корректировочный документ уже оформлен", issueResultView{
				DocKind:        closing.KindTaxCorrection,
				ID:             existing.ID,
				Number:         existing.Number,
				DocFunction:    existing.DocFunction,
				RevisionNo:     existing.RevisionNo,
				AlreadyExisted: true,
			})
		}
		if p.DocFunction.IsCorrective() {
			if err := d.taxCorrections.UpdateForProcessing(ctx, ClosingDocuments, existing.ID, func(doc *tax_correction.TaxCorrection) error {
				doc.DocFunction = p.DocFunction
				return nil
			}); err != nil {
				return processing.Result{}, err
			}
		}
		if err := d.taxCorrections.PostForProcessing(ctx, ClosingDocuments, existing.ID); err != nil {
			return processing.Result{}, err
		}
		updated, err := d.taxCorrections.ReadForProcessing(ctx, ClosingDocuments, existing.ID, false)
		if err != nil {
			return processing.Result{}, err
		}
		return processing.Output("Корректировочный документ проведён", issueResultView{
			DocKind:        closing.KindTaxCorrection,
			ID:             updated.ID,
			Number:         updated.Number,
			DocFunction:    updated.DocFunction,
			RevisionNo:     updated.RevisionNo,
			AlreadyExisted: false,
		})
	}

	src, origFunc, _, err := d.loadCorrectionSource(ctx, basis, id.Nil())
	if err != nil {
		return processing.Result{}, err
	}
	fn := closing.DefaultCorrectionFunction(origFunc, src.SellerVATPayer, src.VATMode)
	if p.DocFunction.IsCorrective() {
		fn = p.DocFunction
	}
	doc := &tax_correction.TaxCorrection{
		Document:    entity.NewDocument(),
		Basis:       basis,
		DocFunction: fn,
		EDOStatus:   closing.EDODraft,
	}
	doc.Date = src.BasisDate
	audit.EnrichCreatedByDirect(ctx, &doc.CreatedBy, &doc.UpdatedBy)
	if err := d.taxCorrections.CreateAndPostForProcessing(ctx, ClosingDocuments, doc); err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Корректировочный документ оформлен", issueResultView{
		DocKind:        closing.KindTaxCorrection,
		ID:             doc.ID,
		Number:         doc.Number,
		DocFunction:    doc.DocFunction,
		RevisionNo:     doc.RevisionNo,
		AlreadyExisted: false,
	})
}

// revise creates a formal correction revision (Исправление № N+1) of an already
// issued TaxInvoice or TaxCorrection, preserving all previous immutable revisions.
func (d *closingDesk) revise(ctx context.Context, p closingParams) (processing.Result, error) {
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return processing.Result{}, err
	}
	reason := strings.TrimSpace(p.CorrectionReason)
	if reason == "" {
		return processing.Result{}, apperror.NewValidation("Укажите причину исправления реквизитов").WithDetail("field", "correctionReason")
	}
	if p.DocumentID == nil || id.IsNil(*p.DocumentID) {
		return processing.Result{}, apperror.NewValidation("Выберите закрывающий документ для исправления").WithDetail("field", "documentId")
	}
	corrDate := time.Now().UTC()
	if p.CorrectionDate != nil && !p.CorrectionDate.IsZero() {
		loc, err := postgres.TenantLocation(ctx)
		if err != nil {
			return processing.Result{}, err
		}
		corrDate = p.CorrectionDate.Start(loc)
	}

	switch p.DocKind {
	case closing.KindTaxInvoice:
		revCtx := context.WithValue(ctx, closingRevisionWrite{}, *p.DocumentID)
		var out issueResultView
		if err := d.taxInvoices.UpdateForProcessing(revCtx, ClosingDocuments, *p.DocumentID, func(doc *tax_invoice.TaxInvoice) error {
			if !doc.Posted {
				return apperror.NewBusinessRule(closing.CodeSourceUnfit, "Исправление оформляется только для уже выпущенного (проведённого) документа")
			}
			doc.RevisionNo++
			doc.CorrectionDate = &corrDate
			doc.CorrectionReason = reason
			applyPrimaryOverrides(doc, p)
			out = issueResultView{DocKind: closing.KindTaxInvoice, ID: doc.ID, Number: doc.Number, DocFunction: doc.DocFunction, RevisionNo: doc.RevisionNo}
			return nil
		}); err != nil {
			return processing.Result{}, err
		}
		return processing.Output("Оформлено исправление № "+strconv.Itoa(out.RevisionNo), out)
	case closing.KindTaxCorrection:
		revCtx := context.WithValue(ctx, closingRevisionWrite{}, *p.DocumentID)
		var out issueResultView
		if err := d.taxCorrections.UpdateForProcessing(revCtx, ClosingDocuments, *p.DocumentID, func(doc *tax_correction.TaxCorrection) error {
			if !doc.Posted {
				return apperror.NewBusinessRule(closing.CodeSourceUnfit, "Исправление оформляется только для уже выпущенного (проведённого) КСФ/УКД")
			}
			doc.RevisionNo++
			doc.CorrectionDate = &corrDate
			doc.CorrectionReason = reason
			if p.DocFunction.IsCorrective() {
				doc.DocFunction = p.DocFunction
			}
			out = issueResultView{DocKind: closing.KindTaxCorrection, ID: doc.ID, Number: doc.Number, DocFunction: doc.DocFunction, RevisionNo: doc.RevisionNo}
			return nil
		}); err != nil {
			return processing.Result{}, err
		}
		return processing.Output("Оформлено исправление № "+strconv.Itoa(out.RevisionNo), out)
	default:
		return processing.Result{}, apperror.NewValidation("Укажите вид закрывающего документа (tax_invoice или tax_correction)")
	}
}

// printRevision renders any saved immutable revision (or a full document pack)
// into self-contained HTML while strictly enforcing the current reader's FLS.
func (d *closingDesk) printRevision(ctx context.Context, p closingParams) (processing.Result, error) {
	if p.DocumentID == nil || id.IsNil(*p.DocumentID) {
		return processing.Result{}, apperror.NewValidation("Выберите закрывающий документ для печати")
	}
	revNo := -1
	if p.RevisionNo != nil {
		revNo = *p.RevisionNo
	}
	variant := strings.ToLower(strings.TrimSpace(p.PrintVariant))

	switch p.DocKind {
	case closing.KindTaxInvoice:
		doc, err := d.taxInvoices.ReadForProcessing(ctx, ClosingDocuments, *p.DocumentID, false)
		if err != nil {
			return processing.Result{}, err
		}
		rev, err := closing_repo.GetRevision(ctx, closing.KindTaxInvoice, doc.ID, revNo)
		if err != nil {
			return processing.Result{}, err
		}
		if rev == nil {
			return processing.Result{}, apperror.NewNotFound("Revision", strconv.Itoa(revNo))
		}
		var snap closing.PrimarySnapshot
		if err := json.Unmarshal(rev.SnapshotJSON, &snap); err != nil {
			return processing.Result{}, err
		}
		policy := security.GetFieldPolicy(ctx, tax_invoice.Definition.Key, "read")
		if variant == "pack" {
			closingVariant := "upd"
			if snap.DocFunction == closing.FuncSF {
				closingVariant = "sf"
			}
			items := []*printing.PrintData{printforms.PrimaryClosingPrintData(snap, closingVariant, policy)}
			if extras, err := d.buildBasisPrintPack(ctx, doc.Basis); err != nil {
				return processing.Result{}, err
			} else {
				items = append(items, extras...)
			}
			html, err := render.Pack("Комплект документов № "+snap.Number, items...)
			if err != nil {
				return processing.Result{}, err
			}
			return processing.Result{Message: "Комплект документов подготовлен к печати", Page: html}, nil
		}
		data := printforms.PrimaryClosingPrintData(snap, variant, policy)
		renderer, err := render.NewRenderer()
		if err != nil {
			return processing.Result{}, err
		}
		var buf bytes.Buffer
		if err := renderer.Render(&buf, printing.TableTemplate, data); err != nil {
			return processing.Result{}, err
		}
		return processing.Result{Message: "Печатная форма редакции № " + strconv.Itoa(rev.RevisionNo), Page: buf.String()}, nil

	case closing.KindTaxCorrection:
		doc, err := d.taxCorrections.ReadForProcessing(ctx, ClosingDocuments, *p.DocumentID, false)
		if err != nil {
			return processing.Result{}, err
		}
		rev, err := closing_repo.GetRevision(ctx, closing.KindTaxCorrection, doc.ID, revNo)
		if err != nil {
			return processing.Result{}, err
		}
		if rev == nil {
			return processing.Result{}, apperror.NewNotFound("Revision", strconv.Itoa(revNo))
		}
		var snap closing.CorrectionSnapshot
		if err := json.Unmarshal(rev.SnapshotJSON, &snap); err != nil {
			return processing.Result{}, err
		}
		policy := security.GetFieldPolicy(ctx, tax_correction.Definition.Key, "read")
		if variant == "pack" {
			closingVariant := "ukd"
			if snap.DocFunction == closing.FuncKSF {
				closingVariant = "ksf"
			}
			items := []*printing.PrintData{printforms.CorrectionClosingPrintData(snap, closingVariant, policy)}
			if extras, err := d.buildBasisPrintPack(ctx, doc.Basis); err != nil {
				return processing.Result{}, err
			} else {
				items = append(items, extras...)
			}
			html, err := render.Pack("Комплект корректировочных документов № "+snap.Number, items...)
			if err != nil {
				return processing.Result{}, err
			}
			return processing.Result{Message: "Комплект документов подготовлен к печати", Page: html}, nil
		}
		data := printforms.CorrectionClosingPrintData(snap, variant, policy)
		renderer, err := render.NewRenderer()
		if err != nil {
			return processing.Result{}, err
		}
		var buf bytes.Buffer
		if err := renderer.Render(&buf, printing.TableTemplate, data); err != nil {
			return processing.Result{}, err
		}
		return processing.Result{Message: "Печатная форма редакции № " + strconv.Itoa(rev.RevisionNo), Page: buf.String()}, nil

	default:
		return processing.Result{}, apperror.NewValidation("Укажите вид закрывающего документа")
	}
}

func (d *closingDesk) buildBasisPrintPack(ctx context.Context, basis entity.TypedRef) ([]*printing.PrintData, error) {
	switch basis.Type {
	case "GoodsIssue":
		gi, err := d.goodsIssues.ReadForProcessing(ctx, ClosingDocuments, basis.ID, false)
		if err != nil {
			return nil, err
		}
		data, err := printforms.GoodsIssue(ctx, gi, security.GetFieldPolicy(ctx, goods_issue.Definition.Key, "read"))
		if err != nil {
			return nil, err
		}
		return []*printing.PrintData{data}, nil
	case "WorkOrder":
		wo, err := d.workOrders.ReadForProcessing(ctx, ClosingDocuments, basis.ID, false)
		if err != nil {
			return nil, err
		}
		pol := security.GetFieldPolicy(ctx, work_order.Definition.Key, "read")
		act, err := printforms.WorkAct(ctx, wo, pol)
		if err != nil {
			return nil, err
		}
		order, err := printforms.WorkOrder(ctx, wo, pol)
		if err != nil {
			return nil, err
		}
		return []*printing.PrintData{act, order}, nil
	case "SalesCorrection":
		sc, err := d.salesCorrections.ReadForProcessing(ctx, ClosingDocuments, basis.ID, false)
		if err != nil {
			return nil, err
		}
		data, err := printforms.SalesCorrection(ctx, sc, security.GetFieldPolicy(ctx, sales_correction.Definition.Key, "read"))
		if err != nil {
			return nil, err
		}
		return []*printing.PrintData{data}, nil
	case "SalesReturn":
		sr, err := d.salesReturns.ReadForProcessing(ctx, ClosingDocuments, basis.ID, false)
		if err != nil {
			return nil, err
		}
		data, err := printforms.SalesReturn(ctx, sr, security.GetFieldPolicy(ctx, sales_return.Definition.Key, "read"))
		if err != nil {
			return nil, err
		}
		return []*printing.PrintData{data}, nil
	default:
		return nil, nil
	}
}

// downloadXML returns the validated FNS Windows-1251 XML file for a saved revision.
// Refuses download if FLS hides any financial or party fields so XML cannot bypass FLS.
func (d *closingDesk) downloadXML(ctx context.Context, p closingParams) (processing.Result, error) {
	if p.DocumentID == nil || id.IsNil(*p.DocumentID) {
		return processing.Result{}, apperror.NewValidation("Выберите закрывающий документ для выгрузки XML")
	}
	revNo := -1
	if p.RevisionNo != nil {
		revNo = *p.RevisionNo
	}
	if err := d.authorizeXMLAccess(ctx, p.DocKind, *p.DocumentID); err != nil {
		return processing.Result{}, err
	}
	rev, err := closing_repo.GetRevision(ctx, p.DocKind, *p.DocumentID, revNo)
	if err != nil {
		return processing.Result{}, err
	}
	if rev == nil {
		return processing.Result{}, apperror.NewNotFound("Revision", strconv.Itoa(revNo))
	}
	if err := edo.ValidateXML(ctx, rev.XMLFormat, rev.XMLBytes, false); err != nil {
		return processing.Result{}, err
	}
	return processing.Output("XML-файл ФНС "+rev.XMLFormat+" сформирован", xmlDownloadView{
		FileName:     rev.XMLFileID + ".xml",
		Format:       rev.XMLFormat,
		SHA256:       rev.XMLSHA256,
		XMLBase64:    base64.StdEncoding.EncodeToString(rev.XMLBytes),
		XSDValidated: true,
	})
}

func (d *closingDesk) authorizeXMLAccess(ctx context.Context, kind closing.DocKind, docID id.ID) error {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return apperror.NewForbidden("Служба проверки прав чтения недоступна")
	}
	if err := reads.RequireFields(ctx, "organization", "name", "inn", "kpp", "legal_address"); err != nil {
		return apperror.NewForbidden("Недостаточно прав на реквизиты организации для выгрузки XML")
	}
	if err := reads.RequireFields(ctx, "counterparty", "name", "inn", "kpp", "legal_address"); err != nil {
		return apperror.NewForbidden("Недостаточно прав на реквизиты контрагента для выгрузки XML")
	}
	switch kind {
	case closing.KindTaxInvoice:
		invoice, err := d.taxInvoices.ReadForProcessing(ctx, ClosingDocuments, docID, false)
		if err != nil {
			return err
		}
		if invoice.Basis.Type == "GoodsIssue" {
			if err := requireSourceAccess(ctx, goods_issue.Definition.Key, invoice.Basis.ID, "goods.marking_codes"); err != nil {
				return err
			}
		}
		if err := reads.RequireFields(ctx, tax_invoice.Definition.Key,
			"number", "date", "organization_id", "customer_id", "payer_id", "currency_id",
			"amount_without_vat", "vat_amount", "total_amount",
			"lines.item_id", "lines.quantity", "lines.price_without_vat", "lines.amount_without_vat", "lines.vat_amount", "lines.total"); err != nil {
			return apperror.NewForbidden("Недостаточно прав на финансовые поля документа для выгрузки XML")
		}
		return nil
	case closing.KindTaxCorrection:
		if _, err := d.taxCorrections.ReadForProcessing(ctx, ClosingDocuments, docID, false); err != nil {
			return err
		}
		if err := reads.RequireFields(ctx, tax_correction.Definition.Key,
			"number", "date", "organization_id", "customer_id", "payer_id", "currency_id",
			"increase_without_vat", "increase_vat", "increase_total", "decrease_without_vat", "decrease_vat", "decrease_total",
			"lines.item_id", "lines.old_quantity", "lines.new_quantity", "lines.old_total", "lines.new_total"); err != nil {
			return apperror.NewForbidden("Недостаточно прав на финансовые поля корректировочного документа для выгрузки XML")
		}
		return nil
	default:
		return apperror.NewValidation("Укажите вид закрывающего документа")
	}
}

// ─── EDO Commands ────────────────────────────────────────────────────────────

func (d *closingDesk) edoSign(ctx context.Context, p closingParams) (processing.Result, error) {
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return processing.Result{}, err
	}
	if p.DocumentID == nil || id.IsNil(*p.DocumentID) {
		return processing.Result{}, apperror.NewValidation("Выберите закрывающий документ для подписания")
	}
	if err := d.authorizeXMLAccess(ctx, p.DocKind, *p.DocumentID); err != nil {
		return processing.Result{}, err
	}
	revNo := -1
	if p.RevisionNo != nil {
		revNo = *p.RevisionNo
	}
	rev, err := closing_repo.GetRevision(ctx, p.DocKind, *p.DocumentID, revNo)
	if err != nil {
		return processing.Result{}, err
	}
	if rev == nil {
		return processing.Result{}, apperror.NewNotFound("Revision", strconv.Itoa(revNo))
	}
	orgID, seller, buyer, err := d.revisionParties(ctx, rev)
	if err != nil {
		return processing.Result{}, err
	}
	orgExt, err := closing_repo.OrgSettings(ctx, orgID)
	if err != nil {
		return processing.Result{}, err
	}
	if orgExt.EDOAccountID == nil {
		return processing.Result{}, apperror.NewBusinessRule(closing.CodeRequisitesMissing, "В карточке организации не выбран аккаунт оператора ЭДО")
	}
	provider, err := edo.ValidateAccount(ctx, *orgExt.EDOAccountID, true)
	if err != nil {
		return processing.Result{}, err
	}
	if issues := closing.ValidateEDORequisites(seller, buyer); len(issues) > 0 {
		return processing.Result{}, requisitesError(issues)
	}

	var sigBytes []byte
	var sigSHA string
	var msg string
	switch p.SigningMode {
	case closing.SignExternalDetached:
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(p.SignatureBase64))
		if err != nil || len(raw) == 0 {
			return processing.Result{}, apperror.NewValidation("Передайте корректную откреплённую подпись УКЭП в формате Base64").WithDetail("field", "signatureBase64")
		}
		sigBytes = raw
		sum := sha256.Sum256(raw)
		sigSHA = hex.EncodeToString(sum[:])
		msg = "Прикреплена внешняя откреплённая электронная подпись"
	case closing.SignStagingTestSign:
		if provider != edo.ProviderDiadocStaging && provider != edo.ProviderEmulator {
			return processing.Result{}, apperror.NewForbidden("Тестовая подпись разрешена только для тестового контура стейджинга или локального эмулятора")
		}
		msg = "Подтверждена тестовая подпись стейджинга (не является действительной УКЭП)"
	default:
		return processing.Result{}, apperror.NewValidation("Выберите способ подписания: внешняя откреплённая подпись (external_detached) или тестовая подпись стейджинга (staging_test_signature)")
	}

	tr, err := closing_repo.LoadTransmission(ctx, p.DocKind, *p.DocumentID, rev.RevisionNo, true)
	if err != nil {
		return processing.Result{}, err
	}
	actor := currentActorID(ctx)
	var actorPtr *id.ID
	if !id.IsNil(actor) {
		actorPtr = &actor
	}
	if tr == nil {
		tr = &closing.Transmission{
			ID:              id.New(),
			RevisionID:      rev.ID,
			DocKind:         p.DocKind,
			DocumentID:      *p.DocumentID,
			RevisionNo:      rev.RevisionNo,
			OrganizationID:  orgID,
			AccountID:       *orgExt.EDOAccountID,
			Provider:        string(provider),
			SenderEDOID:     seller.EDOParticipantID,
			RecipientEDOID:  buyer.EDOParticipantID,
			ClientMessageID: id.New(),
			State:           closing.EDOPrepared,
			SigningMode:     p.SigningMode,
			SignatureSHA256: sigSHA,
			SignatureBytes:  sigBytes,
			CreatedBy:       actor,
		}
		if err := closing_repo.CreateTransmission(ctx, *tr); err != nil {
			return processing.Result{}, err
		}
		_, err = closing_repo.AppendEDOEvent(ctx, closing.EDOEvent{
			ID:             id.New(),
			TransmissionID: tr.ID,
			EventType:      "signed",
			StateBefore:    closing.EDOReady,
			StateAfter:     closing.EDOPrepared,
			Message:        msg,
			ActorID:        actorPtr,
		})
		return processing.Result{Message: msg}, err
	}
	if err := closing.CanSend(tr.State); err != nil && tr.State != closing.EDOSignatureRequired {
		return processing.Result{}, err
	}
	prevState := tr.State
	tr.AccountID = *orgExt.EDOAccountID
	tr.Provider = string(provider)
	tr.SenderEDOID = seller.EDOParticipantID
	tr.RecipientEDOID = buyer.EDOParticipantID
	tr.SigningMode = p.SigningMode
	tr.SignatureSHA256 = sigSHA
	tr.SignatureBytes = sigBytes
	tr.State = closing.EDOPrepared
	tr.LastError = ""
	if err := closing_repo.UpdateTransmission(ctx, *tr); err != nil {
		return processing.Result{}, err
	}
	_, err = closing_repo.AppendEDOEvent(ctx, closing.EDOEvent{
		ID:             id.New(),
		TransmissionID: tr.ID,
		EventType:      "signed",
		StateBefore:    prevState,
		StateAfter:     closing.EDOPrepared,
		Message:        msg,
		ActorID:        actorPtr,
	})
	return processing.Result{Message: msg}, err
}

// edoSend executes EDO transmission in two short DB transactions with the
// operator network call strictly outside any database transaction.
func (d *closingDesk) edoSend(ctx context.Context, run operation.Run[closingParams]) (processing.Result, error) {
	p := run.Options
	if p.DocumentID == nil || id.IsNil(*p.DocumentID) {
		return processing.Result{}, apperror.NewValidation("Выберите закрывающий документ для отправки в ЭДО")
	}
	tx := postgres.MustGetTxManager(ctx)

	var (
		op      closing.Operator
		sendReq closing.SendRequest
		revNo   int
		xmlFmt  string
		trID    id.ID
		actorID *id.ID
	)

	// Tx1: validate rights, lock transmission, reserve sending state.
	err := tx.RunInTransaction(ctx, func(ctx context.Context) error {
		if err := security.GetDataScope(ctx).CanMutate(); err != nil {
			return err
		}
		if err := d.authorizeXMLAccess(ctx, p.DocKind, *p.DocumentID); err != nil {
			return err
		}
		wantedRev := -1
		if p.RevisionNo != nil {
			wantedRev = *p.RevisionNo
		}
		rev, err := closing_repo.GetRevision(ctx, p.DocKind, *p.DocumentID, wantedRev)
		if err != nil {
			return err
		}
		if rev == nil {
			return apperror.NewNotFound("Revision", strconv.Itoa(wantedRev))
		}
		revNo = rev.RevisionNo
		xmlFmt = rev.XMLFormat

		orgID, seller, buyer, err := d.revisionParties(ctx, rev)
		if err != nil {
			return err
		}
		orgExt, err := closing_repo.OrgSettings(ctx, orgID)
		if err != nil {
			return err
		}
		if orgExt.EDOAccountID == nil {
			return apperror.NewBusinessRule(closing.CodeRequisitesMissing, "В карточке организации не выбран аккаунт оператора ЭДО")
		}
		if issues := closing.ValidateEDORequisites(seller, buyer); len(issues) > 0 {
			return requisitesError(issues)
		}
		provider, err := edo.ValidateAccount(ctx, *orgExt.EDOAccountID, true)
		if err != nil {
			return err
		}
		op, err = edo.Connect(ctx, *orgExt.EDOAccountID, true)
		if err != nil {
			return err
		}

		tr, err := closing_repo.LoadTransmission(ctx, p.DocKind, *p.DocumentID, rev.RevisionNo, true)
		if err != nil {
			return err
		}
		actor := currentActorID(ctx)
		if !id.IsNil(actor) {
			actorID = &actor
		}
		if tr == nil {
			return apperror.NewValidation("Перед отправкой в ЭДО прикрепите откреплённую подпись (УКЭП) или подтвердите тестовую подпись стейджинга")
		}
		if err := closing.CanSend(tr.State); err != nil {
			return err
		}
		hasValidSig := (tr.SigningMode == closing.SignExternalDetached && len(tr.SignatureBytes) > 0) ||
			(tr.SigningMode == closing.SignStagingTestSign && (provider == edo.ProviderDiadocStaging || provider == edo.ProviderEmulator))
		if !hasValidSig {
			return apperror.NewValidation("Перед отправкой в ЭДО прикрепите подпись документа")
		}
		prevState := tr.State
		tr.AccountID = *orgExt.EDOAccountID
		tr.Provider = string(provider)
		tr.SenderEDOID = seller.EDOParticipantID
		tr.RecipientEDOID = buyer.EDOParticipantID
		tr.State = closing.EDOSending
		tr.AttemptCount++
		tr.LastError = ""
		if err := closing_repo.UpdateTransmission(ctx, *tr); err != nil {
			return err
		}
		_, err = closing_repo.AppendEDOEvent(ctx, closing.EDOEvent{
			ID:             id.New(),
			TransmissionID: tr.ID,
			EventType:      "send_started",
			StateBefore:    prevState,
			StateAfter:     closing.EDOSending,
			Message:        "Запущена отправка документа в ЭДО (попытка № " + strconv.Itoa(tr.AttemptCount) + ")",
			ActorID:        actorID,
		})
		if err != nil {
			return err
		}
		trID = tr.ID
		sendReq = closing.SendRequest{
			ClientMessageID: tr.ClientMessageID,
			DocKind:         tr.DocKind,
			DocFunction:     rev.DocFunction,
			RevisionNo:      rev.RevisionNo,
			SenderEDOID:     tr.SenderEDOID,
			RecipientEDOID:  tr.RecipientEDOID,
			XMLFileName:     rev.XMLFileID + ".xml",
			XMLBytes:        rev.XMLBytes,
			SigningMode:     tr.SigningMode,
			SignatureBytes:  tr.SignatureBytes,
		}
		return nil
	})
	if err != nil {
		return processing.Result{}, err
	}

	// External step (outside DB transaction): XSD validate & send to operator.
	var res closing.SendResult
	if xsdErr := edo.ValidateXML(ctx, xmlFmt, sendReq.XMLBytes, false); xsdErr != nil {
		res = closing.SendResult{State: closing.EDOError, Message: xsdErr.Error()}
	} else {
		var sendErr error
		res, sendErr = op.Send(ctx, sendReq)
		if sendErr != nil {
			if isUnknownNetworkError(sendErr) || res.State == closing.EDOUnknown {
				res.State = closing.EDOUnknown
				if res.Message == "" {
					res.Message = "Ответ оператора ЭДО не получен (таймаут или разрыв соединения). Выполните сверку статуса перед повторной отправкой"
				}
			} else {
				res.State = closing.EDOError
				if res.Message == "" {
					res.Message = sendErr.Error()
				}
			}
		}
		if res.State == "" {
			res.State = closing.EDOSent
		}
	}

	// Tx2: persist operator outcome & append audit event.
	err = tx.RunInTransaction(ctx, func(ctx context.Context) error {
		tr, err := closing_repo.LoadTransmission(ctx, p.DocKind, *p.DocumentID, revNo, true)
		if err != nil {
			return err
		}
		if tr == nil || tr.ID != trID || tr.State != closing.EDOSending {
			return nil
		}
		if res.OperatorMessageID != "" {
			tr.OperatorMessageID = res.OperatorMessageID
		}
		if res.OperatorEntityID != "" {
			tr.OperatorEntityID = res.OperatorEntityID
		}
		tr.State = res.State
		if res.State == closing.EDOError || res.State == closing.EDOUnknown {
			tr.LastError = res.Message
		} else {
			tr.LastError = ""
		}
		if err := closing_repo.UpdateTransmission(ctx, *tr); err != nil {
			return err
		}
		_, err = closing_repo.AppendEDOEvent(ctx, closing.EDOEvent{
			ID:              id.New(),
			TransmissionID:  tr.ID,
			EventType:       "send_finished",
			ExternalEventID: res.ExternalEventID,
			StateBefore:     closing.EDOSending,
			StateAfter:      res.State,
			Message:         res.Message,
			ActorID:         actorID,
		})
		return err
	})
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Result{Message: res.Message}, nil
}

// edoSync polls operator status or reconciles an unknown/interrupted transmission
// strictly outside DB transactions.
func (d *closingDesk) edoSync(ctx context.Context, run operation.Run[closingParams]) (processing.Result, error) {
	p := run.Options
	if p.DocumentID == nil || id.IsNil(*p.DocumentID) {
		return processing.Result{}, apperror.NewValidation("Выберите закрывающий документ для сверки статуса ЭДО")
	}
	tx := postgres.MustGetTxManager(ctx)

	var (
		op        closing.Operator
		statusReq closing.StatusRequest
		revNo     int
		trID      id.ID
		reconcile bool
		actorID   *id.ID
	)

	err := tx.RunInTransaction(ctx, func(ctx context.Context) error {
		if err := d.authorizeXMLAccess(ctx, p.DocKind, *p.DocumentID); err != nil {
			return err
		}
		wantedRev := -1
		if p.RevisionNo != nil {
			wantedRev = *p.RevisionNo
		}
		rev, err := closing_repo.GetRevision(ctx, p.DocKind, *p.DocumentID, wantedRev)
		if err != nil {
			return err
		}
		if rev == nil {
			return apperror.NewNotFound("Revision", strconv.Itoa(wantedRev))
		}
		revNo = rev.RevisionNo
		tr, err := closing_repo.LoadTransmission(ctx, p.DocKind, *p.DocumentID, rev.RevisionNo, false)
		if err != nil {
			return err
		}
		if tr == nil {
			return apperror.NewValidation("Документ ещё не передавался в ЭДО")
		}
		op, err = edo.Connect(ctx, tr.AccountID, false)
		if err != nil {
			return err
		}
		trID = tr.ID
		reconcile = tr.State == closing.EDOUnknown || tr.State == closing.EDOSending
		statusReq = closing.StatusRequest{
			ClientMessageID:   tr.ClientMessageID,
			OperatorMessageID: tr.OperatorMessageID,
			OperatorEntityID:  tr.OperatorEntityID,
			SenderEDOID:       tr.SenderEDOID,
		}
		actor := currentActorID(ctx)
		if !id.IsNil(actor) {
			actorID = &actor
		}
		return nil
	})
	if err != nil {
		return processing.Result{}, err
	}

	// External step (outside DB transaction)
	var statusRes closing.StatusResult
	if reconcile {
		statusRes, err = op.Reconcile(ctx, statusReq)
	} else {
		statusRes, err = op.CheckStatus(ctx, statusReq)
	}
	if err != nil {
		return processing.Result{}, apperror.NewInternal(err)
	}

	// Tx2: apply reconciled / updated state & deduplicate operator events.
	var finalMsg string
	err = tx.RunInTransaction(ctx, func(ctx context.Context) error {
		tr, err := closing_repo.LoadTransmission(ctx, p.DocKind, *p.DocumentID, revNo, true)
		if err != nil {
			return err
		}
		if tr == nil || tr.ID != trID {
			return nil
		}
		prevState := tr.State
		if reconcile && !statusRes.Found {
			tr.State = closing.EDOError
			tr.LastError = statusRes.Message
			if tr.LastError == "" {
				tr.LastError = "Документ не найден у оператора ЭДО после сбоя связи — разрешена повторная отправка"
			}
			finalMsg = tr.LastError
			if err := closing_repo.UpdateTransmission(ctx, *tr); err != nil {
				return err
			}
			_, err = closing_repo.AppendEDOEvent(ctx, closing.EDOEvent{
				ID:             id.New(),
				TransmissionID: tr.ID,
				EventType:      "reconcile_not_found",
				StateBefore:    prevState,
				StateAfter:     tr.State,
				Message:        finalMsg,
				ActorID:        actorID,
			})
			return err
		}

		if statusRes.OperatorMessageID != "" {
			tr.OperatorMessageID = statusRes.OperatorMessageID
		}
		if statusRes.OperatorEntityID != "" {
			tr.OperatorEntityID = statusRes.OperatorEntityID
		}
		if statusRes.Clarification != "" {
			tr.ClarificationText = statusRes.Clarification
		}
		if statusRes.State != "" && closing.CanTransition(tr.State, statusRes.State) {
			tr.State = statusRes.State
			if tr.State != closing.EDOError && tr.State != closing.EDOUnknown {
				tr.LastError = ""
			}
		}
		for _, ev := range statusRes.Events {
			evState := ev.State
			if evState == "" {
				evState = tr.State
			}
			_, err := closing_repo.AppendEDOEvent(ctx, closing.EDOEvent{
				ID:              id.New(),
				TransmissionID:  tr.ID,
				EventType:       "operator_status",
				ExternalEventID: ev.ExternalEventID,
				StateBefore:     prevState,
				StateAfter:      evState,
				Message:         ev.Message,
				ActorID:         actorID,
			})
			if err != nil {
				return err
			}
		}
		finalMsg = statusRes.Message
		if finalMsg == "" {
			finalMsg = "Статус ЭДО обновлён: " + string(tr.State)
		}
		if len(statusRes.Events) == 0 && prevState != tr.State {
			if _, err := closing_repo.AppendEDOEvent(ctx, closing.EDOEvent{
				ID:             id.New(),
				TransmissionID: tr.ID,
				EventType:      "status_synced",
				StateBefore:    prevState,
				StateAfter:     tr.State,
				Message:        finalMsg,
				ActorID:        actorID,
			}); err != nil {
				return err
			}
		}
		return closing_repo.UpdateTransmission(ctx, *tr)
	})
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Result{Message: finalMsg}, nil
}

// edoEvent idempotently applies an operator webhook/callback event (confirmations,
// clarifications, rejections) deduplicated by ExternalEventID.
func (d *closingDesk) edoEvent(ctx context.Context, p closingParams) (processing.Result, error) {
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return processing.Result{}, err
	}
	if p.DocumentID == nil || id.IsNil(*p.DocumentID) || strings.TrimSpace(p.ExternalEventID) == "" || p.EventState == "" {
		return processing.Result{}, apperror.NewValidation("Укажите документ, externalEventId и eventState события ЭДО")
	}
	if err := d.authorizeXMLAccess(ctx, p.DocKind, *p.DocumentID); err != nil {
		return processing.Result{}, err
	}
	wantedRev := -1
	if p.RevisionNo != nil {
		wantedRev = *p.RevisionNo
	}
	rev, err := closing_repo.GetRevision(ctx, p.DocKind, *p.DocumentID, wantedRev)
	if err != nil {
		return processing.Result{}, err
	}
	if rev == nil {
		return processing.Result{}, apperror.NewNotFound("Revision", strconv.Itoa(wantedRev))
	}
	tr, err := closing_repo.LoadTransmission(ctx, p.DocKind, *p.DocumentID, rev.RevisionNo, true)
	if err != nil {
		return processing.Result{}, err
	}
	if tr == nil {
		return processing.Result{}, apperror.NewValidation("Передача ЭДО для этой редакции ещё не создана")
	}
	prevState := tr.State
	if !closing.CanTransition(prevState, p.EventState) {
		// Check if this external event was already processed before rejecting transition.
		events, err := closing_repo.ListEDOEvents(ctx, tr.ID)
		if err != nil {
			return processing.Result{}, err
		}
		for _, ev := range events {
			if ev.ExternalEventID == strings.TrimSpace(p.ExternalEventID) {
				return processing.Result{Message: "Событие ЭДО уже обработано ранее (повтор проигнорирован)"}, nil
			}
		}
		return processing.Result{}, apperror.NewBusinessRule(closing.CodeRevisionConflict, "Недопустимый переход статуса ЭДО из "+string(prevState)+" в "+string(p.EventState))
	}
	actor := currentActorID(ctx)
	var actorPtr *id.ID
	if !id.IsNil(actor) {
		actorPtr = &actor
	}
	msg := strings.TrimSpace(p.EventMessage)
	if msg == "" {
		msg = "Получено событие ЭДО: " + string(p.EventState)
	}
	inserted, err := closing_repo.AppendEDOEvent(ctx, closing.EDOEvent{
		ID:              id.New(),
		TransmissionID:  tr.ID,
		EventType:       "callback_event",
		ExternalEventID: strings.TrimSpace(p.ExternalEventID),
		StateBefore:     prevState,
		StateAfter:      p.EventState,
		Message:         msg,
		ActorID:         actorPtr,
	})
	if err != nil {
		return processing.Result{}, err
	}
	if !inserted {
		return processing.Result{Message: "Событие ЭДО уже обработано ранее (повтор проигнорирован)"}, nil
	}
	tr.State = p.EventState
	if strings.TrimSpace(p.ClarificationText) != "" {
		tr.ClarificationText = strings.TrimSpace(p.ClarificationText)
	}
	if tr.State != closing.EDOError && tr.State != closing.EDOUnknown {
		tr.LastError = ""
	}
	if err := closing_repo.UpdateTransmission(ctx, *tr); err != nil {
		return processing.Result{}, err
	}
	return processing.Result{Message: msg}, nil
}

// ─── Helpers ─────────────────────────────────────────────────────────────────

func (d *closingDesk) revisionParties(ctx context.Context, rev *closing_repo.RevisionRecord) (id.ID, closing.PartySnapshot, closing.PartySnapshot, error) {
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return id.Nil(), closing.PartySnapshot{}, closing.PartySnapshot{}, err
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return id.Nil(), closing.PartySnapshot{}, closing.PartySnapshot{}, apperror.NewForbidden("Служба проверки прав чтения недоступна")
	}
	var sellerSnap, buyerSnap closing.PartySnapshot
	switch rev.DocKind {
	case closing.KindTaxInvoice:
		var snap closing.PrimarySnapshot
		if err := json.Unmarshal(rev.SnapshotJSON, &snap); err != nil {
			return id.Nil(), closing.PartySnapshot{}, closing.PartySnapshot{}, err
		}
		sellerSnap, buyerSnap = snap.Seller, snap.Buyer
	case closing.KindTaxCorrection:
		var snap closing.CorrectionSnapshot
		if err := json.Unmarshal(rev.SnapshotJSON, &snap); err != nil {
			return id.Nil(), closing.PartySnapshot{}, closing.PartySnapshot{}, err
		}
		sellerSnap, buyerSnap = snap.Seller, snap.Buyer
	default:
		return id.Nil(), closing.PartySnapshot{}, closing.PartySnapshot{}, apperror.NewValidation("Неизвестный вид закрывающего документа")
	}
	// Refresh live EDO participant IDs from org/counterparty extensions so setting
	// EDO ID after document issuance still enables transmission without altering
	// the immutable fiscal snapshot.
	if orgExt, err := closing_repo.OrgSettings(ctx, sellerSnap.ID); err == nil && strings.TrimSpace(orgExt.EDOParticipantID) != "" {
		sellerSnap.EDOParticipantID = strings.TrimSpace(orgExt.EDOParticipantID)
	}
	if cp, err := loadCounterpartyParty(ctx, reads, buyerSnap.ID, loc); err == nil && strings.TrimSpace(cp.EDOParticipantID) != "" {
		buyerSnap.EDOParticipantID = strings.TrimSpace(cp.EDOParticipantID)
	}
	return sellerSnap.ID, sellerSnap, buyerSnap, nil
}

func (d *closingDesk) resolveTarget(ctx context.Context, p closingParams) (entity.TypedRef, closing.DocKind, *id.ID, error) {
	if p.DocumentID != nil && !id.IsNil(*p.DocumentID) && p.DocKind != "" {
		switch p.DocKind {
		case closing.KindTaxInvoice:
			doc, err := d.taxInvoices.ReadForProcessing(ctx, ClosingDocuments, *p.DocumentID, false)
			if err != nil {
				return entity.TypedRef{}, "", nil, err
			}
			return doc.Basis, closing.KindTaxInvoice, p.DocumentID, nil
		case closing.KindTaxCorrection:
			doc, err := d.taxCorrections.ReadForProcessing(ctx, ClosingDocuments, *p.DocumentID, false)
			if err != nil {
				return entity.TypedRef{}, "", nil, err
			}
			return doc.Basis, closing.KindTaxCorrection, p.DocumentID, nil
		}
	}
	basis, err := parseBasis(p)
	if err != nil {
		return entity.TypedRef{}, "", nil, err
	}
	return basis, "", nil, nil
}

func parseBasis(p closingParams) (entity.TypedRef, error) {
	if p.BasisID == nil || id.IsNil(*p.BasisID) || strings.TrimSpace(p.BasisType) == "" {
		return entity.TypedRef{}, apperror.NewValidation("Выберите документ-основание").WithDetail("field", "basisId")
	}
	return entity.NewTypedRef(strings.TrimSpace(p.BasisType), *p.BasisID), nil
}

func applyPrimaryOverrides(doc *tax_invoice.TaxInvoice, p closingParams) {
	if p.DocFunction.IsPrimary() {
		doc.DocFunction = p.DocFunction
	}
	if p.ShipperID != nil {
		doc.ShipperID = p.ShipperID
	}
	if p.ConsigneeID != nil {
		doc.ConsigneeID = p.ConsigneeID
	}
	if strings.TrimSpace(p.PaymentDocRef) != "" {
		doc.PaymentDocRef = strings.TrimSpace(p.PaymentDocRef)
	}
	if strings.TrimSpace(p.AdvanceInvoiceRef) != "" {
		doc.AdvanceInvoiceRef = strings.TrimSpace(p.AdvanceInvoiceRef)
	}
	if strings.TrimSpace(p.StateContractID) != "" {
		doc.StateContractID = strings.TrimSpace(p.StateContractID)
	}
}

func (d *closingDesk) permissionsView(ctx context.Context, basisType string) closingPermissionsView {
	isCorr := basisType == "SalesCorrection" || basisType == "SalesReturn"
	docPerm := "document:tax_invoice"
	if isCorr {
		docPerm = "document:tax_correction"
	}
	return closingPermissionsView{
		CanIssue:       permitted(ctx, "processing:"+ClosingDocuments+":issue") && permitted(ctx, docPerm+":create") && permitted(ctx, docPerm+":post"),
		CanRevise:      permitted(ctx, "processing:"+ClosingDocuments+":revise") && permitted(ctx, docPerm+":update") && permitted(ctx, docPerm+":post"),
		CanPrint:       permitted(ctx, docPerm+":read"),
		CanDownloadXML: permitted(ctx, docPerm+":read"),
		CanSignEDO:     permitted(ctx, "processing:"+ClosingDocuments+":edo_sign"),
		CanSendEDO:     permitted(ctx, "processing:"+ClosingDocuments+":edo_send"),
		CanSyncEDO:     permitted(ctx, "processing:"+ClosingDocuments+":edo_sync"),
	}
}

func edoProviderLabel(p integrations.Provider) string {
	switch p {
	case edo.ProviderDiadocStaging:
		return "Контур.Диадок (тестовый контур)"
	case edo.ProviderEmulator:
		return "Эмулятор ЭДО (локальный стенд)"
	default:
		return string(p)
	}
}

func sourceKindFromItem(k item.Kind) closing.SourceKind {
	switch k {
	case item.Service:
		return closing.SourceService
	case item.Work:
		return closing.SourceWork
	default:
		return closing.SourceGoods
	}
}

func uniqueIDs(ids []id.ID) []id.ID {
	out := make([]id.ID, 0, len(ids))
	for _, uid := range ids {
		if !id.IsNil(uid) && !slices.Contains(out, uid) {
			out = append(out, uid)
		}
	}
	return out
}

func formatQuantityShort(q types.Quantity) string {
	intPart := int64(q) / types.QuantityScale
	fracPart := int64(q) % types.QuantityScale
	if fracPart < 0 {
		fracPart = -fracPart
	}
	if fracPart == 0 {
		return strconv.FormatInt(intPart, 10)
	}
	frac := strconv.FormatInt(fracPart, 10)
	for len(frac) < 4 {
		frac = "0" + frac
	}
	frac = strings.TrimRight(frac, "0")
	return strconv.FormatInt(intPart, 10) + "," + frac
}

func isUnknownNetworkError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr)
}
