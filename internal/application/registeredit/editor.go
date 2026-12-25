// Package registeredit changes the records of an information register by hand,
// for the registers whose declaration allows it (information.Definition.Editable).
package registeredit

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/tx"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
)

// Permission is the permission to change the records of the register key.
func Permission(key string) string { return "register:" + key + ":update" }

// Editor writes the changes. A change and the event that records it are one
// transaction: without the record there is no change.
type Editor struct {
	registers map[string]information.Declared
	txm       tx.Manager
	events    eventlog.Writer
	location  func(context.Context) (*time.Location, error)
}

// New creates the editor of the editable ones of declared. location is the
// tenant's time zone, in which the day of a period is.
func New(txm tx.Manager, events eventlog.Writer, location func(context.Context) (*time.Location, error), declared []information.Declared) *Editor {
	editable := map[string]information.Declared{}
	for _, register := range declared {
		if register.Schema().Editable {
			editable[register.Schema().Key] = register
		}
	}
	return &Editor{registers: editable, txm: txm, events: events, location: location}
}

// Change is what a person did to one record, in the JSON of the register's
// record type, the period of a register kept by day as that day. Without
// Original the record is new, without Record it
// goes.
type Change struct {
	Original json.RawMessage
	Record   json.RawMessage
	ClientIP string
}

// Apply writes change to the register key. The person must see the whole
// record, before and after: a hidden field or a record the profile does not
// admit would be changed unseen.
func (e *Editor) Apply(ctx context.Context, key string, change Change) error {
	user := appctx.GetUser(ctx)
	if user == nil || (!user.IsAdmin && !slices.Contains(user.Permissions, Permission(key))) {
		return apperror.NewForbidden("Нет права на изменение регистра")
	}
	register, ok := e.registers[key]
	if !ok {
		return apperror.NewForbidden("Записи этого регистра нельзя менять вручную")
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return apperror.NewForbidden("authorized reader is unavailable")
	}
	if options.HasHidden(ctx, key) {
		return apperror.NewValidation("Часть полей регистра отключена функциональными опциями, поэтому менять его записи нельзя")
	}
	schema := register.Schema()
	original, err := e.decode(ctx, schema, change.Original)
	if err != nil {
		return err
	}
	record, err := e.decode(ctx, schema, change.Record)
	if err != nil {
		return err
	}
	for _, row := range []information.Record{original, record} {
		if row == nil {
			continue
		}
		if err := reads.CheckRegisterRecord(ctx, key, row); err != nil {
			return err
		}
	}
	if err := checkReferences(ctx, schema, original, record); err != nil {
		return err
	}
	return e.txm.RunInTransaction(ctx, func(ctx context.Context) error {
		if err := register.Edit(ctx, original, record); err != nil {
			return err
		}
		return e.events.Write(ctx, event(schema, original, record, change.ClientIP))
	})
}

func (e *Editor) decode(ctx context.Context, schema *information.Schema, data json.RawMessage) (information.Record, error) {
	if len(data) == 0 || string(data) == "null" {
		return nil, nil
	}
	var day types.Date
	if schema.Periodicity == information.Day {
		var fields map[string]json.RawMessage
		if err := json.UnmarshalStrict(data, &fields); err != nil {
			return nil, apperror.NewInvalidRequest(err)
		}
		if period, ok := fields["period"]; ok {
			if err := json.UnmarshalStrict(period, &day); err != nil {
				return nil, apperror.NewValidation("«Период»: укажите день").WithDetail("field", "period").WithCause(err)
			}
			delete(fields, "period")
		}
		var err error
		if data, err = json.Marshal(fields); err != nil {
			return nil, fmt.Errorf("encode record: %w", err)
		}
	}
	record, ok := schema.RecordZero().(information.Record)
	if !ok {
		return nil, apperror.NewInternal(fmt.Errorf("register %s has no record type", schema.Key))
	}
	if err := json.UnmarshalStrict(data, record); err != nil {
		return nil, apperror.NewInvalidRequest(err)
	}
	if !day.IsZero() {
		loc, err := e.location(ctx)
		if err != nil {
			return nil, err
		}
		record.Header().Period = day.Start(loc)
	}
	return record, nil
}

// values are the stored values of record by column; nil has none.
func values(schema *information.Schema, record information.Record) map[string]any {
	if record == nil {
		return nil
	}
	result := map[string]any{}
	row := schema.Values(record)
	for i, column := range schema.Columns() {
		result[column] = row[i]
	}
	return result
}

// checkReferences refuses a newly chosen object the person cannot read: a
// register's table may have no foreign key to stop a wrong one.
func checkReferences(ctx context.Context, schema *information.Schema, original, record information.Record) error {
	if record == nil {
		return nil
	}
	before, after := values(schema, original), values(schema, record)
	chosen := map[string]map[id.ID]struct{}{}
	fields := map[entity.TypedRef]information.Field{}
	for _, f := range slices.Concat(schema.Dimensions, schema.Resources) {
		target, _ := after[f.Column].(id.ID)
		if f.Type != registers.FieldRef || id.IsNil(target) || before[f.Column] == any(target) {
			continue
		}
		if chosen[f.Ref] == nil {
			chosen[f.Ref] = map[id.ID]struct{}{}
		}
		chosen[f.Ref][target] = struct{}{}
		fields[entity.NewTypedRef(f.Ref, target)] = f
	}
	found, err := readaccess.ReadReferenceGroups(ctx, chosen)
	if err != nil {
		return err
	}
	for ref, rows := range found {
		for _, row := range rows {
			delete(fields, entity.NewTypedRef(ref, row.ID))
		}
	}
	for _, f := range fields {
		return apperror.NewValidation(fmt.Sprintf("«%s»: объект не найден или недоступен", f.Label)).WithDetail("field", f.JSON)
	}
	return nil
}

func event(schema *information.Schema, original, record information.Record, clientIP string) eventlog.Event {
	kind, done := eventlog.EventRegisterUpdate, "изменена"
	switch {
	case original == nil:
		kind, done = eventlog.EventRegisterCreate, "добавлена"
	case record == nil:
		kind, done = eventlog.EventRegisterDelete, "удалена"
	}
	before, after := values(schema, original), values(schema, record)
	changes := map[string]any{}
	for _, column := range schema.Columns() {
		if !reflect.DeepEqual(before[column], after[column]) {
			changes[column] = map[string]any{"old": before[column], "new": after[column]}
		}
	}
	return eventlog.Event{
		Category: eventlog.CategoryData, Severity: eventlog.SeverityInfo, EventType: kind,
		ClientIP: clientIP, EntityType: schema.Key, Changes: changes,
		Message: fmt.Sprintf("В регистре «%s» вручную %s запись", schema.Label, done),
	}
}
