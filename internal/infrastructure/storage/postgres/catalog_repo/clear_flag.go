package catalog_repo

import (
	"context"
	"fmt"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// ClearFlag takes a mark only one item may have, such as «Основной», off the
// items that match others: the mark is moving to the item being written. They
// are written past their service, so their new versions and their history
// records are made here, in the same transaction.
func ClearFlag(ctx context.Context, catalog entity.Definition, flag string, others squirrel.Sqlizer) error {
	query, args, err := squirrel.StatementBuilder.PlaceholderFormat(squirrel.Dollar).
		Update(catalog.Table).Set(flag, false).Set("version", squirrel.Expr("version + 1")).
		Where(squirrel.Eq{flag: true, "deletion_mark": false}).Where(others).
		Suffix("RETURNING id, version").ToSql()
	if err != nil {
		return fmt.Errorf("build clearing of %s.%s: %w", catalog.Table, flag, err)
	}
	var cleared []struct {
		ID      id.ID `db:"id"`
		Version int   `db:"version"`
	}
	if err := postgres.ReadModel(ctx, postgres.MustGetTxManager(ctx).GetQuerier(ctx), catalog.Table, &cleared, query, args...); err != nil {
		return fmt.Errorf("clear %s of %s: %w", flag, catalog.Key, err)
	}
	changes := eventlog.ObjectChanges{Fields: map[string]eventlog.FieldChange{
		flag: {Old: json.RawMessage("true"), New: json.RawMessage("false")},
	}}
	events := postgres.NewEventLogRepo()
	for _, item := range cleared {
		if err := events.Write(ctx, eventlog.CatalogEvent(eventlog.EventCatalogUpdate, catalog.Key, item.ID, item.Version, changes)); err != nil {
			return fmt.Errorf("record cleared %s of %s: %w", flag, catalog.Key, err)
		}
	}
	return nil
}
