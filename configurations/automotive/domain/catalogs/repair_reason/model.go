package repair_reason

import "github.com/alex-bogatiuk/metapus/pkg/sdk/entity"

var Definition = entity.Definition{
	Key: "repair_reason", Name: "RepairReason", Route: "repair-reasons", Table: "cat_repair_reasons",
	Kind: entity.CatalogKind, Code: entity.CodeRule{Prefix: "RR"},
}

type RepairReason struct {
	entity.Catalog
}

func (RepairReason) EntityDefinition() entity.Definition { return Definition }
