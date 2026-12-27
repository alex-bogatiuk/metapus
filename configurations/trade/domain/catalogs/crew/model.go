package crew

import (
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
)

var Definition = entity.Definition{
	Key: "crew", Name: "Crew", Route: "crews", Table: "cat_crews",
	Kind: entity.CatalogKind, Code: entity.CodeRule{Prefix: "CR"},
}

type Crew struct {
	entity.Catalog
}

func (Crew) EntityDefinition() entity.Definition { return Definition }
