package recommendation_repo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/recommendation"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/car_recommendations"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type Filter struct {
	// Car is nil for the recommendations for all the cars.
	Car            *recommendation.Car
	Recommendation *id.ID
	States         []recommendation.State
	Origin         recommendation.Origin
	Urgent         bool
	From, To       *types.Date
}

// Entry is a recommendation with the documents whose reader may see it.
type Entry struct {
	ID id.ID
	car_recommendations.Record
	Documents []entity.TypedRef
}

// List gives a page of recommendations, urgent and recent ones first.
func List(ctx context.Context, f Filter, limit, offset int) ([]Entry, error) {
	car := recommendation.Car{}
	if f.Car != nil {
		car = *f.Car
	}
	states := make([]string, len(f.States))
	for i, s := range f.States {
		states[i] = string(s)
	}
	rows, err := querier(ctx).Query(ctx, `
		SELECT r.recommendation::uuid, r.vehicle_id, r.vin, r.state, r.source_type, r.source_id, r.since, r.reason_id, r.item_id, r.description,
			r.quantity, r.done_quantity, r.urgent, r.document_type, r.document_id, r.refusal_reason_id, r.comment,
			ARRAY(SELECT DISTINCT s.document_type || ':' || s.document_id FROM automotive_recommendation_sources s WHERE s.recommendation_id = r.recommendation::uuid)
		FROM reg_car_recommendations r
		WHERE (NOT $1 OR r.vehicle_id = $2 AND $2 <> $4 OR r.vin = $3 AND $3 <> '' AND (r.vehicle_id = $4 OR $2 = $4))
		AND ($5::text IS NULL OR r.recommendation = $5)
		AND r.state = ANY($6) AND ($7 = '' OR r.source_type = $7) AND (NOT $8 OR r.urgent)
		AND ($9::date IS NULL OR r.since >= $9) AND ($10::date IS NULL OR r.since <= $10)
		ORDER BY r.urgent DESC, r.since DESC, r.recommendation DESC LIMIT $11 OFFSET $12`,
		f.Car != nil, car.VehicleID, car.VIN, id.Nil(), f.Recommendation, states, string(f.Origin), f.Urgent, f.From, f.To, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list recommendations: %w", err)
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Entry, error) {
		var e Entry
		var documents []string
		if err := row.Scan(&e.ID, &e.VehicleID, &e.VIN, &e.State, &e.Source.Type, &e.Source.ID, &e.Since, &e.ReasonID, &e.ItemID, &e.Description,
			&e.Quantity, &e.DoneQuantity, &e.Urgent, &e.Document.Type, &e.Document.ID, &e.RefusalReasonID, &e.Comment, &documents); err != nil {
			return e, err
		}
		e.Recommendation = e.ID.String()
		e.Documents = append(e.Documents, e.Source)
		if !e.Document.IsZero() {
			e.Documents = append(e.Documents, e.Document)
		}
		for _, d := range documents {
			kind, key, _ := strings.Cut(d, ":")
			document, err := id.Parse(key)
			if err != nil {
				return e, err
			}
			e.Documents = append(e.Documents, entity.NewTypedRef(kind, document))
		}
		return e, nil
	})
	if err != nil {
		return nil, fmt.Errorf("list recommendations: %w", err)
	}
	return list, nil
}

// Change is a line of the history of a recommendation.
type Change struct {
	At              time.Time
	Actor           *id.ID
	Manual          bool
	State           recommendation.State
	Done            types.Quantity
	Document        entity.TypedRef
	RefusalReasonID *id.ID
	Comment         string
}

// History reads what has happened to a recommendation, the last change first.
func History(ctx context.Context, r id.ID) ([]Change, error) {
	rows, err := querier(ctx).Query(ctx, `SELECT at, actor, manual, state, done_quantity, document_type, document_id, refusal_reason_id, comment
		FROM automotive_recommendation_events WHERE recommendation_id = $1 ORDER BY at DESC, id DESC`, r)
	if err != nil {
		return nil, fmt.Errorf("read the history of a recommendation: %w", err)
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (c Change, err error) {
		err = row.Scan(&c.At, &c.Actor, &c.Manual, &c.State, &c.Done, &c.Document.Type, &c.Document.ID, &c.RefusalReasonID, &c.Comment)
		return c, err
	})
	if err != nil {
		return nil, fmt.Errorf("read the history of a recommendation: %w", err)
	}
	return list, nil
}
