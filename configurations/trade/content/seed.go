package content

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// Seed sets a default organization and adds a cash desk, warehouses, items and a price type in demo mode.
func (trade) Seed(ctx context.Context, env configuration.SeedEnv) error {
	if !env.Demo {
		return nil
	}
	if _, err := env.Pool.Exec(ctx, `
		WITH active AS (
			SELECT id, code, is_default FROM cat_organizations
			WHERE NOT deletion_mark AND _deleted_at IS NULL
		), promoted AS (
			UPDATE cat_organizations
			SET is_default = TRUE, version = version + 1
			WHERE id = (SELECT id FROM active ORDER BY code, id LIMIT 1)
			  AND NOT is_default AND NOT deletion_mark AND _deleted_at IS NULL
			  AND NOT EXISTS (SELECT 1 FROM active WHERE is_default)
		)
		INSERT INTO cat_organizations (id, code, name, is_default)
		SELECT $1, 'ORG-001', 'ООО Ромашка', TRUE
		WHERE NOT EXISTS (SELECT 1 FROM active)
		ON CONFLICT (code) WHERE deletion_mark = FALSE DO NOTHING
	`, id.New()); err != nil {
		return fmt.Errorf("seed default organization: %w", err)
	}
	for _, w := range []struct{ code, name, address string }{
		{"WH-000001", "Торговый зал", "г. Москва, ул. Ленина, 1"},
		{"WH-000002", "Основной склад", "г. Москва, ул. Складская, 5"},
		{"WH-000003", "Склад брака", "г. Москва, ул. Складская, 5"},
	} {
		if _, err := env.Pool.Exec(ctx, `
			INSERT INTO cat_warehouses (id, code, name, address)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (code) WHERE _deleted_at IS NULL AND code != '' DO NOTHING
		`, id.New(), w.code, w.name, w.address); err != nil {
			return fmt.Errorf("seed warehouse %s: %w", w.code, err)
		}
	}
	for _, i := range []struct{ code, name, article, manufacturer, unit string }{
		{"IT-000001", "Фильтр масляный", "W 712/75", "MANN-FILTER", "шт."},
		{"IT-000002", "Колодки тормозные передние", "0 986 494 524", "Bosch", "комплект"},
		{"IT-000003", "Масло моторное 5W-30, 4 л", "152648", "Castrol", "шт."},
	} {
		if _, err := env.Pool.Exec(ctx, `
			INSERT INTO cat_items (id, code, name, article, manufacturer, unit)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (code) WHERE _deleted_at IS NULL AND code != '' DO NOTHING
		`, id.New(), i.code, i.name, i.article, i.manufacturer, i.unit); err != nil {
			return fmt.Errorf("seed item %s: %w", i.code, err)
		}
	}
	env.Logger.Info("trade demo data seeded: 3 warehouses, 3 items")
	rub, ok := env.Currencies["RUB"]
	if !ok {
		env.Logger.Info("trade demo cash desk and price type skipped: RUB is unavailable")
		return nil
	}
	if _, err := env.Pool.Exec(ctx, `
		INSERT INTO cat_cash_desks (id, code, name, owner_id, currency_id)
		SELECT $1, 'К-001', 'Основная касса', o.id, $2 FROM cat_organizations o
		WHERE o.is_default AND NOT o.deletion_mark AND o._deleted_at IS NULL
		  AND NOT EXISTS (SELECT 1 FROM cat_cash_desks WHERE owner_id = o.id)
		ON CONFLICT DO NOTHING
	`, id.New(), rub); err != nil {
		return fmt.Errorf("seed cash desk: %w", err)
	}
	if _, err := env.Pool.Exec(ctx, `
		INSERT INTO cat_price_types (id, code, name, currency_id, is_main)
		SELECT $1, 'PT-000001', 'Розничная', $2, NOT EXISTS (
			SELECT 1 FROM cat_price_types
			WHERE currency_id = $2 AND is_main AND NOT deletion_mark AND _deleted_at IS NULL
		)
		ON CONFLICT DO NOTHING
	`, id.New(), rub); err != nil {
		return fmt.Errorf("seed demo price type: %w", err)
	}
	return nil
}
