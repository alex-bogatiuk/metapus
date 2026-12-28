// Package order_line_statuses stores the chronological history of order line
// tracking events for the order desk (Стол заказов): external order numbers,
// expected dates, supplier confirmations/delays, refusals with reason,
// substitutions preserving the original requested article, reorders and
// readiness notifications.
package order_line_statuses

import (
	"strconv"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
)

// EventKind names one milestone in the history of an order line.
type EventKind string

const (
	EventOrdered     EventKind = "ordered"
	EventConfirmed   EventKind = "confirmed"
	EventInTransit   EventKind = "in_transit"
	EventDelayed     EventKind = "delayed"
	EventSubstituted EventKind = "substituted"
	EventRefused     EventKind = "refused"
	EventReordered   EventKind = "reordered"
	EventReady       EventKind = "ready"
)

// EventChoice pairs an event kind with its display label.
type EventChoice struct {
	Value EventKind
	Label string
}

// Events lists all supported history event kinds.
var Events = []EventChoice{
	{Value: EventOrdered, Label: "Заказано"},
	{Value: EventConfirmed, Label: "Подтверждён"},
	{Value: EventInTransit, Label: "В пути"},
	{Value: EventDelayed, Label: "Перенос срока"},
	{Value: EventSubstituted, Label: "Замена артикула"},
	{Value: EventRefused, Label: "Отказ поставщика"},
	{Value: EventReordered, Label: "Перезаказ"},
	{Value: EventReady, Label: "Готово к выдаче"},
}

// Valid reports whether k is a known event kind.
func (k EventKind) Valid() bool {
	for _, c := range Events {
		if c.Value == k {
			return true
		}
	}
	return false
}

// Label returns the Russian display label of k.
func (k EventKind) Label() string {
	for _, c := range Events {
		if c.Value == k {
			return c.Label
		}
	}
	return string(k)
}

// OrderLineKey encodes a customer order line code for the register dimension.
func OrderLineKey(code int) string { return strconv.Itoa(code) }

// StockSupplierLineKey encodes a supplier order line code that has no customer order.
func StockSupplierLineKey(code int) string { return "S-" + strconv.Itoa(code) }

// Record is one event in the history of an order line.
type Record struct {
	information.RecordBase

	CustomerOrderID   id.ID     `db:"customer_order_id" json:"customerOrderId" meta:"label:Заказ покупателя,ref:customer_order" register:"dimension"`
	OrderLine         string    `db:"order_line" json:"orderLine" meta:"label:Код строки" register:"dimension"`
	SupplierOrderID   id.ID     `db:"supplier_order_id" json:"supplierOrderId" meta:"label:Заказ поставщику,ref:supplier_order" register:"resource"`
	SupplierLine      string    `db:"supplier_line" json:"supplierLine" meta:"label:Строка заказа поставщику" register:"resource"`
	Status            EventKind `db:"status" json:"status" meta:"label:Событие" register:"resource"`
	ExternalNumber    string    `db:"external_number" json:"externalNumber" meta:"label:Внешний номер" register:"resource"`
	ExpectedDate      string    `db:"expected_date" json:"expectedDate" meta:"label:Ожидаемая дата" register:"resource"`
	OriginalArticle   string    `db:"original_article" json:"originalArticle" meta:"label:Исходный артикул" register:"resource"`
	SubstituteArticle string    `db:"substitute_article" json:"substituteArticle" meta:"label:Артикул замены" register:"resource"`
	ItemID            id.ID     `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" register:"resource"`
	RefusalReason     string    `db:"refusal_reason" json:"refusalReason" meta:"label:Причина / комментарий" register:"resource"`
	AuthorID          id.ID     `db:"author_id" json:"authorId" meta:"label:Автор,ref:user" register:"resource"`
}

// Register is the independent periodic history of order line statuses (reg_order_line_statuses).
var Register = information.New[Record](information.Definition{
	Key: "order_line_statuses", Label: "История статусов строк заказов", Table: "reg_order_line_statuses",
	Periodicity: information.Microsecond, Mode: information.Independent, ReadWith: "customer_order",
})
