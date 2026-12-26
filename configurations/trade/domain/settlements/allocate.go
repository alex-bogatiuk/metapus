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
	if basis.Type == CustomerOrder {
		return spread(amount, nil, Position{Kind: Advance, Document: basis})
	}
	debts := ranked(open, func(p Open) (int, bool) {
		switch {
		case p.Kind != Debt:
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
		return advanceRank(p, basis), p.Kind == Advance
	})
	return spread(amount, advances, Position{Kind: Debt})
}

// Prepayment takes up to limit from the advances an invoice may use: the one
// for its order, the one without an order and those for closed orders. The
// advance for another open order is left for that order.
func Prepayment(limit types.MinorUnits, order entity.TypedRef, open []Open) []Line {
	advances := ranked(open, func(p Open) (int, bool) {
		rank := advanceRank(p, order)
		return rank, p.Kind == Advance && rank < _otherOrder
	})
	return spread(limit, advances, Position{})
}

const _otherOrder = 3

func advanceRank(p Open, order entity.TypedRef) int {
	switch {
	case !order.IsZero() && p.Document == order:
		return 0
	case p.Document.IsZero():
		return 1
	case p.Closed:
		return 2
	default:
		return _otherOrder
	}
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
// take goes to rest, or is left out when rest names no kind.
func spread(amount types.MinorUnits, positions []Open, rest Position) []Line {
	var lines []Line
	add := func(p Position, amount types.MinorUnits) {
		if amount > 0 {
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
