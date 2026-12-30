//go:build integration

package content_test

import (
	"testing"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/migration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

func TestClosingOwnedMigrationAndImmutabilityTriggers(t *testing.T) {
	cfg := content.Trade()
	db := sdktest.NewTenant(t, cfg)
	ctx := db.AdminContext()
	sqlDB := stdlib.OpenDBFromPool(db.Pool)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })

	migrations, err := goose.NewProvider(
		goose.DialectPostgres,
		sqlDB,
		cfg.Migrations(),
		goose.WithTableName(migration.ConfigurationVersionTable(cfg.Name())),
		goose.WithDisableGlobalRegistry(true),
	)
	require.NoError(t, err)

	tables := []string{
		"cat_organizations__trade",
		"cat_counterparties__trade",
		"doc_tax_invoices",
		"doc_tax_invoices__lines",
		"doc_tax_corrections",
		"doc_tax_corrections__lines",
		"sys_trade_tax_revisions",
		"sys_trade_edo_transmissions",
		"sys_trade_edo_events",
	}
	check := func(want bool) {
		t.Helper()
		for _, table := range tables {
			var exists bool
			require.NoError(t, sqlDB.QueryRowContext(ctx, "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists))
			require.Equal(t, want, exists, table)
		}
		// Unrelated existing table stays intact on down migration.
		var giExists bool
		require.NoError(t, sqlDB.QueryRowContext(ctx, "SELECT to_regclass('doc_goods_issues') IS NOT NULL").Scan(&giExists))
		require.True(t, giExists)
	}

	check(true)

	// Verify append-only immutability trigger on sys_trade_tax_revisions rejects UPDATE and DELETE.
	revID, docID := id.New(), id.New()
	_, err = db.Pool.Exec(ctx, `INSERT INTO sys_trade_tax_revisions
		(id, doc_kind, document_id, revision_no, revision_date, doc_function, reason,
		 snapshot_json, snapshot_sha256, xml_format, xml_file_id, xml_bytes, xml_sha256, issued_by)
		VALUES ($1,'tax_invoice',$2,0,now(),'upd_1','','{}','abc','5.03','f1','<x/>'::bytea,'def',$3)`,
		revID, docID, id.New())
	require.NoError(t, err)

	_, err = db.Pool.Exec(ctx, `UPDATE sys_trade_tax_revisions SET reason = 'tampered' WHERE id = $1`, revID)
	require.Error(t, err, "UPDATE on immutable tax revision must fail")
	_, err = db.Pool.Exec(ctx, `DELETE FROM sys_trade_tax_revisions WHERE id = $1`, revID)
	require.Error(t, err, "DELETE on immutable tax revision must fail")

	// Clean DownTo 17 -> Up cycle restores all R04 objects cleanly.
	_, err = migrations.DownTo(ctx, 17)
	require.NoError(t, err)
	check(false)

	_, err = migrations.Up(ctx)
	require.NoError(t, err)
	check(true)
}
