// Package appointment keeps a visit booked on the service's bays and
// equipment: who comes, with what car, for which estimate or work order, and
// the norm the booked time is compared with.
//
// A visit is the add-on's extension of the base's resource booking
// (resource_booking): the base locks the resources, checks shifts and
// capacity and keeps the status; the add-on names the client and the car.
package appointment

import (
	"context"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/resource_booking"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// Visit is empty for a booking of the base that is no service visit. A
// visit may be booked with the phone and the model told by the client, before
// the client's and the car's cards exist.
type Visit struct {
	SpecializationID *id.ID          `db:"specialization_id" json:"specializationId,omitempty" meta:"label:Специализация подбора,ref:qualification,readOnly:true,copy:false,option:auto_service"`
	ClientName       string          `db:"client_name" json:"clientName" meta:"label:Имя клиента,option:auto_service" binding:"omitempty,max=200"`
	Phone            string          `db:"phone" json:"phone" meta:"label:Телефон,option:auto_service" binding:"omitempty,max=50"`
	Model            string          `db:"model" json:"model" meta:"label:Марка и модель,option:auto_service" binding:"omitempty,max=200"`
	VehicleID        *id.ID          `db:"vehicle_id" json:"vehicleId,omitempty" meta:"label:Автомобиль,ref:vehicle,option:auto_service"`
	VehicleModelID   *id.ID          `db:"vehicle_model_id" json:"vehicleModelId,omitempty" meta:"label:Модель для подбора,ref:vehicle_model,option:auto_service"`
	RepairRequest    entity.TypedRef `db:"repair_request" json:"repairRequest" meta:"label:Заявка на ремонт,refs:repair_request,copy:false,option:auto_service"`
	AdvisorID        *id.ID          `db:"advisor_id" json:"advisorId,omitempty" meta:"label:Мастер-приёмщик,ref:employee,option:auto_service"`
}

// RepairRequestID returns the linked repair request ID, or nil when unset.
func (v Visit) RepairRequestID() *id.ID {
	if v.RepairRequest.IsZero() {
		return nil
	}
	key := v.RepairRequest.ID
	return &key
}

// Validate trims the visit's texts.
func (v *Visit) Validate(context.Context) error {
	v.ClientName = strings.TrimSpace(v.ClientName)
	v.Phone = strings.TrimSpace(v.Phone)
	v.Model = strings.TrimSpace(v.Model)
	return nil
}

// Empty reports a booking that is no service visit.
func (v Visit) Empty() bool { return v == Visit{} }

// Check requires a visit to say how to reach the client and which car comes:
// the phone and the model, or the car's card, the estimate or the work order
// that know them.
func (v Visit) Check(workOrder *id.ID) error {
	linked := !v.RepairRequest.IsZero() || workOrder != nil
	if !linked && v.VehicleID == nil && !strings.ContainsAny(v.Phone, "0123456789") {
		return apperror.NewValidation("Укажите телефон клиента").WithDetail("field", "phone")
	}
	if !linked && v.VehicleID == nil && v.Model == "" {
		return apperror.NewValidation("Укажите марку и модель автомобиля").WithDetail("field", "model")
	}
	return nil
}

// Active reports a booking that still holds its visit: one estimate or work
// order has one such booking at a time.
func Active(status resource_booking.Status) bool {
	return status == resource_booking.StatusDraft || status == resource_booking.StatusConfirmed || status == resource_booking.StatusInProgress
}
