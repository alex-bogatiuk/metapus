// Package analog_group is the catalog of analog groups (Группы аналогов): the
// items of one group replace each other. An item is in one group at most, so
// the relation holds both ways and for the whole group. Replacements that hold
// one way only, such as the crosses of part numbers, are not kept here.
package analog_group

import (
	"context"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "analog_group", Name: "AnalogGroup", Route: "analog-groups", Table: "cat_analog_groups",
	Kind: entity.CatalogKind, Code: entity.CodeRule{Prefix: "AN"},
}

// AnalogGroup is one group of items that replace each other.
type AnalogGroup struct {
	entity.Catalog
}

func (AnalogGroup) EntityDefinition() entity.Definition { return Definition }

func (e *AnalogGroup) Validate(ctx context.Context) error { return e.Catalog.Validate(ctx) }
