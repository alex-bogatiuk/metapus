package settlements

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func day(d int) time.Time { return time.Date(2026, 3, d, 12, 0, 0, 0, time.UTC) }

func debt(document entity.TypedRef, amount types.MinorUnits, date, due int) Open {
	return Open{
		Position: Position{Debt, document}, Amount: amount, Date: day(date),
		Day: types.DateOf(day(date), time.UTC), Due: types.DateOf(day(due), time.UTC),
	}
}

func advance(document entity.TypedRef, amount types.MinorUnits, date int, closed bool) Open {
	return Open{Position: Position{Advance, document}, Amount: amount, Date: day(date), Day: types.DateOf(day(date), time.UTC), Closed: closed}
}

func TestAllocate(t *testing.T) {
	none := entity.TypedRef{}
	issue := func() entity.TypedRef { return entity.NewTypedRef(GoodsIssue, id.New()) }
	order := func() entity.TypedRef { return entity.NewTypedRef(CustomerOrder, id.New()) }
	early, late, future := issue(), issue(), issue()
	own, closed, other, older := order(), order(), order(), order()
	bought := entity.NewTypedRef(SupplierOrder, id.New())
	job := entity.NewTypedRef(WorkOrder, id.New())
	debts := []Open{debt(future, 500, 20, 21), debt(late, 300, 5, 15), debt(early, 200, 7, 10), debt(none, 40, 0, 0), advance(own, 900, 1, false)}
	advances := []Open{advance(other, 30, 9, false), advance(older, 20, 3, false), advance(closed, 50, 8, true), advance(none, 70, 0, false), advance(own, 100, 10, false), debt(late, 300, 5, 15)}
	today := types.DateOf(day(10), time.UTC)
	ofOrders := func(share types.MinorUnits, orders ...entity.TypedRef) map[entity.TypedRef]types.MinorUnits {
		shares := map[entity.TypedRef]types.MinorUnits{}
		for _, order := range orders {
			shares[order] = share
		}
		return shares
	}
	type part struct {
		kind     Kind
		document entity.TypedRef
		amount   types.MinorUnits
	}
	tests := []struct {
		name string
		give []Line
		want []part
	}{
		{"the earliest due is paid first", Payment(300, today, none, debts), []part{{Debt, none, 40}, {Debt, early, 200}, {Debt, late, 60}}},
		{"the rest is an advance, not a later invoice", Payment(1000, today, none, debts), []part{{Debt, none, 40}, {Debt, early, 200}, {Debt, late, 300}, {Advance, none, 460}}},
		{"the basis comes first", Payment(310, today, late, debts), []part{{Debt, late, 300}, {Debt, none, 10}}},
		{"the basis may be later", Payment(100, today, future, debts), []part{{Debt, future, 100}}},
		{"a supplier's order takes it all", Payment(1000, today, bought, debts), []part{{Advance, bought, 1000}}},
		{"an order takes it all", Payment(1000, today, own, debts), []part{{Advance, own, 1000}}},
		{"a general receipt leaves work order debt alone", Payment(80, today, none, []Open{debt(job, 100, 1, 1)}), []part{{Advance, none, 80}}},
		{"a general refund leaves a work order deposit alone", Refund(80, none, []Open{advance(job, 100, 1, false)}), []part{{Debt, none, 80}}},
		{"a work order deposit cannot pay another sale", Prepayment(80, nil, []Open{advance(job, 100, 1, true)}), nil},
		{"no debts", Payment(10, today, none, nil), []part{{Advance, none, 10}}},
		{"a refund returns the free advance", Refund(100, none, advances), []part{{Advance, none, 70}, {Advance, closed, 30}}},
		{"a refund for an order", Refund(120, own, advances), []part{{Advance, own, 100}, {Advance, none, 20}}},
		{"a refund takes the older order first, then lends", Refund(300, own, advances), []part{{Advance, own, 100}, {Advance, none, 70}, {Advance, closed, 50}, {Advance, older, 20}, {Advance, other, 30}, {Debt, none, 30}}},
		{"an invoice leaves other orders alone", Prepayment(1000, ofOrders(1000, own), advances), []part{{Advance, own, 100}, {Advance, none, 70}, {Advance, closed, 50}}},
		{"an invoice without an order", Prepayment(80, nil, advances), []part{{Advance, none, 70}, {Advance, closed, 10}}},
		{"a paid invoice needs no advance", Prepayment(0, ofOrders(1000, own), advances), nil},
		{"each order pays for its own part, the older first", Prepayment(1000, ofOrders(25, own, older), advances), []part{{Advance, older, 20}, {Advance, own, 25}, {Advance, none, 70}, {Advance, closed, 50}}},
		{"what a closed order has left is free", Prepayment(1000, ofOrders(10, closed), advances), []part{{Advance, closed, 50}, {Advance, none, 70}}},
		{"the invoice's own limit comes first", Prepayment(30, ofOrders(25, own, older), advances), []part{{Advance, older, 20}, {Advance, own, 10}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []part
			for i, line := range tt.give {
				require.Equal(t, i+1, line.LineNo)
				require.False(t, id.IsNil(line.LineID))
				got = append(got, part{line.Kind, line.SettlementDocument, line.Amount})
			}
			require.Equal(t, tt.want, got)
		})
	}
}

func TestResolve(t *testing.T) {
	stored := []Line{{LineID: id.New(), Kind: Debt, Amount: 100}}
	sent := []Line{{Kind: Debt, Amount: 100}}
	edited := []Line{{Kind: Advance, Amount: 100}}
	tests := []struct {
		name         string
		mode         Mode
		given        []Line
		posted, same bool
		wantMode     Mode
		wantSpread   bool
	}{
		{"a new document", "", nil, false, false, Auto, true},
		{"not posted, sent back", Auto, sent, false, true, Auto, true},
		{"posted, nothing changed", Auto, sent, true, true, Auto, false},
		{"posted, another sum", Auto, sent, true, false, Auto, true},
		{"edited lines", Auto, edited, true, true, Manual, false},
		{"lines removed in auto", Auto, nil, true, true, Auto, false},
		{"by hand", Manual, sent, false, false, Manual, false},
		{"by hand without lines", Manual, nil, false, false, Manual, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mode, spread := Resolve(tt.mode, tt.given, stored, tt.posted, tt.same)
			require.Equal(t, tt.wantMode, mode)
			require.Equal(t, tt.wantSpread, spread)
		})
	}
}

func TestValidatePayment(t *testing.T) {
	issue, receipt, order := entity.NewTypedRef(GoodsIssue, id.New()), entity.NewTypedRef(GoodsReceipt, id.New()), entity.NewTypedRef(CustomerOrder, id.New())
	purchase := entity.NewTypedRef(SupplierOrder, id.New())
	tests := []struct {
		name   string
		side   Side
		refund bool
		line   Line
		field  string
	}{
		{"an invoice's debt", Customers, false, Line{Kind: Debt, SettlementDocument: issue, Amount: 10}, ""},
		{"an order's advance", Customers, false, Line{Kind: Advance, SettlementDocument: order, Amount: 10}, ""},
		{"a refund of an order's advance", Customers, true, Line{Kind: Advance, SettlementDocument: order, Amount: 10}, ""},
		{"a supplier's debt", Suppliers, false, Line{Kind: Debt, SettlementDocument: receipt, Amount: 10}, ""},
		{"without a document", Suppliers, true, Line{Kind: Debt, Amount: 10}, ""},
		{"no kind", Customers, false, Line{Amount: 10}, "allocation[0].kind"},
		{"a debt for an order", Customers, false, Line{Kind: Debt, SettlementDocument: order, Amount: 10}, "allocation[0].settlementDocument"},
		{"an advance for an invoice", Customers, false, Line{Kind: Advance, SettlementDocument: issue, Amount: 10}, "allocation[0].settlementDocument"},
		{"a refund for an invoice", Customers, true, Line{Kind: Debt, SettlementDocument: issue, Amount: 10}, "allocation[0].settlementDocument"},
		{"a supplier's advance for an order", Suppliers, false, Line{Kind: Advance, SettlementDocument: purchase, Amount: 10}, ""},
		{"a supplier's advance for a customer's order", Suppliers, false, Line{Kind: Advance, SettlementDocument: order, Amount: 10}, "allocation[0].settlementDocument"},
		{"a customer's advance for a supplier's order", Customers, false, Line{Kind: Advance, SettlementDocument: purchase, Amount: 10}, "allocation[0].settlementDocument"},
		{"a supplier's debt for an order", Suppliers, false, Line{Kind: Debt, SettlementDocument: purchase, Amount: 10}, "allocation[0].settlementDocument"},
		{"the other side's invoice", Suppliers, false, Line{Kind: Debt, SettlementDocument: issue, Amount: 10}, "allocation[0].settlementDocument"},
		{"no amount", Customers, false, Line{Kind: Debt}, "allocation[0].amount"},
		{"another sum", Customers, false, Line{Kind: Debt, Amount: 9}, "allocation"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidatePayment(tt.side, tt.refund, 10, []Line{tt.line})
			if tt.field == "" {
				require.NoError(t, err)
				return
			}
			failure, ok := apperror.AsAppError(err)
			require.True(t, ok)
			require.Equal(t, 400, apperror.GetHTTPStatus(err))
			require.Equal(t, tt.field, failure.Details["field"])
		})
	}
}
