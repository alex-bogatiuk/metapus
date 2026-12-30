// Package retail_shift defines the кассовая смена document (doc_retail_shifts).
package retail_shift

import (
	"context"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

var Definition = entity.Definition{
	Key: "retail_shift", Name: "RetailShift", Route: "retail-shift", Table: "doc_retail_shifts",
	Kind: entity.DocumentKind, Number: entity.NumberRule{Prefix: "КС"},
	RLSDimensions: map[string]string{"organization": "organization_id", "pos_register": "pos_register_id"},
}

// RetailShift is one cashier shift on a KKM cash register (Кассовая смена).
// Only one shift may be open per PosRegister at a time. Closing the shift
// reconciles totals by payment method and locks all receipts of the shift.
type RetailShift struct {
	entity.Document
	OrganizationID *id.ID             `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization,readOnly:true"`
	PosRegisterID  id.ID              `db:"pos_register_id" json:"posRegisterId" meta:"label:Касса ККМ,ref:pos_register" binding:"required"`
	CurrencyID     id.ID              `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency,readOnly:true"`
	CashierID      *id.ID             `db:"cashier_id" json:"cashierId,omitempty" meta:"label:Кассир,ref:employee"`
	Status         retail.ShiftStatus `db:"status" json:"status" meta:"label:Состояние,default:open,copy:false"`
	OpenedAt       time.Time          `db:"opened_at" json:"openedAt" meta:"label:Открыта,readOnly:true,copy:false"`
	ClosedAt       *time.Time         `db:"closed_at" json:"closedAt,omitempty" meta:"label:Закрыта,readOnly:true,copy:false"`

	OpeningCash types.MinorUnits `db:"opening_cash" json:"openingCash" meta:"label:Наличные на начало,readOnly:true,copy:false"`
	ClosingCash types.MinorUnits `db:"closing_cash" json:"closingCash" meta:"label:Наличные на конец,readOnly:true,copy:false"`

	SalesCash           types.MinorUnits `db:"sales_cash" json:"salesCash" meta:"label:Продажи наличными,readOnly:true,copy:false"`
	SalesCard           types.MinorUnits `db:"sales_card" json:"salesCard" meta:"label:Продажи картой,readOnly:true,copy:false"`
	SalesSBP            types.MinorUnits `db:"sales_sbp" json:"salesSbp" meta:"label:Продажи СБП,readOnly:true,copy:false"`
	ReturnsCash         types.MinorUnits `db:"returns_cash" json:"returnsCash" meta:"label:Возвраты наличными,readOnly:true,copy:false"`
	ReturnsCard         types.MinorUnits `db:"returns_card" json:"returnsCard" meta:"label:Возвраты картой,readOnly:true,copy:false"`
	ReturnsSBP          types.MinorUnits `db:"returns_sbp" json:"returnsSbp" meta:"label:Возвраты СБП,readOnly:true,copy:false"`
	WorkOrderCash       types.MinorUnits `db:"work_order_cash" json:"workOrderCash" meta:"label:Оплата нарядов наличными,readOnly:true,copy:false"`
	WorkOrderCard       types.MinorUnits `db:"work_order_card" json:"workOrderCard" meta:"label:Оплата нарядов картой,readOnly:true,copy:false"`
	WorkOrderSBP        types.MinorUnits `db:"work_order_sbp" json:"workOrderSbp" meta:"label:Оплата нарядов СБП,readOnly:true,copy:false"`
	WorkOrderRefundCash types.MinorUnits `db:"work_order_refund_cash" json:"workOrderRefundCash" meta:"label:Возврат по нарядам наличными,readOnly:true,copy:false"`
	WorkOrderRefundCard types.MinorUnits `db:"work_order_refund_card" json:"workOrderRefundCard" meta:"label:Возврат по нарядам картой,readOnly:true,copy:false"`
	WorkOrderRefundSBP  types.MinorUnits `db:"work_order_refund_sbp" json:"workOrderRefundSbp" meta:"label:Возврат по нарядам СБП,readOnly:true,copy:false"`

	CashIn       types.MinorUnits `db:"cash_in" json:"cashIn" meta:"label:Внесения наличных,readOnly:true,copy:false"`
	CashOut      types.MinorUnits `db:"cash_out" json:"cashOut" meta:"label:Выемки наличных,readOnly:true,copy:false"`
	TotalCash    types.MinorUnits `db:"total_cash" json:"totalCash" meta:"label:Итого наличные,readOnly:true,copy:false"`
	TotalCard    types.MinorUnits `db:"total_card" json:"totalCard" meta:"label:Итого карта,readOnly:true,copy:false"`
	TotalSBP     types.MinorUnits `db:"total_sbp" json:"totalSbp" meta:"label:Итого СБП,readOnly:true,copy:false"`
	TotalAmount  types.MinorUnits `db:"total_amount" json:"totalAmount" meta:"label:Итого за смену,readOnly:true,copy:false"`
	ReceiptCount int              `db:"receipt_count" json:"receiptCount" meta:"label:Чеков,readOnly:true,copy:false"`
}

func (RetailShift) EntityDefinition() entity.Definition { return Definition }

func (s *RetailShift) GetDocumentType() string { return Definition.Name }

func (s *RetailShift) GetRLSDimensions() map[string]string {
	dims := settlement_parties.OrganizationDimensions(s.OrganizationID)
	if dims != nil && !id.IsNil(s.PosRegisterID) {
		dims["pos_register"] = s.PosRegisterID.String()
	}
	return dims
}

func (s *RetailShift) ApplyTotals(t retail.ShiftTotals) {
	s.OpeningCash = t.OpeningCash
	s.ClosingCash = t.ClosingCash
	s.SalesCash = t.SalesCash
	s.SalesCard = t.SalesCard
	s.SalesSBP = t.SalesSBP
	s.ReturnsCash = t.ReturnsCash
	s.ReturnsCard = t.ReturnsCard
	s.ReturnsSBP = t.ReturnsSBP
	s.WorkOrderCash = t.WorkOrderCash
	s.WorkOrderCard = t.WorkOrderCard
	s.WorkOrderSBP = t.WorkOrderSBP
	s.WorkOrderRefundCash = t.WorkOrderRefundCash
	s.WorkOrderRefundCard = t.WorkOrderRefundCard
	s.WorkOrderRefundSBP = t.WorkOrderRefundSBP
	s.CashIn = t.CashIn
	s.CashOut = t.CashOut
	s.TotalCash = t.TotalCash
	s.TotalCard = t.TotalCard
	s.TotalSBP = t.TotalSBP
	s.TotalAmount = t.TotalAmount
	s.ReceiptCount = t.ReceiptCount
}

func (s *RetailShift) Validate(ctx context.Context) error {
	if err := s.Document.Validate(ctx); err != nil {
		return err
	}
	if id.IsNil(s.PosRegisterID) {
		return apperror.NewValidation("Укажите кассу ККМ").WithDetail("field", "posRegisterId")
	}
	if s.Status == "" {
		s.Status = retail.ShiftOpen
	}
	if s.Status != retail.ShiftOpen && s.Status != retail.ShiftClosed {
		return apperror.NewValidation("Недопустимое состояние смены").WithDetail("field", "status")
	}
	if s.CashierID != nil && id.IsNil(*s.CashierID) {
		return apperror.NewValidation("Укажите корректного кассира").WithDetail("field", "cashierId")
	}
	return nil
}

func (s *RetailShift) CanPost(ctx context.Context) error {
	if err := s.Document.CanPost(ctx); err != nil {
		return err
	}
	return s.Validate(ctx)
}
