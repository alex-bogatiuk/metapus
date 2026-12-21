package postgres

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// CurrencyCodes returns the ISO codes of the currencies among currencyIDs,
// such as the currencies a configuration's assets are priced in. A currency
// marked for deletion keeps its code, so rows that still reference it show
// it; a missing currency has none.
func CurrencyCodes(ctx context.Context, currencyIDs []id.ID) (map[id.ID]string, error) {
	codes := make(map[id.ID]string, len(currencyIDs))
	if len(currencyIDs) == 0 {
		return codes, nil
	}
	rows, err := MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx,
		`SELECT id, iso_code FROM cat_currencies WHERE id = ANY($1)`, currencyIDs)
	if err != nil {
		return nil, fmt.Errorf("read currency codes: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var currencyID id.ID
		var code string
		if err := rows.Scan(&currencyID, &code); err != nil {
			return nil, fmt.Errorf("scan currency code: %w", err)
		}
		codes[currencyID] = code
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read currency codes: %w", err)
	}
	return codes, nil
}

// CurrencyUnit is a currency's ISO code and the decimal places of its minor
// units, which a printed amount needs.
type CurrencyUnit struct {
	Code          string
	DecimalPlaces int
}

// CurrencyUnits returns the codes and scales of the currencies among
// currencyIDs, as CurrencyCodes returns the codes.
func CurrencyUnits(ctx context.Context, currencyIDs []id.ID) (map[id.ID]CurrencyUnit, error) {
	units := make(map[id.ID]CurrencyUnit, len(currencyIDs))
	if len(currencyIDs) == 0 {
		return units, nil
	}
	rows, err := MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx,
		`SELECT id, iso_code, decimal_places FROM cat_currencies WHERE id = ANY($1)`, currencyIDs)
	if err != nil {
		return nil, fmt.Errorf("read currency units: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var currencyID id.ID
		var unit CurrencyUnit
		if err := rows.Scan(&currencyID, &unit.Code, &unit.DecimalPlaces); err != nil {
			return nil, fmt.Errorf("scan currency unit: %w", err)
		}
		units[currencyID] = unit
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read currency units: %w", err)
	}
	return units, nil
}
