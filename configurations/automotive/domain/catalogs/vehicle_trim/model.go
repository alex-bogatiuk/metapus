// Package vehicle_trim describes the trims available for one model.
package vehicle_trim

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle_model"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

var Definition = entity.Definition{
	Key: "vehicle_trim", Name: "VehicleTrim", Route: "vehicle-trims", Table: "cat_vehicle_trims",
	Owner: vehicle_model.Definition.Key, Kind: entity.CatalogKind, Code: entity.CodeRule{Prefix: "TR"},
}

type VehicleTrim struct {
	entity.Catalog
	entity.Owned
	WorkClassID  *id.ID `db:"work_class_id" json:"workClassId,omitempty" meta:"label:Класс работ по умолчанию,ref:work_class,option:auto_service"`
	Engine       string `db:"engine" json:"engine" meta:"label:Двигатель"`
	Power        int    `db:"power" json:"power" meta:"label:Мощность (л. с.)"`
	Transmission string `db:"transmission" json:"transmission" meta:"label:Коробка передач"`
	Drive        string `db:"drive" json:"drive" meta:"label:Привод"`
	YearFrom     int    `db:"year_from" json:"yearFrom" meta:"label:Год начала выпуска"`
	YearTo       int    `db:"year_to" json:"yearTo" meta:"label:Год окончания выпуска"`
}

func (VehicleTrim) EntityDefinition() entity.Definition { return Definition }

func (t *VehicleTrim) Validate(ctx context.Context) error {
	if t.Power < 0 {
		return apperror.NewValidation("Мощность не может быть отрицательной").WithDetail("field", "power")
	}
	if t.YearFrom < 0 || t.YearFrom > 9999 {
		return apperror.NewValidation("Укажите год начала выпуска").WithDetail("field", "yearFrom")
	}
	if t.YearTo < 0 || t.YearTo > 9999 || (t.YearTo != 0 && t.YearTo < t.YearFrom) {
		return apperror.NewValidation("Проверьте год окончания выпуска").WithDetail("field", "yearTo")
	}
	return t.Catalog.Validate(ctx)
}
