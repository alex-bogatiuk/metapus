// Package vehicle keeps a car's identity independent of its owner and plate.
package vehicle

import (
	"context"
	"strings"
	"unicode"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

var Definition = entity.Definition{
	Key: "vehicle", Name: "Vehicle", Route: "vehicles", Table: "cat_vehicles",
	Kind: entity.CatalogKind, Code: entity.CodeRule{Prefix: "VH"},
}

// Vehicle holds the current values. A transfer of ownership does not change
// the identity by which orders and recommendations refer to this vehicle.
type Vehicle struct {
	entity.Catalog
	VIN           string `db:"vin" json:"vin" meta:"label:VIN,preview:true"`
	Plate         string `db:"plate" json:"plate" meta:"label:Госномер,preview:true"`
	ProprietorID  *id.ID `db:"proprietor_id" json:"proprietorId,omitempty" meta:"label:Владелец,ref:counterparty"`
	Mileage       int    `db:"mileage" json:"mileage" meta:"label:Пробег (км)"`
	MakeID        *id.ID `db:"make_id" json:"makeId,omitempty" meta:"label:Марка,ref:vehicle_make"`
	ModelID       *id.ID `db:"model_id" json:"modelId,omitempty" meta:"label:Модель,ref:vehicle_model,ownedBy:makeId"`
	TrimID        *id.ID `db:"trim_id" json:"trimId,omitempty" meta:"label:Комплектация,ref:vehicle_trim,ownedBy:modelId"`
	Year          int    `db:"year" json:"year" meta:"label:Год выпуска"`
	Color         string `db:"color" json:"color" meta:"label:Цвет"`
	BodyNumber         string      `db:"body_number" json:"bodyNumber" meta:"label:Номер кузова,group:Идентификаторы"`
	ChassisNumber      string      `db:"chassis_number" json:"chassisNumber" meta:"label:Номер шасси,group:Идентификаторы"`
	EngineNumber       string      `db:"engine_number" json:"engineNumber" meta:"label:Номер двигателя,group:Идентификаторы"`
	WarrantyUntil      *types.Date `db:"warranty_until" json:"warrantyUntil,omitempty" meta:"label:Гарантия до,group:Обслуживание"`
	NextServiceDate    *types.Date `db:"next_service_date" json:"nextServiceDate,omitempty" meta:"label:Дата следующего ТО,group:Обслуживание"`
	NextServiceMileage int         `db:"next_service_mileage" json:"nextServiceMileage" meta:"label:Пробег следующего ТО (км),group:Обслуживание"`
	NextServiceNote    string      `db:"next_service_note" json:"nextServiceNote" meta:"label:Примечание к ТО,group:Обслуживание"`
}

func (Vehicle) EntityDefinition() entity.Definition { return Definition }

func (v *Vehicle) Validate(ctx context.Context) error {
	v.Name = strings.TrimSpace(v.Name)
	v.VIN = NormalizeVIN(v.VIN)
	v.Plate = NormalizePlate(v.Plate)
	v.NextServiceNote = strings.TrimSpace(v.NextServiceNote)
	if err := ValidateSnapshot(v.VIN, v.Mileage); err != nil {
		return err
	}
	if v.NextServiceMileage < 0 {
		return apperror.NewValidation("Пробег следующего ТО не может быть отрицательным").WithDetail("field", "nextServiceMileage")
	}
	if len([]rune(v.NextServiceNote)) > 500 {
		return apperror.NewValidation("Примечание к следующему ТО слишком длинное").WithDetail("field", "nextServiceNote")
	}
	if v.Year < 0 || v.Year > 9999 {
		return apperror.NewValidation("Проверьте год выпуска").WithDetail("field", "year")
	}
	if v.ModelID != nil && v.MakeID == nil {
		return apperror.NewValidation("Для модели укажите марку").WithDetail("field", "makeId")
	}
	if v.TrimID != nil && v.ModelID == nil {
		return apperror.NewValidation("Для комплектации укажите модель").WithDetail("field", "modelId")
	}
	return v.Catalog.Validate(ctx)
}

// NormalizePlate removes printing separators but keeps the original alphabet.
func NormalizePlate(plate string) string {
	return strings.ToUpper(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' || r == '.' {
			return -1
		}
		return r
	}, plate))
}

// ValidateSnapshot is shared by the vehicle and its documents.
func ValidateSnapshot(vin string, mileage int) error {
	if vin != "" && !IsVIN(vin) {
		return apperror.NewValidation("VIN — 17 латинских букв и цифр без I, O и Q").WithDetail("field", "vin")
	}
	if mileage < 0 {
		return apperror.NewValidation("Пробег не может быть отрицательным").WithDetail("field", "mileage")
	}
	return nil
}

// VINLength is the length of a VIN (ISO 3779).
const VINLength = 17

// NormalizeVIN is a VIN as the shop stores and searches it: upper case,
// without spaces and "-".
func NormalizeVIN(vin string) string {
	return strings.ToUpper(strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, vin))
}

// IsVIN reports whether a normalized VIN is well formed: 17 Latin capital
// letters and digits, without I, O and Q, which a VIN never holds.
func IsVIN(vin string) bool {
	return len(vin) == VINLength && IsVINFragment(vin)
}

// IsVINFragment accepts incomplete input before a vehicle is identified.
func IsVINFragment(vin string) bool {
	if len(vin) > VINLength {
		return false
	}
	for _, r := range vin {
		switch {
		case r >= '0' && r <= '9':
		case r >= 'A' && r <= 'Z' && r != 'I' && r != 'O' && r != 'Q':
		default:
			return false
		}
	}
	return true
}
