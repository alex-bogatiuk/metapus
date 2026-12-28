// Package item_barcode is the catalog of the barcodes of items and of their
// packages (Штрихкоды). An item has any number of them. One code may be on
// several items, and a scan of it offers a choice.
package item_barcode

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/packaging"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "item_barcode", Name: "ItemBarcode", Route: "item-barcodes", Table: "cat_item_barcodes",
	Kind: entity.CatalogKind, Owner: item.Definition.Key, Code: entity.CodeRule{Prefix: "BC"},
}

// maxLength is more than any linear code and fits an index.
const maxLength = 200

// ItemBarcode is one barcode of its owner, an item. The name is the code as it
// is printed.
type ItemBarcode struct {
	entity.Catalog
	entity.Owned
	// PackageID is the package the code is on; without one it is on the item's unit.
	PackageID *id.ID `db:"package_id" json:"packageId,omitempty" meta:"label:Упаковка,ref:item_package,ownedBy:ownerId"`
	// ScanKey and Format follow the name; the write hook keeps them.
	ScanKey string `db:"scan_key" json:"scanKey" meta:"label:Код для сравнения,readOnly:true"`
	Format  Format `db:"format" json:"format" meta:"label:Формат,readOnly:true"`
}

func (ItemBarcode) EntityDefinition() entity.Definition { return Definition }

func (b *ItemBarcode) Validate(ctx context.Context) error {
	if err := b.Catalog.Validate(ctx); err != nil {
		return err
	}
	if len(b.Name) > maxLength {
		return apperror.NewValidation("Штрихкод слишком длинный").WithDetail("field", "name")
	}
	return nil
}

// BeforeSave keeps the key and the format of a code and checks that its
// package is one of the item's.
func BeforeSave(items item.Reader, packages packaging.Reader) func(context.Context, *ItemBarcode) error {
	return func(ctx context.Context, barcode *ItemBarcode) error {
		barcode.Name = Clean(barcode.Name)
		if barcode.Name == "" {
			return apperror.NewValidation("Введите штрихкод").WithDetail("field", "name")
		}
		barcode.ScanKey, barcode.Format = Key(barcode.Name), FormatOf(barcode.Name)
		if err := item.CheckPosition(ctx, items, barcode.OwnerID); err != nil {
			return err
		}
		if barcode.PackageID == nil {
			return nil
		}
		found, err := packages.Packages(ctx, []id.ID{*barcode.PackageID})
		if err != nil {
			return err
		}
		if pack, ok := found[*barcode.PackageID]; !ok || pack.ItemID != barcode.OwnerID {
			return apperror.NewValidation("Выберите упаковку этой же номенклатуры").WithDetail("field", "packageId")
		}
		return nil
	}
}
