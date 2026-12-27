// Package maintenance declares the independent rules behind an estimate.
package maintenance

import (
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type Norm struct {
	information.RecordBase
	ItemID  id.ID          `db:"item_id" json:"itemId" meta:"label:Работа,ref:item" register:"dimension"`
	ModelID id.ID          `db:"model_id" json:"modelId" meta:"label:Модель,ref:vehicle_model" register:"dimension"`
	TrimID  id.ID          `db:"trim_id" json:"trimId" meta:"label:Комплектация,ref:vehicle_trim" register:"dimension,optional"`
	Hours   types.Quantity `db:"hours" json:"hours" meta:"label:Норма (ч)" register:"resource"`
}

type Tariff struct {
	information.RecordBase
	OrganizationID id.ID            `db:"organization_id" json:"organizationId" meta:"label:Организация,ref:organization" register:"dimension"`
	WorkClassID    id.ID            `db:"work_class_id" json:"workClassId" meta:"label:Класс работ,ref:work_class" register:"dimension"`
	CurrencyID     id.ID            `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" register:"dimension"`
	RepairKindID   id.ID            `db:"repair_kind_id" json:"repairKindId" meta:"label:Вид ремонта,ref:repair_kind" register:"dimension,optional"`
	WorkshopID     id.ID            `db:"workshop_id" json:"workshopId" meta:"label:Цех,ref:workshop" register:"dimension,optional"`
	PriceTypeID    id.ID            `db:"price_type_id" json:"priceTypeId" meta:"label:Вид цен,ref:price_type" register:"dimension,optional"`
	Rate           types.MinorUnits `db:"rate" json:"rate" meta:"label:Тариф за час" register:"resource,currency=currency_id"`
}

type Component struct {
	information.RecordBase
	Source   entity.TypedRef `db:"source" json:"source" meta:"label:Причина / пакет ТО / работа,refs:repair_reason|work_package|item" register:"dimension"`
	ItemID   id.ID           `db:"item_id" json:"itemId" meta:"label:Работа или деталь,ref:item" register:"dimension"`
	ModelID  id.ID           `db:"model_id" json:"modelId" meta:"label:Модель,ref:vehicle_model" register:"dimension,optional"`
	TrimID   id.ID           `db:"trim_id" json:"trimId" meta:"label:Комплектация,ref:vehicle_trim" register:"dimension,optional"`
	Quantity types.Quantity  `db:"quantity" json:"quantity" meta:"label:Количество" register:"resource"`
}

var (
	Norms      = information.New[Norm](information.Definition{Key: "work_norms", Label: "Нормы времени работ", Table: "reg_work_norms", Periodicity: information.NonPeriodic, Mode: information.Independent, Editable: true})
	Tariffs    = information.New[Tariff](information.Definition{Key: "work_tariffs", Label: "Тарифы нормо-часа", Table: "reg_work_tariffs", Periodicity: information.Day, Mode: information.Independent, Editable: true})
	Components = information.New[Component](information.Definition{Key: "maintenance_components", Label: "Состав ТО и сопутствующие позиции", Table: "reg_maintenance_components", Periodicity: information.NonPeriodic, Mode: information.Independent, Editable: true})
)
