package price_type

import (
	"context"

	"github.com/shopspring/decimal"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Lookup reads one dependency, under the catalog lock when writing a rule.
type Lookup interface {
	Get(context.Context, id.ID) (Info, error)
}

// Rule reads prices of Root, then applies the derived types from root to leaf.
type Rule struct {
	Root  id.ID
	steps []Info
}

func RuleFor(ctx context.Context, reader Lookup, key id.ID) (Rule, error) {
	first, err := reader.Get(ctx, key)
	if err != nil {
		return Rule{}, err
	}
	return Resolve(ctx, reader, first)
}

// Resolve also checks a proposed change, before it replaces the stored node.
func Resolve(ctx context.Context, reader Lookup, current Info) (Rule, error) {
	var rule Rule
	if current.DeletionMark {
		return Rule{}, apperror.NewValidation("Выберите действующий вид цен")
	}
	seen := map[id.ID]bool{current.ID: true}
	for current.BasePriceTypeID != nil {
		key := *current.BasePriceTypeID
		if seen[key] || id.IsNil(key) {
			return Rule{}, apperror.NewValidation("Проверьте базовый вид цен. Циклическая зависимость недопустима")
		}
		seen[key] = true
		base, err := reader.Get(ctx, key)
		if err != nil {
			return Rule{}, err
		}
		if base.DeletionMark || base.CurrencyID != current.CurrencyID || base.WithoutVAT != current.WithoutVAT {
			return Rule{}, apperror.NewValidation("Выберите действующий базовый вид цен с той же валютой и тем же режимом НДС")
		}
		rule.steps = append(rule.steps, current)
		current = base
	}
	rule.Root = current.ID
	return rule, nil
}

// Apply rounds once per step, including when a discount lands on a half step.
func (r Rule) Apply(price types.MinorUnits) (types.MinorUnits, error) {
	hundred := decimal.NewFromInt(100 * types.QuantityScale)
	value := decimal.NewFromInt(int64(price))
	for i := len(r.steps) - 1; i >= 0; i-- {
		s := r.steps[i]
		step := decimal.NewFromInt(max(1, int64(s.RoundingStep)))
		factor := hundred.Add(decimal.NewFromInt(s.Markup.Int64Scaled()))
		value = value.Mul(factor).DivRound(hundred.Mul(step), 0).Mul(step)
		if !value.IsPositive() || !value.BigInt().IsInt64() {
			return 0, apperror.NewValidation("Расчётная цена вне допустимого диапазона. Проверьте наценку и шаг округления")
		}
	}
	return types.MinorUnits(value.IntPart()), nil
}

// ApplyMarkup applies the same one-step percentage and rounding as a derived type.
func ApplyMarkup(price types.MinorUnits, markup types.Quantity, step types.MinorUnits) (types.MinorUnits, error) {
	return (Rule{steps: []Info{{Markup: markup, RoundingStep: step}}}).Apply(price)
}
