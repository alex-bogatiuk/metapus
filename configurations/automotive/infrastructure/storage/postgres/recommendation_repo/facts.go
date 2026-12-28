package recommendation_repo

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/repair_request"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/recommendation"
	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// visit is the lateral join that finds the order and the car of a request r:
// the car of its order, then that of its last signed inspection, then the one
// the request itself names. A whole VIN names the car it belongs to.
const visit = `
	CROSS JOIN LATERAL (SELECT COALESCE(
		(SELECT work_order_id FROM automotive_receptions WHERE request_id = r.id),
		CASE r.basis_type WHEN 'WorkOrder' THEN r.basis_id
		 WHEN 'VehicleInspection' THEN (SELECT basis_id FROM doc_vehicle_inspections WHERE id = r.basis_id AND basis_type = 'WorkOrder') END) AS order_id) visit
	CROSS JOIN LATERAL (SELECT COALESCE(
		(SELECT vehicle_id FROM doc_work_orders__automotive WHERE id = visit.order_id),
		(SELECT i.vehicle_id FROM doc_vehicle_inspections i WHERE i.posted AND NOT i.deletion_mark
		 AND (i.basis_id = r.id OR i.basis_id = visit.order_id OR i.id = r.basis_id) ORDER BY i.date DESC, i.id DESC LIMIT 1),
		r.vehicle_id) AS named) named
	LEFT JOIN cat_vehicles car ON car.id = COALESCE(named.named,
		(SELECT v.id FROM cat_vehicles v WHERE v.vin = r.vin AND length(r.vin) = 17 AND NOT v.deletion_mark))`

// split tells that the client has agreed to a part of the reason v: the rest
// of its works are recommendations of their own then.
const split = `EXISTS (SELECT 1 FROM doc_repair_requests__lines k WHERE k.document_id = v.document_id AND k.reason_code = v.reason_code
	AND k.recommendation_id IS NULL AND k.decision = 'agreed')`

// source is a line of a valid document that suggests work for a known car.
type source struct {
	Line     id.ID
	Document entity.TypedRef
	Date     time.Time
	recommendation.Car
	recommendation.Content
	// Set for a line already known.
	Recommendation id.ID
	SeenAt         time.Time
}

// sources reads what the documents suggest now. A line of an estimate becomes
// a recommendation when it is declined or deferred and stays one afterwards.
func sources(ctx context.Context, documents []id.ID) ([]source, error) {
	rows, err := querier(ctx).Query(ctx, `
		SELECT found.line_id, found.kind, found.document_id, found.date, COALESCE(c.id, '00000000-0000-0000-0000-000000000000'::uuid), COALESCE(NULLIF(c.vin, ''), found.vin, ''),
			COALESCE(found.item_id, '00000000-0000-0000-0000-000000000000'::uuid), COALESCE(found.reason_id, '00000000-0000-0000-0000-000000000000'::uuid), found.description, found.quantity, found.urgent,
			COALESCE(known.recommendation_id, '00000000-0000-0000-0000-000000000000'::uuid), COALESCE(known.seen_at, now())
		FROM (
			SELECT l.line_id, l.line_no, 'CustomerOrder' AS kind, l.document_id, o.date, a.vehicle_id, a.vin, l.item_id, NULL::uuid AS reason_id, l.description, l.quantity, l.urgent
			FROM doc_customer_orders__automotive__recommendations l
			JOIN doc_customer_orders o ON o.id = l.document_id JOIN doc_customer_orders__automotive a ON a.id = o.id
			WHERE l.document_id = ANY($1) AND o.posted AND NOT o.deletion_mark AND o.status IN ('in_progress', 'completed')
			UNION ALL
			SELECT l.line_id, l.line_no, 'WorkOrder', l.document_id, w.date, a.vehicle_id, '', l.item_id, NULL, l.description, l.quantity, l.urgent
			FROM doc_work_orders__automotive__recommendations l
			JOIN doc_work_orders w ON w.id = l.document_id JOIN doc_work_orders__automotive a ON a.id = w.id
			WHERE l.document_id = ANY($1) AND w.posted AND NOT w.deletion_mark
			UNION ALL
			SELECT l.line_id, l.line_no, 'VehicleInspection', l.document_id, i.date, i.vehicle_id, '', NULL, l.reason_id, l.description, 0, FALSE
			FROM doc_vehicle_inspections__findings l JOIN doc_vehicle_inspections i ON i.id = l.document_id
			WHERE l.document_id = ANY($1) AND i.posted AND NOT i.deletion_mark
			UNION ALL
			SELECT l.line_id, l.line_no, 'RepairRequest', l.document_id, r.date, car.id, CASE WHEN length(r.vin) = 17 AND car.id IS NULL THEN r.vin ELSE '' END,
				l.item_id, v.reason_id, '', l.quantity, FALSE
			FROM doc_repair_requests__lines l JOIN doc_repair_requests r ON r.id = l.document_id
			JOIN doc_repair_requests__reasons v ON v.document_id = l.document_id AND v.reason_code = l.reason_code`+visit+`
			WHERE l.document_id = ANY($1) AND NOT r.deletion_mark AND l.recommendation_id IS NULL
			AND (l.decision IN ('declined', 'deferred') OR EXISTS (SELECT 1 FROM automotive_recommendation_sources s WHERE s.line_id = l.line_id))
			AND (v.recommendation_id IS NULL OR `+split+`)
		) found
		LEFT JOIN cat_vehicles c ON c.id = COALESCE(found.vehicle_id, (SELECT v.id FROM cat_vehicles v WHERE v.vin = found.vin AND found.vin <> '' AND NOT v.deletion_mark))
		LEFT JOIN automotive_recommendation_sources known ON known.line_id = found.line_id
		WHERE c.id IS NOT NULL OR found.vin <> ''
		ORDER BY known.seen_at NULLS LAST, found.date, found.document_id, found.line_no`, documents)
	if err != nil {
		return nil, fmt.Errorf("read recommended work: %w", err)
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (s source, err error) {
		err = row.Scan(&s.Line, &s.Document.Type, &s.Document.ID, &s.Date, &s.VehicleID, &s.VIN, &s.ItemID, &s.ReasonID, &s.Description, &s.Quantity, &s.Urgent,
			&s.Recommendation, &s.SeenAt)
		return s, err
	})
	if err != nil {
		return nil, fmt.Errorf("read recommended work: %w", err)
	}
	return list, nil
}

// use is the work of a recommendation in a request and in its order.
type use struct {
	recommendation.Fact
	recommendation.Car
	recommendation.Content
	Request id.ID
	Date    time.Time
}

// uses reads what requests and work orders do with the recommendations.
// Documents that are cancelled or gone say nothing.
func uses(ctx context.Context, recommendations []id.ID) (map[id.ID][]use, error) {
	rows, err := querier(ctx).Query(ctx, `
		WITH link AS (
			SELECT l.recommendation_id, l.document_id, l.line_id, FALSE AS whole
			FROM doc_repair_requests__lines l WHERE l.recommendation_id = ANY($1)
			UNION ALL
			SELECT s.recommendation_id, l.document_id, l.line_id, FALSE
			FROM automotive_recommendation_sources s JOIN doc_repair_requests__lines l ON l.line_id = s.line_id
			JOIN doc_repair_requests__reasons v ON v.document_id = l.document_id AND v.reason_code = l.reason_code
			WHERE s.recommendation_id = ANY($1) AND l.recommendation_id IS NULL AND (v.recommendation_id IS NULL OR `+split+`)
			UNION ALL
			SELECT v.recommendation_id, v.document_id, l.line_id, TRUE
			FROM doc_repair_requests__reasons v LEFT JOIN doc_repair_requests__lines l
				ON l.document_id = v.document_id AND l.reason_code = v.reason_code AND l.recommendation_id IS NULL
			WHERE v.recommendation_id = ANY($1) AND (l.line_id IS NULL OR l.decision IN ('pending', 'agreed') OR NOT `+split+`)
		)
		SELECT link.recommendation_id, link.whole, r.id, r.date, COALESCE(car.id, '00000000-0000-0000-0000-000000000000'::uuid), COALESCE(NULLIF(car.vin, ''), CASE WHEN length(r.vin) = 17 THEN r.vin END, ''),
			COALESCE(l.decision, 'pending'), l.decided_at, COALESCE(l.quantity, 0), COALESCE(l.item_id, '00000000-0000-0000-0000-000000000000'::uuid), COALESCE(l.refusal_reason_id, '00000000-0000-0000-0000-000000000000'::uuid),
			COALESCE(v.reason_id, '00000000-0000-0000-0000-000000000000'::uuid), CASE WHEN link.whole THEN v.complaint ELSE '' END,
			COALESCE(w.id, '00000000-0000-0000-0000-000000000000'::uuid), COALESCE(w.status, ''), COALESCE(w.posted, FALSE), COALESCE(w.deletion_mark, FALSE),
			m.target_line_id IS NOT NULL, COALESCE(work.quantity, goods.quantity)
		FROM link
		JOIN doc_repair_requests r ON r.id = link.document_id`+visit+`
		LEFT JOIN doc_repair_requests__lines l ON l.line_id = link.line_id
		LEFT JOIN doc_repair_requests__reasons v ON v.document_id = r.id
			AND (v.reason_code = l.reason_code OR l.line_id IS NULL AND v.recommendation_id = link.recommendation_id)
		LEFT JOIN doc_work_orders w ON w.id = visit.order_id
		LEFT JOIN automotive_reception_lines m ON m.source_line_id = l.line_id
		LEFT JOIN doc_work_orders__works work ON work.line_id = m.target_line_id AND work.document_id = w.id
		LEFT JOIN doc_work_orders__goods goods ON goods.line_id = m.target_line_id AND goods.document_id = w.id
		WHERE NOT r.deletion_mark
		ORDER BY r.date, r.id, l.line_no`, recommendations)
	if err != nil {
		return nil, fmt.Errorf("read the use of recommendations: %w", err)
	}
	result := map[id.ID][]use{}
	var (
		key, request, order   id.ID
		u                     use
		decision              repair_request.Decision
		decided               *time.Time
		status                state.Status
		posted, marked, moved bool
		performed             *types.Quantity
		refusal               id.ID
		whole                 bool
	)
	_, err = pgx.ForEachRow(rows, []any{&key, &whole, &request, &u.Date, &u.VehicleID, &u.VIN, &decision, &decided, &u.Content.Quantity, &u.ItemID, &refusal,
		&u.ReasonID, &u.Description, &order, &status, &posted, &marked, &moved, &performed}, func() error {
		found := u
		found.Request = request
		found.Fact = recommendation.Fact{Document: entity.NewTypedRef(repair_request.Definition.Name, request), Whole: whole}
		if decided != nil {
			found.At = *decided
		}
		over := !id.IsNil(order) && (marked || status == state.Closed || status == state.Cancelled)
		switch {
		case moved:
			if marked || status == state.Cancelled || performed == nil {
				return nil
			}
			found.Document, found.State = entity.NewTypedRef(work_order.Definition.Name, order), recommendation.Agreed
			if status == state.Closed && posted {
				found.State, found.Fact.Quantity = recommendation.Done, *performed
			}
		case decision == repair_request.Declined:
			found.State, found.RefusalReasonID = recommendation.Declined, refusal
		case decision == repair_request.Deferred:
			found.State = recommendation.Actual
		case over:
			return nil // the visit has ended without this work
		case decision == repair_request.Agreed:
			found.State = recommendation.Agreed
		default:
			found.State = recommendation.Offered
		}
		result[key] = append(result[key], found)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the use of recommendations: %w", err)
	}
	return result, nil
}

// related are the document itself and the requests whose car or progress
// depends on it.
func related(ctx context.Context, document id.ID) ([]id.ID, error) {
	rows, err := querier(ctx).Query(ctx, `
		SELECT $1::uuid
		UNION SELECT request_id FROM automotive_receptions WHERE work_order_id = $1
		UNION SELECT basis_id FROM doc_vehicle_inspections WHERE id = $1 AND basis_type = 'RepairRequest'
		UNION SELECT a.request_id FROM automotive_receptions a JOIN doc_vehicle_inspections i ON i.basis_id = a.work_order_id WHERE i.id = $1
		UNION SELECT r.id FROM doc_repair_requests r WHERE r.basis_id = $1
		UNION SELECT r.id FROM doc_repair_requests r JOIN doc_vehicle_inspections i ON i.id = r.basis_id WHERE i.basis_id = $1`, document)
	if err != nil {
		return nil, fmt.Errorf("find the requests of a document: %w", err)
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[id.ID])
	if err != nil {
		return nil, fmt.Errorf("find the requests of a document: %w", err)
	}
	return list, nil
}
