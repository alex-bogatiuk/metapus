// Package month_closing is the month closing (Закрытие месяца): it costs what
// left the warehouses of an organization in the month, sold, moved or written
// off, at the month's average cost of each item at each warehouse (средняя за
// месяц) in the accounting currency.
//
// For an item at a warehouse the average is the cost of the stock at the
// month's start (the register of the stock's cost, which only closings write)
// plus what came in the month, over their quantity: purchases, goods found at
// the price they were put on the books, and goods other warehouses sent at the
// averages of those warehouses (package costing). Posting the closing writes
// what came and what left into the stock's cost, and the cost of the sales, the
// transfers and the write-offs to their registers; an item that has all left
// takes all of its cost.
//
// The closing is calculated when it is posted, from the registers as they
// are then: its movements are a function of the month's documents, and
// reposting it recalculates the month. The documents that move goods are in
// the cost sequence of their organization (inventory_cost.Sequence): changing
// one in a closed month moves the sequence back, and the organization's
// closings from that month on must be posted again, in order.
package month_closing

import (
	"context"
	"fmt"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock_operations"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "month_closing", Name: "MonthClosing", Route: "month-closing", Table: "doc_month_closings",
	Kind: entity.DocumentKind, RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
	// A document without a number gets the next one of its yearly series (ЗМ-2026-00001).
	Number:   entity.NumberRule{Prefix: "ЗМ"},
	Sequence: entity.SequenceRule{Restores: inventory_cost.Sequence, By: inventory_cost.SequenceBy},
}

// Error codes of the month closing.
const (
	// CodeOtherCurrency: the month has purchases, or the stock has cost,
	// in a currency other than the closing's accounting currency.
	CodeOtherCurrency = "MONTH_CLOSING_OTHER_CURRENCY"
	// CodeAlreadyClosed: another posted closing has costed the month.
	CodeAlreadyClosed = "MONTH_CLOSING_ALREADY_CLOSED"
	// CodeStockShort: more has left a warehouse than the stock's cost covers,
	// because an earlier month with stock is not closed.
	CodeStockShort = "MONTH_CLOSING_STOCK_SHORT"
)

// MonthClosing closes the month of its date for its organization.
type MonthClosing struct {
	entity.Document
	OrganizationID *id.ID `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	// CurrencyID is the accounting currency (валюта учёта) the cost is kept
	// in: the tenant's when the closing was created (BeforeCreate).
	CurrencyID id.ID `db:"currency_id" json:"currencyId" meta:"label:Валюта учёта,ref:currency,readOnly:true"`
}

func (MonthClosing) EntityDefinition() entity.Definition { return Definition }

func (e *MonthClosing) GetDocumentType() string { return Definition.Name }

func (e *MonthClosing) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(e.OrganizationID)
}

// SettlementParties names the organization to check; a closing settles
// nothing.
func (e *MonthClosing) SettlementParties() settlement_parties.Parties {
	return settlement_parties.Parties{OrganizationID: e.OrganizationID}
}

// SetOrganizationID assigns the default organization by value.
func (e *MonthClosing) SetOrganizationID(organization id.ID) {
	e.OrganizationID = &organization
}

func (e *MonthClosing) Validate(ctx context.Context) error {
	if err := e.Document.Validate(ctx); err != nil {
		return err
	}
	return settlement_parties.ValidateOrganizationReference(e.OrganizationID)
}

// AccountingCurrency is the field a new closing takes the tenant's accounting
// currency in. A stored one keeps its own: the cost of its month is in it.
func (e *MonthClosing) AccountingCurrency() *id.ID { return &e.CurrencyID }

// SequencePeriod is the calendar month of the closing's date in the tenant's
// time zone loc.
func (e *MonthClosing) SequencePeriod(loc *time.Location) (from, to time.Time) {
	day := types.DateOf(e.Date, loc)
	return day.MonthStart().Start(loc), day.NextMonthStart().Start(loc)
}

// CanPost checks the closing before posting; the calculation is the
// posting's.
func (e *MonthClosing) CanPost(ctx context.Context) error {
	if err := e.Document.CanPost(ctx); err != nil {
		return err
	}
	if id.IsNil(e.CurrencyID) {
		return apperror.NewValidation("В документе нет валюты учёта. Она берётся из базовой валюты при создании документа")
	}
	return settlement_parties.ValidateOrganizationReference(e.OrganizationID)
}

// RegisterMovements calculates the month (month.go): what came to each
// warehouse goes into the stock's cost, what left it comes out at the average
// cost, and the cost of the sales, the transfers and the write-offs goes to
// their registers, all at the month's last moment.
func (e *MonthClosing) RegisterMovements(ctx context.Context, out *accumulation.Movements) error {
	if err := settlement_parties.ValidateOrganizationReference(e.OrganizationID); err != nil {
		return err
	}
	loc, err := inventory_cost.Register.Location(ctx)
	if err != nil {
		return err
	}
	from, to := e.SequencePeriod(loc)
	own := accumulation.Filter{"organization_id": *e.OrganizationID}
	if err := e.refuseClosedMonth(ctx, from, to, own); err != nil {
		return err
	}
	m := &month{closing: e, at: to.Add(-time.Microsecond), stocks: map[stockKey]*stock{}}
	if err := m.read(ctx, from, to, own); err != nil {
		return err
	}
	if err := m.costTransfers(ctx); err != nil {
		return err
	}
	return m.write(ctx, out)
}

// refuseClosedMonth refuses a month another posted closing has costed: the
// month has cost movements besides the closing's own. The posting reads
// the movements before it reverses the closing's earlier ones, so those are
// left out when they are in this month of this organization.
func (e *MonthClosing) refuseClosedMonth(ctx context.Context, from, to time.Time, own accumulation.Filter) error {
	closed := apperror.NewBusinessRule(CodeAlreadyClosed, fmt.Sprintf("Месяц %s уже закрыт для организации другим документом", from.Format("01.2006")))
	inMonth := func(organization id.ID, at time.Time) bool {
		return organization == *e.OrganizationID && !at.Before(from) && at.Before(to)
	}
	costed, err := sales.Register.Turnovers(ctx, from, to, own)
	if err != nil {
		return err
	}
	ownSales, err := sales.Register.Movements(ctx, e.ID)
	if err != nil {
		return err
	}
	var cost types.MinorUnits
	for _, s := range costed {
		cost += s.Cost
	}
	for _, s := range ownSales {
		if inMonth(s.OrganizationID, s.Period) {
			cost -= s.Cost
		}
	}
	// A month whose goods only moved between warehouses leaves the stock's cost
	// of the organization as it was: its transfers have cost instead.
	moved, err := stock_operations.Register.Turnovers(ctx, from, to, own)
	if err != nil {
		return err
	}
	ownMoved, err := stock_operations.Register.Movements(ctx, e.ID)
	if err != nil {
		return err
	}
	for _, o := range moved {
		if o.Kind != stock_operations.Surplus { // the document costs what it found
			cost += o.Cost
		}
	}
	for _, o := range ownMoved {
		if inMonth(o.OrganizationID, o.Period) {
			cost -= o.Cost
		}
	}
	if cost != 0 {
		return closed
	}
	stocked, err := inventory_cost.Register.Turnovers(ctx, from, to, own)
	if err != nil {
		return err
	}
	ownStock, err := inventory_cost.Register.Movements(ctx, e.ID)
	if err != nil {
		return err
	}
	var quantity types.Quantity
	var amount types.MinorUnits
	for _, s := range stocked {
		quantity, amount = quantity+s.Quantity, amount+s.Amount
	}
	for _, s := range ownStock {
		switch {
		case !inMonth(s.OrganizationID, s.Period):
		case s.RecordType == entity.RecordTypeExpense:
			quantity, amount = quantity+s.Quantity, amount+s.Amount
		default:
			quantity, amount = quantity-s.Quantity, amount-s.Amount
		}
	}
	if quantity != 0 || amount != 0 {
		return closed
	}
	return nil
}

var (
	_ accumulation.Source                            = (*MonthClosing)(nil)
	_ settlement_parties.DefaultOrganizationDocument = (*MonthClosing)(nil)
	_ entity.SequencePeriod                          = (*MonthClosing)(nil)
)
