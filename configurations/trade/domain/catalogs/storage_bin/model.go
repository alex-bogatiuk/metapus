// Package storage_bin is the catalog of the places goods lie in at a warehouse
// (Складские ячейки): a rack, a shelf, a box. Bins are kept by a functional
// option; without it everything lies outside the bins.
package storage_bin

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/warehouse"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// Option is the key of the functional option «Складские ячейки».
const Option = "storage_bins"

// CodeInUse refuses another warehouse for a bin goods have been in.
const CodeInUse = "STORAGE_BIN_IN_USE"

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "storage_bin", Name: "StorageBin", Route: "storage-bins", Table: "cat_storage_bins",
	Kind: entity.CatalogKind, Owner: warehouse.Definition.Key,
	// An empty code is numbered from the catalog's series (BIN-000001).
	Code: entity.CodeRule{Prefix: "BIN"},
}

// StorageBin is one bin of its owner, a warehouse.
type StorageBin struct {
	entity.Catalog
	entity.Owned
}

func (StorageBin) EntityDefinition() entity.Definition { return Definition }

func (e *StorageBin) Validate(ctx context.Context) error { return e.Catalog.Validate(ctx) }

// Writer reads what a change of a stored bin depends on.
type Writer interface {
	// LockWarehouse holds the stored bin against postings until the
	// transaction ends and returns its warehouse.
	LockWarehouse(ctx context.Context, bin id.ID) (warehouse id.ID, found bool, err error)
	// Moved reports whether goods have been in the bin.
	Moved(ctx context.Context, bin id.ID) (bool, error)
}

// BeforeUpdate keeps a bin goods have been in at its warehouse: the register
// names the warehouse and the bin side by side.
func BeforeUpdate(stored Writer) func(context.Context, *StorageBin) error {
	return func(ctx context.Context, bin *StorageBin) error {
		was, found, err := stored.LockWarehouse(ctx, bin.ID)
		if err != nil || !found || was == bin.OwnerID {
			return err
		}
		moved, err := stored.Moved(ctx, bin.ID)
		if err != nil {
			return err
		}
		if moved {
			return apperror.NewBusinessRule(CodeInUse, "Склад ячейки нельзя изменить: через неё уже проходил товар. Создайте новую ячейку на нужном складе").
				WithDetail("field", "ownerId")
		}
		return nil
	}
}
