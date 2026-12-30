// Package dossier_repo stores and queries the client and vehicle dossier:
// interaction-to-request links, authorized persons (trustees), vehicle
// documents, installed equipment, and read models filtered by readaccess in content.
package dossier_repo

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/dossier"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/eventlog"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const _eventType eventlog.EventType = "automotive.dossier"

// LockEvent serializes transition from one customer interaction to a repair request.
func LockEvent(ctx context.Context, eventID id.ID) error {
	_, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx,
		`SELECT pg_advisory_xact_lock(hashtext('automotive_event_request'), hashtext($1::text))`, eventID)
	if err != nil {
		return fmt.Errorf("lock customer event: %w", err)
	}
	return nil
}

// EventRequestLink describes a repair request created from a customer interaction.
type EventRequestLink struct {
	EventID         id.ID
	RepairRequestID id.ID
	Number          string
}

// ActiveEventRequest finds a non-deleted repair request linked to eventID.
func ActiveEventRequest(ctx context.Context, eventID id.ID) (EventRequestLink, bool, error) {
	var link EventRequestLink
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
SELECT er.event_id, er.repair_request_id, r.number
FROM automotive_event_requests er
JOIN doc_repair_requests r ON r.id = er.repair_request_id
WHERE er.event_id = $1 AND NOT r.deletion_mark
ORDER BY er.created_at DESC
LIMIT 1`, eventID).Scan(&link.EventID, &link.RepairRequestID, &link.Number)
	if errors.Is(err, pgx.ErrNoRows) {
		return EventRequestLink{}, false, nil
	}
	if err != nil {
		return EventRequestLink{}, false, fmt.Errorf("read event request link: %w", err)
	}
	return link, true, nil
}

// EventRequestsByEvents loads active linked repair requests for a batch of events.
func EventRequestsByEvents(ctx context.Context, eventIDs []id.ID) (map[id.ID]EventRequestLink, error) {
	out := make(map[id.ID]EventRequestLink, len(eventIDs))
	if len(eventIDs) == 0 {
		return out, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
SELECT er.event_id, er.repair_request_id, r.number
FROM automotive_event_requests er
JOIN doc_repair_requests r ON r.id = er.repair_request_id
WHERE er.event_id = ANY($1) AND NOT r.deletion_mark`, eventIDs)
	if err != nil {
		return nil, fmt.Errorf("read event request links: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var l EventRequestLink
		if err := rows.Scan(&l.EventID, &l.RepairRequestID, &l.Number); err != nil {
			return nil, err
		}
		out[l.EventID] = l
	}
	return out, rows.Err()
}

// LinkEventRequest records the durable link between a customer interaction and
// the repair request created from it.
func LinkEventRequest(ctx context.Context, eventID, requestID id.ID) error {
	var actor *id.ID
	if parsed, err := id.Parse(appctx.GetUserID(ctx)); err == nil && !id.IsNil(parsed) {
		actor = &parsed
	}
	_, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx,
		`INSERT INTO automotive_event_requests (repair_request_id, event_id, created_by) VALUES ($1, $2, $3)`,
		requestID, eventID, actor)
	if err != nil {
		return fmt.Errorf("link event to repair request: %w", err)
	}
	return nil
}

// TrusteesByOwner returns trustees granted by ownerID (optionally filtered to
// those applying to vehicleID or to all vehicles of the owner).
func TrusteesByOwner(ctx context.Context, ownerID id.ID, vehicleID *id.ID) ([]dossier.Trustee, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
SELECT id, counterparty_id, vehicle_id, full_name, phone, email, relation, authority_doc,
       valid_from, valid_until, active, notes, version
FROM automotive_client_trustees
WHERE counterparty_id = $1
  AND ($2::uuid IS NULL OR vehicle_id IS NULL OR vehicle_id = $2)
ORDER BY active DESC, full_name, id`, ownerID, vehicleID)
	if err != nil {
		return nil, fmt.Errorf("list client trustees: %w", err)
	}
	defer rows.Close()
	var list []dossier.Trustee
	for rows.Next() {
		var t dossier.Trustee
		var vf, vu *time.Time
		if err := rows.Scan(&t.ID, &t.CounterpartyID, &t.VehicleID, &t.FullName, &t.Phone, &t.Email,
			&t.Relation, &t.AuthorityDoc, &vf, &vu, &t.Active, &t.Notes, &t.Version); err != nil {
			return nil, err
		}
		t.ValidFrom = toDatePtr(vf)
		t.ValidUntil = toDatePtr(vu)
		list = append(list, t)
	}
	return list, rows.Err()
}

func TrusteeByID(ctx context.Context, uid id.ID) (dossier.Trustee, error) {
	var t dossier.Trustee
	var vf, vu *time.Time
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
SELECT id, counterparty_id, vehicle_id, full_name, phone, email, relation, authority_doc,
       valid_from, valid_until, active, notes, version
FROM automotive_client_trustees WHERE id = $1`, uid).Scan(
		&t.ID, &t.CounterpartyID, &t.VehicleID, &t.FullName, &t.Phone, &t.Email,
		&t.Relation, &t.AuthorityDoc, &vf, &vu, &t.Active, &t.Notes, &t.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, apperror.NewNotFound("Доверенное лицо", uid)
	}
	if err != nil {
		return t, fmt.Errorf("read client trustee: %w", err)
	}
	t.ValidFrom = toDatePtr(vf)
	t.ValidUntil = toDatePtr(vu)
	return t, nil
}

func SaveTrustee(ctx context.Context, t *dossier.Trustee) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	if t.Version == 1 {
		_, err := q.Exec(ctx, `
INSERT INTO automotive_client_trustees
 (id, counterparty_id, vehicle_id, full_name, phone, email, relation, authority_doc, valid_from, valid_until, active, notes, version)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,1)`,
			t.ID, t.CounterpartyID, t.VehicleID, t.FullName, t.Phone, t.Email,
			t.Relation, t.AuthorityDoc, fromDatePtr(t.ValidFrom), fromDatePtr(t.ValidUntil), t.Active, t.Notes)
		if err != nil {
			return fmt.Errorf("insert client trustee: %w", err)
		}
	} else {
		tag, err := q.Exec(ctx, `
UPDATE automotive_client_trustees
SET vehicle_id=$2, full_name=$3, phone=$4, email=$5, relation=$6, authority_doc=$7,
    valid_from=$8, valid_until=$9, active=$10, notes=$11, version=$12
WHERE id=$1 AND version=$12-1`,
			t.ID, t.VehicleID, t.FullName, t.Phone, t.Email, t.Relation, t.AuthorityDoc,
			fromDatePtr(t.ValidFrom), fromDatePtr(t.ValidUntil), t.Active, t.Notes, t.Version)
		if err != nil {
			return fmt.Errorf("update client trustee: %w", err)
		}
		if tag.RowsAffected() != 1 {
			return apperror.NewConcurrentModification("Доверенное лицо", t.ID)
		}
	}
	return recordAudit(ctx, dossier.TrusteeKey, t.ID, t.Version, "save_trustee")
}

func DocumentsByVehicles(ctx context.Context, vehicleIDs []id.ID) ([]dossier.VehicleDocument, error) {
	if len(vehicleIDs) == 0 {
		return nil, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
SELECT id, vehicle_id, counterparty_id, kind, number, issuer, issued_at, valid_until, notes, active, version
FROM automotive_vehicle_documents
WHERE vehicle_id = ANY($1)
ORDER BY active DESC, kind, id`, vehicleIDs)
	if err != nil {
		return nil, fmt.Errorf("list vehicle documents: %w", err)
	}
	defer rows.Close()
	var list []dossier.VehicleDocument
	for rows.Next() {
		var d dossier.VehicleDocument
		var issued, valid *time.Time
		if err := rows.Scan(&d.ID, &d.VehicleID, &d.CounterpartyID, &d.Kind, &d.Number, &d.Issuer,
			&issued, &valid, &d.Notes, &d.Active, &d.Version); err != nil {
			return nil, err
		}
		d.IssuedAt = toDatePtr(issued)
		d.ValidUntil = toDatePtr(valid)
		list = append(list, d)
	}
	return list, rows.Err()
}

func DocumentByID(ctx context.Context, uid id.ID) (dossier.VehicleDocument, error) {
	var d dossier.VehicleDocument
	var issued, valid *time.Time
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
SELECT id, vehicle_id, counterparty_id, kind, number, issuer, issued_at, valid_until, notes, active, version
FROM automotive_vehicle_documents WHERE id = $1`, uid).Scan(
		&d.ID, &d.VehicleID, &d.CounterpartyID, &d.Kind, &d.Number, &d.Issuer,
		&issued, &valid, &d.Notes, &d.Active, &d.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, apperror.NewNotFound("Документ автомобиля", uid)
	}
	if err != nil {
		return d, fmt.Errorf("read vehicle document: %w", err)
	}
	d.IssuedAt = toDatePtr(issued)
	d.ValidUntil = toDatePtr(valid)
	return d, nil
}

func SaveDocument(ctx context.Context, d *dossier.VehicleDocument) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	if d.Version == 1 {
		_, err := q.Exec(ctx, `
INSERT INTO automotive_vehicle_documents
 (id, vehicle_id, counterparty_id, kind, number, issuer, issued_at, valid_until, notes, active, version)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,1)`,
			d.ID, d.VehicleID, d.CounterpartyID, string(d.Kind), d.Number, d.Issuer,
			fromDatePtr(d.IssuedAt), fromDatePtr(d.ValidUntil), d.Notes, d.Active)
		if err != nil {
			return fmt.Errorf("insert vehicle document: %w", err)
		}
	} else {
		tag, err := q.Exec(ctx, `
UPDATE automotive_vehicle_documents
SET counterparty_id=$2, kind=$3, number=$4, issuer=$5, issued_at=$6, valid_until=$7, notes=$8, active=$9, version=$10
WHERE id=$1 AND version=$10-1`,
			d.ID, d.CounterpartyID, string(d.Kind), d.Number, d.Issuer,
			fromDatePtr(d.IssuedAt), fromDatePtr(d.ValidUntil), d.Notes, d.Active, d.Version)
		if err != nil {
			return fmt.Errorf("update vehicle document: %w", err)
		}
		if tag.RowsAffected() != 1 {
			return apperror.NewConcurrentModification("Документ автомобиля", d.ID)
		}
	}
	return recordAudit(ctx, dossier.DocumentKey, d.ID, d.Version, "save_vehicle_document")
}

func EquipmentByVehicles(ctx context.Context, vehicleIDs []id.ID) ([]dossier.InstalledEquipment, error) {
	if len(vehicleIDs) == 0 {
		return nil, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
SELECT id, vehicle_id, name, category, serial_number, installed_at, warranty_until, work_order_id, notes, active, version
FROM automotive_vehicle_equipment
WHERE vehicle_id = ANY($1)
ORDER BY active DESC, name, id`, vehicleIDs)
	if err != nil {
		return nil, fmt.Errorf("list vehicle equipment: %w", err)
	}
	defer rows.Close()
	var list []dossier.InstalledEquipment
	for rows.Next() {
		var e dossier.InstalledEquipment
		var installed, warranty *time.Time
		if err := rows.Scan(&e.ID, &e.VehicleID, &e.Name, &e.Category, &e.SerialNumber,
			&installed, &warranty, &e.WorkOrderID, &e.Notes, &e.Active, &e.Version); err != nil {
			return nil, err
		}
		e.InstalledAt = toDatePtr(installed)
		e.WarrantyUntil = toDatePtr(warranty)
		list = append(list, e)
	}
	return list, rows.Err()
}

func EquipmentByID(ctx context.Context, uid id.ID) (dossier.InstalledEquipment, error) {
	var e dossier.InstalledEquipment
	var installed, warranty *time.Time
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
SELECT id, vehicle_id, name, category, serial_number, installed_at, warranty_until, work_order_id, notes, active, version
FROM automotive_vehicle_equipment WHERE id = $1`, uid).Scan(
		&e.ID, &e.VehicleID, &e.Name, &e.Category, &e.SerialNumber,
		&installed, &warranty, &e.WorkOrderID, &e.Notes, &e.Active, &e.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, apperror.NewNotFound("Оборудование автомобиля", uid)
	}
	if err != nil {
		return e, fmt.Errorf("read vehicle equipment: %w", err)
	}
	e.InstalledAt = toDatePtr(installed)
	e.WarrantyUntil = toDatePtr(warranty)
	return e, nil
}

func SaveEquipment(ctx context.Context, e *dossier.InstalledEquipment) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	if e.Version == 1 {
		_, err := q.Exec(ctx, `
INSERT INTO automotive_vehicle_equipment
 (id, vehicle_id, name, category, serial_number, installed_at, warranty_until, work_order_id, notes, active, version)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,1)`,
			e.ID, e.VehicleID, e.Name, e.Category, e.SerialNumber,
			fromDatePtr(e.InstalledAt), fromDatePtr(e.WarrantyUntil), e.WorkOrderID, e.Notes, e.Active)
		if err != nil {
			return fmt.Errorf("insert vehicle equipment: %w", err)
		}
	} else {
		tag, err := q.Exec(ctx, `
UPDATE automotive_vehicle_equipment
SET name=$2, category=$3, serial_number=$4, installed_at=$5, warranty_until=$6,
    work_order_id=$7, notes=$8, active=$9, version=$10
WHERE id=$1 AND version=$10-1`,
			e.ID, e.Name, e.Category, e.SerialNumber,
			fromDatePtr(e.InstalledAt), fromDatePtr(e.WarrantyUntil), e.WorkOrderID, e.Notes, e.Active, e.Version)
		if err != nil {
			return fmt.Errorf("update vehicle equipment: %w", err)
		}
		if tag.RowsAffected() != 1 {
			return apperror.NewConcurrentModification("Оборудование автомобиля", e.ID)
		}
	}
	return recordAudit(ctx, dossier.EquipmentKey, e.ID, e.Version, "save_equipment")
}

// VehicleMatch is a raw search candidate; caller must authorize through readaccess.
type VehicleMatch struct {
	ID           id.ID
	ProprietorID *id.ID
}

// SearchVehicles finds active vehicles matching query across only the fields
// the caller is allowed to read (preventing FLS leaks through search predicates).
func SearchVehicles(ctx context.Context, query, normVIN, normPlate, digits string,
	canName, canCode, canVIN, canPlate, canOwnerName, canOwnerPhone bool, limit int) ([]VehicleMatch, error) {
	if limit <= 0 || limit > 50 {
		limit = 30
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
SELECT v.id, v.proprietor_id
FROM cat_vehicles v
LEFT JOIN cat_counterparties c ON c.id = v.proprietor_id AND NOT c.deletion_mark AND NOT c.is_folder
WHERE NOT v.deletion_mark AND NOT v.is_folder
  AND (
    ($1 AND v.name ILIKE '%' || $7 || '%')
    OR ($2 AND v.code ILIKE '%' || $7 || '%')
    OR ($3 AND $8 <> '' AND v.vin LIKE '%' || $8 || '%')
    OR ($4 AND $9 <> '' AND v.plate LIKE '%' || $9 || '%')
    OR ($5 AND (c.name ILIKE '%' || $7 || '%' OR c.full_name ILIKE '%' || $7 || '%'))
    OR ($6 AND $10 <> '' AND regexp_replace(c.phone, '\D', '', 'g') LIKE '%' || $10 || '%')
  )
ORDER BY v.name, v.id
LIMIT $11`,
		canName, canCode, canVIN, canPlate, canOwnerName, canOwnerPhone,
		query, normVIN, normPlate, digits, limit)
	if err != nil {
		return nil, fmt.Errorf("search vehicles: %w", err)
	}
	defer rows.Close()
	var list []VehicleMatch
	for rows.Next() {
		var m VehicleMatch
		if err := rows.Scan(&m.ID, &m.ProprietorID); err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, rows.Err()
}

// VehiclesOfOwner returns active vehicle IDs currently owned by ownerID.
func VehiclesOfOwner(ctx context.Context, ownerID id.ID) ([]id.ID, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
SELECT id FROM cat_vehicles
WHERE proprietor_id = $1 AND NOT deletion_mark AND NOT is_folder
ORDER BY name, id`, ownerID)
	if err != nil {
		return nil, fmt.Errorf("vehicles of owner: %w", err)
	}
	defer rows.Close()
	var ids []id.ID
	for rows.Next() {
		var uid id.ID
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		ids = append(ids, uid)
	}
	return ids, rows.Err()
}

// VehicleRow is the full vehicle catalog row for dossier projection.
type VehicleRow struct {
	ID                 id.ID
	Code               string
	Name               string
	VIN                string
	Plate              string
	ProprietorID       *id.ID
	Mileage            int
	MakeID             *id.ID
	ModelID            *id.ID
	TrimID             *id.ID
	Year               int
	Color              string
	BodyNumber         string
	ChassisNumber      string
	EngineNumber       string
	WarrantyUntil      *types.Date
	NextServiceDate    *types.Date
	NextServiceMileage int
	NextServiceNote    string
	Version            int
}

func VehiclesByIDs(ctx context.Context, ids []id.ID) ([]VehicleRow, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
SELECT id, code, name, vin, plate, proprietor_id, mileage, make_id, model_id, trim_id,
       year, color, body_number, chassis_number, engine_number,
       warranty_until, next_service_date, next_service_mileage, next_service_note, version
FROM cat_vehicles
WHERE id = ANY($1) AND NOT deletion_mark AND NOT is_folder
ORDER BY name, id`, ids)
	if err != nil {
		return nil, fmt.Errorf("read vehicles by ids: %w", err)
	}
	defer rows.Close()
	var list []VehicleRow
	for rows.Next() {
		var r VehicleRow
		var warranty, nextSvc *time.Time
		if err := rows.Scan(&r.ID, &r.Code, &r.Name, &r.VIN, &r.Plate, &r.ProprietorID, &r.Mileage,
			&r.MakeID, &r.ModelID, &r.TrimID, &r.Year, &r.Color, &r.BodyNumber, &r.ChassisNumber, &r.EngineNumber,
			&warranty, &nextSvc, &r.NextServiceMileage, &r.NextServiceNote, &r.Version); err != nil {
			return nil, err
		}
		r.WarrantyUntil = toDatePtr(warranty)
		r.NextServiceDate = toDatePtr(nextSvc)
		list = append(list, r)
	}
	return list, rows.Err()
}

// WorkOrderRow is a raw work order header joined with its automotive reception row.
type WorkOrderRow struct {
	ID             id.ID
	Number         string
	Date           time.Time
	OrganizationID *id.ID
	CustomerID     id.ID
	PayerID        *id.ID
	ContractID     *id.ID
	CurrencyID     id.ID
	StateID        *id.ID
	Status         string
	TotalAmount    types.MinorUnits
	VehicleID      *id.ID
	Mileage        int
	RepairKindID   *id.ID
}

// VehicleWorkOrders returns non-deleted work orders for the given vehicles.
func VehicleWorkOrders(ctx context.Context, vehicleIDs []id.ID, limit int) ([]WorkOrderRow, error) {
	if len(vehicleIDs) == 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
SELECT o.id, o.number, o.date, o.organization_id, o.customer_id, o.payer_id, o.contract_id,
       o.currency_id, o.state_id, o.status, o.total_amount, a.vehicle_id, a.mileage, a.repair_kind_id
FROM doc_work_orders o
JOIN doc_work_orders__automotive a ON a.id = o.id
WHERE a.vehicle_id = ANY($1) AND NOT o.deletion_mark
ORDER BY o.date DESC, o.id DESC
LIMIT $2`, vehicleIDs, limit)
	if err != nil {
		return nil, fmt.Errorf("read vehicle work orders: %w", err)
	}
	return scanWorkOrders(rows)
}

// CustomerWorkOrders returns non-deleted work orders where customer_id = customerID.
func CustomerWorkOrders(ctx context.Context, customerID id.ID, limit int) ([]WorkOrderRow, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
SELECT o.id, o.number, o.date, o.organization_id, o.customer_id, o.payer_id, o.contract_id,
       o.currency_id, o.state_id, o.status, o.total_amount, a.vehicle_id, COALESCE(a.mileage, 0), a.repair_kind_id
FROM doc_work_orders o
LEFT JOIN doc_work_orders__automotive a ON a.id = o.id
WHERE o.customer_id = $1 AND NOT o.deletion_mark
ORDER BY o.date DESC, o.id DESC
LIMIT $2`, customerID, limit)
	if err != nil {
		return nil, fmt.Errorf("read customer work orders: %w", err)
	}
	return scanWorkOrders(rows)
}

func scanWorkOrders(rows pgx.Rows) ([]WorkOrderRow, error) {
	defer rows.Close()
	var list []WorkOrderRow
	for rows.Next() {
		var r WorkOrderRow
		if err := rows.Scan(&r.ID, &r.Number, &r.Date, &r.OrganizationID, &r.CustomerID, &r.PayerID, &r.ContractID,
			&r.CurrencyID, &r.StateID, &r.Status, &r.TotalAmount, &r.VehicleID, &r.Mileage, &r.RepairKindID); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

// OrderLineRow is one work, goods or material line of a work order.
type OrderLineRow struct {
	DocumentID id.ID
	Role       string // work | goods | material
	ItemID     id.ID
	Quantity   types.Quantity
	Unit       string
	Price      types.MinorUnits
	Total      types.MinorUnits
}

// WorkOrderLines reads works, goods and materials of the given work order IDs.
func WorkOrderLines(ctx context.Context, orderIDs []id.ID) (map[id.ID][]OrderLineRow, error) {
	out := make(map[id.ID][]OrderLineRow, len(orderIDs))
	if len(orderIDs) == 0 {
		return out, nil
	}
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	queries := []struct {
		role string
		sql  string
	}{
		{"work", `SELECT document_id, item_id, quantity, unit, price, total FROM doc_work_orders__works WHERE document_id = ANY($1) ORDER BY line_no`},
		{"goods", `SELECT document_id, item_id, quantity, unit, price, total FROM doc_work_orders__goods WHERE document_id = ANY($1) ORDER BY line_no`},
		{"material", `SELECT document_id, item_id, quantity, ''::text, 0::bigint, 0::bigint FROM doc_work_orders__materials WHERE document_id = ANY($1) ORDER BY line_no`},
	}
	for _, spec := range queries {
		rows, err := q.Query(ctx, spec.sql, orderIDs)
		if err != nil {
			return nil, fmt.Errorf("read work order %s lines: %w", spec.role, err)
		}
		for rows.Next() {
			var r OrderLineRow
			r.Role = spec.role
			if err := rows.Scan(&r.DocumentID, &r.ItemID, &r.Quantity, &r.Unit, &r.Price, &r.Total); err != nil {
				rows.Close()
				return nil, err
			}
			out[r.DocumentID] = append(out[r.DocumentID], r)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return out, nil
}

// CustomerDocIDs lists non-deleted document IDs belonging to customerID (and
// never to a previous owner of a transferred vehicle).
func CustomerOrderIDs(ctx context.Context, customerID id.ID, limit int) ([]id.ID, error) {
	return queryDocIDs(ctx, `SELECT id FROM doc_customer_orders WHERE customer_id = $1 AND NOT deletion_mark ORDER BY date DESC, id DESC LIMIT $2`, customerID, limit)
}

func GoodsIssueIDs(ctx context.Context, customerID id.ID, limit int) ([]id.ID, error) {
	return queryDocIDs(ctx, `SELECT id FROM doc_goods_issues WHERE customer_id = $1 AND NOT deletion_mark ORDER BY date DESC, id DESC LIMIT $2`, customerID, limit)
}

func InspectionIDs(ctx context.Context, customerID id.ID, limit int) ([]id.ID, error) {
	return queryDocIDs(ctx, `SELECT id FROM doc_vehicle_inspections WHERE customer_id = $1 AND NOT deletion_mark ORDER BY date DESC, id DESC LIMIT $2`, customerID, limit)
}

func BookingIDs(ctx context.Context, customerID id.ID, limit int) ([]id.ID, error) {
	return queryDocIDs(ctx, `SELECT id FROM doc_resource_bookings WHERE customer_id = $1 AND NOT deletion_mark ORDER BY starts_at DESC, id DESC LIMIT $2`, customerID, limit)
}

// RepairRequestIDs returns repair requests that belong strictly to customerID:
// either linked to customerID's work order / interaction / booking, or naming
// one of customerID's vehicles when customerID was already its proprietor at
// the moment of creation (never returning a previous owner's repair request).
func RepairRequestIDs(ctx context.Context, customerID id.ID, vehicleIDs []id.ID, limit int) ([]id.ID, error) {
	if limit <= 0 || limit > 50 {
		limit = 30
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
SELECT r.id
FROM doc_repair_requests r
LEFT JOIN automotive_receptions rec ON rec.request_id = r.id
LEFT JOIN doc_work_orders wo ON wo.id = COALESCE(rec.work_order_id, CASE WHEN r.basis_type = 'WorkOrder' THEN r.basis_id END)
LEFT JOIN automotive_event_requests er ON er.repair_request_id = r.id
LEFT JOIN sys_customer_events ev ON ev.id = er.event_id
LEFT JOIN doc_resource_bookings__automotive ba ON ba.repair_request_type = 'RepairRequest' AND ba.repair_request_id = r.id
LEFT JOIN doc_resource_bookings bk ON bk.id = ba.id
WHERE NOT r.deletion_mark
  AND (
    wo.customer_id = $1
    OR ev.customer_id = $1
    OR bk.customer_id = $1
    OR (
      r.vehicle_id = ANY($2)
      AND (wo.customer_id IS NULL OR wo.customer_id = $1)
      AND (ev.customer_id IS NULL OR ev.customer_id = $1)
      AND (bk.customer_id IS NULL OR bk.customer_id = $1)
      AND (
        SELECT h.proprietor_id
        FROM reg_vehicle_history h
        WHERE h.vehicle_id = r.vehicle_id AND h.period <= r.created_at
        ORDER BY h.period DESC
        LIMIT 1
      ) = $1
    )
  )
GROUP BY r.id, r.date
ORDER BY r.date DESC, r.id DESC
LIMIT $3`, customerID, vehicleIDs, limit)
	if err != nil {
		return nil, fmt.Errorf("list customer repair requests: %w", err)
	}
	defer rows.Close()
	var ids []id.ID
	for rows.Next() {
		var uid id.ID
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		ids = append(ids, uid)
	}
	return ids, rows.Err()
}

// ContractIDs returns active contracts of customerID.
func ContractIDs(ctx context.Context, customerID id.ID) ([]id.ID, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
SELECT id FROM cat_contracts
WHERE counterparty_id = $1 AND NOT deletion_mark AND NOT is_folder
ORDER BY name, id`, customerID)
	if err != nil {
		return nil, fmt.Errorf("list customer contracts: %w", err)
	}
	defer rows.Close()
	var ids []id.ID
	for rows.Next() {
		var uid id.ID
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		ids = append(ids, uid)
	}
	return ids, rows.Err()
}

func queryDocIDs(ctx context.Context, query string, customerID id.ID, limit int) ([]id.ID, error) {
	if limit <= 0 || limit > 50 {
		limit = 30
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, query, customerID, limit)
	if err != nil {
		return nil, fmt.Errorf("list customer documents: %w", err)
	}
	defer rows.Close()
	var ids []id.ID
	for rows.Next() {
		var uid id.ID
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		ids = append(ids, uid)
	}
	return ids, rows.Err()
}

func recordAudit(ctx context.Context, kind string, key id.ID, version int, action string) error {
	return postgres.NewEventLogRepo().Write(ctx, eventlog.Event{
		EventType: _eventType, Category: eventlog.CategoryData, Severity: eventlog.SeverityInfo,
		Source: "automotive", EntityType: kind, EntityID: &key, UserID: appctx.GetUserID(ctx),
		Message: "Досье клиента и автомобиля",
		Changes: map[string]any{"version": strconv.Itoa(version), "action": action},
	})
}

func toDatePtr(t *time.Time) *types.Date {
	if t == nil {
		return nil
	}
	d := types.DateOf(*t, time.UTC)
	return &d
}

func fromDatePtr(d *types.Date) *time.Time {
	if d == nil || d.IsZero() {
		return nil
	}
	t := d.Start(time.UTC)
	return &t
}
