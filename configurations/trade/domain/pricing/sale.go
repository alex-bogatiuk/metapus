package pricing

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Stocked also treats an unclassified line as goods until PrepareSale runs.
func Stocked(kind item.Kind) bool { return kind != item.Service && kind != item.Work }

func CheckSaleLine(number int, kind item.Kind, warehouse *id.ID, reserve types.Quantity, bin *id.ID) error {
	if Stocked(kind) {
		if warehouse == nil || id.IsNil(*warehouse) {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: укажите склад для товара", number)).WithDetail("field", "warehouseId")
		}
	} else if reserve != 0 || bin != nil {
		return apperror.NewValidation(fmt.Sprintf("Строка %d: для услуги или работы нельзя указать резерв или ячейку", number))
	}
	return nil
}

// SaleTerms are fixed when an item is selected. TimeNorm is the price
// multiplier for hourly work only. Fixed prices already cover one operation.
type SaleTerms struct {
	ItemID   id.ID
	Unit     string
	TimeNorm types.Quantity
}

// SaleLine addresses the same fields on an order and an issue.
type SaleLine struct {
	LineID, ItemID id.ID
	OrderLine      *int
	Kind           *item.Kind
	Unit           *string
	TimeNorm       *types.Quantity
	// WorkNorm also captures the hours of fixed-price work for productivity.
	WorkNorm *types.Quantity
	Tariff   *types.MinorUnits
	PricedLine
}

// PrepareSale always derives stock behavior from the catalog. For an unchanged
// item the stored line's terms take precedence over the order and catalog.
func PrepareSale(ctx context.Context, reader item.Reader, lines, stored []SaleLine, order map[int]SaleTerms) error {
	ids := make([]id.ID, len(lines))
	for i, line := range lines {
		ids[i] = line.ItemID
	}
	items, err := item.Read(ctx, reader, ids)
	if err != nil {
		return err
	}
	previous := make(map[id.ID]SaleTerms, len(stored))
	for _, line := range stored {
		previous[line.LineID] = SaleTerms{ItemID: line.ItemID, Unit: *line.Unit, TimeNorm: *line.TimeNorm}
	}
	for i, line := range lines {
		c := items[line.ItemID]
		*line.Kind = c.Kind
		terms := previous[line.LineID]
		if terms.ItemID != line.ItemID && line.OrderLine != nil {
			terms = order[*line.OrderLine]
		}
		if terms.ItemID != line.ItemID {
			terms = SaleTerms{ItemID: line.ItemID, Unit: c.Unit}
			if c.Hourly || line.WorkNorm != nil {
				terms.TimeNorm = c.TimeNorm
			}
		}
		if line.WorkNorm != nil {
			*line.WorkNorm = terms.TimeNorm
			if !c.Hourly {
				terms.TimeNorm = 0
			}
		}
		*line.Unit, *line.TimeNorm = terms.Unit, terms.TimeNorm
		if line.Tariff.IsNegative() || (!c.Hourly && !line.Tariff.IsZero()) {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: тариф должен быть положительным и применим только к работе с ценой за нормо-час", i+1)).WithDetail("field", "goods.tariff")
		}
		if line.Tariff.IsZero() {
			continue
		}
		price, err := LineAmount(*line.Tariff, terms.TimeNorm)
		if err != nil {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: цена работы превышает допустимое значение", i+1))
		}
		amount, err := LineAmount(price, line.Quantity)
		if err != nil {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: сумма работы превышает допустимое значение", i+1))
		}
		*line.Price, *line.Amount = price, amount
	}
	return nil
}
