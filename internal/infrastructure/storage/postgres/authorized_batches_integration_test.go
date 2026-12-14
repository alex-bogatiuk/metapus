//go:build integration

package postgres_test

import (
	"context"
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
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type readTrace struct{ queries []pgx.TraceQueryStartData }

func (r *readTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	r.queries = append(r.queries, data)
	return ctx
}

func (*readTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

type readTarget struct {
	ID      id.ID     `db:"id" json:"id"`
	Org     id.ID     `db:"org" json:"org"`
	Number  string    `db:"number" json:"number"`
	Date    time.Time `db:"date" json:"date"`
	Blocked bool      `db:"blocked" json:"blocked"`
	Amount  int64     `db:"total_amount" json:"totalAmount"`
	Preview string    `db:"preview" json:"preview"`
}

func (r *readTarget) GetID() id.ID { return r.ID }

func TestAuthorizedReadIDBatches(t *testing.T) {
	db := testsupport.NewSecurityTenants(t)[0]
	reg := metadata.NewRegistry()
	def := metadata.Inspect(readTarget{}, "ReadTarget", metadata.TypeDocument)
	def.Key, def.TableName, def.ReadPermission = "read_target", "read_target", "target:read"
	def.RLSDimensions = map[string]string{"organization": "org"}
	reg.Register(def)
	ctx := db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: []string{"target:read"}})
	_, err := db.Pool.Exec(ctx, "create table read_target(id uuid,org uuid,number text,date timestamptz,blocked bool)")
	require.NoError(t, err)
	refs := make([]domain.RefResolveRequest, readaccess.IDBatchSize+1)
	for k := range refs {
		refs[k] = domain.RefResolveRequest{RefType: def.Name, RefID: id.New()}
	}
	org := id.New()
	_, err = db.Pool.Exec(ctx, `insert into read_target values($1,$4,'FLS',now(),false),($2,$4,'CEL',now(),true),($3,$5,'RLS',now(),false)`, refs[0].RefID, refs[1].RefID, refs[2].RefID, org, id.New())
	require.NoError(t, err)
	trace := new(readTrace)
	cfg := db.Pool.Config()
	cfg.ConnConfig.Tracer = trace
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	defer pool.Close()
	ctx = tenant.WithTxManager(ctx, postgres.NewTxManagerFromRawPool(pool))
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	defer engine.Stop()
	ctx = readaccess.WithService(ctx, postgres.NewAuthorizedReadService(reg, engine))
	ctx = security.WithDataScope(ctx, &security.DataScope{Dimensions: map[string][]string{"organization": {org.String()}}})
	ctx = security.WithFieldPolicies(ctx, map[string]*security.FieldPolicy{"read_target:read": {AllowedFields: []string{"*", "-number"}}})
	ctx = security.WithPolicyRules(ctx, []security.PolicyRule{&security_profile.PolicyRule{ID: id.New(), EntityName: def.Key, Actions: []string{"read"}, Expression: "doc.blocked == true", Effect: "deny", Enabled: true}})
	resolver := postgres.NewPresentationResolver(reg)
	for n, want := range map[int]int{readaccess.IDBatchSize: 1, readaccess.IDBatchSize + 1: 2} {
		trace.queries = nil
		got, err := resolver.ResolveRefs(ctx, refs[:n])
		require.NoError(t, err)
		require.Len(t, got, 1)
		require.Equal(t, refs[0].RefID, got[0].RefID)
		require.Empty(t, got[0].Number)
		require.NotContains(t, got[0].Presentation, "FLS")
		require.Len(t, trace.queries, want)
		for k, q := range trace.queries {
			require.Regexp(t, `id = ANY\(\$[0-9]+::uuid\[\]\)`, q.SQL)
			require.NotContains(t, q.SQL, "total_amount")
			require.NotContains(t, q.SQL, "preview")
			require.IsType(t, []id.ID{}, q.Args[len(q.Args)-1])
			require.Len(t, q.Args[len(q.Args)-1], min(n-k*readaccess.IDBatchSize, readaccess.IDBatchSize))
		}
	}
}
