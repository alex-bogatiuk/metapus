package department

import "github.com/alex-bogatiuk/metapus/pkg/sdk/entity"

var Definition = entity.Definition{
	Key: "department", Name: "Department", Route: "departments", Table: "cat_departments",
	Kind: entity.CatalogKind, Code: entity.CodeRule{Prefix: "DE"},
}

type Department struct {
	entity.Catalog
}

func (Department) EntityDefinition() entity.Definition { return Definition }
