package migration

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
)

// AppliedSchema reads the migration state of a tenant database of
// configuration with add-on addOn (empty without one) from its goose
// histories, without migrating it. A history the database lacks is at
// version 0.
func AppliedSchema(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, configuration, addOn string) (tenant.Schema, error) {
	schema := tenant.Schema{Configuration: configuration, AddOn: addOn}
	histories := []struct {
		table   string
		version *int
	}{{PlatformVersionTable, &schema.Version}, {ConfigurationVersionTable(configuration), &schema.ConfigurationVersion}}
	if addOn != "" {
		histories = append(histories, struct {
			table   string
			version *int
		}{ConfigurationVersionTable(addOn), &schema.AddOnVersion})
	}
	for _, history := range histories {
		table := pgx.Identifier{history.table}.Sanitize()
		var exists bool
		if err := db.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&exists); err != nil {
			return tenant.Schema{}, fmt.Errorf("look up %s: %w", history.table, err)
		}
		if !exists {
			continue
		}
		if err := db.QueryRow(ctx, `SELECT COALESCE(MAX(version_id), 0) FROM `+table+` WHERE is_applied`).Scan(history.version); err != nil {
			return tenant.Schema{}, fmt.Errorf("read %s: %w", history.table, err)
		}
	}
	return schema, nil
}
