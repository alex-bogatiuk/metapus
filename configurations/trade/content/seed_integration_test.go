//go:build integration

package content_test

import (
	"os/exec"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/logger"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

func TestSeedMakesADefaultOrganization(t *testing.T) {
	t.Run("platform and trade seed", func(t *testing.T) {
		db := sdktest.NewTenant(t, content.Trade())
		// The production command runs the platform demo seed before trade's.
		cmd := exec.CommandContext(t.Context(), "go", "run", "./cmd/trade-seed")
		cmd.Dir = "../../.."
		cmd.Env = append(cmd.Environ(),
			"DATABASE_URL="+db.Pool.Config().ConnString(), "DATABASE_URL_FILE=",
			"META_DATABASE_URL=", "META_DATABASE_URL_FILE=",
			"SEED_DEMO_DATA=true", "ADMIN_PASSWORD=disposable-test-password", "ADMIN_PASSWORD_FILE=", "ADMIN_EMAIL=seed-test@example.test",
		)
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", output)
		requireDefaultOrganization(t, db, "ORG-001", 1)
	})

	t.Run("empty and repeated demo seed", func(t *testing.T) {
		db := sdktest.NewTenant(t, content.Trade())
		env := configuration.SeedEnv{Demo: true, Pool: &postgres.Pool{Pool: db.Pool}, Logger: logger.Default()}
		require.NoError(t, content.Trade().Seed(t.Context(), env))
		first := requireDefaultOrganization(t, db, "ORG-001", 1)
		require.NoError(t, content.Trade().Seed(t.Context(), env))
		require.Equal(t, first, requireDefaultOrganization(t, db, "ORG-001", 1))
	})

	t.Run("promotes first active organization only in demo mode", func(t *testing.T) {
		db := sdktest.NewTenant(t, content.Trade())
		env := configuration.SeedEnv{Pool: &postgres.Pool{Pool: db.Pool}, Logger: logger.Default()}
		require.NoError(t, content.Trade().Seed(t.Context(), env))
		var count int
		require.NoError(t, db.Pool.QueryRow(t.Context(), `SELECT count(*) FROM cat_organizations`).Scan(&count))
		require.Zero(t, count)

		other, first, marked := id.New(), id.New(), id.New()
		_, err := db.Pool.Exec(t.Context(), `INSERT INTO cat_organizations (id, code, name, is_default, deletion_mark)
			VALUES ($1, 'Z', 'Другая', FALSE, FALSE), ($2, 'B', 'Первая активная', FALSE, FALSE), ($3, 'A', 'Помеченная', TRUE, TRUE)`, other, first, marked)
		require.NoError(t, err)
		require.NoError(t, content.Trade().Seed(t.Context(), env))
		require.NoError(t, db.Pool.QueryRow(t.Context(), `SELECT count(*) FROM cat_organizations WHERE NOT deletion_mark AND is_default`).Scan(&count))
		require.Zero(t, count)

		env.Demo = true
		require.NoError(t, content.Trade().Seed(t.Context(), env))
		require.Equal(t, first, requireDefaultOrganization(t, db, "B", 2))
		require.NoError(t, content.Trade().Seed(t.Context(), env))
		require.Equal(t, first, requireDefaultOrganization(t, db, "B", 2))
	})

	t.Run("keeps the existing default with a higher code", func(t *testing.T) {
		db := sdktest.NewTenant(t, content.Trade())
		primary, first := id.New(), id.New()
		_, err := db.Pool.Exec(t.Context(), `INSERT INTO cat_organizations (id, code, name, is_default)
			VALUES ($1, 'Z', 'Основная', TRUE), ($2, 'B', 'Первая активная', FALSE)`, primary, first)
		require.NoError(t, err)

		env := configuration.SeedEnv{Demo: true, Pool: &postgres.Pool{Pool: db.Pool}, Logger: logger.Default()}
		require.NoError(t, content.Trade().Seed(t.Context(), env))
		require.Equal(t, primary, requireDefaultOrganization(t, db, "Z", 2))

		var isDefault bool
		var version int
		err = db.Pool.QueryRow(t.Context(), `SELECT is_default, version FROM cat_organizations WHERE id = $1`, first).Scan(&isDefault, &version)
		require.NoError(t, err)
		require.False(t, isDefault)
		require.Equal(t, 1, version)
	})
}

func requireDefaultOrganization(t *testing.T, db *sdktest.Tenant, code string, active int) id.ID {
	t.Helper()
	var count, defaults int
	require.NoError(t, db.Pool.QueryRow(t.Context(), `SELECT count(*), count(*) FILTER (WHERE is_default)
		FROM cat_organizations WHERE NOT deletion_mark AND _deleted_at IS NULL`).Scan(&count, &defaults))
	require.Equal(t, active, count)
	require.Equal(t, 1, defaults)
	var organization id.ID
	var actual string
	require.NoError(t, db.Pool.QueryRow(t.Context(), `SELECT id, code FROM cat_organizations
		WHERE NOT deletion_mark AND _deleted_at IS NULL AND is_default`).Scan(&organization, &actual))
	require.Equal(t, code, actual)
	return organization
}

func TestSeedMakesAMainPriceType(t *testing.T) {
	tests := []struct {
		name      string
		giveDemo  bool
		giveRUB   bool
		giveMain  bool
		wantCount int
		wantMain  bool
	}{
		{name: "repeated_demo", giveDemo: true, giveRUB: true, wantCount: 1, wantMain: true},
		{name: "existing_main", giveDemo: true, giveRUB: true, giveMain: true, wantCount: 2},
		{name: "without_rub", giveDemo: true},
		{name: "without_demo", giveRUB: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := sdktest.NewTenant(t, content.Trade())
			ctx := t.Context()
			env := configuration.SeedEnv{Demo: tt.giveDemo, Pool: &postgres.Pool{Pool: db.Pool}, Logger: logger.Default()}
			rub := id.New()
			if tt.giveRUB {
				_, err := db.Pool.Exec(ctx, `INSERT INTO cat_currencies (id, code, name, iso_code, symbol, decimal_places, minor_multiplier)
					VALUES ($1, 'RUB', 'Рубль', 'RUB', '₽', 2, 100)`, rub)
				require.NoError(t, err)
				env.Currencies = map[string]id.ID{"RUB": rub}
			}
			if tt.giveMain {
				_, err := db.Pool.Exec(ctx, `INSERT INTO cat_price_types (code, name, currency_id, is_main)
					VALUES ('PT-EXISTING', 'Существующий основной', $1, TRUE)`, rub)
				require.NoError(t, err)
			}
			for range 2 {
				require.NoError(t, content.Trade().Seed(ctx, env))
			}
			var count int
			require.NoError(t, db.Pool.QueryRow(ctx, `SELECT count(*) FROM cat_price_types`).Scan(&count))
			require.Equal(t, tt.wantCount, count)
			if tt.wantCount == 0 {
				return
			}
			var currency id.ID
			var name string
			var isMain bool
			require.NoError(t, db.Pool.QueryRow(ctx, `SELECT currency_id, name, is_main FROM cat_price_types WHERE code = 'PT-000001'`).
				Scan(&currency, &name, &isMain))
			require.Equal(t, rub, currency)
			require.Equal(t, "Розничная", name)
			require.Equal(t, tt.wantMain, isMain)
			if tt.giveMain {
				require.NoError(t, db.Pool.QueryRow(ctx, `SELECT is_main FROM cat_price_types WHERE code = 'PT-EXISTING'`).Scan(&isMain))
				require.True(t, isMain)
			}
		})
	}
}
