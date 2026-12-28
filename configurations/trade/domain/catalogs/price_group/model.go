// Package price_group is the catalog of price groups (Ценовые группы): items
// that are priced alike. An item is in one group at most; lists filter by it
// and markups are set for it.
package price_group

import (
	"context"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "price_group", Name: "PriceGroup", Route: "price-groups", Table: "cat_price_groups",
	Kind: entity.CatalogKind, Code: entity.CodeRule{Prefix: "PG"},
}

// PriceGroup is one price group.
type PriceGroup struct {
	entity.Catalog
}

func (PriceGroup) EntityDefinition() entity.Definition { return Definition }

func (e *PriceGroup) Validate(ctx context.Context) error { return e.Catalog.Validate(ctx) }
