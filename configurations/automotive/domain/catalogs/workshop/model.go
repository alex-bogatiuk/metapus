package workshop

import (
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/department"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
)

var Definition = entity.Definition{
	Key: "workshop", Name: "Workshop", Route: "workshops", Table: "cat_workshops",
	Owner: department.Definition.Key, Kind: entity.CatalogKind, Code: entity.CodeRule{Prefix: "WS"},
}

type Workshop struct {
	entity.Catalog
	entity.Owned
}

func (Workshop) EntityDefinition() entity.Definition { return Definition }
