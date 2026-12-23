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

type readTrace struct {
	queries []pgx.TraceQueryStartData
	batches int
}

func (r *readTrace) TraceBatchStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchStartData) context.Context {
	r.batches++
	return ctx
}
func (r *readTrace) TraceBatchQuery(_ context.Context, _ *pgx.Conn, q pgx.TraceBatchQueryData) {
	r.queries = append(r.queries, pgx.TraceQueryStartData{SQL: q.SQL, Args: q.Args})
}
func (*readTrace) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData) {}

func (r *readTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	r.queries = append(r.queries, data)
	return ctx
}

func (*readTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

type readTarget struct {
	ID      id.ID     `db:"id" json:"id" meta:"type:id"`
	Org     id.ID     `db:"org" json:"org" meta:"ref:organization"`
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
	base := ctx
	ctx = security.WithDataScope(ctx, &security.DataScope{Dimensions: map[string][]string{"organization": {org.String()}}})
	ctx = security.WithFieldPolicies(ctx, map[string]*security.FieldPolicy{"read_target:read": {AllowedFields: []string{"*", "-number"}}})
	ctx = security.WithPolicyRules(ctx, []security.PolicyRule{&security_profile.PolicyRule{ID: id.New(), EntityName: def.Key, Actions: []string{"read"}, Expression: "doc.blocked == true", Effect: "deny", Enabled: true}})
	resolver := postgres.NewPresentationResolver(reg)
	for n, want := range map[int]int{0: 0, 1: 1, readaccess.IDBatchSize: 1, readaccess.IDBatchSize + 1: 2} {
		trace.queries = nil
		input := refs[:n:n]
		if n > 0 {
			input = append(input, refs[0])
		}
		got, err := resolver.ResolveRefs(ctx, input)
		require.NoError(t, err)
		if n == 0 {
			require.Empty(t, got)
			require.Empty(t, trace.queries)
			continue
		}
		require.Len(t, got, 1)
		require.Equal(t, refs[0].RefID, got[0].RefID)
		require.Empty(t, got[0].Number)
		require.NotContains(t, got[0].Presentation, "FLS")
		require.Len(t, trace.queries, want)
		for k, q := range trace.queries {
			require.Regexp(t, `id = ANY\(\$[0-9]+::uuid\[\]\)`, q.SQL)
			require.NotContains(t, q.SQL, "total_amount")
			require.NotContains(t, q.SQL, "preview")
			require.NotContains(t, q.SQL, "number")
			require.Contains(t, q.SQL, "blocked")
			require.Contains(t, q.SQL, "org")
			require.IsType(t, []id.ID{}, q.Args[len(q.Args)-1])
			require.Len(t, q.Args[len(q.Args)-1], min(n-k*readaccess.IDBatchSize, readaccess.IDBatchSize))
		}
	}

	_, err = db.Pool.Exec(ctx, "alter table read_target add column preview text default 'detail',add column total_amount bigint default 0")
	require.NoError(t, err)
	full, err := postgres.NewRefResolverRepo(reg).ResolveRefs(base, refs[:1])
	require.NoError(t, err)
	trace.queries = nil
	labels, err := resolver.ResolveRefs(base, refs[:1])
	require.NoError(t, err)
	require.Len(t, labels, 1)
	require.Contains(t, labels[0].Presentation, "FLS от ")
	require.Equal(t, full[0].Presentation, labels[0].Presentation)
	require.Len(t, trace.queries, 1)
	require.Equal(t, "SELECT id, number, date FROM read_target WHERE id = ANY($1::uuid[]) ORDER BY id ASC", trace.queries[0].SQL)
}

type readCatalog struct {
	ID        id.ID      `db:"id" json:"id" meta:"type:id"`
	Name      string     `db:"name" json:"name"`
	Code      string     `db:"code" json:"code"`
	Preview   string     `db:"preview" json:"preview"`
	DeletedAt *time.Time `db:"_deleted_at" json:"deletedAt"`
}

func (v *readCatalog) GetID() id.ID { return v.ID }

func TestReferencePresentations(t *testing.T) {
	db := testsupport.NewSecurityTenants(t)[0]
	reg := metadata.NewRegistry()
	def := metadata.Inspect(readCatalog{}, "ReadCatalog", metadata.TypeCatalog)
	def.Key, def.TableName, def.ReadPermission = "read_catalog", "read_catalog", "target:read"
	reg.Register(def)
	principal := appctx.UserContext{UserID: id.New().String(), Permissions: []string{"target:read"}, Roles: []string{"admin"}}
	ctx := db.Context(principal)
	uid, deleted := id.New(), id.New()
	_, err := db.Pool.Exec(ctx, "create table read_catalog(id uuid primary key,name text,code text,preview text,_deleted_at timestamptz)")
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, `insert into read_catalog values($1,'Visible','C1','policy',null),($2,'Deleted','C2','other',now())`, uid, deleted)
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, `insert into auth_users(id,email,password_hash,first_name,last_name) values($1,'mail@test','unused','First','Last')`, uid)
	require.NoError(t, err)
	trace := new(readTrace)
	cfg := db.Pool.Config()
	cfg.MaxConns = 1
	cfg.ConnConfig.Tracer = trace
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	defer pool.Close()
	tx := postgres.NewTxManagerFromRawPool(pool)
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	defer engine.Stop()
	reads := postgres.NewAuthorizedReadService(reg, engine)
	ctx = readaccess.WithService(tenant.WithTxManager(ctx, tx), reads)
	req := []domain.RefResolveRequest{{RefType: def.Name, RefID: uid}}
	full, err := postgres.NewRefResolverRepo(reg).ResolveRefs(ctx, req)
	require.NoError(t, err)
	labels, err := postgres.NewPresentationResolver(reg).ResolveRefs(ctx, req)
	require.NoError(t, err)
	require.Equal(t, "Visible (C1)", labels[0].Presentation)
	require.Equal(t, full[0].Presentation, labels[0].Presentation)
	require.Nil(t, labels[0].PreviewData)

	for n, want := range map[int]int{0: 0, 1: 1, 1000: 1, 1001: 2} {
		*trace = readTrace{}
		r := postgres.NewReferenceResolver()
		r.Add(def.TableName, id.Nil())
		for i := range n {
			if i == 0 {
				r.Add(def.TableName, uid)
				r.Add(def.TableName, uid)
			} else if i == 1 {
				r.Add(def.TableName, deleted)
			} else {
				r.Add(def.TableName, id.New())
			}
		}
		got, err := r.Resolve(ctx)
		require.NoError(t, err)
		require.Len(t, trace.queries, want)
		if n == 0 {
			require.Empty(t, got)
			continue
		}
		require.Len(t, got[def.TableName], 1)
		require.Equal(t, "Visible", got.Get(def.TableName, uid).Name)
		require.Equal(t, "C1", got.Get(def.TableName, uid).Code)
		for i, q := range trace.queries {
			require.NotContains(t, q.SQL, "preview")
			require.Contains(t, q.SQL, "_deleted_at IS NULL")
			require.Len(t, q.Args[0], min(n-i*readaccess.IDBatchSize, readaccess.IDBatchSize))
		}
	}
	r := postgres.NewReferenceResolver()
	r.Add(def.TableName, uid)
	rule := func(expr string) context.Context {
		return security.WithPolicyRules(ctx, []security.PolicyRule{&security_profile.PolicyRule{ID: id.New(), EntityName: def.Key, Actions: []string{"read"}, Expression: expr, Effect: "deny", Enabled: true}})
	}
	*trace = readTrace{}
	got, err := r.Resolve(rule("doc.missing == 'value'"))
	require.NoError(t, err)
	require.Empty(t, got.Get(def.TableName, uid))
	require.Empty(t, trace.queries)
	policy := rule("doc.preview == 'policy'")
	got, err = r.Resolve(policy)
	require.NoError(t, err)
	require.Empty(t, got.Get(def.TableName, uid))
	require.Contains(t, trace.queries[0].SQL, "preview")
	rows, err := reads.ReadPresentations(rule("doc.preview == 'other'"), def.Key, []id.ID{uid})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.NotContains(t, rows[0].Fields, "preview")
	r.Add("users", uid)
	*trace = readTrace{}
	masked := security.WithFieldPolicies(ctx, map[string]*security.FieldPolicy{
		"user:read":       {AllowedFields: []string{"*", "-last_name"}},
		def.Key + ":read": {AllowedFields: []string{"*", "-code"}},
	})
	got, err = r.Resolve(masked)
	require.NoError(t, err)
	require.Equal(t, 1, trace.batches)
	require.Len(t, trace.queries, 2)
	for _, q := range trace.queries {
		require.NotContains(t, q.SQL, "last_name")
		require.NotContains(t, q.SQL, "password_hash")
		require.NotContains(t, q.SQL, "code")
	}
	require.Equal(t, "First", got.Get("users", uid).Name)
	require.Equal(t, "Visible", got.Get(def.TableName, uid).Name)
	require.Empty(t, got.Get(def.TableName, uid).Code)
	email := security.WithFieldPolicies(ctx, map[string]*security.FieldPolicy{"user:read": {AllowedFields: []string{"email"}}})
	got, err = r.Resolve(email)
	require.NoError(t, err)
	require.Equal(t, "mail@test", got.Get("users", uid).Name)
	*trace = readTrace{}
	got, err = r.Resolve(appctx.WithUser(ctx, &appctx.UserContext{UserID: principal.UserID}))
	require.NoError(t, err)
	require.Empty(t, got.Get("users", uid))
	require.Empty(t, got.Get(def.TableName, uid))
	require.Empty(t, trace.queries)

	// A failed scan must not return partial results, even if a different
	// target succeeded. A single-slot pool makes a leaked connection observable.
	bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err = db.Pool.Exec(bounded, "update read_catalog set name=null where id=$1", uid)
	require.NoError(t, err)
	got, err = r.Resolve(bounded)
	require.Error(t, err)
	require.Nil(t, got)
	_, err = db.Pool.Exec(bounded, "update read_catalog set name='Restored' where id=$1", uid)
	require.NoError(t, err)
	require.NoError(t, tx.RunInTransaction(bounded, func(in context.Context) error {
		result, err := r.Resolve(in)
		if err == nil {
			require.Equal(t, "Restored", result.Get(def.TableName, uid).Name)
		}
		return err
	}))
	lock, err := db.Pool.Begin(bounded)
	require.NoError(t, err)
	defer lock.Rollback(ctx)
	_, err = lock.Exec(bounded, "lock table read_catalog in access exclusive mode")
	require.NoError(t, err)
	blocked, stop := context.WithCancel(bounded)
	defer stop()
	done := make(chan error, 1)
	go func() { _, err := r.Resolve(blocked); done <- err }()
	require.Eventually(t, func() bool {
		var waiting bool
		err := db.Pool.QueryRow(bounded, `select exists(select from pg_locks where relation='read_catalog'::regclass and not granted)`).Scan(&waiting)
		return err == nil && waiting
	}, 5*time.Second, 10*time.Millisecond)
	stop()
	select {
	case err := <-done:
		require.Error(t, err)
	case <-bounded.Done():
		t.Fatal("batch cancellation timed out")
	}
	require.NoError(t, lock.Rollback(ctx))
	got, err = r.Resolve(bounded)
	require.NoError(t, err)
	require.Equal(t, "Restored", got.Get(def.TableName, uid).Name)
	require.Equal(t, "Last First", got.Get("users", uid).Name)
}
