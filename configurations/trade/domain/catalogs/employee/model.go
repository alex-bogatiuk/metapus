package employee

import (
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

var Definition = entity.Definition{
	Key: "employee", Name: "Employee", Route: "employees", Table: "cat_employees",
	Kind: entity.CatalogKind, Code: entity.CodeRule{Prefix: "EMP"},
}

type Employee struct {
	entity.Catalog
	CrewID   *id.ID `db:"crew_id" json:"crewId,omitempty" meta:"label:Бригада,ref:crew,option:work_orders"`
	Position string `db:"position" json:"position" meta:"label:Должность"`
}

func (Employee) EntityDefinition() entity.Definition { return Definition }
