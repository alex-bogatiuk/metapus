// Package vehicle_inspection records the state a car is taken into the
// workshop in: its equipment, damages, mileage and fuel, and what else the
// inspection has found. Posting the act signs it.
package vehicle_inspection

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/choice"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

var Definition = entity.Definition{
	Key: "vehicle_inspection", Name: "VehicleInspection", Route: "vehicle-inspection", Table: "doc_vehicle_inspections",
	Kind: entity.DocumentKind, Number: entity.NumberRule{Prefix: "АО"},
	RLSDimensions: map[string]string{"organization": "organization_id"},
	Parts:         []entity.Part{{Key: "equipment", Field: "equipment"}, {Key: "damages", Field: "damages"}, {Key: "findings", Field: "findings"}},
}

// Fuel is the level of the tank or of the battery by the gauge.
type Fuel string

var FuelLevels = choice.List[Fuel]{
	{Value: "reserve", Label: "Резерв"}, {Value: "quarter", Label: "1/4 (25 %)"}, {Value: "half", Label: "1/2 (50 %)"}, {Value: "three_quarters", Label: "3/4 (75 %)"}, {Value: "full", Label: "Полный"},
}

// Presence is what the inspection says of a piece of equipment.
type Presence string

const (
	Present Presence = "present"
	Absent  Presence = "absent"
	Broken  Presence = "broken"
)

var Presences = choice.List[Presence]{{Value: Present, Label: "Есть"}, {Value: Absent, Label: "Нет"}, {Value: Broken, Label: "Неисправно"}}

type DamageKind string

var DamageKinds = choice.List[DamageKind]{
	{Value: "scratch", Label: "Царапина"}, {Value: "dent", Label: "Вмятина"}, {Value: "chip", Label: "Скол"}, {Value: "crack", Label: "Трещина"}, {Value: "paint", Label: "Повреждение краски"},
	{Value: "rust", Label: "Коррозия"}, {Value: "missing", Label: "Деталь отсутствует"}, {Value: "other", Label: "Другое"},
}

type VehicleInspection struct {
	entity.Document
	Basis          entity.TypedRef `db:"basis" json:"basis" meta:"label:Основание,refs:repair_request|work_order,copy:false"`
	OrganizationID *id.ID          `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	VehicleID      *id.ID          `db:"vehicle_id" json:"vehicleId,omitempty" meta:"label:Автомобиль,ref:vehicle"`
	CustomerID     *id.ID          `db:"customer_id" json:"customerId,omitempty" meta:"label:Клиент,ref:counterparty"`
	ClientName     string          `db:"client_name" json:"clientName" meta:"label:Автомобиль передал,copy:false"`
	AdvisorID      *id.ID          `db:"advisor_id" json:"advisorId,omitempty" meta:"label:Осмотр провёл,ref:employee"`
	Mileage        int             `db:"mileage" json:"mileage" meta:"label:Пробег (км),copy:false"`
	FuelLevel      Fuel            `db:"fuel_level" json:"fuelLevel" meta:"label:Топливо или заряд,copy:false"`
	Revision       int             `db:"revision" json:"revision" meta:"label:Редакция,readOnly:true,copy:false"`
	Equipment      []Equipment     `db:"-" json:"equipment" meta:"label:Комплектность"`
	Damages        []Damage        `db:"-" json:"damages" meta:"label:Повреждения"`
	Findings       []Finding       `db:"-" json:"findings" meta:"label:Выявлено при осмотре,copy:false"`
}

type Equipment struct {
	LineID      id.ID    `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo      int      `db:"line_no" json:"lineNo" meta:"label:№"`
	EquipmentID id.ID    `db:"equipment_id" json:"equipmentId" meta:"label:Предмет,ref:vehicle_equipment" binding:"required"`
	Presence    Presence `db:"presence" json:"presence" meta:"label:Наличие,default:present"`
	Comment     string   `db:"comment" json:"comment" meta:"label:Примечание"`
}

type Damage struct {
	LineID      id.ID      `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo      int        `db:"line_no" json:"lineNo" meta:"label:№"`
	Zone        Zone       `db:"zone" json:"zone" meta:"label:Место" binding:"required"`
	Kind        DamageKind `db:"kind" json:"kind" meta:"label:Повреждение" binding:"required"`
	Description string     `db:"description" json:"description" meta:"label:Описание"`
}

// Finding is work the client has not asked for. The repair request takes it
// over as a reason of its own, for the client to decide on.
type Finding struct {
	LineID      id.ID  `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo      int    `db:"line_no" json:"lineNo" meta:"label:№"`
	ReasonID    *id.ID `db:"reason_id" json:"reasonId,omitempty" meta:"label:Типовая причина,ref:repair_reason"`
	Description string `db:"description" json:"description" meta:"label:Что выявлено"`
}

func (VehicleInspection) EntityDefinition() entity.Definition { return Definition }
func (*VehicleInspection) GetDocumentType() string            { return Definition.Name }
func (v *VehicleInspection) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(v.OrganizationID)
}

func (v *VehicleInspection) Validate(ctx context.Context) error {
	if err := v.Document.Validate(ctx); err != nil {
		return err
	}
	v.ClientName = strings.TrimSpace(v.ClientName)
	if v.Mileage < 0 || v.Mileage > math.MaxInt32 {
		return apperror.NewValidation("Проверьте пробег").WithDetail("field", "mileage")
	}
	if v.FuelLevel != "" && !FuelLevels.Has(v.FuelLevel) {
		return apperror.NewValidation("Выберите уровень топлива или заряда").WithDetail("field", "fuelLevel")
	}
	seen := make(map[id.ID]bool, len(v.Equipment))
	for i := range v.Equipment {
		line := &v.Equipment[i]
		if line.Presence == "" {
			line.Presence = Present
		}
		if !Presences.Has(line.Presence) {
			return apperror.NewValidation(fmt.Sprintf("Комплектность, строка %d. Выберите наличие", i+1))
		}
		if seen[line.EquipmentID] {
			return apperror.NewValidation(fmt.Sprintf("Комплектность, строка %d. Предмет уже указан", i+1))
		}
		seen[line.EquipmentID] = true
	}
	for i, line := range v.Damages {
		if _, ok := CarScheme.Find(line.Zone); !ok || !DamageKinds.Has(line.Kind) {
			return apperror.NewValidation(fmt.Sprintf("Повреждения, строка %d. Выберите место и вид повреждения", i+1))
		}
	}
	for i := range v.Findings {
		line := &v.Findings[i]
		line.Description = strings.TrimSpace(line.Description)
		if line.Description == "" && line.ReasonID == nil {
			return apperror.NewValidation(fmt.Sprintf("Выявлено при осмотре, строка %d. Опишите неисправность или выберите причину", i+1))
		}
	}
	return nil
}

// CanPost checks what the client puts a signature under.
func (v *VehicleInspection) CanPost(ctx context.Context) error {
	if err := v.Document.CanPost(ctx); err != nil {
		return err
	}
	for _, missing := range []struct {
		field, message string
		is             bool
	}{
		{"vehicleId", "Укажите автомобиль", v.VehicleID == nil},
		{"clientName", "Укажите, кто передал автомобиль", v.ClientName == ""},
		{"advisorId", "Укажите, кто провёл осмотр", v.AdvisorID == nil},
		{"fuelLevel", "Укажите уровень топлива или заряда", v.FuelLevel == ""},
		{"mileage", "Укажите пробег. Если одометр не читается, напишите об этом в комментарии", v.Mileage == 0 && strings.TrimSpace(v.Description) == ""},
	} {
		if missing.is {
			return apperror.NewValidation(missing.message).WithDetail("field", missing.field)
		}
	}
	return nil
}
