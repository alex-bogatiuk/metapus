package vehicle_repo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/repair_kind"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/work_order_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/workshop_place"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

func CanDisableService(ctx context.Context) error {
	var active bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
 SELECT EXISTS (SELECT 1 FROM doc_work_orders__automotive a
 JOIN doc_work_orders w ON w.id=a.id
 WHERE w.status NOT IN ('closed','cancelled') AND NOT w.deletion_mark
 AND (a.mileage<>0 OR num_nonnulls(a.vehicle_id,a.repair_kind_id,a.advisor_id,
 a.department_id,a.workshop_id,a.service_bay_id)>0))`).Scan(&active)
	if err != nil {
		return fmt.Errorf("check open service visits: %w", err)
	}
	if active {
		return apperror.NewBusinessRule("AUTO_ACTIVE_VISITS", "Сначала закройте или отмените открытые заказ-наряды автосервиса")
	}
	return nil
}

func CheckWalkInCustomer(ctx context.Context, kind *repair_kind.RepairKind) error {
	if kind.WalkInCustomerID == nil {
		return nil
	}
	var valid bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cat_counterparties WHERE id=$1 AND NOT deletion_mark AND NOT is_folder)`, kind.WalkInCustomerID).Scan(&valid)
	if err != nil {
		return fmt.Errorf("check walk-in customer: %w", err)
	}
	if !valid || !readable(ctx, "counterparty", *kind.WalkInCustomerID) {
		return apperror.NewValidation("Выберите доступного разового клиента").WithDetail("field", "walkInCustomerId")
	}
	return nil
}

func (Reader) CheckReception(ctx context.Context, customer id.ID, visit *work_order_automotive.Reception) error {
	var customerOK, carOK, kindOK, advisorOK bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
 SELECT EXISTS(SELECT 1 FROM cat_counterparties WHERE id=$1 AND NOT deletion_mark AND NOT is_folder),
 EXISTS(SELECT 1 FROM cat_vehicles WHERE id=$2 AND NOT deletion_mark),
 EXISTS(SELECT 1 FROM cat_repair_kinds WHERE id=$3 AND NOT deletion_mark),
 EXISTS(SELECT 1 FROM cat_employees WHERE id=$4 AND NOT deletion_mark)`,
		customer, visit.VehicleID, visit.RepairKindID, visit.AdvisorID).Scan(&customerOK, &carOK, &kindOK, &advisorOK)
	if err != nil {
		return fmt.Errorf("check reception references: %w", err)
	}
	if err := checkChosen(ctx, []chosen{
		{"counterparty", "customerId", "Выберите доступного клиента", &customer, customerOK},
		{"vehicle", "vehicleId", "Выберите доступный автомобиль", visit.VehicleID, carOK},
		{"repair_kind", "repairKindId", "Выберите доступный вид ремонта", visit.RepairKindID, kindOK},
		{"employee", "advisorId", "Выберите доступного мастера-приёмщика", visit.AdvisorID, advisorOK},
	}); err != nil {
		return err
	}
	return Reader{}.CheckPlace(ctx, visit.DepartmentID, visit.WorkshopID, visit.ServiceBayID)
}

// CheckPlace implements workshop_place.Reader; the visit of a work order is
// served in a place of the same kind.
func (Reader) CheckPlace(ctx context.Context, department, workshop, bay *id.ID) error {
	var departmentOK, workshopOK, bayOK bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
 SELECT EXISTS(SELECT 1 FROM cat_departments WHERE id=$1 AND NOT deletion_mark),
 EXISTS(SELECT 1 FROM cat_workshops WHERE id=$2 AND owner_id=$1 AND NOT deletion_mark),
 EXISTS(SELECT 1 FROM cat_service_bays WHERE id=$3 AND owner_id=$2 AND NOT deletion_mark)`,
		department, workshop, bay).Scan(&departmentOK, &workshopOK, &bayOK)
	if err != nil {
		return fmt.Errorf("check the place of a visit: %w", err)
	}
	return checkChosen(ctx, []chosen{
		{"department", "departmentId", "Выберите доступное подразделение", department, departmentOK},
		{"workshop", "workshopId", "Выберите цех указанного подразделения", workshop, workshopOK},
		{"service_bay", "serviceBayId", "Выберите пост указанного цеха", bay, bayOK},
	})
}

// PlaceOf implements workshop_place.Reader.
func (Reader) PlaceOf(ctx context.Context, workOrder id.ID) (workshop_place.Place, error) {
	var place workshop_place.Place
	if !readable(ctx, "work_order", workOrder, "department_id", "workshop_id", "service_bay_id") {
		return place, nil
	}
	return storedPlace(ctx, "doc_work_orders__automotive", workOrder)
}

// StoredPlace implements workshop_place.Reader.
func (Reader) StoredPlace(ctx context.Context, table string, document id.ID) (workshop_place.Place, bool, error) {
	var exists bool
	header, _, _ := strings.Cut(table, "__")
	if err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM `+pgx.Identifier{header}.Sanitize()+` WHERE id=$1)`, document).Scan(&exists); err != nil || !exists {
		return workshop_place.Place{}, false, err
	}
	place, err := storedPlace(ctx, table, document)
	return place, true, err
}

func storedPlace(ctx context.Context, table string, document id.ID) (workshop_place.Place, error) {
	var p workshop_place.Place
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx,
		`SELECT department_id, workshop_id, service_bay_id FROM `+pgx.Identifier{table}.Sanitize()+` WHERE id=$1`, document).
		Scan(&p.DepartmentID, &p.WorkshopID, &p.ServiceBayID)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return p, fmt.Errorf("read the place of a document: %w", err)
	}
	return p, nil
}

type chosen struct {
	key, field, message string
	value               *id.ID
	valid               bool
}

func checkChosen(ctx context.Context, refs []chosen) error {
	for _, ref := range refs {
		if ref.value != nil && (!ref.valid || !readable(ctx, ref.key, *ref.value)) {
			return apperror.NewValidation(ref.message).WithDetail("field", ref.field)
		}
	}
	return nil
}

func (Reader) StoredVisit(ctx context.Context, order id.ID) (*id.ID, int, error) {
	var car *id.ID
	var mileage int
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT vehicle_id,mileage FROM doc_work_orders__automotive WHERE id=$1`, order).Scan(&car, &mileage)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, fmt.Errorf("read previous visit of work order: %w", err)
	}
	return car, mileage, nil
}

func (Reader) Odometer(ctx context.Context, car id.ID) (int, error) {
	if !readable(ctx, "vehicle", car, "mileage") {
		return 0, apperror.NewForbidden("Нет права на чтение пробега автомобиля")
	}
	var mileage int
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT mileage FROM cat_vehicles WHERE id=$1 AND NOT deletion_mark FOR SHARE`, car).Scan(&mileage)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, apperror.NewValidation("Выберите доступный автомобиль").WithDetail("field", "vehicleId")
	}
	if err != nil {
		return 0, fmt.Errorf("read vehicle odometer: %w", err)
	}
	return mileage, nil
}

func (Reader) Issued(ctx context.Context, order id.ID) (*time.Time, error) {
	var at time.Time
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, "SELECT handed_over_at FROM automotive_vehicle_handovers WHERE work_order_id=$1", order).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read vehicle handover: %w", err)
	}
	return &at, nil
}

func (Reader) Record(ctx context.Context, order work_order_automotive.Handover, actor id.ID) (time.Time, error) {
	var at time.Time
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `INSERT INTO automotive_vehicle_handovers
 (work_order_id,order_version,handed_over_by) VALUES($1,$2,$3) RETURNING handed_over_at`, order.OrderID, order.Version, actor).Scan(&at)
	return at, err
}

// Number is unique for live documents. Access to the matched document is
// checked before the caller can see any of its fields.
func (Reader) ByNumber(ctx context.Context, number string) (id.ID, error) {
	var key id.ID
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, "SELECT id FROM doc_work_orders WHERE number=$1 AND number<>'' AND NOT deletion_mark", number).Scan(&key)
	if errors.Is(err, pgx.ErrNoRows) {
		return key, apperror.NewNotFound("Заказ-наряд", number)
	}
	return key, err
}
