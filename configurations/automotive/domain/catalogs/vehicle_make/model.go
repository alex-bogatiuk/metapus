// Package vehicle_make holds car makes, independent of parts manufacturers.
package vehicle_make

import "github.com/alex-bogatiuk/metapus/pkg/sdk/entity"

var Definition = entity.Definition{
	Key: "vehicle_make", Name: "VehicleMake", Route: "vehicle-makes", Table: "cat_vehicle_makes",
	Kind: entity.CatalogKind, Code: entity.CodeRule{Prefix: "VM"},
}

type VehicleMake struct {
	entity.Catalog
	Country string `db:"country" json:"country" meta:"label:Страна"`
}

func (VehicleMake) EntityDefinition() entity.Definition { return Definition }
