package vehicle_repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	request "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/repair_request"
	inspection "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/vehicle_inspection"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/work_order_automotive"
	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func querier(ctx context.Context) postgres.Querier {
	return postgres.MustGetTxManager(ctx).GetQuerier(ctx)
}

// Order is the work order of a request: the one its work was moved to, or the
// one the request was made for.
type Order struct {
	ID             id.ID
	Number         string
	Status         state.Status
	Deleted        bool
	OrganizationID *id.ID
	CustomerID     id.ID
	VehicleID      *id.ID
	// Request is the request the order is already linked to.
	Request       *id.ID
	RequestNumber string
}

// Linked tells whether the work of the request has been moved to the order.
func (o *Order) Linked(r *request.RepairRequest) bool {
	return o != nil && o.Request != nil && *o.Request == r.ID
}

// Open tells whether the order accepts more work.
func (o *Order) Open() bool { return o != nil && !o.Deleted && request.OpenForWork(o.Status) }

const selectOrder = `SELECT w.id, w.number, w.status, w.deletion_mark, w.organization_id, w.customer_id, a.vehicle_id, link.request_id, COALESCE(r.number, '')
	FROM doc_work_orders w
	LEFT JOIN doc_work_orders__automotive a ON a.id = w.id
	LEFT JOIN automotive_receptions link ON link.work_order_id = w.id
	LEFT JOIN doc_repair_requests r ON r.id = link.request_id
	WHERE w.id = `

func readOrder(ctx context.Context, where string, args ...any) (*Order, error) {
	var o Order
	err := querier(ctx).QueryRow(ctx, selectOrder+where, args...).
		Scan(&o.ID, &o.Number, &o.Status, &o.Deleted, &o.OrganizationID, &o.CustomerID, &o.VehicleID, &o.Request, &o.RequestNumber)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read work order of a request: %w", err)
	}
	return &o, nil
}

// OrderByID reads an order, nil when there is none.
func OrderByID(ctx context.Context, key id.ID) (*Order, error) { return readOrder(ctx, `$1`, key) }

// OrderOf finds the order of a request, nil before the reception of a car
// that was booked.
func OrderOf(ctx context.Context, r *request.RepairRequest) (*Order, error) {
	var basis *id.ID
	if !r.Basis.IsZero() {
		basis = &r.Basis.ID
	}
	return readOrder(ctx, `COALESCE(
		(SELECT work_order_id FROM automotive_receptions WHERE request_id = $1),
		CASE $2::text WHEN $4 THEN $3::uuid
		 WHEN $5 THEN (SELECT basis_id FROM doc_vehicle_inspections WHERE id = $3 AND basis_type = $4) END)`,
		r.ID, r.Basis.Type, basis, work_order.Definition.Name, inspection.Definition.Name)
}

// CopyOrderTerms gives a request the terms of the order it is made for. The
// caller has checked the reader's right to the order and these fields.
func CopyOrderTerms(ctx context.Context, order id.ID, r *request.RepairRequest) error {
	err := querier(ctx).QueryRow(ctx, `SELECT w.organization_id, w.currency_id, w.price_type_id, w.vat_mode, w.warehouse_id,
		a.repair_kind_id, a.department_id, a.workshop_id, a.advisor_id, a.promised_at
		FROM doc_work_orders w LEFT JOIN doc_work_orders__automotive a ON a.id = w.id WHERE w.id = $1`, order).
		Scan(&r.OrganizationID, &r.CurrencyID, &r.PriceTypeID, &r.VATMode, &r.WarehouseID,
			&r.RepairKindID, &r.DepartmentID, &r.WorkshopID, &r.AdvisorID, &r.DueAt)
	if err != nil {
		return fmt.Errorf("read terms of a work order: %w", err)
	}
	return nil
}

// LinkOrder records that the work of the request goes into the order.
func LinkOrder(ctx context.Context, r *request.RepairRequest, order id.ID) error {
	_, err := querier(ctx).Exec(ctx, `INSERT INTO automotive_receptions(request_id,work_order_id,request_version) VALUES($1,$2,$3)`, r.ID, order, r.Version)
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23505" {
		return apperror.NewConflict("По заказ-наряду уже есть другая заявка. Добавьте работы в неё")
	}
	if err != nil {
		return fmt.Errorf("save repair reception: %w", err)
	}
	return nil
}

// RecordOrigins remembers which line of the estimate each line of the order
// comes from. The primary key of a source line stops a second transfer.
func RecordOrigins(ctx context.Context, r *request.RepairRequest, origins []request.Origin) error {
	from, to := make([]id.ID, len(origins)), make([]id.ID, len(origins))
	for i, v := range origins {
		from[i], to[i] = v.Source, v.Target
	}
	_, err := querier(ctx).Exec(ctx, `INSERT INTO automotive_reception_lines(request_id,source_line_id,target_line_id) SELECT $1,s,t FROM unnest($2::uuid[],$3::uuid[]) AS link(s,t)`, r.ID, from, to)
	if err != nil {
		return fmt.Errorf("save repair line origins: %w", err)
	}
	return nil
}

// ReceptionOrigins returns the original mapping even if lines have since
// moved or been removed from the work order.
func ReceptionOrigins(ctx context.Context, key id.ID) (map[id.ID]id.ID, error) {
	rows, err := querier(ctx).Query(ctx, `SELECT source_line_id,target_line_id FROM automotive_reception_lines WHERE request_id=$1`, key)
	if err != nil {
		return nil, fmt.Errorf("read line origins: %w", err)
	}
	result := map[id.ID]id.ID{}
	var from, to id.ID
	if _, err := pgx.ForEachRow(rows, []any{&from, &to}, func() error {
		result[from] = to
		return nil
	}); err != nil {
		return nil, fmt.Errorf("read line origins: %w", err)
	}
	return result, nil
}

// OrderForRequest is the order the work of a request was moved to, nil ID when
// there is none.
func OrderForRequest(ctx context.Context, key id.ID) (id.ID, error) {
	var order id.ID
	err := querier(ctx).QueryRow(ctx, `SELECT work_order_id FROM automotive_receptions WHERE request_id=$1`, key).Scan(&order)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return id.Nil(), fmt.Errorf("read repair reception: %w", err)
	}
	return order, nil
}

// Limits implements work_order_automotive.Estimates.
func (Reader) Limits(ctx context.Context, order id.ID) (map[id.ID]work_order_automotive.Limit, error) {
	var linked bool
	if err := querier(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM automotive_receptions WHERE work_order_id = $1)`, order).Scan(&linked); err != nil {
		return nil, fmt.Errorf("find the request of a work order: %w", err)
	}
	if !linked {
		return nil, nil
	}
	rows, err := querier(ctx).Query(ctx, `
		WITH agreed AS (
			SELECT m.target_line_id AS line_id, l.item_id, l.quantity, l.price, l.total
			FROM automotive_receptions r
			JOIN automotive_reception_lines m ON m.request_id = r.request_id
			JOIN doc_repair_requests__lines l ON l.line_id = m.source_line_id
			WHERE r.work_order_id = $1
		), stored AS (
			SELECT line_id, item_id, quantity, price, total FROM doc_work_orders__works WHERE document_id = $1
			UNION ALL SELECT line_id, item_id, quantity, price, total FROM doc_work_orders__goods WHERE document_id = $1
		)
		SELECT * FROM agreed
		UNION ALL SELECT * FROM stored WHERE line_id NOT IN (SELECT line_id FROM agreed)`, order)
	if err != nil {
		return nil, fmt.Errorf("read agreed work: %w", err)
	}
	limits := map[id.ID]work_order_automotive.Limit{}
	var (
		line id.ID
		l    work_order_automotive.Limit
	)
	if _, err := pgx.ForEachRow(rows, []any{&line, &l.ItemID, &l.Quantity, &l.Price, &l.Total}, func() error {
		limits[line] = l
		return nil
	}); err != nil {
		return nil, fmt.Errorf("read agreed work: %w", err)
	}
	return limits, nil
}

// Finding is work found by a signed inspection of the car of a request.
type Finding struct {
	ID          id.ID
	ReasonID    *id.ID
	Description string
	Act         id.ID
	ActNumber   string
}

// acts selects the signed inspections of the car of a request: made for the
// request, for its order, or the one the request was made by.
const acts = ` FROM doc_vehicle_inspections i WHERE i.posted AND NOT i.deletion_mark
	AND (i.basis_id = $1 OR i.basis_id = $2 OR i.id = $3)`

func actsOf(r *request.RepairRequest, order *Order) []any {
	args := []any{r.ID, nil, nil}
	if order != nil {
		args[1] = order.ID
	}
	if r.Basis.Type == inspection.Definition.Name {
		args[2] = r.Basis.ID
	}
	return args
}

func Findings(ctx context.Context, r *request.RepairRequest, order *Order) ([]Finding, error) {
	rows, err := querier(ctx).Query(ctx, `SELECT f.line_id, f.reason_id, f.description, act.id, act.number
		FROM (SELECT i.id, i.number, i.date`+acts+`) act
		JOIN doc_vehicle_inspections__findings f ON f.document_id = act.id ORDER BY act.date, act.id, f.line_no`, actsOf(r, order)...)
	if err != nil {
		return nil, fmt.Errorf("read inspection findings: %w", err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Finding])
	if err != nil {
		return nil, fmt.Errorf("read inspection findings: %w", err)
	}
	return found, nil
}

// Inspected is what the last signed inspection says of the car.
type Inspected struct {
	Act       id.ID
	VehicleID id.ID
	Mileage   int
	Customer  *id.ID
}

// LastInspection is nil for a car that was not inspected.
func LastInspection(ctx context.Context, r *request.RepairRequest, order *Order) (*Inspected, error) {
	var v Inspected
	err := querier(ctx).QueryRow(ctx, `SELECT i.id, i.vehicle_id, i.mileage, i.customer_id`+acts+` ORDER BY i.date DESC, i.id DESC LIMIT 1`, actsOf(r, order)...).
		Scan(&v.Act, &v.VehicleID, &v.Mileage, &v.Customer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read last inspection: %w", err)
	}
	return &v, nil
}

// SaveEstimate keeps the version of the estimate the client is asked about:
// its terms never change, only the answers to it do.
func SaveEstimate(ctx context.Context, r *request.RepairRequest) error {
	if r.EstimateVersion == 0 {
		return nil
	}
	var author *id.ID
	if user, err := id.Parse(appctx.GetUserID(ctx)); err == nil {
		author = &user
	}
	if _, err := querier(ctx).Exec(ctx, `INSERT INTO automotive_estimate_versions(request_id,version,created_by,currency_id,total_amount,agreed_amount)
		VALUES($1,$2,$3,$4,$5,$6)
		ON CONFLICT (request_id,version) DO UPDATE SET total_amount=EXCLUDED.total_amount, agreed_amount=EXCLUDED.agreed_amount`,
		r.ID, r.EstimateVersion, author, r.CurrencyID, r.TotalAmount, r.AgreedAmount); err != nil {
		return fmt.Errorf("save estimate version: %w", err)
	}
	if len(r.Lines) == 0 {
		return nil
	}
	reasons := make(map[int]request.Reason, len(r.Reasons))
	for _, v := range r.Reasons {
		reasons[v.ReasonCode] = v
	}
	batch := &pgx.Batch{}
	for i, l := range r.Lines {
		v := reasons[l.ReasonCode]
		batch.Queue(`INSERT INTO automotive_estimate_version_lines(request_id,version,line_no,line_id,reason_code,reason_id,complaint,source,item_id,item_kind,quantity,unit,price,vat_amount,total,decision,decided_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
			ON CONFLICT (request_id,version,line_no) DO UPDATE SET decision=EXCLUDED.decision, decided_at=EXCLUDED.decided_at`,
			r.ID, r.EstimateVersion, i+1, l.LineID, l.ReasonCode, v.ReasonID, v.Complaint, v.Source, l.ItemID, l.ItemKind, l.Quantity, l.Unit, l.Price, l.VATAmount, l.Total, l.Decision, l.DecidedAt)
	}
	if err := querier(ctx).SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("save estimate version lines: %w", err)
	}
	return nil
}

// Estimate is a stored version with the names it is shown by left to the caller.
type Estimate struct {
	Version       int
	CreatedAt     time.Time
	CreatedBy     *id.ID
	CurrencyID    id.ID
	Total, Agreed types.MinorUnits
	Lines         []EstimateLine
}

type EstimateLine struct {
	Version    int
	ReasonCode int
	ReasonID   *id.ID
	Complaint  string
	Source     request.Source
	ItemID     id.ID
	Quantity   types.Quantity
	Unit       string
	Price      types.MinorUnits
	Total      types.MinorUnits
	Decision   request.Decision
	DecidedAt  *time.Time
}

// Estimates gives the versions of the estimate, the last one first.
func Estimates(ctx context.Context, key id.ID) ([]Estimate, error) {
	rows, err := querier(ctx).Query(ctx, `SELECT version, created_at, created_by, currency_id, total_amount, agreed_amount
		FROM automotive_estimate_versions WHERE request_id=$1 ORDER BY version DESC`, key)
	if err != nil {
		return nil, fmt.Errorf("read estimate versions: %w", err)
	}
	versions, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (v Estimate, err error) {
		err = row.Scan(&v.Version, &v.CreatedAt, &v.CreatedBy, &v.CurrencyID, &v.Total, &v.Agreed)
		return v, err
	})
	if err != nil {
		return nil, fmt.Errorf("read estimate versions: %w", err)
	}
	rows, err = querier(ctx).Query(ctx, `SELECT version, reason_code, reason_id, complaint, source, item_id, quantity, unit, price, total, decision, decided_at
		FROM automotive_estimate_version_lines WHERE request_id=$1 ORDER BY version DESC, line_no`, key)
	if err != nil {
		return nil, fmt.Errorf("read estimate version lines: %w", err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowToStructByPos[EstimateLine])
	if err != nil {
		return nil, fmt.Errorf("read estimate version lines: %w", err)
	}
	at := make(map[int]int, len(versions))
	for i, v := range versions {
		at[v.Version] = i
	}
	for _, l := range lines {
		v := &versions[at[l.Version]]
		v.Lines = append(v.Lines, l)
	}
	return versions, nil
}

// VehicleCard is what a document made for a car takes from it.
type VehicleCard struct {
	Name, VIN       string
	Owner           *id.ID
	ModelID, TrimID *id.ID
	Mileage         int
}

// CardOf reads a car the caller has checked the right to.
func CardOf(ctx context.Context, car id.ID) (VehicleCard, error) {
	var v VehicleCard
	err := querier(ctx).QueryRow(ctx, `SELECT name, vin, proprietor_id, model_id, trim_id, mileage FROM cat_vehicles WHERE id=$1`, car).
		Scan(&v.Name, &v.VIN, &v.Owner, &v.ModelID, &v.TrimID, &v.Mileage)
	if err != nil {
		return v, fmt.Errorf("read vehicle card: %w", err)
	}
	return v, nil
}

// Contact gives the name and the phone of a client the caller has checked the
// right to.
func Contact(ctx context.Context, customer id.ID) (name, phone string, err error) {
	err = querier(ctx).QueryRow(ctx, `SELECT name, COALESCE(phone, '') FROM cat_counterparties WHERE id=$1`, customer).Scan(&name, &phone)
	if err != nil {
		return "", "", fmt.Errorf("read client contact: %w", err)
	}
	return name, phone, nil
}

// Readable tells whether the user may read the fields of a record.
func Readable(ctx context.Context, key string, record *id.ID, fields ...string) bool {
	return record != nil && readable(ctx, key, *record, fields...)
}
