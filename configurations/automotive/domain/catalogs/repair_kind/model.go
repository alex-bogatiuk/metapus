package repair_kind

import (
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

var Definition = entity.Definition{
	Key: "repair_kind", Name: "RepairKind", Route: "repair-kinds", Table: "cat_repair_kinds",
	Kind: entity.CatalogKind, Code: entity.CodeRule{Prefix: "RK"},
}

type RepairKind struct {
	entity.Catalog
	WalkInCustomerID *id.ID `db:"walk_in_customer_id" json:"walkInCustomerId,omitempty" meta:"label:Разовый клиент,ref:counterparty"`
}

func (RepairKind) EntityDefinition() entity.Definition { return Definition }
