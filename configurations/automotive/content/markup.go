package content

import (
	"context"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/selection"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/parts_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/price_type_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
)

type markupEditor struct{ information.Declared }

func (e markupEditor) Edit(ctx context.Context, original, record information.Record) error {
	if record == nil {
		return e.Declared.Edit(ctx, original, nil)
	}
	rule := record.(*selection.Rule)
	info, err := (price_type_repo.Reader{}).Get(ctx, rule.PriceTypeID)
	if err != nil {
		return err
	}
	if info.DeletionMark {
		return apperror.NewValidation("Выберите действующий вид цен")
	}
	if err := rule.Validate(info.CurrencyID); err != nil {
		return err
	}
	if err := parts_repo.Lock(ctx, "matrix"); err != nil {
		return err
	}
	if err := e.Declared.Edit(ctx, original, record); err != nil {
		return err
	}
	rules, err := selection.Matrix.Records(ctx, information.Filter{"price_type_id": rule.PriceTypeID}, time.Time{}, time.Time{})
	if err != nil {
		return err
	}
	for _, r := range rules {
		if r.Band != rule.Band && r.Overlaps(*rule) {
			return selection.Ambiguous()
		}
	}
	return nil
}
