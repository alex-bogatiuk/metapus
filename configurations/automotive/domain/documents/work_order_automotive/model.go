// Package work_order_automotive records the vehicle and place of a service visit.
package work_order_automotive

import (
	"context"
	"math"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

// Reception may be empty for an ordinary work order of the base. An express
// visit can be recorded without a vehicle dossier, booking or VIN.
type Reception struct {
	RepairRequest entity.TypedRef `db:"repair_request" json:"repairRequest" meta:"label:Заявка на ремонт,refs:repair_request,readOnly:true,copy:false,option:auto_service"`
	PromisedAt    *time.Time      `db:"promised_at" json:"promisedAt,omitempty" meta:"label:Срок готовности,copy:false,option:auto_service"`
	VehicleID     *id.ID          `db:"vehicle_id" json:"vehicleId,omitempty" meta:"label:Автомобиль,ref:vehicle,option:auto_service"`
	Mileage       int             `db:"mileage" json:"mileage" meta:"label:Пробег при заезде (км),copy:false,option:auto_service"`
	RepairKindID  *id.ID          `db:"repair_kind_id" json:"repairKindId,omitempty" meta:"label:Вид ремонта,ref:repair_kind,option:auto_service"`
	AdvisorID     *id.ID          `db:"advisor_id" json:"advisorId,omitempty" meta:"label:Мастер-приёмщик,ref:employee,copy:false,option:auto_service"`
	DepartmentID  *id.ID          `db:"department_id" json:"departmentId,omitempty" meta:"label:Подразделение,ref:department,copy:false,option:auto_service"`
	WorkshopID    *id.ID          `db:"workshop_id" json:"workshopId,omitempty" meta:"label:Цех,ref:workshop,ownedBy:departmentId,copy:false,option:auto_service"`
	ServiceBayID  *id.ID          `db:"service_bay_id" json:"serviceBayId,omitempty" meta:"label:Пост,ref:service_bay,ownedBy:workshopId,copy:false,option:auto_service"`
}

func (r *Reception) Validate(context.Context) error {
	if r.Mileage < 0 || r.Mileage > math.MaxInt32 {
		return apperror.NewValidation("Проверьте пробег при заезде").WithDetail("field", "mileage")
	}
	return CheckPlaceChain(r.DepartmentID, r.WorkshopID, r.ServiceBayID)
}

// CheckPlaceChain requires the department of a workshop and the workshop of a bay.
func CheckPlaceChain(department, workshop, bay *id.ID) error {
	if workshop != nil && department == nil {
		return apperror.NewValidation("Для цеха укажите подразделение").WithDetail("field", "departmentId")
	}
	if bay != nil && workshop == nil {
		return apperror.NewValidation("Для поста укажите цех").WithDetail("field", "workshopId")
	}
	return nil
}

type Reader interface {
	CheckReception(ctx context.Context, customer id.ID, visit *Reception) error
	StoredVisit(ctx context.Context, order id.ID) (car *id.ID, mileage int, err error)
	Odometer(ctx context.Context, car id.ID) (int, error)
}

func BeforeWrite(s Reader, hold func(context.Context) (bool, error)) func(context.Context, *work_order.WorkOrder, *Reception) error {
	return func(ctx context.Context, doc *work_order.WorkOrder, r *Reception) error {
		if *r == (Reception{}) {
			return nil
		}
		on, err := hold(ctx)
		if err != nil {
			return err
		}
		if !on {
			if doc.Status == work_order_state.Cancelled || doc.Status == work_order_state.Closed {
				return nil
			}
			return apperror.NewValidation("Чтобы оформить или возобновить приёмку, включите автосервис")
		}
		if err = s.CheckReception(ctx, doc.CustomerID, r); err != nil {
			return err
		}
		previous, mileage, err := s.StoredVisit(ctx, doc.ID)
		if err != nil {
			return err
		}
		if sameVehicle(previous, r.VehicleID) {
			return nil
		}
		// An omitted extension field survives an edit. On a vehicle change,
		// keep an explicit new reading but never transfer the old one.
		if r.Mileage != 0 && r.Mileage != mileage {
			return nil
		}
		if policy := security.GetFieldPolicy(ctx, work_order.Definition.Key, "write"); policy != nil && !policy.IsFieldAllowed("mileage") {
			return apperror.NewForbidden("Нет права на заполнение пробега автомобиля")
		}
		r.Mileage = 0
		if r.VehicleID != nil {
			r.Mileage, err = s.Odometer(ctx, *r.VehicleID)
		}
		return err
	}
}

func sameVehicle(a, b *id.ID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
