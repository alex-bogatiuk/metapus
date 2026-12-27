package settlements

import (
	"cmp"
	"slices"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Payment spreads amount paid on day: over the invoice the payment is based
// on, then the debt without an invoice, then the invoices of that day and
// before, the earliest due first; the rest is an advance. A payment based on
// an order is all an advance for the order.
func Payment(amount types.MinorUnits, day types.Date, basis entity.TypedRef, open []Open) []Line {
	if isOrder(basis.Type) {
		return spread(amount, nil, Position{Kind: Advance, Document: basis})
	}
	debts := ranked(open, func(p Open) (int, bool) {
		switch {
		case p.Kind != Debt || p.Document.Type == WorkOrder:
			return 0, false
		case !basis.IsZero() && p.Document == basis:
			return 0, true
		case p.Document.IsZero():
			return 1, true
		default:
			return 2, !p.Day.After(day)
		}
	})
	return spread(amount, debts, Position{Kind: Advance})
}

// Refund spreads amount returned: over the advance for the order the refund
// is based on, then the advance without an order, then those for closed
// orders and for the others, the oldest first; the rest is a debt without an
// invoice.
func Refund(amount types.MinorUnits, basis entity.TypedRef, open []Open) []Line {
	advances := ranked(open, func(p Open) (int, bool) {
		rank := 3
		switch {
		case !basis.IsZero() && p.Document == basis:
			rank = 0
		case p.Document.IsZero():
			rank = 1
		case p.Closed:
			rank = 2
		}
		return rank, p.Kind == Advance && p.Document.Type != WorkOrder
	})
	return spread(amount, advances, Position{Kind: Debt})
}

// Prepayment takes up to limit from the advances an invoice may use. First
// come those for its orders, each for no more than the invoice has of that
// order (Terms.Orders): the rest of the advance pays for what the order still
// awaits. Then the one without an order and what is left for closed orders.
// The advance for another open order is left for that order.
func Prepayment(limit types.MinorUnits, orders map[entity.TypedRef]types.MinorUnits, open []Open) []Line {
	own := ranked(open, func(p Open) (int, bool) {
		return 0, p.Kind == Advance && orders[p.Document] > 0
	})
	for i, p := range own {
		own[i].Amount = min(p.Amount, orders[p.Document])
	}
	free := ranked(open, func(p Open) (int, bool) {
		if p.Document.IsZero() {
			return 1, p.Kind == Advance
		}
		return 2, p.Kind == Advance && p.Closed && p.Document.Type != WorkOrder
	})
	for i, p := range free {
		free[i].Amount -= min(p.Amount, orders[p.Document])
	}
	return spread(limit, append(own, free...), Position{})
}

// ranked keeps the positions rank accepts in the order they are settled in:
// by rank, then by due day, date and number.
func ranked(open []Open, rank func(Open) (int, bool)) []Open {
	type candidate struct {
		Open
		rank int
	}
	var candidates []candidate
	for _, p := range open {
		if r, ok := rank(p); ok && p.Amount > 0 {
			candidates = append(candidates, candidate{p, r})
		}
	}
	slices.SortStableFunc(candidates, func(a, b candidate) int {
		return cmp.Or(cmp.Compare(a.rank, b.rank), a.Due.Compare(b.Due), a.Date.Compare(b.Date),
			cmp.Compare(a.Number, b.Number), cmp.Compare(a.Document.ID.String(), b.Document.ID.String()))
	})
	positions := make([]Open, len(candidates))
	for i, c := range candidates {
		positions[i] = c.Open
	}
	return positions
}

// spread takes amount from the positions one after another. What they do not
// take goes to rest, or is left out when rest names no kind. A position met
// twice makes one line.
func spread(amount types.MinorUnits, positions []Open, rest Position) []Line {
	var lines []Line
	add := func(p Position, amount types.MinorUnits) {
		if amount <= 0 {
			return
		}
		if i := slices.IndexFunc(lines, func(l Line) bool { return l.Position() == p }); i >= 0 {
			lines[i].Amount += amount
		} else {
			lines = append(lines, Line{LineID: id.New(), LineNo: len(lines) + 1, Kind: p.Kind, SettlementDocument: p.Document, Amount: amount})
		}
	}
	for _, p := range positions {
		if amount <= 0 {
			return lines
		}
		taken := min(amount, p.Amount)
		add(p.Position, taken)
		amount -= taken
	}
	if rest.Kind != "" {
		add(rest, amount)
	}
	return lines
}
