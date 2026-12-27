package work_class

import (
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
)

var Definition = entity.Definition{
	Key: "work_class", Name: "WorkClass", Route: "work-classes", Table: "cat_work_classes",
	Kind: entity.CatalogKind, Code: entity.CodeRule{Prefix: "WC"},
}

type WorkClass struct {
	entity.Catalog
}

func (WorkClass) EntityDefinition() entity.Definition { return Definition }
