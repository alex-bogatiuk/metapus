// Package vehicle_model lists the models of a make.
package vehicle_model

import (
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle_make"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
)

var Definition = entity.Definition{
	Key: "vehicle_model", Name: "VehicleModel", Route: "vehicle-models", Table: "cat_vehicle_models",
	Owner: vehicle_make.Definition.Key, Kind: entity.CatalogKind, Code: entity.CodeRule{Prefix: "MD"},
}

type VehicleModel struct {
	entity.Catalog
	entity.Owned
	Generation string `db:"generation" json:"generation" meta:"label:Поколение"`
}

func (VehicleModel) EntityDefinition() entity.Definition { return Definition }
