// Package proportion divides amounts of money by quantities: every amount of
// the trade documents that is a part of another is rounded here, one way.
package proportion

import (
	"errors"

	"github.com/shopspring/decimal"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Of is amount × part / whole, rounded half away from zero; the amount itself
// when part is the whole. Without a whole, or outside the range of amounts,
// it is an error.
func Of(amount types.MinorUnits, part, whole types.Quantity) (types.MinorUnits, error) {
	if part == whole {
		return amount, nil
	}
	if whole.IsZero() {
		return 0, errors.New("a part of an empty whole")
	}
	product := decimal.NewFromInt(int64(amount)).Mul(decimal.NewFromInt(part.Int64Scaled()))
	result := product.DivRound(decimal.NewFromInt(whole.Int64Scaled()), 0).BigInt()
	if !result.IsInt64() {
		return 0, errors.New("amount outside int64 range")
	}
	return types.MinorUnits(result.Int64()), nil
}
