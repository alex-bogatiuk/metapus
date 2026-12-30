//go:build integration

package content_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/migration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

func TestInvoiceOwnedMigration(t *testing.T) {
	cfg := content.Trade()
	db := sdktest.NewTenant(t, cfg)
	ctx := db.AdminContext()
	sqlDB := stdlib.OpenDBFromPool(db.Pool)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	migrations, err := goose.NewProvider(goose.DialectPostgres, sqlDB, cfg.Migrations(),
		goose.WithTableName(migration.ConfigurationVersionTable(cfg.Name())), goose.WithDisableGlobalRegistry(true))
	require.NoError(t, err)
	check := func(want bool) {
		t.Helper()
		for _, table := range []string{"doc_payment_invoices", "sys_trade_sbp", "sys_trade_invoice_matches", "doc_bank_receipts", "reg_funds_movements"} {
			var exists bool
			require.NoError(t, sqlDB.QueryRowContext(ctx, "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists))
			require.Equal(t, want || table == "doc_bank_receipts" || table == "reg_funds_movements", exists, table)
		}
	}
	check(true)
	_, err = migrations.DownTo(ctx, 16)
	require.NoError(t, err)
	check(false)
	_, err = migrations.Up(ctx)
	require.NoError(t, err)
	check(true)
}

func TestInvoiceNotificationRoute(t *testing.T) {
	cfg := content.Trade()
	server, err := cfg.Server(t.Context(), configuration.ServerEnv{})
	require.NoError(t, err)
	t.Setenv("TRADE_SBP_CHANNELS", "demo="+id.New().String())
	router := sdktest.NewRouter(sdktest.Compose(cfg), server.RouteModules...)
	for _, tt := range []struct{ path, header string }{
		{"unassigned", ""}, {"demo?tenant=" + id.New().String(), ""}, {"demo", id.New().String()},
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/trade/sbp/"+tt.path, nil)
		if tt.header != "" {
			r.Header.Set("X-Tenant-ID", tt.header)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		require.Equal(t, http.StatusNotFound, w.Code)
	}
}
