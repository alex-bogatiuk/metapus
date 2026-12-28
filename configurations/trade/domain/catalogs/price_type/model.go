// Package price_type is the catalog of price types (Виды цен): retail,
// wholesale and other price lists, each in one currency. One active price
// type per currency is the main one that a new customer order takes. What a
// price type's prices mean, their currency and whether VAT is in them, cannot
// change once prices, orders or contracts use it.
package price_type

import (
	"context"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "price_type", Name: "PriceType", Route: "price-types", Table: "cat_price_types",
	Kind: entity.CatalogKind,
	Code: entity.CodeRule{Prefix: "PT"},
}

// Error codes of price type checks.
const (
	CodeUnknown          = "TRADE_UNKNOWN_PRICE_TYPE"
	CodeInvalid          = "TRADE_INVALID_PRICE_TYPE"
	CodeCurrencyMismatch = "TRADE_PRICE_TYPE_CURRENCY_MISMATCH"
	CodeCurrencyLocked   = "TRADE_PRICE_TYPE_CURRENCY_LOCKED"
	CodeVATLocked        = "TRADE_PRICE_TYPE_VAT_LOCKED"
)

// PriceType is one price type; IsMain marks the main one of its currency.
type PriceType struct {
	entity.Catalog
	CurrencyID id.ID `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" binding:"required"`
	IsMain     bool  `db:"is_main" json:"isMain" meta:"label:Основной вид цен в своей валюте"`
	// A derived type applies its percentage and rounding step to the base price.
	BasePriceTypeID *id.ID           `db:"base_price_type_id" json:"basePriceTypeId,omitempty" meta:"label:Базовый вид цен,ref:price_type"`
	Markup          types.Quantity   `db:"markup" json:"markup" meta:"label:Наценка (%)"`
	RoundingStep    types.MinorUnits `db:"rounding_step" json:"roundingStep" meta:"label:Шаг округления"`
	WithoutVAT      bool             `db:"without_vat" json:"withoutVat" meta:"label:Цены без НДС"`
}

func (PriceType) EntityDefinition() entity.Definition { return Definition }

func (e *PriceType) Validate(ctx context.Context) error {
	if err := e.Catalog.Validate(ctx); err != nil {
		return err
	}
	if id.IsNil(e.CurrencyID) {
		return apperror.NewValidation("Укажите валюту вида цен").WithDetail("field", "currency_id")
	}
	if e.BasePriceTypeID == nil && (e.Markup != 0 || e.RoundingStep != 0) {
		return apperror.NewValidation("Для наценки и округления выберите базовый вид цен")
	}
	if e.Markup.Int64Scaled() <= -100*types.QuantityScale || e.RoundingStep < 0 {
		return apperror.NewValidation("Наценка должна быть больше −100 %, шаг округления не может быть отрицательным")
	}
	return nil
}

// Info is what documents need to know of a price type.
type Info struct {
	ID              id.ID
	Name            string
	CurrencyID      id.ID
	DeletionMark    bool
	WithoutVAT      bool
	BasePriceTypeID *id.ID
	Markup          types.Quantity
	RoundingStep    types.MinorUnits
}

// Reader checks price types in the transaction of the current write.
type Reader interface {
	Get(ctx context.Context, priceTypeID id.ID) (Info, error)
	Main(ctx context.Context, currencyID id.ID) (Info, bool, error)
	LockReads(ctx context.Context) error
}

// Writer serializes catalog writes and enforces the price type invariants.
type Writer interface {
	Lookup
	HasSettings(context.Context, id.ID) (bool, error)
	LockWrites(ctx context.Context) error
	Lock(ctx context.Context, priceTypeID id.ID) (stored Info, found bool, err error)
	Referenced(ctx context.Context, priceTypeID id.ID) (bool, error)
	ClearMain(ctx context.Context, currencyID, except id.ID) error
}

// BeforeSave is the before-create and before-update hook. Every write locks
// the catalog before its row because clearing the main flag can lock other rows.
func BeforeSave(writer Writer) func(context.Context, *PriceType) error {
	return func(ctx context.Context, priceType *PriceType) error {
		if err := writer.LockWrites(ctx); err != nil {
			return err
		}
		if priceType.DeletionMark {
			priceType.IsMain = false
		}
		stored, found, err := writer.Lock(ctx, priceType.ID)
		if err != nil {
			return err
		}
		if priceType.BasePriceTypeID != nil {
			_, err := Resolve(ctx, writer, Info{ID: priceType.ID, CurrencyID: priceType.CurrencyID, WithoutVAT: priceType.WithoutVAT, BasePriceTypeID: priceType.BasePriceTypeID})
			if err != nil {
				return err
			}
		}
		if found && stored.BasePriceTypeID == nil && priceType.BasePriceTypeID != nil {
			used, err := writer.HasSettings(ctx, priceType.ID)
			if err != nil {
				return err
			}
			if used {
				return apperror.NewValidation("По этому виду уже установлены цены. Создайте новый расчётный вид")
			}
		}
		if found && (stored.CurrencyID != priceType.CurrencyID || stored.WithoutVAT != priceType.WithoutVAT) {
			used, err := writer.Referenced(ctx, priceType.ID)
			if err != nil {
				return err
			}
			if used && stored.CurrencyID == priceType.CurrencyID {
				return apperror.NewBusinessRule(CodeVATLocked, "Признак «Цены без НДС» нельзя изменить: по виду цен уже есть цены, заказы или договоры. Заведите новый вид цен")
			}
			if used {
				return apperror.NewBusinessRule(CodeCurrencyLocked, "Валюту вида цен нельзя изменить: по нему уже есть цены, заказы или договоры. Заведите новый вид цен")
			}
		}
		if priceType.IsMain {
			return writer.ClearMain(ctx, priceType.CurrencyID, priceType.ID)
		}
		return nil
	}
}
