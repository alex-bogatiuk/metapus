// Package price_type is the catalog of price types (Виды цен): retail,
// wholesale and other price lists, each in one currency. One active price
// type per currency is the main one that a new customer order takes. The
// currency of a price type that prices, orders or contracts use cannot change.
package price_type

import (
	"bytes"
	"context"
	"slices"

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
)

// PriceType is one price type; IsMain marks the main one of its currency.
type PriceType struct {
	entity.Catalog
	CurrencyID id.ID `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" binding:"required"`
	IsMain     bool  `db:"is_main" json:"isMain" meta:"label:Основной вид цен в своей валюте"`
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
}

// Reader checks price types in the transaction of the current write.
type Reader interface {
	Get(ctx context.Context, priceTypeID id.ID) (Info, error)
	Main(ctx context.Context, currencyID id.ID) (Info, bool, error)
	// Currency reads the stored currency without a lock.
	Currency(ctx context.Context, priceTypeID id.ID) (currencyID id.ID, found bool, err error)
	Lock(ctx context.Context, priceTypeID id.ID) (currencyID id.ID, found bool, err error)
	Referenced(ctx context.Context, priceTypeID id.ID) (bool, error)
	LockMain(ctx context.Context, currencyID id.ID) error
	ClearMain(ctx context.Context, currencyID, except id.ID) error
}

// BeforeSave is the catalog's before-create and before-update hook: a marked
// price type is not main, the currency of a used one cannot change, and a
// main one clears the main mark of the others in its currency.
//
// A main one locks its currencies before its row, so writers of the mains of
// one currency queue up. When it moves to another currency it locks the old
// one too, in sorted order: two mains that swap currencies would otherwise
// each hold its own row and wait for the other's in ClearMain.
func BeforeSave(reader Reader) func(context.Context, *PriceType) error {
	return func(ctx context.Context, priceType *PriceType) error {
		if priceType.DeletionMark {
			priceType.IsMain = false
		}
		var read id.ID
		var readFound bool
		if priceType.IsMain {
			var err error
			if read, readFound, err = reader.Currency(ctx, priceType.ID); err != nil {
				return err
			}
			if err := lockMains(ctx, reader, priceType.CurrencyID, read); err != nil {
				return err
			}
		}
		currency, found, err := reader.Lock(ctx, priceType.ID)
		if err != nil {
			return err
		}
		// The currency changed between the read and the row lock: the old
		// currency may be unlocked, so the writer starts over.
		if priceType.IsMain && (found != readFound || currency != read) {
			return apperror.NewConcurrentModification(Definition.Name, priceType.ID)
		}
		if found && currency != priceType.CurrencyID {
			used, err := reader.Referenced(ctx, priceType.ID)
			if err != nil {
				return err
			}
			if used {
				return apperror.NewBusinessRule(CodeCurrencyLocked, "Валюту вида цен нельзя изменить: по нему уже есть цены, заказы или договоры. Заведите новый вид цен")
			}
		}
		if priceType.IsMain {
			return reader.ClearMain(ctx, priceType.CurrencyID, priceType.ID)
		}
		return nil
	}
}

// lockMains locks the main price type of each currency in a fixed order.
func lockMains(ctx context.Context, reader Reader, currencies ...id.ID) error {
	currencies = slices.DeleteFunc(currencies, id.IsNil)
	slices.SortFunc(currencies, func(a, b id.ID) int { return bytes.Compare(a[:], b[:]) })
	for _, currency := range slices.Compact(currencies) {
		if err := reader.LockMain(ctx, currency); err != nil {
			return err
		}
	}
	return nil
}
