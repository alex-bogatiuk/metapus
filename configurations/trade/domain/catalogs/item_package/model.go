// Package item_package is the catalog of the packages items are bought in
// (Упаковки): a box of 12, a barrel of 200 litres. Stock, cost and prices stay
// in the item's own unit; a package only says how many of them it holds.
package item_package

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "item_package", Name: "ItemPackage", Route: "item-packages", Table: "cat_item_packages",
	Kind: entity.CatalogKind, Owner: item.Definition.Key, Code: entity.CodeRule{Prefix: "UP"},
}

// ItemPackage is one package of its owner, an item.
type ItemPackage struct {
	entity.Catalog
	entity.Owned
	// Ratio is how many of the item's units the package holds. Documents keep
	// the ratio they were entered with, so it may change.
	Ratio types.Quantity `db:"ratio" json:"ratio" meta:"label:Единиц в упаковке" binding:"required"`
}

func (ItemPackage) EntityDefinition() entity.Definition { return Definition }

func (e *ItemPackage) Validate(ctx context.Context) error {
	if err := e.Catalog.Validate(ctx); err != nil {
		return err
	}
	if !e.Ratio.IsPositive() {
		return apperror.NewValidation("Укажите, сколько единиц в упаковке: число больше нуля").WithDetail("field", "ratio")
	}
	return nil
}

// Owners returns the item of a stored package and locks the package until the
// transaction ends; found is false for an unknown one.
type Owners interface {
	LockOwner(ctx context.Context, pack id.ID) (owner id.ID, found bool, err error)
}

// BeforeCreate refuses a package of a group of items.
func BeforeCreate(items item.Reader) func(context.Context, *ItemPackage) error {
	return func(ctx context.Context, pack *ItemPackage) error {
		return item.CheckPosition(ctx, items, pack.OwnerID)
	}
}

// BeforeUpdate keeps a package at its item: documents and barcodes name the
// item and the package side by side.
func BeforeUpdate(stored Owners) func(context.Context, *ItemPackage) error {
	return func(ctx context.Context, pack *ItemPackage) error {
		owner, found, err := stored.LockOwner(ctx, pack.ID)
		if err != nil || !found || owner == pack.OwnerID {
			return err
		}
		return apperror.NewValidation("Упаковку нельзя перенести на другую номенклатуру. Создайте её там заново").WithDetail("field", "ownerId")
	}
}
