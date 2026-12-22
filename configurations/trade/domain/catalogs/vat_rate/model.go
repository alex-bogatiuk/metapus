// Package vat_rate is the catalog of VAT rates (Ставки НДС). A rate is a row
// rather than a constant: the law changes them, and documents keep the rate
// they were written with. One rate is the main one, which lines of items
// without their own rate take.
package vat_rate

import (
	"context"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "vat_rate", Name: "VatRate", Route: "vat-rates", Table: "cat_vat_rates",
	Kind: entity.CatalogKind,
	Code: entity.CodeRule{Prefix: "VR"},
}

// CodeLocked: documents have been calculated by the rate.
const CodeLocked = "TRADE_VAT_RATE_LOCKED"

// Hundred is 100% in the units of Percent.
const Hundred = types.Quantity(100 * types.QuantityScale)

// VATRate is one rate. Exempt is «Без НДС», which the law tells from 0%.
type VATRate struct {
	entity.Catalog
	Percent types.Quantity `db:"percent" json:"percent" meta:"label:Процент"`
	Exempt  bool           `db:"exempt" json:"exempt" meta:"label:Без НДС"`
	IsMain  bool           `db:"is_main" json:"isMain" meta:"label:Основная ставка"`
}

func (VATRate) EntityDefinition() entity.Definition { return Definition }

func (e *VATRate) Validate(ctx context.Context) error {
	if err := e.Catalog.Validate(ctx); err != nil {
		return err
	}
	if e.Percent.IsNegative() || e.Percent > Hundred {
		return apperror.NewValidation("Ставка НДС должна быть от 0 до 100%").WithDetail("field", "percent")
	}
	if e.Exempt && e.Percent != 0 {
		return apperror.NewValidation("У ставки «Без НДС» процент равен нулю").WithDetail("field", "percent")
	}
	return nil
}

// The rates every tenant starts with (db/configuration/trade/00001).
var (
	Standard = id.MustParse("01960000-0000-7000-8000-000000000101") // 22%, the main one
	Reduced  = id.MustParse("01960000-0000-7000-8000-000000000103") // 10%
	Zero     = id.MustParse("01960000-0000-7000-8000-000000000106") // 0%
	None     = id.MustParse("01960000-0000-7000-8000-000000000107") // Без НДС
)

// Writer serializes catalog writes and enforces the rates' invariants; the
// configuration's storage implements it (infrastructure/storage/postgres/vat_repo).
type Writer interface {
	LockWrites(ctx context.Context) error
	Lock(ctx context.Context, rate id.ID) (stored *VATRate, err error)
	Referenced(ctx context.Context, rate id.ID) (bool, error)
	ClearMain(ctx context.Context, except id.ID) error
}

// BeforeSave is the before-create and before-update hook: a rate documents
// have used keeps its percent, and the main rate is one.
func BeforeSave(writer Writer) func(context.Context, *VATRate) error {
	return func(ctx context.Context, rate *VATRate) error {
		if err := writer.LockWrites(ctx); err != nil {
			return err
		}
		if rate.DeletionMark {
			rate.IsMain = false
		}
		stored, err := writer.Lock(ctx, rate.ID)
		if err != nil {
			return err
		}
		if stored != nil && (stored.Percent != rate.Percent || stored.Exempt != rate.Exempt) {
			used, err := writer.Referenced(ctx, rate.ID)
			if err != nil {
				return err
			}
			if used {
				return apperror.NewBusinessRule(CodeLocked, "Ставку НДС нельзя изменить: по ней уже есть документы. Заведите новую ставку")
			}
		}
		if rate.IsMain {
			return writer.ClearMain(ctx, rate.ID)
		}
		return nil
	}
}
