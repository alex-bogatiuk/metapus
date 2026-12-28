// Package supplier_order_automotive extends the base supplier order lines with
// supplier portal tracking: external order number, line expected date, supplier
// status, substitute article and refusal reason.
package supplier_order_automotive

import (
	"context"
	"strings"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// LineStatus is the external status of a supplier order line.
type LineStatus string

const (
	StatusOrdered     LineStatus = "ordered"
	StatusConfirmed   LineStatus = "confirmed"
	StatusInTransit   LineStatus = "in_transit"
	StatusDelayed     LineStatus = "delayed"
	StatusSubstituted LineStatus = "substituted"
	StatusRefused     LineStatus = "refused"
)

// StatusChoice pairs a status code with its display label.
type StatusChoice struct {
	Value LineStatus
	Label string
}

// Statuses lists all supported external statuses of supplier order lines.
var Statuses = []StatusChoice{
	{Value: StatusOrdered, Label: "Заказано"},
	{Value: StatusConfirmed, Label: "Подтверждён"},
	{Value: StatusInTransit, Label: "В пути"},
	{Value: StatusDelayed, Label: "Перенос срока"},
	{Value: StatusSubstituted, Label: "Замена артикула"},
	{Value: StatusRefused, Label: "Отказ поставщика"},
}

// Valid reports whether s is empty or a known external line status.
func (s LineStatus) Valid() bool {
	if s == "" {
		return true
	}
	for _, c := range Statuses {
		if c.Value == s {
			return true
		}
	}
	return false
}

// Label returns the human-readable Russian label of the status.
func (s LineStatus) Label() string {
	for _, c := range Statuses {
		if c.Value == s {
			return c.Label
		}
	}
	return ""
}

// GoodsLineAutomotive extends supplier_order.GoodsLine in doc_supplier_orders__goods__automotive.
type GoodsLineAutomotive struct {
	ExternalNumber    string      `db:"external_number" json:"externalNumber" meta:"label:Внешний номер,copy:false" binding:"omitempty,max=120"`
	ExpectedDate      *types.Date `db:"expected_date" json:"expectedDate,omitempty" meta:"label:Срок строки,copy:false"`
	SupplierStatus    LineStatus  `db:"supplier_status" json:"supplierStatus" meta:"label:Статус поставщика,copy:false"`
	SubstituteArticle string      `db:"substitute_article" json:"substituteArticle" meta:"label:Артикул замены,copy:false" binding:"omitempty,max=120"`
	RefusalReason     string      `db:"refusal_reason" json:"refusalReason" meta:"label:Причина отказа,copy:false" binding:"omitempty,max=300"`
}

// Validate trims text fields and verifies the status value.
func (e *GoodsLineAutomotive) Validate(context.Context) error {
	e.ExternalNumber = strings.TrimSpace(e.ExternalNumber)
	e.SupplierStatus = LineStatus(strings.TrimSpace(string(e.SupplierStatus)))
	e.SubstituteArticle = strings.TrimSpace(e.SubstituteArticle)
	e.RefusalReason = strings.TrimSpace(e.RefusalReason)
	if !e.SupplierStatus.Valid() {
		return apperror.NewValidation("Укажите допустимый статус строки поставщика").WithDetail("field", "supplierStatus")
	}
	return nil
}
