//go:build integration

package search_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/catalogs/counterparty"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/search"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// A rare pattern must keep using the trigram indexes after its statement is
// cached: PostgreSQL considers a generic plan from the sixth execution on.
func TestRareCounterpartySearchKeepsUsingIndexes(t *testing.T) {
	db := testsupport.NewSecurityTenants(t)[0]
	ctx := db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: []string{"counterparty:read"}})
	_, err := db.Pool.Exec(ctx, `INSERT INTO cat_counterparties (code,name,type,legal_form,inn,phone,email)
SELECT 'CP-'||lpad(i::text,8,'0'),'Контрагент '||md5(i::text),'customer','company',lpad((7700000000+i)::text,10,'0'),'+7 9'||i,'user'||md5(i::text)||'@example.com'
FROM generate_series(1,40000) i`)
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, "VACUUM ANALYZE cat_counterparties")
	require.NoError(t, err)

	// One connection shares its statement cache and reports its own statistics.
	cfg := db.Pool.Config()
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	defer pool.Close()
	ctx = tenant.WithTxManager(ctx, postgres.NewTxManagerFromRawPool(pool))
	fullReads := func() (scans int64) {
		_, err := pool.Exec(ctx, "SELECT pg_stat_force_next_flush()")
		require.NoError(t, err)
		require.NoError(t, pool.QueryRow(ctx, `SELECT t.seq_scan+i.idx_scan FROM pg_stat_user_tables t
JOIN pg_stat_user_indexes i USING (relid) WHERE t.relname='cat_counterparties' AND i.indexrelname IN ('cat_counterparties_pkey')`).Scan(&scans))
		return scans
	}

	reg := metadata.NewRegistry()
	def := metadata.Inspect(counterparty.Counterparty{}, "Counterparty", metadata.TypeCatalog)
	def.Key, def.TableName, def.RoutePrefix, def.ReadPermission = "counterparty", "cat_counterparties", "counterparties", "counterparty:read"
	def.SearchColumns = &metadata.SearchColumns{SearchCols: []string{"name", "code", "inn", "phone", "email"}, TitleCol: "name", SubtitleCol: "code"}
	reg.Register(def)
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	defer engine.Stop()
	global := search.NewService(reg, postgres.NewAuthorizedReadService(reg, engine), nil)
	repo := catalog_repo.NewCounterpartyRepo()

	for name, find := range map[string]func(string) int{
		"global search": func(query string) int {
			found, err := global.Search(ctx, query, 5)
			require.NoError(t, err)
			return len(found.Results)
		},
		"list": func(query string) int {
			page, err := repo.List(ctx, domain.ListFilter{Search: query, Limit: 100, SkipCount: true})
			require.NoError(t, err)
			return len(page.Items)
		},
	} {
		t.Run(name, func(t *testing.T) {
			before := fullReads()
			start := time.Now()
			for range 10 {
				require.Equal(t, 1, find("00039999"))
				require.Zero(t, find("нет-такого"))
			}
			t.Logf("%s per search", time.Since(start)/20)
			require.Equal(t, before, fullReads(), "the search read every row")
		})
	}
}
