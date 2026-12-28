// Package recommendation_repo derives the recommendations for cars from the
// documents that suggest, offer and do the work.
package recommendation_repo

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/repair_request"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/recommendation"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/car_recommendations"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func querier(ctx context.Context) postgres.Querier {
	return postgres.MustGetTxManager(ctx).GetQuerier(ctx)
}

// lockCars makes the decisions about one car take turns. The caller already
// holds the document it writes: documents come first, then cars.
func lockCars(ctx context.Context, cars ...recommendation.Car) error {
	var keys []string
	for _, c := range cars {
		if !id.IsNil(c.VehicleID) {
			keys = append(keys, "car-recommendations:"+c.VehicleID.String())
		}
		if c.VIN != "" {
			keys = append(keys, "car-recommendations:"+c.VIN)
		}
	}
	slices.Sort(keys)
	for _, key := range slices.Compact(keys) {
		if _, err := querier(ctx).Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, key); err != nil {
			return fmt.Errorf("lock the recommendations of a car: %w", err)
		}
	}
	return nil
}

// Sync derives anew all the recommendations a written document may change: its
// own ones and the others of the same car. It runs in the transaction of the
// document, after its row and its lines are stored.
func Sync(ctx context.Context, document entity.TypedRef) error {
	documents, err := related(ctx, document.ID)
	if err != nil {
		return err
	}
	touched, err := touchedBy(ctx, documents)
	if err != nil {
		return err
	}
	found, err := sources(ctx, documents)
	if err != nil {
		return err
	}
	if len(touched) == 0 && len(found) == 0 {
		return nil
	}
	cars, err := carsOf(ctx, touched)
	if err != nil {
		return err
	}
	for _, s := range found {
		cars = append(cars, s.Car)
	}
	if err := lockCars(ctx, cars...); err != nil {
		return err
	}
	known, err := ofCars(ctx, cars)
	if err != nil {
		return err
	}
	for _, r := range known {
		touched = append(touched, key(r))
	}
	return derive(ctx, touched, documents, document, false)
}

func key(r car_recommendations.Record) id.ID { return id.MustParse(r.Recommendation) }

// touchedBy are the recommendations the documents suggest, use or have used.
func touchedBy(ctx context.Context, documents []id.ID) ([]id.ID, error) {
	return ids(ctx, `
		SELECT recommendation_id FROM automotive_recommendation_sources WHERE document_id = ANY($1)
		UNION SELECT recommendation_id FROM doc_repair_requests__lines WHERE document_id = ANY($1) AND recommendation_id IS NOT NULL
		UNION SELECT recommendation_id FROM doc_repair_requests__reasons WHERE document_id = ANY($1) AND recommendation_id IS NOT NULL
		UNION SELECT recommendation::uuid FROM reg_car_recommendations WHERE document_id = ANY($1) OR source_id = ANY($1)`, documents)
}

func ids(ctx context.Context, query string, args ...any) ([]id.ID, error) {
	rows, err := querier(ctx).Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("find recommendations: %w", err)
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[id.ID])
	if err != nil {
		return nil, fmt.Errorf("find recommendations: %w", err)
	}
	return list, nil
}

func carsOf(ctx context.Context, recommendations []id.ID) ([]recommendation.Car, error) {
	records, err := Records(ctx, recommendations)
	if err != nil {
		return nil, err
	}
	cars := make([]recommendation.Car, 0, len(records))
	for _, r := range records {
		cars = append(cars, r.Car())
	}
	return cars, nil
}

// Records reads recommendations by their IDs; a withdrawn one has no record.
func Records(ctx context.Context, recommendations []id.ID) (map[id.ID]car_recommendations.Record, error) {
	if len(recommendations) == 0 {
		return nil, nil
	}
	keys := make([]string, len(recommendations))
	for i, r := range recommendations {
		keys[i] = r.String()
	}
	records, err := car_recommendations.Register.Records(ctx, map[string]any{"recommendation": keys}, time.Time{}, time.Time{})
	if err != nil {
		return nil, err
	}
	result := make(map[id.ID]car_recommendations.Record, len(records))
	for _, r := range records {
		result[key(r)] = r
	}
	return result, nil
}

// OfCar reads the recommendations of a car, those written by its VIN before
// it had a card as well.
func OfCar(ctx context.Context, car recommendation.Car) ([]car_recommendations.Record, error) {
	return ofCars(ctx, []recommendation.Car{car})
}

func ofCars(ctx context.Context, cars []recommendation.Car) ([]car_recommendations.Record, error) {
	var vehicles []id.ID
	var vins []string
	for _, c := range cars {
		if !id.IsNil(c.VehicleID) {
			vehicles = append(vehicles, c.VehicleID)
		}
		if c.VIN != "" {
			vins = append(vins, c.VIN)
		}
	}
	seen := map[string]bool{}
	var result []car_recommendations.Record
	read := func(filter map[string]any) error {
		records, err := car_recommendations.Register.Records(ctx, filter, time.Time{}, time.Time{})
		if err != nil {
			return err
		}
		for _, r := range records {
			if !seen[r.Recommendation] && slices.ContainsFunc(cars, r.Car().Same) {
				seen[r.Recommendation] = true
				result = append(result, r)
			}
		}
		return nil
	}
	if len(vehicles) > 0 {
		if err := read(map[string]any{"vehicle_id": vehicles}); err != nil {
			return nil, err
		}
	}
	if len(vins) > 0 {
		if err := read(map[string]any{"vin": vins}); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// derive writes the records of the recommendations from the facts. The cars
// are locked. by is the document whose change is being written; a quiet run
// leaves the history to the caller.
func derive(ctx context.Context, recommendations, documents []id.ID, by entity.TypedRef, quiet bool) error {
	suggesting, err := ids(ctx, `SELECT DISTINCT document_id FROM automotive_recommendation_sources WHERE recommendation_id = ANY($1)`, recommendations)
	if err != nil {
		return err
	}
	found, err := sources(ctx, distinct(append(suggesting, documents...)))
	if err != nil {
		return err
	}
	recommendations = distinct(recommendations)
	// The same documents may suggest other work. All that is known of it is not
	// read here, so it is left alone; new lines come only with their document.
	found = slices.DeleteFunc(found, func(s source) bool {
		if id.IsNil(s.Recommendation) {
			return !slices.Contains(documents, s.Document.ID)
		}
		return !slices.Contains(recommendations, s.Recommendation)
	})
	stored, err := Records(ctx, recommendations)
	if err != nil {
		return err
	}
	used, err := uses(ctx, recommendations)
	if err != nil {
		return err
	}
	living, err := attach(ctx, found, stored, used)
	if err != nil {
		return err
	}
	for r := range living {
		recommendations = append(recommendations, r)
	}
	recommendations = distinct(recommendations)
	// Lines attached a moment ago are uses of their recommendations too.
	if used, err = uses(ctx, recommendations); err != nil {
		return err
	}
	last, err := lastEvents(ctx, recommendations)
	if err != nil {
		return err
	}
	manual, err := manualFacts(ctx, recommendations)
	if err != nil {
		return err
	}
	zone, err := postgres.TenantLocation(ctx)
	if err != nil {
		return err
	}
	for _, r := range recommendations {
		old, exists := stored[r]
		record, alive := compose(r, living[r], used[r], manual[r], zone)
		var entry event
		switch {
		case alive:
			if !exists || record != old {
				if err := car_recommendations.Register.Set(ctx, record); err != nil {
					return err
				}
			}
			entry = event{State: record.State, Done: record.DoneQuantity, Document: record.Document, RefusalReasonID: record.RefusalReasonID, Comment: record.Comment}
		case exists:
			if err := car_recommendations.Register.Delete(ctx, old); err != nil {
				return err
			}
			entry = event{State: recommendation.Withdrawn, Done: old.DoneQuantity}
		default:
			continue
		}
		if quiet || last[r].same(entry) {
			continue
		}
		if entry.Document.IsZero() {
			entry.Document = by
		}
		if err := entry.write(ctx, r); err != nil {
			return err
		}
	}
	return nil
}

func distinct(list []id.ID) []id.ID {
	slices.SortFunc(list, func(a, b id.ID) int { return slices.Compare(a[:], b[:]) })
	return slices.Compact(list)
}

// attach finds a recommendation for every line that suggests work. A line
// keeps the one it has; a new line joins the same work already recommended for
// the car, unless it is done or comes from another line of the same document.
func attach(ctx context.Context, found []source, stored map[id.ID]car_recommendations.Record, used map[id.ID][]use) (map[id.ID][]source, error) {
	living := map[id.ID][]source{}
	var fresh []source
	for _, s := range found {
		first := living[s.Recommendation]
		if id.IsNil(s.Recommendation) || len(first) > 0 && (!first[0].Car.Same(s.Car) || !first[0].Content.Same(s.Content)) {
			fresh = append(fresh, s)
			continue
		}
		living[s.Recommendation] = append(first, s)
	}
	batch := &pgx.Batch{}
	for _, s := range fresh {
		busy := func(r id.ID) bool {
			return slices.ContainsFunc(living[r], func(o source) bool { return o.Document == s.Document }) ||
				slices.ContainsFunc(used[r], func(u use) bool { return u.Request == s.Document.ID })
		}
		match := func(r id.ID, car recommendation.Car, content recommendation.Content) bool {
			return r != s.Recommendation && car.Same(s.Car) && content.Same(s.Content) && !busy(r)
		}
		s.Recommendation = joined(match, stored, living)
		living[s.Recommendation] = append(living[s.Recommendation], s)
		batch.Queue(`INSERT INTO automotive_recommendation_sources(line_id, recommendation_id, document_type, document_id, seen_at) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (line_id) DO UPDATE SET recommendation_id = EXCLUDED.recommendation_id`, s.Line, s.Recommendation, s.Document.Type, s.Document.ID, s.SeenAt)
	}
	if batch.Len() == 0 {
		return living, nil
	}
	if err := querier(ctx).SendBatch(ctx, batch).Close(); err != nil {
		return nil, fmt.Errorf("save the source of a recommendation: %w", err)
	}
	return living, nil
}

// joined is the oldest suitable recommendation or a new one.
func joined(match func(id.ID, recommendation.Car, recommendation.Content) bool, stored map[id.ID]car_recommendations.Record, living map[id.ID][]source) id.ID {
	var best id.ID
	consider := func(r id.ID) {
		if id.IsNil(best) || slices.Compare(r[:], best[:]) < 0 {
			best = r
		}
	}
	for r, record := range stored {
		if record.State != recommendation.Done && match(r, record.Car(), record.Content()) {
			consider(r)
		}
	}
	for r, lines := range living {
		if _, old := stored[r]; !old && match(r, lines[0].Car, lines[0].Content) {
			consider(r)
		}
	}
	if id.IsNil(best) {
		return id.New()
	}
	return best
}

// compose makes the record of a recommendation; there is none once no valid
// document suggests or uses it.
func compose(r id.ID, living []source, used []use, manual []recommendation.Fact, zone *time.Location) (car_recommendations.Record, bool) {
	record := car_recommendations.Record{Recommendation: r.String()}
	var car recommendation.Car
	var content recommendation.Content
	switch {
	case len(living) > 0:
		first := living[0]
		car, content, record.Source, record.Since = first.Car, first.Content, first.Document, types.DateOf(first.Date, zone)
	case len(used) > 0:
		first := used[0]
		car, content, record.Source, record.Since = first.Car, first.Content, entity.NewTypedRef(repair_request.Definition.Name, first.Request), types.DateOf(first.Date, zone)
	}
	if !car.Known() {
		return record, false
	}
	facts := slices.Clone(manual)
	for _, s := range living {
		content.Urgent = content.Urgent || s.Urgent
		if content.Description == "" {
			content.Description = s.Description
		}
		if s.Document.Type != repair_request.Definition.Name { // an estimate speaks by its decisions
			facts = append(facts, recommendation.Fact{State: recommendation.Actual, At: s.SeenAt})
		}
	}
	for _, u := range used {
		if u.Car.Same(car) {
			facts = append(facts, u.Fact)
		}
	}
	outcome := recommendation.Evaluate(content.Quantity, facts)
	record.VehicleID, record.VIN = car.VehicleID, car.VIN
	record.ItemID, record.ReasonID, record.Description, record.Quantity, record.Urgent = content.ItemID, content.ReasonID, content.Description, content.Quantity, content.Urgent
	record.State, record.DoneQuantity, record.Document, record.RefusalReasonID, record.Comment = outcome.State, outcome.Done, outcome.Document, outcome.RefusalReasonID, outcome.Comment
	return record, true
}

// event is a line of the history.
type event struct {
	State           recommendation.State
	Done            types.Quantity
	Document        entity.TypedRef
	RefusalReasonID id.ID
	Comment         string
	Manual          bool
}

// same leaves out the document of a return to the actual ones: it is the one
// that was cancelled, not one the state holds by.
func (e *event) same(next event) bool {
	if e == nil || e.State != next.State || e.Done != next.Done || e.RefusalReasonID != next.RefusalReasonID || e.Comment != next.Comment {
		return false
	}
	return next.Document.IsZero() || e.Document == next.Document
}

func (e event) write(ctx context.Context, r id.ID) error {
	var actor, refusal *id.ID
	if user, err := id.Parse(appctx.GetUserID(ctx)); err == nil && !id.IsNil(user) {
		actor = &user
	}
	if !id.IsNil(e.RefusalReasonID) {
		refusal = &e.RefusalReasonID
	}
	_, err := querier(ctx).Exec(ctx, `INSERT INTO automotive_recommendation_events(id, recommendation_id, at, actor, manual, state, done_quantity, document_type, document_id, refusal_reason_id, comment)
		VALUES ($1, $2, clock_timestamp(), $3, $4, $5, $6, $7, $8, $9, $10)`,
		id.New(), r, actor, e.Manual, e.State, e.Done, e.Document.Type, e.Document.ID, refusal, e.Comment)
	if err != nil {
		return fmt.Errorf("write the history of a recommendation: %w", err)
	}
	return nil
}

func lastEvents(ctx context.Context, recommendations []id.ID) (map[id.ID]*event, error) {
	rows, err := querier(ctx).Query(ctx, `SELECT DISTINCT ON (recommendation_id) recommendation_id, state, done_quantity, document_type, document_id, refusal_reason_id, comment
		FROM automotive_recommendation_events WHERE recommendation_id = ANY($1) ORDER BY recommendation_id, at DESC, id DESC`, recommendations)
	if err != nil {
		return nil, fmt.Errorf("read the history of recommendations: %w", err)
	}
	result := map[id.ID]*event{}
	var (
		r       id.ID
		e       event
		refusal *id.ID
	)
	if _, err := pgx.ForEachRow(rows, []any{&r, &e.State, &e.Done, &e.Document.Type, &e.Document.ID, &refusal, &e.Comment}, func() error {
		found := e
		if refusal != nil {
			found.RefusalReasonID = *refusal
		}
		result[r] = &found
		return nil
	}); err != nil {
		return nil, fmt.Errorf("read the history of recommendations: %w", err)
	}
	return result, nil
}

func manualFacts(ctx context.Context, recommendations []id.ID) (map[id.ID][]recommendation.Fact, error) {
	rows, err := querier(ctx).Query(ctx, `SELECT recommendation_id, state, at, refusal_reason_id, comment
		FROM automotive_recommendation_events WHERE recommendation_id = ANY($1) AND manual ORDER BY at, id`, recommendations)
	if err != nil {
		return nil, fmt.Errorf("read decisions about recommendations: %w", err)
	}
	result := map[id.ID][]recommendation.Fact{}
	var (
		r       id.ID
		f       recommendation.Fact
		refusal *id.ID
	)
	if _, err := pgx.ForEachRow(rows, []any{&r, &f.State, &f.At, &refusal, &f.Comment}, func() error {
		found := f
		if refusal != nil {
			found.RefusalReasonID = *refusal
		}
		result[r] = append(result[r], found)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("read decisions about recommendations: %w", err)
	}
	return result, nil
}

// Decide records a refusal of the client told outside a request, or takes a
// refusal back.
func Decide(ctx context.Context, r id.ID, state recommendation.State, refusalReason id.ID, comment string) error {
	record, err := lockRecord(ctx, r)
	if err != nil {
		return err
	}
	switch {
	case state == recommendation.Declined && record.State != recommendation.Actual:
		return apperror.NewConflict("Отказ можно записать только для актуальной рекомендации. Сейчас она в состоянии «" + recommendation.States.Label(record.State) + "»")
	case state == recommendation.Actual && record.State != recommendation.Declined:
		return apperror.NewConflict("Вернуть можно только рекомендацию, от которой клиент отказался")
	}
	entry := event{State: state, Done: record.DoneQuantity, RefusalReasonID: refusalReason, Comment: comment, Manual: true}
	if err := entry.write(ctx, r); err != nil {
		return err
	}
	return derive(ctx, []id.ID{r}, nil, entity.TypedRef{}, true)
}

func lockRecord(ctx context.Context, r id.ID) (car_recommendations.Record, error) {
	missing := func() error {
		return apperror.NewConflict("Рекомендация снята: документ, из которого она получена, отменён. Обновите список")
	}
	records, err := Records(ctx, []id.ID{r})
	if err != nil {
		return car_recommendations.Record{}, err
	}
	record, ok := records[r]
	if !ok {
		return record, missing()
	}
	if err := lockCars(ctx, record.Car()); err != nil {
		return record, err
	}
	if records, err = Records(ctx, []id.ID{r}); err != nil {
		return record, err
	}
	if record, ok = records[r]; !ok {
		return record, missing()
	}
	return record, nil
}

// Offer is a recommendation a request takes over.
type Offer struct {
	Recommendation id.ID
	// ItemID is the item of the line, nil for a whole reason.
	ItemID *id.ID
}

// CheckOffers lets a request take recommendations of its car that no other
// open request is busy with. The car stays locked until the request is stored.
func CheckOffers(ctx context.Context, request id.ID, car recommendation.Car, offers []Offer) error {
	if len(offers) == 0 {
		return nil
	}
	if !car.Known() {
		return apperror.NewValidation("Чтобы добавить рекомендации, выберите автомобиль или укажите полный VIN").WithDetail("field", "vehicleId")
	}
	list := make([]id.ID, len(offers))
	for i, o := range offers {
		list[i] = o.Recommendation
	}
	records, err := Records(ctx, list)
	if err != nil {
		return err
	}
	cars := []recommendation.Car{car}
	for _, r := range records {
		cars = append(cars, r.Car())
	}
	if err := lockCars(ctx, cars...); err != nil {
		return err
	}
	if records, err = Records(ctx, list); err != nil {
		return err
	}
	used, err := uses(ctx, distinct(slices.Clone(list)))
	if err != nil {
		return err
	}
	for _, o := range offers {
		record, ok := records[o.Recommendation]
		if !ok {
			return apperror.NewConflict("Рекомендация снята: документ, из которого она получена, отменён. Обновите список")
		}
		if !record.Car().Same(car) {
			return apperror.NewValidation("Рекомендация относится к другому автомобилю").WithDetail("field", "vehicleId")
		}
		if o.ItemID != nil && !id.IsNil(record.ItemID) && *o.ItemID != record.ItemID {
			return apperror.NewValidation("В рекомендации указана другая номенклатура. Уберите связь с рекомендацией или верните прежнюю позицию")
		}
		if record.State == recommendation.Done {
			return apperror.NewConflict("Рекомендация уже выполнена. Обновите список")
		}
		for _, u := range used[o.Recommendation] {
			if u.Request != request && u.State.Live() && u.Car.Same(car) {
				return apperror.NewConflict("Рекомендация уже добавлена в другую незакрытую заявку. Обновите список")
			}
		}
	}
	return nil
}

// OfLines finds the recommendations made from lines of documents.
func OfLines(ctx context.Context, lines []id.ID) (map[id.ID]id.ID, error) {
	rows, err := querier(ctx).Query(ctx, `SELECT line_id, recommendation_id FROM automotive_recommendation_sources WHERE line_id = ANY($1)`, lines)
	if err != nil {
		return nil, fmt.Errorf("find recommendations of a document: %w", err)
	}
	result := map[id.ID]id.ID{}
	var line, r id.ID
	if _, err := pgx.ForEachRow(rows, []any{&line, &r}, func() error {
		result[line] = r
		return nil
	}); err != nil {
		return nil, fmt.Errorf("find recommendations of a document: %w", err)
	}
	return result, nil
}
