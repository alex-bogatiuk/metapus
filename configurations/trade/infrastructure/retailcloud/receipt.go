package retailcloud

import (
	"context"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail/fiscal"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
)

type amounts struct {
	Cash, Electronic json.RawMessage
}
type item struct {
	Label                   string
	Price, Quantity, Amount json.RawMessage
	Vat                     *int
	Method, Object          int
	MeasurementUnit         string
}
type receiptBody struct {
	Items          []item
	TaxationSystem int
	CashierName    string
	Amounts        amounts
}
type order struct {
	Inn, Type, InvoiceId string
	CustomerReceipt      receiptBody
}

func payload(i fiscal.Intent) order {
	kind := "Income"
	if i.Operation.IsRefund() {
		kind = "IncomeReturn"
	}
	tax, _ := strconv.Atoi(i.Tax)
	body := receiptBody{Items: make([]item, len(i.Lines)), CashierName: i.Cashier, TaxationSystem: tax, Amounts: amounts{json.RawMessage(rub(i.Cash)), json.RawMessage(rub(i.Card))}}
	for n, l := range i.Lines {
		body.Items[n] = item{l.Label, json.RawMessage(rub(l.Price)), json.RawMessage(strconv.Quote(l.Quantity.String())), json.RawMessage(rub(l.Amount)), l.VAT, l.Method, l.Object, l.Unit}
	}
	invoice := i.Receipt.String()
	if i.Attempt > 0 {
		invoice += "-" + strconv.Itoa(i.Attempt)
	}
	return order{i.INN, kind, invoice, body}
}

type receiptID struct {
	ID string `json:"Id"`
}
type queued struct {
	Success bool
	Model   struct {
		ID        string `json:"Id"`
		ErrorCode int
	}
}
type receiptData struct {
	Success bool
	Model   struct {
		Items          []item
		Amounts        *amounts
		AdditionalData struct {
			ID                                                                                      string `json:"Id"`
			Amount                                                                                  json.RawMessage
			InvoiceID                                                                               string `json:"InvoiceId"`
			OrganizationInn, Type, DeviceNumber, FiscalNumber, DocumentNumber, FiscalSign, DateTime string
		}
	}
}

func equal(a, b json.RawMessage) bool {
	if len(a) > 32 || len(b) > 32 {
		return false
	}
	parse := func(x json.RawMessage) (*big.Rat, bool) {
		v := strings.Trim(string(x), "\"")
		if strings.Trim(v, "0123456789.") != "" {
			return nil, false
		}
		return new(big.Rat).SetString(v)
	}
	x, ok := parse(a)
	y, valid := parse(b)
	return ok && valid && x.Cmp(y) == 0
}
func matches(rows, want []item) bool {
	if len(rows) != len(want) {
		return false
	}
	for n, l := range rows {
		w := want[n]
		if l.Label != w.Label || !equal(l.Price, w.Price) || !equal(l.Quantity, w.Quantity) || !equal(l.Amount, w.Amount) || l.Method != w.Method || l.Object != w.Object || (l.Vat == nil) != (w.Vat == nil) || l.Vat != nil && *l.Vat != *w.Vat {
			return false
		}
	}
	return true
}
func (c *client) receipt(ctx context.Context, i fiscal.Intent, s fiscal.Step, ref string) fiscal.Evidence {
	const base = "https://api.cloudpayments.ru/kkt/receipt"
	ticket := payload(i)
	if s == fiscal.Register {
		var r queued
		if !call(ctx, c, http.MethodPost, base, ticket.InvoiceId, ticket, &r) {
			return uncertain("connection")
		}
		if !r.Success || r.Model.ErrorCode != 0 || !fiscal.ValidRef(r.Model.ID) {
			return uncertain("registration")
		}
		return fiscal.Evidence{State: fiscal.Pending, Ref: r.Model.ID}
	}
	if ref == "" {
		ref = i.FiscalRef
	}
	if !fiscal.ValidRef(ref) {
		return uncertain("reference")
	}
	var status struct {
		Success bool
		Model   string
	}
	if !call(ctx, c, http.MethodPost, base+"/status/get", "", receiptID{ref}, &status) || !status.Success {
		return uncertain("connection")
	}
	if status.Model == "Queued" {
		return fiscal.Evidence{State: fiscal.Pending}
	}
	if status.Model == "Error" && i.FiscalRef != "" && ref == i.FiscalRef {
		return fiscal.Evidence{State: fiscal.Failed, Reason: "not_registered", Ref: ref}
	}
	if status.Model != "Processed" {
		return uncertain("registration")
	}
	var r receiptData
	if !call(ctx, c, http.MethodPost, base+"/get", "", receiptID{ref}, &r) || !r.Success {
		return uncertain("connection")
	}
	d := r.Model.AdditionalData
	doc := fiscal.Document{Drive: d.FiscalNumber, Number: d.DocumentNumber, Sign: d.FiscalSign, Device: d.DeviceNumber, Date: d.DateTime}
	_, localErr := time.Parse("2006-01-02T15:04:05", doc.Date)
	_, utcErr := time.Parse(time.RFC3339, doc.Date)
	a := r.Model.Amounts
	if d.ID != ref || d.InvoiceID != ticket.InvoiceId || d.OrganizationInn != ticket.Inn || d.Type != ticket.Type || !doc.Valid(i.Drive) || localErr != nil && utcErr != nil ||
		!equal(d.Amount, json.RawMessage(rub(i.Card+i.Cash))) || !matches(r.Model.Items, ticket.CustomerReceipt.Items) ||
		a != nil && (!equal(a.Cash, ticket.CustomerReceipt.Amounts.Cash) || !equal(a.Electronic, ticket.CustomerReceipt.Amounts.Electronic)) {
		return uncertain("mismatch")
	}
	return fiscal.Evidence{State: fiscal.Confirmed, Ref: ref, Document: &doc}
}
