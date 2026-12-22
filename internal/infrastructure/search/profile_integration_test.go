//go:build integration

package search_test

import (
	"context"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/search"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type searchTrace struct {
	queries []string
	batches int
}

func (r *searchTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	r.queries = append(r.queries, q.SQL)
	return ctx
}
func (*searchTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
func (r *searchTrace) TraceBatchStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchStartData) context.Context {
	r.batches++
	return ctx
}
func (r *searchTrace) TraceBatchQuery(_ context.Context, _ *pgx.Conn, q pgx.TraceBatchQueryData) {
	r.queries = append(r.queries, q.SQL)
}
func (*searchTrace) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData) {}

func TestGlobalSearchProfile(t *testing.T) {
	if os.Getenv("METAPUS_SEARCH_PROFILE") != "1" {
		t.Skip("opt-in search profile")
	}
	db := testsupport.NewSecurityTenants(t)[0]
	ctx := db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: []string{"profile:read"}})
	_, err := db.Pool.Exec(ctx, `CREATE TABLE test_search_profile (
 id uuid PRIMARY KEY, code text NOT NULL, name text NOT NULL,
 organization_id uuid, address text NOT NULL, parent_id uuid, is_folder bool NOT NULL DEFAULT false,
 deletion_mark bool NOT NULL DEFAULT false, version int NOT NULL DEFAULT 1,
 attributes jsonb NOT NULL DEFAULT '{}', _deleted_at timestamptz, _txid bigint NOT NULL DEFAULT 0,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
 INSERT INTO test_search_profile(id,code,name,address,attributes)
 SELECT gen_random_uuid_v7(), 'P-'||i,'Needle '||i, repeat(md5(i::text),128),jsonb_build_object('text',repeat(md5((i*3)::text),128))
 FROM generate_series(1,12000) i`)
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, "VACUUM ANALYZE test_search_profile")
	require.NoError(t, err)
	reg := metadata.NewRegistry()
	def := metadata.Inspect(testSearchItem{}, "Profile", metadata.TypeCatalog)
	def.Key, def.TableName, def.RoutePrefix, def.ReadPermission = "profile", "test_search_profile", "profiles", "profile:read"
	reg.Register(def)
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	defer engine.Stop()
	svc := search.NewService(reg, postgres.NewAuthorizedReadService(reg, engine), nil)
	trace := new(searchTrace)
	cfg := db.Pool.Config()
	cfg.ConnConfig.Tracer = trace
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	defer pool.Close()
	traced := tenant.WithTxManager(ctx, postgres.NewTxManagerFromRawPool(pool))
	for _, tc := range []struct {
		name  string
		ctx   context.Context
		query string
	}{
		{"common", ctx, "Needle"},
		{"rare", ctx, "P-11999"},
		{"cel", security.WithPolicyRules(ctx, []security.PolicyRule{&security_profile.PolicyRule{ID: id.New(), EntityName: "profile", Actions: []string{"read"}, Expression: `doc.address.startsWith("never")`, Effect: "deny", Enabled: true}}), "Needle"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trace.queries = nil
			traceCtx := tenant.WithTxManager(tc.ctx, postgres.MustGetTxManager(traced))
			want, err := svc.Search(traceCtx, tc.query, 5)
			require.NoError(t, err)
			t.Logf("SQL %d %v", len(trace.queries), trace.queries)
			require.NotEmpty(t, want.Results)
			var samples []time.Duration
			for i := range 55 {
				start := time.Now()
				got, err := svc.Search(tc.ctx, tc.query, 5)
				elapsed := time.Since(start)
				require.NoError(t, err)
				require.Equal(t, want, got)
				if i >= 5 {
					samples = append(samples, elapsed)
				}
			}
			slices.Sort(samples)
			t.Logf("%s rows=%d p50=%s p95=%s", tc.name, len(want.Results), samples[24], samples[47])
		})
	}
	// Reuse an identical row set in eight registered tables so only the
	// transport changes between sequential and batched reads.
	targets := make([]readaccess.SearchTarget, 0, 8)
	for i := range 8 {
		name := fmt.Sprintf("profile_%d", i)
		table := "test_search_" + name
		_, err := db.Pool.Exec(ctx, "CREATE TABLE "+table+" (LIKE test_search_profile INCLUDING ALL)")
		require.NoError(t, err)
		_, err = db.Pool.Exec(ctx, "INSERT INTO "+table+" SELECT * FROM test_search_profile LIMIT 1000")
		require.NoError(t, err)
		clone := def
		clone.Key, clone.Name, clone.TableName = name, name, table
		reg.Register(clone)
		targets = append(targets, readaccess.SearchTarget{Key: name, SearchColumns: []string{"name", "code"}, DisplayColumns: []string{"name", "code"}})
	}
	reader := postgres.NewAuthorizedReadService(reg, engine)
	sequential := func(ctx context.Context) ([][]readaccess.Projection, error) {
		out := make([][]readaccess.Projection, len(targets))
		for i, target := range targets {
			rows, err := reader.SearchEntities(ctx, []readaccess.SearchTarget{target}, "Needle", 5)
			if err != nil {
				return nil, err
			}
			out[i] = rows[0]
		}
		return out, nil
	}
	batch := func(ctx context.Context) ([][]readaccess.Projection, error) {
		return reader.SearchEntities(ctx, targets, "Needle", 5)
	}
	want, err := sequential(ctx)
	require.NoError(t, err)
	for _, mode := range []struct {
		name string
		run  func(context.Context) ([][]readaccess.Projection, error)
	}{{"sequential", sequential}, {"batch", batch}, {"batch", batch}, {"sequential", sequential}} {
		*trace = searchTrace{}
		got, err := mode.run(traced)
		require.NoError(t, err)
		require.Equal(t, want, got)
		t.Logf("%s SQL=%d batches=%d", mode.name, len(trace.queries), trace.batches)
		var samples []time.Duration
		for i := range 55 {
			start := time.Now()
			got, err := mode.run(ctx)
			elapsed := time.Since(start)
			require.NoError(t, err)
			require.Equal(t, want, got)
			if i >= 5 {
				samples = append(samples, elapsed)
			}
		}
		slices.Sort(samples)
		t.Logf("%s p50=%s p95=%s", mode.name, samples[24], samples[47])
	}

}
