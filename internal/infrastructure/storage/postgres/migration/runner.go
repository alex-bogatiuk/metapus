// Package migration provides reusable goose migration execution using the Go library API.
// Works in distroless containers (no goose CLI needed).
//
// A tenant database gets migrations from sources embedded in the binary
// (see dbassets), each with a goose history of its own:
//   - the platform's (db/migrations), in goose_db_version_platform;
//   - its configuration's (db/configuration/<name>), in
//     goose_db_version_<name>; a tenant database holds one configuration's
//     migrations for life;
//   - its optional add-on's, in a separate goose_db_version_<name>;
//   - the client extension modules' (db/extensions/<module>), versions
//     10000+, in goose_db_version_extensions.
//
// The metadata database has histories of its own (RunMeta).
package migration

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"strings"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"

	dbassets "github.com/alex-bogatiuk/metapus/db"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
)

const (
	// PlatformVersionTable is the goose history of the platform's migrations.
	PlatformVersionTable = "goose_db_version_platform"
	// ExtensionsVersionTable is the goose history of the extension modules'
	// migrations.
	ExtensionsVersionTable = "goose_db_version_extensions"
)

var configurationName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// validConfigurationName is configuration.ValidName.
func validConfigurationName(name string) bool {
	return configurationName.MatchString(name) && name != "platform" && name != "extensions"
}

// ConfigurationVersionTable is the goose history of configuration name's
// migrations in a tenant database and of its meta migrations in the metadata
// database.
func ConfigurationVersionTable(name string) string { return "goose_db_version_" + name }

// WithConfiguration makes Run apply configuration name's tenant migrations
// after the platform's; source is nil when the configuration ships none. A
// database that holds another configuration's migrations is refused. Without
// it Run applies the platform's and the extensions' migrations to a database
// of any configuration.
func WithConfiguration(name string, source fs.FS) Option {
	return func(o *options) {
		o.configuration = name
		o.configurationSource = source
	}
}

// WithAddOn makes Run apply the tenant migrations of add-on name, built on
// the configuration of WithConfiguration, after the configuration's in a
// goose history of their own; source is nil when the add-on ships none. A
// database that holds another add-on's migrations is refused.
func WithAddOn(name string, source fs.FS) Option {
	return func(o *options) {
		o.addOn = name
		o.addOnSource = source
	}
}

// Result is what Run applied.
type Result struct {
	// Output lists every migration applied and every step taken.
	Output string
	// Schema is the database's migration state after the run.
	Schema tenant.Schema
}

// RunAll is Run that returns only its output.
func RunAll(dsn string, opts ...Option) (output string, err error) {
	result, err := Run(dsn, opts...)
	return result.Output, err
}

// Run migrates a tenant database in order: platform, base configuration,
// add-on and extension modules. It then syncs permissions and checks the
// declarative accumulation and information registers supplied as options. A
// session lock serializes the whole run, starting before the history check.
func Run(dsn string, opts ...Option) (result Result, err error) {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	result.Schema.Configuration = o.configuration
	result.Schema.AddOn = o.addOn
	if o.configuration != "" && !validConfigurationName(o.configuration) {
		return result, fmt.Errorf("invalid configuration name %q", o.configuration)
	}
	if o.addOn != "" && (o.configuration == "" || !validConfigurationName(o.addOn) || o.addOn == o.configuration) {
		return result, fmt.Errorf("invalid add-on %q of configuration %q", o.addOn, o.configuration)
	}
	db, err := openSession(dsn)
	if err != nil {
		return result, err
	}
	defer func() { _ = db.Close() }()

	var out strings.Builder
	defer func() { result.Output = out.String() }()
	ctx := context.Background()

	if err := lockMigrations(ctx, db); err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, unlockMigrations(ctx, db)) }()

	if o.configuration != "" {
		if err := refuseOtherConfigurations(ctx, db, o.configuration, o.addOn); err != nil {
			return result, err
		}
		// A configuration or add-on without migrations still marks the
		// database as its own with an empty history.
		if o.configurationSource == nil {
			if err := ensureHistory(ctx, db, ConfigurationVersionTable(o.configuration)); err != nil {
				return result, err
			}
		}
		if o.addOn != "" && o.addOnSource == nil {
			if err := ensureHistory(ctx, db, ConfigurationVersionTable(o.addOn)); err != nil {
				return result, err
			}
		}
	}
	sources, err := tenantSources(o)
	if err != nil {
		return result, err
	}
	for _, source := range sources {
		version, err := source.apply(ctx, db, &out)
		if err != nil {
			return result, err
		}
		switch source.table {
		case PlatformVersionTable:
			result.Schema.Version = int(version)
		case ConfigurationVersionTable(o.configuration):
			result.Schema.ConfigurationVersion = int(version)
		case ConfigurationVersionTable(o.addOn):
			result.Schema.AddOnVersion = int(version)
		}
	}
	if len(o.permissions) > 0 {
		synced, serr := SyncPermissions(ctx, db, o.permissions)
		if serr != nil {
			return result, serr
		}
		fmt.Fprintf(&out, "[permissions] %d created and granted to %s, %d regrouped\n",
			len(synced.Created), AdminRoleCode, len(synced.Updated))
	}
	if o.syncRoles {
		synced, serr := SyncRoles(ctx, db, o.roles)
		if serr != nil {
			return result, serr
		}
		fmt.Fprintf(&out, "[roles] %d created, %d permissions granted, %d revoked\n", synced.Created, synced.Granted, synced.Revoked)
	}
	if len(o.registers) > 0 {
		if err := CheckAccumulationRegisters(ctx, db, o.registers); err != nil {
			return result, err
		}
		fmt.Fprintf(&out, "[registers] %d accumulation registers match their tables\n", len(o.registers))
	}
	if len(o.information) > 0 {
		if err := CheckInformationRegisters(ctx, db, o.information); err != nil {
			return result, err
		}
		fmt.Fprintf(&out, "[registers] %d information registers match their tables\n", len(o.information))
	}
	return result, nil
}

// migrationSource is one migration source of a database with its goose
// history.
type migrationSource struct {
	name  string
	table string
	files fs.FS
	// outOfOrder lets a lower version apply after a higher one: extension
	// modules land in any order.
	outOfOrder bool
}

func (s migrationSource) provider(db *sql.DB) (*goose.Provider, error) {
	provider, err := goose.NewProvider(goose.DialectPostgres, db, s.files,
		goose.WithTableName(s.table), goose.WithAllowOutofOrder(s.outOfOrder), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		return nil, fmt.Errorf("create goose provider for %s: %w", s.name, err)
	}
	return provider, nil
}

// apply applies the source's pending migrations, listing them in out, and
// returns the version the database is at.
func (s migrationSource) apply(ctx context.Context, db *sql.DB, out *strings.Builder) (int64, error) {
	provider, err := s.provider(db)
	if err != nil {
		return 0, err
	}
	results, uperr := provider.Up(ctx)
	for _, r := range results {
		if r.Error != nil {
			fmt.Fprintf(out, "[%s] migration %d FAILED: %v\n", s.name, r.Source.Version, r.Error)
		} else {
			fmt.Fprintf(out, "[%s] migration %d applied (%.2fms)\n", s.name, r.Source.Version, r.Duration.Seconds()*1000)
		}
	}
	if uperr != nil {
		return 0, fmt.Errorf("%s migrations: %w", s.name, uperr)
	}
	version, err := provider.GetDBVersion(ctx)
	if err != nil {
		return 0, fmt.Errorf("%s schema version: %w", s.name, err)
	}
	return version, nil
}

// tenantSources lists a tenant database's migration sources in the order
// they apply: the platform's, the configuration's, the add-on's, the
// extension modules'.
func tenantSources(o options) ([]migrationSource, error) {
	platform, err := dbassets.PlatformMigrations()
	if err != nil {
		return nil, err
	}
	sources := []migrationSource{{name: "platform", table: PlatformVersionTable, files: platform}}
	if o.configurationSource != nil {
		sources = append(sources, migrationSource{name: o.configuration, table: ConfigurationVersionTable(o.configuration), files: o.configurationSource})
	}
	if o.addOn != "" && o.addOnSource != nil {
		sources = append(sources, migrationSource{name: o.addOn, table: ConfigurationVersionTable(o.addOn), files: o.addOnSource})
	}
	extensions, err := dbassets.ExtensionMigrations()
	if err != nil {
		return nil, err
	}
	if names, _ := fs.Glob(extensions, "*.sql"); len(names) > 0 {
		sources = append(sources, migrationSource{name: "extensions", table: ExtensionsVersionTable, files: extensions, outOfOrder: true})
	}
	return sources, nil
}

// refuseOtherConfigurations fails when the database keeps the goose history
// of a configuration other than configuration and its add-on addOn.
func refuseOtherConfigurations(ctx context.Context, db *sql.DB, configuration, addOn string) error {
	rows, err := db.QueryContext(ctx, `
		SELECT tablename FROM pg_tables
		WHERE schemaname = current_schema() AND tablename LIKE 'goose\_db\_version\_%'
		ORDER BY tablename`)
	if err != nil {
		return fmt.Errorf("list goose histories: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			return err
		}
		if table == PlatformVersionTable || table == ExtensionsVersionTable || table == ConfigurationVersionTable(configuration) ||
			addOn != "" && table == ConfigurationVersionTable(addOn) {
			continue
		}
		return fmt.Errorf("%w: the database holds the migrations of configuration %q, not %q",
			tenant.ErrConfigurationMismatch, strings.TrimPrefix(table, "goose_db_version_"), configuration)
	}
	return rows.Err()
}

// ensureHistory creates a missing goose history with version 0. The caller
// holds the session lock, and the transaction commits the table and row together.
func ensureHistory(ctx context.Context, db *sql.DB, table string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return tx.Rollback()
	}
	store, err := database.NewStore(database.DialectPostgres, table)
	if err != nil {
		return err
	}
	if err := store.CreateVersionTable(ctx, tx); err != nil {
		return fmt.Errorf("create %s: %w", table, err)
	}
	if err := store.Insert(ctx, tx, database.InsertRequest{Version: 0}); err != nil {
		return fmt.Errorf("initialize %s: %w", table, err)
	}
	return tx.Commit()
}

// openSession gives goose and the other migration steps one private session.
// The DSN must pin a PostgreSQL backend for the whole run: connect directly
// or use PgBouncer in session pooling mode.
// A replacement connection would lose the lock and invalidate the history check.
func openSession(dsn string) (*sql.DB, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("open migration database: %w", err)
	}
	var connected atomic.Bool
	db := stdlib.OpenDB(*cfg, stdlib.OptionBeforeConnect(func(context.Context, *pgx.ConnConfig) error {
		if connected.Swap(true) {
			return errors.New("migration session was lost")
		}
		return nil
	}))
	db.SetMaxOpenConns(1)
	return db, nil
}

func lockMigrations(ctx context.Context, db *sql.DB) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("connect for migrations: %w", err)
	}
	_, lockErr := conn.ExecContext(ctx, `SELECT pg_advisory_lock(hashtext('metapus_migrations'))`)
	// Return the session to the private pool so goose can use the same
	// connection and acquire its transaction-level SQL locks on it.
	if err := errors.Join(lockErr, conn.Close()); err != nil {
		return fmt.Errorf("lock migrations: %w", err)
	}
	return nil
}

func unlockMigrations(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `SELECT pg_advisory_unlock(hashtext('metapus_migrations'))`); err != nil {
		return fmt.Errorf("unlock migrations: %w", err)
	}
	return nil
}
