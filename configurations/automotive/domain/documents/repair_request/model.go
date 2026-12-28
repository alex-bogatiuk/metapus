// Package repair_request keeps the estimate of a repair: what the client asked
// for, what the workshop offers and what the client answered to each work.
package repair_request

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/choice"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

var Definition = entity.Definition{
	Key: "repair_request", Name: "RepairRequest", Route: "repair-request", Table: "doc_repair_requests",
	Kind: entity.DocumentKind, Number: entity.NumberRule{Prefix: "ЗР"},
	RLSDimensions: map[string]string{"organization": "organization_id"},
	Parts:         []entity.Part{{Key: "reasons", Field: "reasons"}, {Key: "lines", Field: "lines"}},
}

// Decision is the client's answer to a line of the estimate.
type Decision string

const (
	Pending  Decision = "pending"
	Agreed   Decision = "agreed"
	Declined Decision = "declined"
	// Deferred work leaves the offer and becomes a recommendation for the car.
	Deferred Decision = "deferred"
)

// Source tells who has suggested the work.
type Source string

const (
	FromClient         Source = "client"
	FromInspection     Source = "inspection"
	FromDiagnostics    Source = "diagnostics"
	FromRecommendation Source = "recommendation"
)

var (
	Decisions   = choice.List[Decision]{{Value: Pending, Label: "Ожидает решения"}, {Value: Agreed, Label: "Согласовано"}, {Value: Declined, Label: "Отказ"}, {Value: Deferred, Label: "Отложено"}}
	SourceNames = choice.List[Source]{{Value: FromClient, Label: "Клиент"}, {Value: FromInspection, Label: "Осмотр"}, {Value: FromDiagnostics, Label: "Диагностика"}, {Value: FromRecommendation, Label: "Рекомендация"}}
)

type RepairRequest struct {
	entity.Document
	// Basis is the act of the inspection the request was made by, or the work
	// order taken without a request: agreed work then goes into that order.
	Basis      entity.TypedRef `db:"basis" json:"basis" meta:"label:Основание,refs:work_order|vehicle_inspection,copy:false"`
	ClientName string          `db:"client_name" json:"clientName" meta:"label:Имя клиента" binding:"required"`
	Phone      string          `db:"phone" json:"phone" meta:"label:Телефон" binding:"required"`
	Model      string          `db:"model" json:"model" meta:"label:Марка и модель" binding:"required"`
	// VehicleID names the car of a regular client before it arrives.
	VehicleID      *id.ID     `db:"vehicle_id" json:"vehicleId,omitempty" meta:"label:Автомобиль,ref:vehicle"`
	ModelID        *id.ID     `db:"vehicle_model_id" json:"vehicleModelId,omitempty" meta:"label:Модель для подбора,ref:vehicle_model"`
	TrimID         *id.ID     `db:"trim_id" json:"trimId,omitempty" meta:"label:Комплектация,ref:vehicle_trim,ownedBy:vehicleModelId"`
	RepairKindID   *id.ID     `db:"repair_kind_id" json:"repairKindId,omitempty" meta:"label:Вид ремонта,ref:repair_kind"`
	DepartmentID   *id.ID     `db:"department_id" json:"departmentId,omitempty" meta:"label:Подразделение,ref:department"`
	WorkshopID     *id.ID     `db:"workshop_id" json:"workshopId,omitempty" meta:"label:Цех,ref:workshop,ownedBy:departmentId"`
	VIN            string     `db:"vin" json:"vin" meta:"label:VIN или его часть"`
	AdvisorID      *id.ID     `db:"advisor_id" json:"advisorId,omitempty" meta:"label:Мастер-приёмщик,ref:employee"`
	PlannedAt      *time.Time `db:"planned_at" json:"plannedAt,omitempty" meta:"label:Ожидаемый заезд,copy:false"`
	DueAt          *time.Time `db:"due_at" json:"dueAt,omitempty" meta:"label:Обещанный срок готовности,copy:false"`
	OrganizationID *id.ID     `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	WarehouseID    *id.ID     `db:"warehouse_id" json:"warehouseId,omitempty" meta:"label:Склад деталей,ref:warehouse"`
	CurrencyID     id.ID      `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency"`
	PriceTypeID    *id.ID     `db:"price_type_id" json:"priceTypeId,omitempty" meta:"label:Вид цен,ref:price_type"`
	VATMode        vat.Mode   `db:"vat_mode" json:"vatMode" meta:"label:НДС"`
	// EstimateVersion grows with every change of the work, its prices or its
	// reasons, so a printed offer names the terms the client has seen.
	EstimateVersion int              `db:"estimate_version" json:"estimateVersion" meta:"label:Версия сметы,readOnly:true,copy:false"`
	TotalAmount     types.MinorUnits `db:"total_amount" json:"totalAmount" meta:"label:Сумма предложения,readOnly:true"`
	AgreedAmount    types.MinorUnits `db:"agreed_amount" json:"agreedAmount" meta:"label:Согласовано,readOnly:true,copy:false"`
	Reasons         []Reason         `db:"-" json:"reasons" meta:"label:Причины обращения"`
	Lines           []Line           `db:"-" json:"lines" meta:"label:Работы и детали"`
}

type Reason struct {
	LineID     id.ID  `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo     int    `db:"line_no" json:"lineNo" meta:"label:№"`
	ReasonCode int    `db:"reason_code" json:"reasonCode" meta:"label:Код причины,total:false"`
	ReasonID   *id.ID `db:"reason_id" json:"reasonId,omitempty" meta:"label:Типовая причина,ref:repair_reason"`
	Complaint  string `db:"complaint" json:"complaint" meta:"label:Описание"`
	Source     Source `db:"source" json:"source" meta:"label:Источник,default:client"`
	// RecommendationID is the recommendation for the car the reason was taken
	// from, one found by the inspection of this visit too.
	RecommendationID *id.ID `db:"recommendation_id" json:"recommendationId,omitempty" meta:"label:Рекомендация,type:id,copy:false"`
}

type Line struct {
	LineID     id.ID    `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo     int      `db:"line_no" json:"lineNo" meta:"label:№"`
	ReasonCode int      `db:"reason_code" json:"reasonCode" meta:"label:Код причины,total:false"`
	ItemID     id.ID    `db:"item_id" json:"itemId" meta:"label:Работа или деталь,ref:item" binding:"required"`
	Decision   Decision `db:"decision" json:"decision" meta:"label:Решение клиента,copy:false,default:pending,clearOn:itemId|quantity|price|coefficient|tariffChoice|packageId|reasonCode"`
	// RefusalReasonID is why the client has declined the line.
	RefusalReasonID *id.ID           `db:"refusal_reason_id" json:"refusalReasonId,omitempty" meta:"label:Причина отказа,ref:refusal_reason,copy:false,clearOn:decision"`
	Quantity        types.Quantity   `db:"quantity" json:"quantity" meta:"label:Количество,default:1"`
	Unit            string           `db:"unit" json:"unit" meta:"label:Ед.,readOnly:true,copy:false"`
	Price           types.MinorUnits `db:"price" json:"price" meta:"label:Цена,clearOn:itemId,total:false"`
	Amount          types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма,calc:quantity*price"`
	VATRateID       *id.ID           `db:"vat_rate_id" json:"vatRateId,omitempty" meta:"label:Ставка НДС,ref:vat_rate,clearOn:itemId"`
	VATAmount       types.MinorUnits `db:"vat_amount" json:"vatAmount" meta:"label:Сумма НДС,readOnly:true"`
	Total           types.MinorUnits `db:"total" json:"total" meta:"label:Всего,readOnly:true"`
	ItemKind        item.Kind        `db:"item_kind" json:"itemKind" meta:"label:Вид,readOnly:true,copy:false"`
	PackageID       *id.ID           `db:"package_id" json:"packageId,omitempty" meta:"label:Пакет ТО,ref:work_package,clearOn:itemId,copy:false"`
	WorkClassID     *id.ID           `db:"work_class_id" json:"workClassId,omitempty" meta:"label:Класс работ,ref:work_class,readOnly:true,copy:false"`
	NormSource      string           `db:"norm_source" json:"normSource" meta:"label:Источник нормы,readOnly:true,copy:false"`
	Tariff          types.MinorUnits `db:"tariff" json:"tariff" meta:"label:Тариф за час,readOnly:true,total:false,copy:false"`
	TariffChoice    string           `db:"tariff_choice" json:"tariffChoice" meta:"label:Основание тарифа,clearOn:itemId,copy:false"`
	Coefficient     types.Quantity   `db:"coefficient" json:"coefficient" meta:"label:Коэффициент,default:1,total:false,clearOn:itemId"`
	TimeNorm        types.Quantity   `db:"time_norm" json:"timeNorm" meta:"label:Норма (ч),readOnly:true,total:false,copy:false"`
	DecidedAt       *time.Time       `db:"decided_at" json:"decidedAt,omitempty" meta:"label:Дата решения,readOnly:true,copy:false"`
	// RecommendationID is the recommendation the line carries out.
	RecommendationID *id.ID `db:"recommendation_id" json:"recommendationId,omitempty" meta:"label:Рекомендация,type:id,copy:false,clearOn:itemId"`
}

func (RepairRequest) EntityDefinition() entity.Definition { return Definition }
func (*RepairRequest) GetDocumentType() string            { return Definition.Name }
func (r *RepairRequest) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(r.OrganizationID)
}

func (v *Reason) normalize() {
	v.Complaint = strings.TrimSpace(v.Complaint)
	if v.Source == "" {
		v.Source = FromClient
	}
	if v.RecommendationID != nil && v.Source == FromClient {
		v.Source = FromRecommendation
	}
}

// A code belongs to a reason, independently of its position in the grid.
// Never recycle a removed reason's code in the same edit.
func (r *RepairRequest) AssignReasons(old *RepairRequest) error {
	for i := range r.Reasons {
		r.Reasons[i].normalize()
	}
	used := make(map[int]id.ID, len(r.Reasons))
	previous := map[id.ID]int{}
	if old != nil {
		for _, v := range old.Reasons {
			used[v.ReasonCode] = v.LineID
			previous[v.LineID] = v.ReasonCode
		}
	}
	for i := range r.Reasons {
		v := &r.Reasons[i]
		if code, ok := previous[v.LineID]; ok {
			if v.ReasonCode != 0 && v.ReasonCode != code {
				return apperror.NewValidation("Код сохранённой причины менять нельзя")
			}
			v.ReasonCode = code
		}
		if k, ok := used[v.ReasonCode]; ok && k != v.LineID {
			return apperror.NewValidation("Код причины уже занят")
		}
		if v.ReasonCode != 0 {
			used[v.ReasonCode] = v.LineID
		}
	}
	next := 1
	for i := range r.Reasons {
		v := &r.Reasons[i]
		if v.ReasonCode == 0 {
			for {
				if _, exists := used[next]; !exists {
					break
				}
				next++
			}
			v.ReasonCode = next
			next++
		}
	}
	if len(r.Reasons) == 1 {
		for i := range r.Lines {
			if r.Lines[i].ReasonCode == 0 {
				r.Lines[i].ReasonCode = r.Reasons[0].ReasonCode
			}
		}
	}
	return nil
}

func (r *RepairRequest) Validate(ctx context.Context) error {
	if err := r.Document.Validate(ctx); err != nil {
		return err
	}
	r.ClientName = strings.TrimSpace(r.ClientName)
	r.Phone = strings.TrimSpace(r.Phone)
	r.Model = strings.TrimSpace(r.Model)
	if r.ClientName == "" || r.Model == "" || !strings.ContainsAny(r.Phone, "0123456789") {
		return apperror.NewValidation("Укажите имя клиента, телефон и модель автомобиля")
	}
	r.VIN = vehicle.NormalizeVIN(r.VIN)
	if !vehicle.IsVINFragment(r.VIN) {
		return apperror.NewValidation("Укажите до 17 знаков VIN без I, O и Q").WithDetail("field", "vin")
	}
	if r.PlannedAt != nil && r.DueAt != nil && r.DueAt.Before(*r.PlannedAt) {
		return apperror.NewValidation("Срок готовности раньше заезда").WithDetail("field", "dueAt")
	}
	codes := map[int]bool{}
	for i := range r.Reasons {
		v := &r.Reasons[i]
		v.normalize()
		if v.Complaint == "" && v.ReasonID == nil {
			return apperror.NewValidation("Выберите причину или опишите её")
		}
		if !SourceNames.Has(v.Source) {
			return apperror.NewValidation("Выберите источник причины")
		}
		if v.ReasonCode < 1 || v.ReasonCode > math.MaxInt32 || codes[v.ReasonCode] {
			return apperror.NewValidation("Укажите разные положительные коды причин")
		}
		codes[v.ReasonCode] = true
	}
	for i := range r.Lines {
		l := &r.Lines[i]
		if !codes[l.ReasonCode] {
			return apperror.NewValidation(fmt.Sprintf("Строка %d. Укажите код из причин обращения", i+1))
		}
		if !l.Quantity.IsPositive() || l.Price < 0 || l.Amount < 0 || l.Decision == Agreed && l.Price == 0 {
			return apperror.NewValidation(fmt.Sprintf("Строка %d. Проверьте количество и цену. Для согласования нужна цена", i+1))
		}
		if l.Decision != "" && !Decisions.Has(l.Decision) {
			return apperror.NewValidation(fmt.Sprintf("Строка %d. Выберите решение клиента", i+1))
		}
		if l.Decision != Declined {
			l.RefusalReasonID = nil
		} else if l.RefusalReasonID == nil {
			return apperror.NewValidation(fmt.Sprintf("Строка %d. Укажите причину отказа. Если клиент вернётся к работе позже, выберите «Отложено»", i+1)).WithDetail("field", "refusalReasonId")
		}
	}
	return nil
}
