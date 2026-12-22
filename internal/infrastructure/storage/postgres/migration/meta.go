package migration

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/jackc/pgx/v5"

	dbassets "github.com/alex-bogatiuk/metapus/db"
)

// MetaVersionTable is the goose history of the platform's migrations in the
// metadata database.
const MetaVersionTable = "goose_db_version"

// MetaSource is a configuration's part of the metadata database: migrations
// applied after the platform's, in the history
// ConfigurationVersionTable(Configuration). One metadata database serves the
// tenants of several configurations, so it may hold the parts of others.
type MetaSource struct {
	Configuration string
	Files         fs.FS
}

// RunMeta initializes and upgrades the metadata database: the platform's
// migrations, then those of configurations in the given order. A session lock
// serializes the whole run.
func RunMeta(dsn string, configurations ...MetaSource) (output string, err error) {
	sources, err := metaSources(configurations)
	if err != nil {
		return "", err
	}
	db, err := openSession(dsn)
	if err != nil {
		return "", err
	}
	defer func() { _ = db.Close() }()
	ctx := context.Background()
	if err := lockMigrations(ctx, db); err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, unlockMigrations(ctx, db)) }()

	var out strings.Builder
	for _, source := range sources {
		if _, err := source.apply(ctx, db, &out); err != nil {
			return out.String(), err
		}
	}
	return out.String(), nil
}

// CheckMeta fails unless the metadata database is at the versions this binary
// ships for the platform and configurations. It only reads the histories, so
// a process checks it at startup under its own database role.
func CheckMeta(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, configurations ...MetaSource) error {
	sources, err := metaSources(configurations)
	if err != nil {
		return err
	}
	for _, source := range sources {
		expected, err := dbassets.HighestVersion(source.files)
		if err != nil {
			return fmt.Errorf("%s migrations: %w", source.name, err)
		}
		var exists bool
		if err := db.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, source.table).Scan(&exists); err != nil {
			return fmt.Errorf("find %s: %w", source.table, err)
		}
		applied := 0
		if exists {
			if err := db.QueryRow(ctx, `SELECT COALESCE(MAX(version_id), 0) FROM `+source.table+` WHERE is_applied`).Scan(&applied); err != nil {
				return fmt.Errorf("read %s: %w", source.table, err)
			}
		}
		if applied != expected {
			return fmt.Errorf("metadata database: %s schema is at version %d, this binary expects %d; run init-meta of this configuration's tenant command",
				source.name, applied, expected)
		}
	}
	return nil
}

func metaSources(configurations []MetaSource) ([]migrationSource, error) {
	platform, err := dbassets.MetaMigrations()
	if err != nil {
		return nil, err
	}
	sources := []migrationSource{{name: "meta", table: MetaVersionTable, files: platform}}
	for _, c := range configurations {
		if !validConfigurationName(c.Configuration) {
			return nil, fmt.Errorf("invalid configuration name %q", c.Configuration)
		}
		sources = append(sources, migrationSource{name: "meta " + c.Configuration, table: ConfigurationVersionTable(c.Configuration), files: c.Files})
	}
	return sources, nil
}
