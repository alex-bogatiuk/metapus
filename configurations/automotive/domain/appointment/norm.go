package appointment

import (
	"math/big"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/scheduling"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Step is the grid a visit is booked on: the norm is rounded up to it.
const Step = 15 * time.Minute

// NormLine is a work of an estimate or a work order: its norm in hours for
// one operation and the number of operations.
type NormLine struct {
	TimeNorm types.Quantity
	Quantity types.Quantity
}

// Norm is the time the works take by their norms, to the minute up. A work
// without a norm (a fixed price) adds nothing.
func Norm(lines []NormLine) time.Duration {
	total := new(big.Int)
	for _, l := range lines {
		if !l.TimeNorm.IsPositive() || !l.Quantity.IsPositive() {
			continue
		}
		total.Add(total, new(big.Int).Mul(big.NewInt(l.TimeNorm.Int64Scaled()), big.NewInt(l.Quantity.Int64Scaled())))
	}
	// hours scaled twice by QuantityScale; minutes = total * 60 / scale²
	scale := big.NewInt(types.QuantityScale)
	denominator := new(big.Int).Mul(scale, scale)
	minutes, rest := new(big.Int).QuoRem(new(big.Int).Mul(total, big.NewInt(60)), denominator, new(big.Int))
	if rest.Sign() > 0 {
		minutes.Add(minutes, big.NewInt(1))
	}
	const maxMinutes = int64(366 * 24 * 60)
	if !minutes.IsInt64() || minutes.Int64() > maxMinutes {
		return time.Duration(maxMinutes) * time.Minute
	}
	return time.Duration(minutes.Int64()) * time.Minute
}

// Fitted is the duration a booking takes to cover the norm: rounded up to
// Step. It is zero for a zero norm.
func Fitted(norm time.Duration) time.Duration {
	if norm <= 0 {
		return 0
	}
	if rest := norm % Step; rest != 0 {
		norm += Step - rest
	}
	return norm
}

// Differs reports a booked duration that does not cover the norm the way
// booking it anew would: the master decides whether to change the booking.
func Differs(norm, booked time.Duration) bool {
	return norm > 0 && Fitted(norm) != booked
}

// Slot is the time a resource is held and how many of its units.
type Slot struct {
	StartsAt, EndsAt time.Time
	Units            int
}

// Load is the working time of a resource in the period and how much of it
// the bookings hold, weighted by the units of its capacity.
func Load(working []scheduling.Window, capacity int, slots []Slot) (work, busy time.Duration) {
	if capacity < 1 {
		capacity = 1
	}
	windows := slices.Clone(working)
	slices.SortFunc(windows, func(a, b scheduling.Window) int { return a.StartsAt.Compare(b.StartsAt) })
	for _, w := range windows {
		if w.EndsAt.After(w.StartsAt) {
			work += w.EndsAt.Sub(w.StartsAt)
		}
	}
	var held time.Duration
	for _, s := range slots {
		units := s.Units
		if units < 1 {
			units = 1
		}
		for _, w := range windows {
			start, end := later(s.StartsAt, w.StartsAt), earlier(s.EndsAt, w.EndsAt)
			if end.After(start) {
				held += end.Sub(start) * time.Duration(units)
			}
		}
	}
	busy = held / time.Duration(capacity)
	return work, min(busy, work)
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
