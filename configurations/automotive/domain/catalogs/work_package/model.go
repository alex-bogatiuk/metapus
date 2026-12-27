package work_package

import (
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

var Definition = entity.Definition{
	Key: "work_package", Name: "WorkPackage", Route: "work-packages", Table: "cat_work_packages",
	Kind: entity.CatalogKind, Code: entity.CodeRule{Prefix: "TO"},
}

type WorkPackage struct {
	entity.Catalog
	ReasonID *id.ID `db:"reason_id" json:"reasonId,omitempty" meta:"label:Причина обращения,ref:repair_reason"`
}

func (WorkPackage) EntityDefinition() entity.Definition { return Definition }
