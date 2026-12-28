// Package appointment_repo reads the service visits booked on the bays and
// the equipment of the car service: the add-on's extension of the base's
// bookings and resources, joined with the base's tables by ID.
package appointment_repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/appointment"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/workshop_place"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/resource"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/resource_booking"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// _maxVisits bounds the visits of one day list.
const _maxVisits = 500

// Resource is a bay or a piece of equipment the service books.
type Resource struct {
	ID   id.ID
	Kind resource.Kind
	workshop_place.Place
}

// Resources are the active bays and equipment (resources of the kinds
// workplace and equipment), of the department and the workshop when given.
func Resources(ctx context.Context, department, workshop *id.ID) ([]Resource, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
 SELECT r.id, r.kind, a.department_id, a.workshop_id, a.service_bay_id
 FROM cat_resources r LEFT JOIN cat_resources__automotive a ON a.id = r.id
 WHERE NOT r.deletion_mark AND NOT r.is_folder AND r.active AND r.kind IN ('workplace', 'equipment')
 AND ($1::uuid IS NULL OR a.department_id = $1) AND ($2::uuid IS NULL OR a.workshop_id = $2)
 ORDER BY r.kind DESC, r.name, r.id`, department, workshop)
	if err != nil {
		return nil, fmt.Errorf("service resources: %w", err)
	}
	defer rows.Close()
	out := make([]Resource, 0, 16)
	for rows.Next() {
		var r Resource
		if err := rows.Scan(&r.ID, &r.Kind, &r.DepartmentID, &r.WorkshopID, &r.ServiceBayID); err != nil {
			return nil, fmt.Errorf("scan service resource: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Places are the places of the resources that have one.
func Places(ctx context.Context, resources []id.ID) (map[id.ID]workshop_place.Place, error) {
	out := make(map[id.ID]workshop_place.Place, len(resources))
	if len(resources) == 0 {
		return out, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
 SELECT id, department_id, workshop_id, service_bay_id FROM cat_resources__automotive
 WHERE id = ANY($1) AND department_id IS NOT NULL`, resources)
	if err != nil {
		return nil, fmt.Errorf("resource places: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key id.ID
		var p workshop_place.Place
		if err := rows.Scan(&key, &p.DepartmentID, &p.WorkshopID, &p.ServiceBayID); err != nil {
			return nil, fmt.Errorf("scan resource place: %w", err)
		}
		out[key] = p
	}
	return out, rows.Err()
}

// BayTaken names another bay resource of the bay. The caller holds the lock of
// the bay (LockKey).
func BayTaken(ctx context.Context, bay, exclude id.ID) (string, bool, error) {
	var name string
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
 SELECT r.name FROM cat_resources__automotive a JOIN cat_resources r ON r.id = a.id
 WHERE a.service_bay_id = $1 AND r.id <> $2 AND r.kind = 'workplace' AND NOT r.deletion_mark
 ORDER BY r.name LIMIT 1`, bay, exclude).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("bay resource: %w", err)
	}
	return name, true, nil
}

// LockKey serializes, till the end of the transaction, the writes that check
// the same object: a bay, an estimate or a work order and its visits.
func LockKey(ctx context.Context, object id.ID) error {
	_, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx,
		`SELECT pg_advisory_xact_lock(hashtextextended('automotive_visit:' || $1::text, 0))`, object)
	if err != nil {
		return fmt.Errorf("lock visit object: %w", err)
	}
	return nil
}

// Link is what a visit is booked for.
type Link int

const (
	// LinkRequest is the visit's estimate.
	LinkRequest Link = iota + 1
	// LinkWorkOrder is the booking's work order.
	LinkWorkOrder
)

// ActiveVisit names another booking that holds the estimate or the work order
// (appointment.Active). The caller holds the lock of the object (LockKey).
func ActiveVisit(ctx context.Context, link Link, object, exclude id.ID) (string, bool, error) {
	query := `SELECT b.number FROM doc_resource_bookings b JOIN doc_resource_bookings__automotive a ON a.id = b.id
 WHERE a.repair_request_id = $1 AND b.id <> $2 AND NOT b.deletion_mark AND b.status IN ('draft', 'confirmed', 'in_progress')
 ORDER BY b.number LIMIT 1`
	if link == LinkWorkOrder {
		query = `SELECT b.number FROM doc_resource_bookings b
 WHERE b.work_order_id = $1 AND b.id <> $2 AND NOT b.deletion_mark AND b.status IN ('draft', 'confirmed', 'in_progress')
 ORDER BY b.number LIMIT 1`
	}
	var number string
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, query, object, exclude).Scan(&number)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("active visit: %w", err)
	}
	return number, true, nil
}

// RequestBooked names a booking, of any status, made for the estimate.
func RequestBooked(ctx context.Context, request id.ID) (string, bool, error) {
	var number string
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
 SELECT b.number FROM doc_resource_bookings b JOIN doc_resource_bookings__automotive a ON a.id = b.id
 WHERE a.repair_request_id = $1 ORDER BY b.number LIMIT 1`, request).Scan(&number)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("request booking: %w", err)
	}
	return number, true, nil
}

// Line is a resource and the time a visit holds it.
type Line struct {
	LineID, ResourceID id.ID
	StartsAt, EndsAt   time.Time
	Units              int
}

// Visit is a booking with lines on the listed resources and its visit.
type Visit struct {
	BookingID      id.ID
	Number         string
	Version        int
	Posted         bool
	Status         resource_booking.Status
	StartsAt       time.Time
	EndsAt         time.Time
	Subject        string
	CancelReason   string
	OrganizationID id.ID
	CustomerID     *id.ID
	WorkOrderID    *id.ID
	appointment.Visit
	Lines []Line
}

// Visits are the bookings, of every status, that hold one of the resources
// within [from, to), in the order of their start.
func Visits(ctx context.Context, resources []id.ID, from, to time.Time) ([]Visit, error) {
	if len(resources) == 0 {
		return []Visit{}, nil
	}
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `
 SELECT b.id, b.number, b.version, b.posted, b.status, b.starts_at, b.ends_at, b.subject, b.cancel_reason,
 b.organization_id, b.customer_id, b.work_order_id,
 COALESCE(a.client_name, ''), COALESCE(a.phone, ''), COALESCE(a.model, ''), a.vehicle_id, a.vehicle_model_id, COALESCE(a.repair_request_type, ''), a.repair_request_id, a.advisor_id
 FROM doc_resource_bookings b LEFT JOIN doc_resource_bookings__automotive a ON a.id = b.id
 WHERE NOT b.deletion_mark AND EXISTS (SELECT 1 FROM doc_resource_bookings__allocations l
 WHERE l.document_id = b.id AND l.resource_id = ANY($1) AND l.starts_at < $3 AND l.ends_at > $2)
 ORDER BY b.starts_at, b.number, b.id LIMIT $4`, resources, from, to, _maxVisits)
	if err != nil {
		return nil, fmt.Errorf("visits: %w", err)
	}
	defer rows.Close()
	visits := make([]Visit, 0, 32)
	index := map[id.ID]int{}
	for rows.Next() {
		var v Visit
		var reqType string
		var reqID *id.ID
		if err := rows.Scan(&v.BookingID, &v.Number, &v.Version, &v.Posted, &v.Status, &v.StartsAt, &v.EndsAt, &v.Subject, &v.CancelReason,
			&v.OrganizationID, &v.CustomerID, &v.WorkOrderID,
			&v.ClientName, &v.Phone, &v.Model, &v.VehicleID, &v.VehicleModelID, &reqType, &reqID, &v.AdvisorID); err != nil {
			return nil, fmt.Errorf("scan visit: %w", err)
		}
		if reqType != "" && reqID != nil {
			v.RepairRequest = entity.NewTypedRef(reqType, *reqID)
		}
		index[v.BookingID] = len(visits)
		visits = append(visits, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("visits: %w", err)
	}
	if len(visits) == 0 {
		return visits, nil
	}
	ids := make([]id.ID, len(visits))
	for i, v := range visits {
		ids[i] = v.BookingID
	}
	lines, err := q.Query(ctx, `SELECT document_id, line_id, resource_id, starts_at, ends_at, units
 FROM doc_resource_bookings__allocations WHERE document_id = ANY($1) ORDER BY document_id, line_no`, ids)
	if err != nil {
		return nil, fmt.Errorf("visit lines: %w", err)
	}
	defer lines.Close()
	for lines.Next() {
		var doc id.ID
		var l Line
		if err := lines.Scan(&doc, &l.LineID, &l.ResourceID, &l.StartsAt, &l.EndsAt, &l.Units); err != nil {
			return nil, fmt.Errorf("scan visit line: %w", err)
		}
		v := &visits[index[doc]]
		v.Lines = append(v.Lines, l)
	}
	return visits, lines.Err()
}

// Norms are the works of the work orders and of the estimates; an estimate
// leaves out what the client has declined or deferred.
func Norms(ctx context.Context, orders, requests []id.ID) (map[id.ID][]appointment.NormLine, error) {
	out := make(map[id.ID][]appointment.NormLine, len(orders)+len(requests))
	if len(orders)+len(requests) == 0 {
		return out, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
 SELECT document_id, time_norm, quantity FROM doc_work_orders__works WHERE document_id = ANY($1)
 UNION ALL
 SELECT document_id, time_norm, quantity FROM doc_repair_requests__lines
 WHERE document_id = ANY($2) AND decision NOT IN ('declined', 'deferred')`, orders, requests)
	if err != nil {
		return nil, fmt.Errorf("visit norms: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var doc id.ID
		var norm, quantity int64
		if err := rows.Scan(&doc, &norm, &quantity); err != nil {
			return nil, fmt.Errorf("scan visit norm: %w", err)
		}
		out[doc] = append(out[doc], appointment.NormLine{TimeNorm: types.NewQuantityFromInt64Scaled(norm), Quantity: types.NewQuantityFromInt64Scaled(quantity)})
	}
	return out, rows.Err()
}

// CanDisableService refuses to switch the car service off while visits are
// booked and not finished.
func CanDisableService(ctx context.Context) error {
	var active bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
 SELECT EXISTS (SELECT 1 FROM doc_resource_bookings b JOIN doc_resource_bookings__automotive a ON a.id = b.id
 WHERE b.posted AND NOT b.deletion_mark AND b.status IN ('confirmed', 'in_progress')
 AND (a.phone <> '' OR a.model <> '' OR a.client_name <> '' OR num_nonnulls(a.vehicle_id, a.vehicle_model_id, a.repair_request_id, a.advisor_id) > 0))`).Scan(&active)
	if err != nil {
		return fmt.Errorf("check booked visits: %w", err)
	}
	if active {
		return apperror.NewBusinessRule("AUTO_ACTIVE_APPOINTMENTS", "Сначала завершите, отмените или отметьте неявкой записи в автосервис")
	}
	return nil
}
