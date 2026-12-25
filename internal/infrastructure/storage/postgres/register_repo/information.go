package register_repo

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// InformationStore keeps the records of declarative information registers
// in the tables their schemas name. It holds no state: the transaction comes
// from the context.
type InformationStore struct {
	builder squirrel.StatementBuilderType
}

// NewInformationStore creates the store.
func NewInformationStore() *InformationStore {
	return &InformationStore{builder: squirrel.StatementBuilder.PlaceholderFormat(squirrel.Dollar)}
}

// Upsert writes the record, replacing the one with its key.
func (s *InformationStore) Upsert(ctx context.Context, schema *information.Schema, record information.Record) error {
	columns := schema.Columns()
	updates := make([]string, 0, len(schema.Resources)+2)
	for _, c := range append(schema.ResourceColumns(), headerUpdates(schema)...) {
		updates = append(updates, fmt.Sprintf("%s = EXCLUDED.%s", quote(c), quote(c)))
	}
	q := s.builder.Insert(quote(schema.Table)).Columns(quoted(columns)...).Values(schema.Values(record)...).
		Suffix(fmt.Sprintf("ON CONFLICT (%s) DO UPDATE SET %s", strings.Join(quoted(schema.KeyColumns()), ", "), strings.Join(updates, ", ")))
	if schema.HasTypedRefs() {
		return s.writeWithReferences(ctx, schema, []information.Record{record}, q)
	}
	return s.writeIndependent(ctx, schema, q)
}

// headerUpdates are the header columns a replaced record takes over besides
// its key: none but the recorder, which an Independent register has not.
func headerUpdates(schema *information.Schema) []string {
	if schema.Mode == information.Recorder {
		return []string{"recorder_id", "recorder_type"}
	}
	return nil
}

// DeleteKey removes the record with the key of record.
func (s *InformationStore) DeleteKey(ctx context.Context, schema *information.Schema, record information.Record) error {
	eq := squirrel.Eq{}
	for i, value := range schema.KeyValues(record) {
		eq[quote(schema.KeyColumns()[i])] = value
	}
	return s.writeIndependent(ctx, schema, s.builder.Delete(quote(schema.Table)).Where(eq))
}

// InsertRecords writes a document's records; a key another record holds is
// a conflict the user sees.
func (s *InformationStore) InsertRecords(ctx context.Context, schema *information.Schema, records []information.Record) error {
	if len(records) == 0 {
		return nil
	}
	q := s.builder.Insert(quote(schema.Table)).Columns(quoted(schema.Columns())...)
	for _, r := range records {
		q = q.Values(schema.Values(r)...)
	}
	var err error
	if schema.HasTypedRefs() {
		err = s.writeWithReferences(ctx, schema, records, q)
	} else {
		err = s.exec(ctx, q)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return apperror.NewBusinessRule(apperror.CodeDuplicate,
			fmt.Sprintf("«%s» уже хранит запись с таким периодом и измерениями", schema.Label)).WithCause(err)
	}
	return err
}

// DeleteRecorder removes the records of a document.
func (s *InformationStore) DeleteRecorder(ctx context.Context, schema *information.Schema, recorderID id.ID) error {
	return s.exec(ctx, s.builder.Delete(quote(schema.Table)).Where(squirrel.Eq{"recorder_id": recorderID}))
}

// SelectSliceLast reads the latest record at or before at per combination.
// Dimension conditions select the combinations. Resource conditions hold for
// the latest record itself: an indexed resource finds the combinations that
// ever had the value, the slice is taken for them, and only latest records
// that still have it remain.
func (s *InformationStore) SelectSliceLast(ctx context.Context, schema *information.Schema, at time.Time, filter information.Filter, dst any) error {
	dims := quoted(schema.DimensionColumns())
	keys, resources := splitFilter(schema, filter)
	q := s.builder.Select(quoted(schema.Columns())...).From(quote(schema.Table)).Where(keys)
	if !schema.Periodic() {
		return s.selectInto(ctx, q.Where(resources).OrderBy(dims...), dst)
	}
	last, err := schema.StoredPeriod(ctx, s, at)
	if err != nil {
		return err
	}
	period := squirrel.LtOrEq{"period": last}
	q = q.Where(period)
	if len(dims) == 0 {
		q = q.OrderBy("period DESC").Limit(1)
	} else {
		if len(resources) > 0 {
			// Nested builders keep "?" placeholders; the outer one numbers them.
			candidates := squirrel.Select(dims...).From(quote(schema.Table)).
				Where(keys).Where(resources).Where(period)
			q = q.Where(squirrel.Expr("("+strings.Join(dims, ", ")+") IN (?)", candidates))
		}
		q = q.Options("DISTINCT ON (" + strings.Join(dims, ", ") + ")").OrderBy(append(dims, "period DESC")...)
	}
	if len(resources) == 0 {
		return s.selectInto(ctx, q, dst)
	}
	inner := q.PlaceholderFormat(squirrel.Question)
	outer := s.builder.Select(quoted(schema.Columns())...).FromSelect(inner, "slice").Where(resources).OrderBy(dims...)
	return s.selectInto(ctx, outer, dst)
}

// splitFilter separates conditions on dimensions from conditions on indexed
// resources; Register.query admits no other column.
func splitFilter(schema *information.Schema, filter information.Filter) (keys, resources squirrel.And) {
	for column, value := range filter {
		cond := registerCondition(column, value)
		if schema.IsDimension(column) {
			keys = append(keys, cond)
		} else {
			resources = append(resources, cond)
		}
	}
	return keys, resources
}

// SelectRecords reads the records the filter selects in [from, to].
func (s *InformationStore) SelectRecords(ctx context.Context, schema *information.Schema, filter information.Filter, from, to time.Time, dst any) error {
	keys, resources := splitFilter(schema, filter)
	q := s.builder.Select(quoted(schema.Columns())...).From(quote(schema.Table)).Where(keys).Where(resources)
	if schema.Periodic() {
		if !from.IsZero() {
			first, err := schema.StoredPeriod(ctx, s, from)
			if err != nil {
				return err
			}
			q = q.Where(squirrel.GtOrEq{"period": first})
		}
		if !to.IsZero() {
			q = q.Where(squirrel.LtOrEq{"period": to})
		}
	}
	return s.selectInto(ctx, q.OrderBy(quoted(schema.KeyColumns())...), dst)
}

// SelectRecorder reads a document's records.
func (s *InformationStore) SelectRecorder(ctx context.Context, schema *information.Schema, recorderID id.ID, dst any) error {
	q := s.builder.Select(quoted(schema.Columns())...).From(quote(schema.Table)).
		Where(squirrel.Eq{"recorder_id": recorderID}).OrderBy(quoted(schema.KeyColumns())...)
	return s.selectInto(ctx, q, dst)
}

// LockInformationRegister holds the writer lock until the current transaction ends.
func LockInformationRegister(ctx context.Context, schema *information.Schema, shared bool) error {
	tx := postgres.MustGetTxManager(ctx).GetTx(ctx)
	if tx == nil {
		return fmt.Errorf("information register lock requires a transaction")
	}
	return postgres.LockRelation(ctx, tx, schema.Table, shared, 10*time.Second)
}

func (s *InformationStore) writeIndependent(ctx context.Context, schema *information.Schema, q squirrel.Sqlizer) error {
	return s.underWriterLock(ctx, schema, func(ctx context.Context) error { return s.exec(ctx, q) })
}

// underWriterLock runs write so that it does not meet a file being loaded
// into an Import register.
func (s *InformationStore) underWriterLock(ctx context.Context, schema *information.Schema, write func(context.Context) error) error {
	if !schema.Import {
		return write(ctx)
	}
	return postgres.MustGetTxManager(ctx).RunInTransaction(ctx, func(ctx context.Context) error {
		if err := LockInformationRegister(ctx, schema, true); err != nil {
			if errors.Is(err, postgres.ErrRelationBusy) {
				return (&apperror.AppError{Code: apperror.CodeImportInProgress, Message: "Регистр занят загрузкой", HTTPStatus: http.StatusConflict}).WithCause(err)
			}
			return err
		}
		return write(ctx)
	})
}

// ReplaceRecord deletes original, compared in every column, and inserts record.
func (s *InformationStore) ReplaceRecord(ctx context.Context, schema *information.Schema, original, record information.Record) error {
	return postgres.MustGetTxManager(ctx).RunInTransaction(ctx, func(ctx context.Context) error {
		return s.underWriterLock(ctx, schema, func(ctx context.Context) error {
			if original != nil {
				same := squirrel.Eq{}
				for i, value := range schema.Values(original) {
					same[quote(schema.Columns()[i])] = value
				}
				sql, args, err := s.builder.Delete(quote(schema.Table)).Where(same).ToSql()
				if err != nil {
					return fmt.Errorf("build statement: %w", err)
				}
				deleted, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, sql, args...)
				if err != nil {
					return fmt.Errorf("delete %s record: %w", schema.Key, err)
				}
				if deleted.RowsAffected() == 0 {
					conflict := apperror.NewConcurrentModification(schema.Key, "")
					conflict.Message = "Запись уже изменена или удалена. Обновите список и повторите правку."
					return conflict
				}
			}
			if record == nil {
				return nil
			}
			err := s.InsertRecords(ctx, schema, []information.Record{record})
			if postgres.IsForeignKeyViolation(err) {
				return apperror.NewValidation("Запись ссылается на объект, которого нет").WithCause(err)
			}
			return err
		})
	})
}

func (s *InformationStore) exec(ctx context.Context, q squirrel.Sqlizer) error {
	sql, args, err := q.ToSql()
	if err != nil {
		return fmt.Errorf("build statement: %w", err)
	}
	_, err = postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, sql, args...)
	return err
}

func (s *InformationStore) selectInto(ctx context.Context, q squirrel.SelectBuilder, dst any) error {
	return (&AccumulationStore{builder: s.builder}).selectInto(ctx, "information", q, dst)
}

// Location is the tenant's time zone.
func (*InformationStore) Location(ctx context.Context) (*time.Location, error) {
	return postgres.TenantLocation(ctx)
}

var _ information.Store = (*InformationStore)(nil)

// Lock each target until the register write commits. A polymorphic column
// cannot use a foreign key to a single table.
func (s *InformationStore) writeWithReferences(ctx context.Context, schema *information.Schema, records []information.Record, stmt squirrel.Sqlizer) error {
	targets := map[string]map[id.ID]string{}
	if err := schema.CollectTypedRefTargets(records, targets); err != nil {
		return err
	}
	for table, keys := range targets {
		for key := range keys {
			if postgres.IsTypedRefLocked(ctx, table, key) {
				delete(keys, key)
			}
		}
		if len(keys) == 0 {
			delete(targets, table)
		}
	}
	if len(targets) == 0 {
		return s.exec(ctx, stmt)
	}
	tx := postgres.MustGetTxManager(ctx)
	return tx.RunInTransaction(ctx, func(ctx context.Context) error {
		for _, table := range schema.OrderedTables(targets) {
			if err := postgres.LockTypedReferences(ctx, table, targets[table], id.ID{}, postgres.MissingObject); err != nil {
				return err
			}
		}
		return s.exec(ctx, stmt)
	})
}

// LockTypedRefs validates and locks planned polymorphic targets in global
// reference lock order and marks them locked in ctx.
func (s *InformationStore) LockTypedRefs(
	ctx context.Context,
	order func(map[string]map[id.ID]string) []string,
	source entity.TypedRef,
	exists bool,
	refs []posting.PlannedTypedRef,
) (context.Context, error) {
	return lockPlannedTypedRefs(ctx, order, source, exists, refs)
}

func lockPlannedTypedRefs(
	ctx context.Context,
	order func(map[string]map[id.ID]string) []string,
	source entity.TypedRef,
	exists bool,
	refs []posting.PlannedTypedRef,
) (context.Context, error) {
	targets := map[string]map[id.ID]string{}
	locked := map[string]map[id.ID]bool{}
	markLocked := func(table string, key id.ID) {
		if locked[table] == nil {
			locked[table] = map[id.ID]bool{}
		}
		locked[table][key] = true
	}
	for _, item := range refs {
		if item.Ref.Validate() != nil {
			return ctx, apperror.NewValidation("Недопустимая ссылка").WithDetail("field", item.Field)
		}
		if item.Table == "" {
			continue
		}
		markLocked(item.Table, item.Ref.ID)
		if !exists && item.Ref == source {
			continue
		}
		if postgres.IsTypedRefLocked(ctx, item.Table, item.Ref.ID) {
			continue
		}
		if targets[item.Table] == nil {
			targets[item.Table] = map[id.ID]string{}
		}
		targets[item.Table][item.Ref.ID] = item.Field
	}
	for _, table := range order(targets) {
		if err := postgres.LockTypedReferences(ctx, table, targets[table], id.ID{}, postgres.MissingMovementTarget); err != nil {
			return ctx, err
		}
	}
	return postgres.WithLockedTypedRefs(ctx, locked), nil
}
