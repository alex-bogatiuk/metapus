// Package vehicle_equipment lists what the workshop checks in a car it takes.
package vehicle_equipment

import "github.com/alex-bogatiuk/metapus/pkg/sdk/entity"

var Definition = entity.Definition{
	Key: "vehicle_equipment", Name: "VehicleEquipment", Route: "vehicle-equipment", Table: "cat_vehicle_equipment",
	Kind: entity.CatalogKind, Code: entity.CodeRule{Prefix: "VE"},
}

type VehicleEquipment struct {
	entity.Catalog
}

func (VehicleEquipment) EntityDefinition() entity.Definition { return Definition }
