package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/maintenance"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
)

// The standard editor checks permissions, changed references, record policies
// and concurrency. Check the relationships between fields inside its transaction.
type maintenanceRules struct {
	information.Declared
	enabled func(context.Context) (bool, error)
}

func (rules maintenanceRules) Edit(ctx context.Context, original, record information.Record) error {
	on, err := rules.enabled(ctx)
	if err != nil {
		return err
	}
	if !on {
		return apperror.NewValidation("Включите автосервис")
	}
	if record != nil {
		reads, ok := readaccess.FromContext(ctx)
		if !ok {
			return apperror.NewForbidden("Нет доступа к настройкам расчёта")
		}
		if err := checkRule(ctx, reads, record); err != nil {
			return err
		}
	}
	return rules.Declared.Edit(ctx, original, record)
}

func checkRule(ctx context.Context, reads *readaccess.Service, record information.Record) error {
	checkWork := func(key id.ID) error {
		if err := reads.RequireFields(ctx, "item", "kind", "is_folder"); err != nil {
			return err
		}
		v, err := reads.ReadOne(ctx, "item", key)
		if err != nil {
			return err
		}
		if v.Fields["kind"] != item.Work || v.Fields["isFolder"] == true {
			return apperror.NewValidation("Выберите номенклатуру вида «Работа»")
		}
		return nil
	}
	var trim, model id.ID
	switch row := record.(type) {
	case *maintenance.Norm:
		if row.Hours <= 0 {
			return apperror.NewValidation("Норма времени должна быть больше нуля")
		}
		if err := checkWork(row.ItemID); err != nil {
			return err
		}
		trim, model = row.TrimID, row.ModelID
	case *maintenance.Component:
		if row.Quantity <= 0 {
			return apperror.NewValidation("Количество должно быть больше нуля")
		}
		if row.Source.Type == item.Definition.Name {
			if row.Source.ID == row.ItemID {
				return apperror.NewValidation("Работа не может сопутствовать самой себе")
			}
			if err := checkWork(row.Source.ID); err != nil {
				return err
			}
		}
		trim, model = row.TrimID, row.ModelID
	case *maintenance.Tariff:
		if row.Rate <= 0 {
			return apperror.NewValidation("Тариф должен быть больше нуля")
		}
		if !id.IsNil(row.PriceTypeID) {
			if err := reads.RequireFields(ctx, "price_type", "currency_id"); err != nil {
				return err
			}
			pt, err := reads.ReadOne(ctx, "price_type", row.PriceTypeID)
			if err != nil {
				return err
			}
			if pt.Fields["currencyId"] != row.CurrencyID {
				return apperror.NewValidation("Валюта тарифа не совпадает с валютой вида цен")
			}
		}
	}
	if !id.IsNil(trim) {
		if err := reads.RequireFields(ctx, "vehicle_trim", "owner_id"); err != nil {
			return err
		}
		t, err := reads.ReadOne(ctx, "vehicle_trim", trim)
		if err != nil {
			return err
		}
		if t.Fields["ownerId"] != model {
			return apperror.NewValidation("Выберите модель этой комплектации")
		}
	}
	return nil
}
