// Package price_setting is the price setting document (Установка цен
// номенклатуры): the selling prices of items from the document's date on.
// Posting records them in the item prices register; reposting replaces
// them, unposting removes them.
package price_setting

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/item_prices"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "price_setting", Name: "PriceSetting", Route: "price-setting", Table: "doc_price_settings",
	Kind: entity.DocumentKind,
	// A document without a number gets the next one of its yearly series (УЦ-2026-00001).
	Number: entity.NumberRule{Prefix: "УЦ"},
	Parts:  []entity.Part{{Key: "prices", Field: "prices"}},
}

// PriceSetting sets item prices for one price type in its currency.
type PriceSetting struct {
	entity.Document
	PriceTypeID id.ID       `db:"price_type_id" json:"priceTypeId" meta:"label:Вид цен,ref:price_type" binding:"required"`
	CurrencyID  id.ID       `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" binding:"required"`
	Prices      []PriceLine `db:"-" json:"prices" meta:"label:Цены"`
}

// PriceLine is a row of the prices table part (doc_price_settings__prices).
type PriceLine struct {
	LineID id.ID            `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int              `db:"line_no" json:"lineNo" meta:"label:№"`
	ItemID id.ID            `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	Price  types.MinorUnits `db:"price" json:"price" meta:"label:Цена"`
}

func (PriceSetting) EntityDefinition() entity.Definition { return Definition }

func (e *PriceSetting) GetDocumentType() string { return Definition.Name }

func (e *PriceSetting) Validate(ctx context.Context) error {
	if err := e.Document.Validate(ctx); err != nil {
		return err
	}
	if err := e.validateReferences(); err != nil {
		return err
	}
	seen := make(map[id.ID]int, len(e.Prices))
	for _, line := range e.Prices {
		if !line.Price.IsPositive() {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: цена должна быть больше нуля", line.LineNo))
		}
		if first, ok := seen[line.ItemID]; ok {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: цена этого товара уже указана в строке %d", line.LineNo, first))
		}
		seen[line.ItemID] = line.LineNo
	}
	return nil
}

func (e *PriceSetting) validateReferences() error {
	if id.IsNil(e.PriceTypeID) {
		return apperror.NewValidation("Укажите вид цен").WithDetail("field", "price_type_id")
	}
	if id.IsNil(e.CurrencyID) {
		return apperror.NewValidation("Укажите валюту документа").WithDetail("field", "currency_id")
	}
	return nil
}

// BeforeSave checks the selected price type. A zero previous ID denotes a new document.
func BeforeSave(reader price_type.Reader) func(context.Context, *PriceSetting, id.ID) error {
	return func(ctx context.Context, doc *PriceSetting, previousPriceType id.ID) error {
		if err := doc.validateReferences(); err != nil {
			return err
		}
		info, err := reader.Get(ctx, doc.PriceTypeID)
		if err != nil {
			return err
		}
		if info.BasePriceTypeID != nil {
			return apperror.NewValidation("Для расчётного вида установите цены его базового вида")
		}
		if info.DeletionMark && previousPriceType != doc.PriceTypeID {
			return apperror.NewBusinessRule(price_type.CodeInvalid, "Выберите действующий вид цен")
		}
		if info.CurrencyID != doc.CurrencyID {
			return apperror.NewBusinessRule(price_type.CodeCurrencyMismatch, "Валюта документа не совпадает с валютой вида цен")
		}
		return nil
	}
}

// CanPost checks the document before posting.
func (e *PriceSetting) CanPost(ctx context.Context) error {
	if err := e.Document.CanPost(ctx); err != nil {
		return err
	}
	if len(e.Prices) == 0 {
		return apperror.NewValidation("Добавьте хотя бы одну строку с ценой")
	}
	return e.Validate(ctx)
}

// RegisterMovements records every line's price from the document's date.
func (e *PriceSetting) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	for _, line := range e.Prices {
		item_prices.Register.Record(out, item_prices.Record{
			PriceTypeID: e.PriceTypeID, ItemID: line.ItemID, Price: line.Price, CurrencyID: e.CurrencyID,
		})
	}
	return nil
}

var _ accumulation.Source = (*PriceSetting)(nil)
