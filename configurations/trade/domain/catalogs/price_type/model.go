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
	// WithoutVAT: the prices do not include VAT; by default they do.
	WithoutVAT bool `db:"without_vat" json:"withoutVat" meta:"label:Цены без НДС"`
}

func (PriceType) EntityDefinition() entity.Definition { return Definition }

func (e *PriceType) Validate(ctx context.Context) error {
	if err := e.Catalog.Validate(ctx); err != nil {
		return err
	}
	if id.IsNil(e.CurrencyID) {
		return apperror.NewValidation("Укажите валюту вида цен").WithDetail("field", "currency_id")
	}
	return nil
}

// Info is what documents need to know of a price type.
type Info struct {
	ID           id.ID
	Name         string
	CurrencyID   id.ID
	DeletionMark bool
	WithoutVAT   bool
}

// Reader checks price types in the transaction of the current write.
type Reader interface {
	Get(ctx context.Context, priceTypeID id.ID) (Info, error)
	Main(ctx context.Context, currencyID id.ID) (Info, bool, error)
	LockReads(ctx context.Context) error
}

// Writer serializes catalog writes and enforces the price type invariants.
type Writer interface {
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
