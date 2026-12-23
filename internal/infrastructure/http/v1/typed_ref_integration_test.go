//go:build integration

package v1

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/importing"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/numerator"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/document_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
	sdk "github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
)

type pairLine struct {
	LineID id.ID           `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int             `db:"line_no" json:"lineNo"`
	Target entity.TypedRef `db:"target" json:"target" meta:"refs:pair_doc|pair_cat"`
}
type pairDoc struct {
	expense bool
	invalid bool
	entity.Document
	Basis      entity.TypedRef `db:"basis" json:"basis" meta:"refs:pair_doc"`
	OrdinaryID *id.ID          `db:"ordinary_id" json:"ordinaryId" meta:"ref:pair_cat"`
	Target     entity.TypedRef `db:"target" json:"target" meta:"refs:pair_doc|pair_cat"`
	Other      entity.TypedRef `db:"other" json:"other" meta:"refs:pair_doc"`
	More       []pairLine      `db:"-" json:"moreLines"`
	Lines      []pairLine      `db:"-" json:"lines"`
	register   *accumulation.Register[pairEntry]
	move       entity.TypedRef
}
type pairCat struct {
	entity.Catalog
	Target entity.TypedRef `db:"target" json:"target" meta:"refs:pair_doc|pair_cat"`
}

func (pairCat) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.CatalogKind, Key: "pair_cat", Name: "PairCat", Table: "cat_pair", Route: "pair-cats", RLSDimensions: map[string]string{"organization": "parent_id"}}
}

func (pairDoc) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.DocumentKind, Key: "pair_doc", Name: "PairDoc", Table: "doc_pair", Route: "pair-docs", Parts: []entity.Part{{Key: "lines", Field: "lines"}, {Key: "more_lines", Field: "moreLines"}}}
}

func (*pairDoc) GetDocumentType() string { return "PairDoc" }

type pairPostPreparationKey struct{}

func (d *pairDoc) CanPost(ctx context.Context) error {
	if prepare, ok := ctx.Value(pairPostPreparationKey{}).(func(*pairDoc)); ok {
		prepare(d)
	}
	return d.Document.CanPost(ctx)
}

type pairEntry struct {
	entity.MovementBase
	Target entity.TypedRef `db:"target" json:"target" register:"dimension" meta:"refs:pair_cat|pair_doc"`
	Units  types.Quantity  `db:"units" json:"units" register:"resource"`
}

// scopedEntry is a register row restricted by organization (RLS) and holding a
// text dimension the read rules test.
type scopedEntry struct {
	entity.MovementBase
	OrgID id.ID          `db:"org_id" json:"organizationId" meta:"ref:pair_cat" register:"dimension"`
	Note  string         `db:"note" json:"note" register:"dimension"`
	Units types.Quantity `db:"units" json:"units" register:"resource"`
}

func (d *pairDoc) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	ref := d.move
	if ref.IsZero() && !d.invalid {
		ref = entity.NewTypedRef("PairDoc", d.ID)
	}
	if d.register.Schema().Kind == accumulation.Turnovers {
		d.register.Turnover(out, pairEntry{Target: ref, Units: 1})
	} else if d.expense {
		d.register.Expense(out, pairEntry{Target: ref, Units: 1})
	} else {
		d.register.Receipt(out, pairEntry{Target: ref, Units: 1})
	}
	return nil
}

type pairFixture struct {
	cat      *domain.CatalogService[*pairCat]
	ctx      context.Context
	db       *testsupport.SecurityTenant
	svc      *domain.BaseDocumentService[*pairDoc]
	engine   *posting.Engine
	reg      *accumulation.Register[pairEntry]
	turnover *accumulation.Register[pairEntry]
	scoped   *accumulation.Register[scopedEntry]
	router   *gin.Engine
	meta     *metadata.Registry
	target   entity.TypedRef
}

// postContext prepares the working document without changing the later recorder read.
func (f *pairFixture) postContext(docID id.ID, prepare func(*pairDoc)) context.Context {
	return context.WithValue(f.ctx, pairPostPreparationKey{}, func(doc *pairDoc) {
		if doc.ID == docID {
			doc.register = f.reg
			prepare(doc)
		}
	})
}

func newPairFixture(t *testing.T, configure ...func(*FactoryRegistry)) *pairFixture {
	t.Helper()
	f := &pairFixture{db: testsupport.NewSecurityTenants(t)[0], router: gin.New(), engine: posting.NewEngine(postgres.NewDocLocker()), target: entity.NewTypedRef("PairCat", id.New())}
	f.reg = accumulation.New[pairEntry](accumulation.Definition{Key: "pair_register", Label: "Пары", Table: "reg_pair", Kind: accumulation.Balances, NonNegative: true})
	f.turnover = accumulation.New[pairEntry](accumulation.Definition{Key: "pair_turn", Label: "Turn", Table: "reg_pair_turn", Kind: accumulation.Turnovers})
	f.scoped = accumulation.New[scopedEntry](accumulation.Definition{Key: "pair_scoped", Label: "Scoped", Table: "reg_pair_scoped", Kind: accumulation.Turnovers,
		RLSDimensions: map[string]string{"organization": "org_id"}})
	factories := NewFactoryRegistry()
	auto := Document[pairDoc](metadata.Presentation{Singular: "Документ", Plural: "Документы"}).Configure(func(s *domain.BaseDocumentService[*pairDoc]) { f.svc = s })
	factories.RegisterDocument(auto)
	catalog := Catalog[pairCat](metadata.Presentation{Singular: "Цель", Plural: "Цели"}).Configure(func(s *domain.CatalogService[*pairCat]) { f.cat = s })
	factories.RegisterCatalog(catalog)
	factories.RegisterAccumulation(f.reg)
	factories.RegisterAccumulation(f.turnover)
	factories.RegisterAccumulation(f.scoped)
	for _, fn := range configure {
		fn(factories)
	}
	ResolvePoints(factories)
	factories.ResolveMetadata()
	f.meta = factories.typedRegistry
	accumulation.Install(f.engine, f.reg, f.turnover)
	catHandler := catalog.Build(CatalogDeps{BaseHandler: handlers.NewBaseHandler(), Numerator: numerator.New()})
	handler := auto.Build(DocumentDeps{BaseHandler: handlers.NewBaseHandler(), PostingEngine: f.engine, Numerator: numerator.New()})
	user := appctx.UserContext{UserID: id.New().String(), IsAdmin: true, Permissions: []string{"doc:read", "doc:create", "doc:update", "doc:delete", "doc:post", "catalog:pair_cat:read", "document:pair_doc:read"}}
	f.ctx = readaccess.WithService(f.db.Context(user), postgres.NewAuthorizedReadService(factories.typedRegistry, nil))
	_, err := f.db.Pool.Exec(f.ctx, `CREATE TABLE doc_pair(id uuid PRIMARY KEY, number text UNIQUE, date timestamptz, posted bool, posted_version int,
 basis_type text, basis_id uuid, description text, created_by uuid, updated_by uuid, created_at timestamptz, updated_at timestamptz,
 deletion_mark bool, version int, attributes jsonb, _txid bigint default 0, _deleted_at timestamptz,ordinary_id uuid,other_type text,other_id uuid,CHECK ((other_type IS NULL)=(other_id IS NULL)),target_type text,target_id uuid,CHECK ((target_type IS NULL)=(target_id IS NULL)));
 CREATE TABLE doc_pair__lines(document_id uuid REFERENCES doc_pair ON DELETE CASCADE,line_id uuid PRIMARY KEY,line_no integer,target_type text,target_id uuid,CHECK ((target_type IS NULL)=(target_id IS NULL)));
 CREATE TABLE doc_pair__more_lines(LIKE doc_pair__lines INCLUDING ALL);
 CREATE TABLE cat_pair(id uuid PRIMARY KEY,parent_id uuid,is_folder boolean default false,name text,code text,version int DEFAULT 1,deletion_mark bool DEFAULT false,created_by uuid,updated_by uuid,created_at timestamptz,updated_at timestamptz,attributes jsonb,_txid bigint default 0,_deleted_at timestamptz,target_type text,target_id uuid,CHECK ((target_type IS NULL)=(target_id IS NULL)));`+migration.AccumulationDDL(f.reg.Schema())+migration.AccumulationDDL(f.turnover.Schema())+migration.AccumulationDDL(f.scoped.Schema()))
	require.NoError(t, err)
	_, err = f.db.Pool.Exec(f.ctx, "INSERT INTO auth_users(id,email,password_hash) VALUES ($1,'pair@test','fixture')", user.UserID)
	require.NoError(t, err)
	_, err = f.db.Pool.Exec(f.ctx, "INSERT INTO cat_pair(id,name,code) VALUES ($1,'Объект','CAT')", f.target.ID)
	require.NoError(t, err)
	f.router.Use(middleware.ErrorHandler(), factories.applyFieldOptions, func(c *gin.Context) {
		permissions := map[string]struct{}{}
		for _, p := range user.Permissions {
			permissions[p] = struct{}{}
		}
		c.Set("permissions_set", permissions)
		c.Next()
	})
	RegisterCatalogRoutes(f.router.Group("/cats"), catHandler, "catalog:pair_cat")
	RegisterDocumentRoutes(f.router.Group("/docs"), handler, "doc", metadata.DocumentCapabilities{List: true, Create: true, Read: true, Update: true, Post: true, ExportList: true, BatchActionByFilter: true, SetDeletionMark: true})
	return f
}

func TestTypedRefRecorderRule(t *testing.T) {
	f := newPairFixture(t)
	doc := &pairDoc{Document: entity.NewDocument(), Target: f.target, Lines: []pairLine{{Target: f.target}}, register: f.reg}
	doc.Number = "P1"
	require.NoError(t, f.svc.PostAndSave(f.ctx, doc))
	rows, err := f.reg.Movements(f.ctx, doc.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, doc.ID, rows[0].Target.ID)
	stored, err := f.svc.GetByID(f.ctx, doc.ID)
	require.NoError(t, err)
	require.Equal(t, f.target, stored.Target)
	require.Equal(t, f.target, stored.Lines[0].Target)
	stored.register = f.reg
	stored.Posted = false
	stored.PostedVersion = 0
	stored.move = f.target
	require.NoError(t, f.svc.UpdateAndRepost(f.ctx, stored))
	rows, err = f.reg.Movements(f.ctx, doc.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, f.target, rows[0].Target)
	stored.move = entity.NewTypedRef("PairCat", id.New())
	require.ErrorContains(t, f.svc.UpdateAndRepost(f.ctx, stored), "pair_register.target")
	rows, err = f.reg.Movements(f.ctx, doc.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, f.target, rows[0].Target)
	require.NoError(t, f.svc.Unpost(f.ctx, doc.ID))
	rows, err = f.reg.Movements(f.ctx, doc.ID)
	require.NoError(t, err)
	require.Empty(t, rows)
}

func TestTypedRefOverHTTP(t *testing.T) {
	f := newPairFixture(t)
	call := func(method, path, key, body string, want int) string {
		req := httptest.NewRequestWithContext(f.ctx, method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, req)
		require.Equal(t, want, w.Code, w.Body.String())
		return w.Body.String()
	}
	clientID := id.New()
	pair, _ := json.Marshal(f.target)
	body := `{"description":"original","ordinaryId":"` + f.target.ID.String() + `","number":"P1","date":"2026-10-10T00:00:00Z","id":"` + clientID.String() + `","target":` + string(pair) + `,"lines":[{"target":` + string(pair) + `}]}`
	key := id.New().String()
	call("POST", "/docs", id.New().String(), body, 400)
	var created int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT count(*) FROM doc_pair").Scan(&created))
	require.Zero(t, created)
	body = strings.Replace(body, `"id":"`+clientID.String()+`",`, "", 1)
	result := call("POST", "/docs", key, body, 201)
	require.Contains(t, call("GET", "/docs", "", "", 200), "targetDisplay")
	var doc pairDoc
	require.NoError(t, json.Unmarshal([]byte(result), &doc))
	require.NotEqual(t, clientID, doc.ID)
	require.Equal(t, f.target, doc.Target)
	for _, response := range []string{result, call("POST", "/docs", key, body, 201), call("GET", "/docs/"+doc.ID.String(), "", "", 200)} {
		require.Equal(t, 2, strings.Count(response, "targetDisplay"), response)
	}
	require.Equal(t, &f.target.ID, doc.OrdinaryID)
	require.Equal(t, "original", doc.Description)
	original := f.ctx
	reader := *appctx.GetUser(original)
	reader.IsAdmin = false
	reader.Permissions = []string{"document:pair_doc:read", "doc:read"}
	f.ctx = appctx.WithUser(original, &reader)
	limited := call("GET", "/docs/"+doc.ID.String(), "", "", 200)
	require.NotContains(t, limited, "targetDisplay")
	require.NotContains(t, limited, `"ordinary":`)
	require.Contains(t, limited, `"ordinaryId":"`+f.target.ID.String()+`"`)
	require.Contains(t, limited, `"refId":"`+f.target.ID.String()+`"`)
	f.ctx = security.WithFieldPolicies(original, map[string]*security.FieldPolicy{"pair_doc:write": {AllowedFields: []string{"*", "-target"}}})
	call("PUT", "/docs/"+doc.ID.String(), id.New().String(), `{"version":1,"date":"2026-10-10T00:00:00Z","target":null}`, 403)
	f.ctx = original
	update := strings.Replace(body, "{", `{"version":1,`, 1)
	result = call("PUT", "/docs/"+doc.ID.String(), id.New().String(), update, 200)
	require.Equal(t, 2, strings.Count(result, "targetDisplay"))
	result = call("PUT", "/docs/"+doc.ID.String(), id.New().String(), `{"version":2,"date":"2026-10-10T00:00:00Z"}`, 200)
	require.Contains(t, result, `"target":null`)
	saved, err := f.svc.GetByID(f.ctx, doc.ID)
	require.NoError(t, err)
	require.Nil(t, saved.OrdinaryID)
	require.Empty(t, saved.Description)
	require.True(t, saved.Target.IsZero())
}

func TestTypedRefReferences(t *testing.T) {
	f := newPairFixture(t)
	doc := &pairDoc{Document: entity.NewDocument(), Target: f.target, Lines: []pairLine{{Target: f.target}}}
	doc.Number = "P2"
	require.NoError(t, f.svc.Create(f.ctx, doc))
	finder := postgres.NewRefFinderRepo(f.meta)
	hidden := security.WithFieldPolicies(f.ctx, map[string]*security.FieldPolicy{"pair_doc:read": {AllowedFields: []string{"*", "-target"}, TableParts: map[string][]string{"lines": {"*", "-target"}}}})
	invisible, err := finder.FindReferences(hidden, domain.FindReferencesRequest{EntityName: "PairCat", EntityID: f.target.ID})
	require.NoError(t, err)
	require.Empty(t, invisible)
	refs, err := finder.FindReferences(f.ctx, domain.FindReferencesRequest{EntityName: "PairCat", EntityID: f.target.ID})
	require.NoError(t, err)
	require.Len(t, refs, 2)
	refs, err = finder.FindReferences(f.ctx, domain.FindReferencesRequest{EntityName: "PairDoc", EntityID: f.target.ID})
	require.NoError(t, err)
	require.Empty(t, refs)
	_, err = f.db.Pool.Exec(f.ctx, "UPDATE cat_pair SET deletion_mark=true")
	require.NoError(t, err)
	deleter := postgres.NewMarkedObjectsRepo(f.meta, nil)
	items := []domain.MarkedObjectRef{{EntityName: "PairCat", EntityID: f.target.ID}}
	plan, err := deleter.PlanDeletion(hidden, items)
	require.NoError(t, err)
	require.Equal(t, 1, plan.Blocked)
	result, err := deleter.DeleteMarked(hidden, items)
	require.NoError(t, err)
	require.Equal(t, 1, result.Skipped)
	require.Zero(t, result.Errors)
	require.NoError(t, f.svc.SetDeletionMark(f.ctx, doc.ID, true))
	items = append(items, domain.MarkedObjectRef{EntityName: "PairDoc", EntityID: doc.ID})
	plan, err = deleter.PlanDeletion(f.ctx, items)
	require.NoError(t, err)
	require.Equal(t, 2, plan.Deletable)
	result, err = deleter.DeleteMarked(f.ctx, items)
	require.NoError(t, err)
	require.Equal(t, 2, result.Deleted)
	require.Zero(t, result.Errors)
}

func TestTypedRefShortageMessage(t *testing.T) {
	f := newPairFixture(t)
	target := &pairDoc{Document: entity.NewDocument()}
	target.Number = "P-100"
	require.NoError(t, f.svc.Create(f.ctx, target))
	for _, withName := range []bool{false, true} {
		doc := &pairDoc{Document: entity.NewDocument(), register: f.reg, expense: true, Target: entity.NewTypedRef("PairDoc", target.ID)}
		doc.move = doc.Target
		doc.Number = "P-200"
		want := "объект типа «Документ»"
		if withName {
			f.reg.BindNames(postgres.NewRefResolverRepo(f.meta))
			want = "P-100 от"
		}
		err := f.svc.PostAndSave(f.ctx, doc)
		app, ok := apperror.AsAppError(err)
		require.True(t, ok, "%v", err)
		require.Equal(t, "INSUFFICIENT_BALANCE", app.Code)
		require.Contains(t, app.Message, want)
		raw, err := json.Marshal(app)
		require.NoError(t, err)
		require.NotContains(t, string(raw), target.ID.String())
	}
}

func TestTypedRefMovementsView(t *testing.T) {
	f := newPairFixture(t)
	doc := &pairDoc{Document: entity.NewDocument(), register: f.reg, move: f.target, Target: f.target}
	doc.Number = "P-300"
	require.NoError(t, f.svc.PostAndSave(f.ctx, doc))
	rows, err := f.reg.GetDocumentMovements(f.ctx, doc.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "typed_ref", rows[0].Columns[0].Type)
	require.NoError(t, readaccess.EnrichMovementRefs(f.ctx, rows, postgres.NewRefResolverRepo(f.meta)))
	value := rows[0].Data["target"].(entity.MovementRefValue)
	require.Contains(t, value.Name, "Объект")
	require.Equal(t, f.target.Type, value.RefType)
	require.Equal(t, f.target.ID.String(), value.RefID)
}

// The test normally commits to release the lock. Roll back on early exit.
func rollbackTestLock(t *testing.T, lock pgx.Tx) {
	t.Helper()
	if err := lock.Rollback(t.Context()); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
		t.Errorf("roll back test lock: %v", err)
	}
}

func TestTypedRefWriteValidation(t *testing.T) {
	f := newPairFixture(t)
	bad := entity.NewTypedRef("Other", id.New())
	for _, tt := range []struct {
		header, line entity.TypedRef
		path         string
	}{
		{bad, f.target, "target"}, {f.target, bad, "lines[0].target"}, {f.target, entity.NewTypedRef("PairCat", id.New()), "lines[0].target"},
	} {
		doc := &pairDoc{Document: entity.NewDocument(), Target: tt.header, Lines: []pairLine{{Target: tt.line}}}
		app, ok := apperror.AsAppError(f.svc.Create(f.ctx, doc))
		require.True(t, ok)
		require.Equal(t, 400, app.HTTPStatus)
		require.Equal(t, tt.path, app.Details["field"])
	}
	f.svc.GetHooks().On(domain.BeforeCreate, func(_ context.Context, d *pairDoc) error { d.Target = bad; return nil })
	require.Error(t, f.svc.Create(f.ctx, &pairDoc{Document: entity.NewDocument()}))
	for _, mode := range []string{"delete", "two_targets", "marked_source"} {
		for _, first := range []string{"write", "delete"} {
			t.Run(mode+"/"+first, func(t *testing.T) {
				f := newPairFixture(t)
				second := id.New()
				_, err := f.db.Pool.Exec(f.ctx, `INSERT INTO cat_pair(id,name,code) VALUES($1,'Другой','B')`, second)
				require.NoError(t, err)
				_, err = f.db.Pool.Exec(f.ctx, "UPDATE cat_pair SET deletion_mark=true")
				require.NoError(t, err)
				items := []domain.MarkedObjectRef{{EntityName: "PairCat", EntityID: f.target.ID}, {EntityName: "PairCat", EntityID: second}}
				doc := &pairDoc{Document: entity.NewDocument()}
				doc.Number = "R1"
				if mode == "marked_source" {
					require.NoError(t, f.svc.Create(f.ctx, doc))
					require.NoError(t, f.svc.SetDeletionMark(f.ctx, doc.ID, true))
					doc, err = f.svc.GetByID(f.ctx, doc.ID)
					require.NoError(t, err)
					items[1] = domain.MarkedObjectRef{EntityName: "PairDoc", EntityID: doc.ID}
				}
				doc.Target = f.target
				if mode == "two_targets" {
					doc.Lines = []pairLine{{Target: entity.NewTypedRef("PairCat", second)}}
				}
				write := func(ctx context.Context) error {
					if mode == "marked_source" {
						return f.svc.Update(ctx, doc)
					}
					return f.svc.Create(ctx, doc)
				}
				var result domain.DeleteMarkedResult
				remove := func(ctx context.Context) error {
					if mode == "delete" {
						return f.cat.Delete(ctx, f.target.ID)
					}
					var err error
					result, err = postgres.NewMarkedObjectsRepo(f.meta, nil).DeleteMarked(ctx, items)
					return err
				}
				one, two := write, remove
				if first == "delete" {
					one, two = two, one
				}
				ctx, cancel := context.WithTimeout(f.ctx, 10*time.Second)
				defer cancel()
				// A separate transaction holds the second row. The first
				// contender must already own the first row while waiting for it.
				start := func(op func(context.Context) error, hold <-chan struct{}) (int, <-chan error) {
					pid := make(chan int, 1)
					done := make(chan error, 1)
					go func() {
						done <- f.db.Tx.RunInTransaction(ctx, func(tx context.Context) error {
							var backend int
							if err := f.db.Tx.GetQuerier(tx).QueryRow(tx, "SELECT pg_backend_pid()").Scan(&backend); err != nil {
								return err
							}
							pid <- backend
							if err := op(tx); err != nil {
								return err
							}
							if hold != nil {
								select {
								case <-hold:
								case <-ctx.Done():
									return ctx.Err()
								}
							}
							return nil
						})
					}()
					select {
					case n := <-pid:
						return n, done
					case err := <-done:
						t.Fatalf("before barrier: %v", err)
						return 0, nil
					}
				}
				waits := func(waiter, owner int) {
					require.Eventually(t, func() bool {
						var blocked bool
						err := f.db.Pool.QueryRow(ctx, "SELECT $1::integer=ANY(pg_blocking_pids($2))", owner, waiter).Scan(&blocked)
						return err == nil && blocked
					}, 3*time.Second, 10*time.Millisecond, "backend %d must wait for %d", waiter, owner)
				}
				var barrier int
				release := make(chan struct{})
				if mode != "delete" {
					lock, beginErr := f.db.Pool.Begin(ctx)
					require.NoError(t, beginErr)
					defer rollbackTestLock(t, lock)
					table := "cat_pair"
					if mode == "marked_source" {
						table = "doc_pair"
					}
					require.NoError(t, lock.QueryRow(ctx, "SELECT pg_backend_pid() FROM "+table+" WHERE id=$1 FOR UPDATE", items[1].EntityID).Scan(&barrier))
					pid, done := start(one, nil)
					waits(pid, barrier)
					pid2, done2 := start(two, nil)
					waits(pid2, pid)
					require.NoError(t, lock.Commit(ctx))
					require.NoError(t, <-done)
					err = <-done2
				} else {
					ready := make(chan struct{})
					pid, done := start(func(ctx context.Context) error {
						if err := one(ctx); err != nil {
							return err
						}
						close(ready)
						return nil
					}, release)
					select {
					case <-ready:
					case <-ctx.Done():
						t.Fatal(ctx.Err())
					}
					pid2, done2 := start(two, nil)
					waits(pid2, pid)
					close(release)
					require.NoError(t, <-done)
					err = <-done2
				}
				other := err
				require.NoError(t, ctx.Err())
				if first == "delete" || mode == "delete" {
					require.Error(t, other)
					want := 400
					if first == "write" {
						want = 409
					}
					require.Equal(t, want, apperror.GetHTTPStatus(other), other)
				} else {
					require.NoError(t, other)
				}
				if mode != "delete" {
					require.Zero(t, result.Errors)
					if mode == "two_targets" && first == "write" {
						require.Equal(t, 2, result.Skipped)
						require.Zero(t, result.Deleted)
					} else {
						require.Equal(t, 2, result.Deleted)
						require.Zero(t, result.Skipped)
					}
				}
				var dangling int
				require.NoError(t, f.db.Pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT target_id FROM doc_pair UNION ALL SELECT target_id FROM doc_pair__lines) s LEFT JOIN cat_pair c ON c.id=s.target_id WHERE s.target_id IS NOT NULL AND c.id IS NULL`).Scan(&dangling))
				require.Zero(t, dangling)
				var hasSource, hasFirst, hasSecond bool
				require.NoError(t, f.db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM doc_pair WHERE id=$1 AND target_id=$2),EXISTS(SELECT FROM cat_pair WHERE id=$2),EXISTS(SELECT FROM cat_pair WHERE id=$3)`, doc.ID, f.target.ID, second).Scan(&hasSource, &hasFirst, &hasSecond))
				survives := first == "write" && mode != "marked_source"
				require.Equal(t, survives, hasSource)
				require.Equal(t, survives, hasFirst)
				require.Equal(t, mode != "two_targets" || survives, hasSecond)
			})
		}
	}
}

func TestTypedRefUnsupportedSurfaces(t *testing.T) {
	f := newPairFixture(t)
	im := newImporter[pairCat](pairCat{}.EntityDefinition(), autoShapeFor[pairCat](), f.cat, nil, optionGate{})
	_, ok := im.fieldByName("target")
	require.False(t, ok)
	_, err := im.columns([]string{"Object"}, map[string]string{"Object": "target"}, false)
	require.Error(t, err)
	cols, err := im.columns([]string{"Code", "Name"}, map[string]string{"Code": "code", "Name": "name"}, false)
	require.NoError(t, err)
	_, err = f.db.Pool.Exec(f.ctx, "UPDATE cat_pair SET target_type='PairCat',target_id=id")
	require.NoError(t, err)
	created, err := im.importRow(f.ctx, importing.Row{Cells: []string{"CAT", "Updated"}}, cols, true, nil)
	require.NoError(t, err)
	require.False(t, created)
	stored, err := f.cat.GetByCode(f.ctx, "CAT")
	require.NoError(t, err)
	require.Equal(t, f.target, stored.Target)
	require.Equal(t, "Updated", stored.Name)
}

func TestTypedRefReferencesSameTable(t *testing.T) {
	f := newPairFixture(t)
	makeDoc := func(number string) *pairDoc {
		d := &pairDoc{Document: entity.NewDocument()}
		d.Number = number
		return d
	}
	b := makeDoc("B")
	self := entity.NewTypedRef("PairDoc", b.ID)
	b.Target = self
	require.NoError(t, f.svc.Create(f.ctx, b))
	a := makeDoc("A")
	a.Target = self
	require.NoError(t, f.svc.Create(f.ctx, a))
	c := makeDoc("C")
	c.Lines = []pairLine{{Target: self}}
	require.NoError(t, f.svc.Create(f.ctx, c))
	finder := postgres.NewRefFinderRepo(f.meta)
	find := func(key id.ID) []id.ID {
		refs, err := finder.FindReferences(f.ctx, domain.FindReferencesRequest{EntityName: "PairDoc", EntityID: key})
		require.NoError(t, err)
		result := make([]id.ID, 0, len(refs))
		for _, r := range refs {
			result = append(result, r.SourceID)
		}
		return result
	}
	require.ElementsMatch(t, []id.ID{a.ID, b.ID, c.ID}, find(b.ID))
	selfDoc := makeDoc("Self")
	selfDoc.Target = entity.NewTypedRef("PairDoc", selfDoc.ID)
	require.NoError(t, f.svc.Create(f.ctx, selfDoc))
	require.NoError(t, f.svc.SetDeletionMark(f.ctx, selfDoc.ID, true))
	selfOnly := []domain.MarkedObjectRef{{EntityName: "PairDoc", EntityID: selfDoc.ID}}
	selfRepo := postgres.NewMarkedObjectsRepo(f.meta, nil)
	selfPlan, err := selfRepo.PlanDeletion(f.ctx, selfOnly)
	require.NoError(t, err)
	require.Equal(t, 1, selfPlan.Deletable)
	selfResult, err := selfRepo.DeleteMarked(f.ctx, selfOnly)
	require.NoError(t, err)
	require.Equal(t, 1, selfResult.Deleted)
	b.Target = entity.NewTypedRef("PairDoc", a.ID)
	require.NoError(t, f.svc.Update(f.ctx, b))
	require.Equal(t, []id.ID{b.ID}, find(a.ID))
	_, err = f.db.Pool.Exec(f.ctx, "UPDATE doc_pair SET other_type='PairCat',other_id=$1 WHERE id=$2", f.target.ID, b.ID)
	require.NoError(t, err)
	outside, err := finder.FindReferences(f.ctx, domain.FindReferencesRequest{EntityName: "PairCat", EntityID: f.target.ID})
	require.NoError(t, err)
	require.Empty(t, outside)
	require.ElementsMatch(t, []id.ID{a.ID, c.ID}, find(b.ID))
	related := handlers.NewRelatedDocumentsHandler(postgres.NewRelatedDocRepo(f.meta), "PairDoc")
	f.router.GET("/docs/:id/related-documents", related.GetRelatedDocuments)
	get := func(ctx context.Context) string {
		req := httptest.NewRequestWithContext(ctx, "GET", "/docs/"+b.ID.String()+"/related-documents", nil)
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, req)
		require.Equal(t, 200, w.Code, w.Body.String())
		return w.Body.String()
	}
	visible := get(f.ctx)
	require.Contains(t, visible, a.ID.String())
	require.Contains(t, visible, c.ID.String())
	hidden := get(security.WithFieldPolicies(f.ctx, map[string]*security.FieldPolicy{"pair_doc:read": {AllowedFields: []string{"*", "-target"}, TableParts: map[string][]string{"lines": {"*", "-target"}}}}))
	require.NotContains(t, hidden, a.ID.String())
	require.NotContains(t, hidden, c.ID.String())
	_, err = f.db.Pool.Exec(f.ctx, "UPDATE doc_pair SET deletion_mark=true")
	require.NoError(t, err)
	blocked, err := postgres.NewMarkedObjectsRepo(f.meta, nil).DeleteMarked(f.ctx, []domain.MarkedObjectRef{{EntityName: "PairDoc", EntityID: b.ID}})
	require.NoError(t, err)
	require.Equal(t, 1, blocked.Skipped)
	require.Zero(t, blocked.Deleted)
	all := []domain.MarkedObjectRef{{EntityName: "PairDoc", EntityID: a.ID}, {EntityName: "PairDoc", EntityID: b.ID}, {EntityName: "PairDoc", EntityID: c.ID}}
	deleter := postgres.NewMarkedObjectsRepo(f.meta, nil)
	plan, err := deleter.PlanDeletion(f.ctx, all)
	require.NoError(t, err)
	require.Equal(t, 3, plan.Deletable)
	deleted, err := deleter.DeleteMarked(f.ctx, all)
	require.NoError(t, err)
	require.Equal(t, 3, deleted.Deleted)
}

func TestTypedRefRoundTrip(t *testing.T) {
	f := newPairFixture(t)
	d := &pairDoc{Document: entity.NewDocument(), Target: f.target}
	d.Number = "R"
	d.Other = entity.NewTypedRef("PairDoc", d.ID)
	d.Lines = []pairLine{{Target: f.target}, {Target: d.Other}}
	require.NoError(t, f.svc.Create(f.ctx, d))
	check := func(got *pairDoc, err error) {
		require.NoError(t, err)
		require.Equal(t, d.Number, got.Number)
		require.Equal(t, d.Target, got.Target)
		require.Equal(t, d.Other, got.Other)
		require.Len(t, got.Lines, 2)
		require.Equal(t, d.Target, got.Lines[0].Target)
		require.Equal(t, d.Other, got.Lines[1].Target)
	}
	check(f.svc.GetByID(f.ctx, d.ID))
	numbered, err := f.svc.Repo.GetByNumber(f.ctx, d.Number)
	require.NoError(t, err)
	require.Equal(t, d.Target, numbered.Target)
	require.Equal(t, d.Other, numbered.Other)
	d.Target = entity.TypedRef{}
	require.NoError(t, f.svc.Update(f.ctx, d))
	var cleared bool
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT target_id IS NULL AND target_type IS NULL FROM doc_pair WHERE id=$1", d.ID).Scan(&cleared))
	require.True(t, cleared)
	d.Target = f.target
	require.NoError(t, f.svc.Update(f.ctx, d))
	require.NoError(t, f.db.Tx.RunInTransaction(f.ctx, func(ctx context.Context) error {
		check(f.svc.GetByIDForUpdate(ctx, d.ID))
		return nil
	}))
	reads, ok := readaccess.FromContext(f.ctx)
	require.True(t, ok)
	got, err := reads.ReadOne(f.ctx, "pair_doc", d.ID)
	require.NoError(t, err)
	require.Equal(t, d.Target, got.Fields["target"])
	require.Equal(t, d.Other, got.Fields["other"])
}

func TestTypedRefRecorderRuleStored(t *testing.T) {
	t.Run("unsaved line", func(t *testing.T) {
		f := newPairFixture(t)
		d := &pairDoc{Document: entity.NewDocument(), Lines: []pairLine{{Target: f.target}}}
		d.Number = "Draft"
		require.NoError(t, f.svc.Create(f.ctx, d))
		b := entity.NewTypedRef("PairCat", id.New())
		_, err := f.db.Pool.Exec(f.ctx, "INSERT INTO cat_pair(id,name,code) VALUES($1,'B','B')", b.ID)
		require.NoError(t, err)
		ctx := f.postContext(d.ID, func(doc *pairDoc) {
			doc.Lines[0].Target = b
			doc.move = b
		})
		require.ErrorContains(t, f.svc.Post(ctx, d.ID), "pair_register.target")
		stored, err := f.svc.GetByID(f.ctx, d.ID)
		require.NoError(t, err)
		require.False(t, stored.Posted)
		require.Equal(t, f.target, stored.Lines[0].Target)
	})
	t.Run("mark and delete", func(t *testing.T) {
		f := newPairFixture(t)
		d := &pairDoc{Document: entity.NewDocument(), register: f.reg, move: f.target, Lines: []pairLine{{Target: f.target}}}
		d.Number = "Posted"
		require.NoError(t, f.svc.PostAndSave(f.ctx, d))
		counts := func(want int) {
			for _, table := range []string{"reg_pair_movements", "reg_pair_balances"} {
				var n int
				require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT count(*) FROM "+table).Scan(&n))
				require.Equal(t, want, n)
			}
		}
		counts(1)
		exec := func(query string) { _, err := f.db.Pool.Exec(f.ctx, query); require.NoError(t, err) }
		spent := &pairDoc{Document: entity.NewDocument(), Target: f.target, register: f.reg, move: f.target, expense: true}
		spent.Number = "Spent"
		require.NoError(t, f.svc.PostAndSave(f.ctx, spent))
		refusal := f.svc.SetDeletionMark(f.ctx, d.ID, true)
		app, ok := apperror.AsAppError(refusal)
		require.True(t, ok, "%v", refusal)
		require.Equal(t, "INSUFFICIENT_BALANCE", app.Code)
		var n int
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT count(*) FROM reg_pair_movements").Scan(&n))
		require.Equal(t, 2, n)
		require.NoError(t, f.svc.Unpost(f.ctx, spent.ID))
		spent, err := f.svc.GetByID(f.ctx, spent.ID)
		require.NoError(t, err)
		spent.Target = entity.TypedRef{}
		require.NoError(t, f.svc.Update(f.ctx, spent))
		exec("ALTER TABLE doc_pair ADD CONSTRAINT block_mark CHECK (NOT deletion_mark)")
		require.Error(t, f.svc.SetDeletionMark(f.ctx, d.ID, true))
		counts(1)
		stored, err := f.svc.GetByID(f.ctx, d.ID)
		require.NoError(t, err)
		require.True(t, stored.Posted)
		exec("ALTER TABLE doc_pair DROP CONSTRAINT block_mark")
		require.NoError(t, f.svc.SetDeletionMark(f.ctx, d.ID, true))
		counts(0)
		exec("UPDATE cat_pair SET deletion_mark=true")
		deleter := postgres.NewMarkedObjectsRepo(f.meta, nil)
		items := []domain.MarkedObjectRef{{EntityName: "PairCat", EntityID: f.target.ID}, {EntityName: "PairDoc", EntityID: d.ID}}
		result, err := deleter.DeleteMarked(f.ctx, items[:1])
		require.NoError(t, err)
		require.Equal(t, 1, result.Skipped)
		result, err = deleter.DeleteMarked(f.ctx, items)
		require.NoError(t, err)
		require.Equal(t, 2, result.Deleted)
		counts(0)
		exec("ALTER TABLE doc_pair ADD CONSTRAINT block_post CHECK (NOT posted)")
		failed := &pairDoc{Document: entity.NewDocument(), register: f.reg}
		failed.Number = "Failed"
		require.Error(t, f.svc.PostAndSave(f.ctx, failed))
		counts(0)
	})
}

type manualPairService interface {
	Create(context.Context, *pairDoc) error
	GetByID(context.Context, id.ID) (*pairDoc, error)
	PostAndSave(context.Context, *pairDoc) error
	UpdateAndRepost(context.Context, *pairDoc) error
	Unpost(context.Context, id.ID) error
	SetDeletionMark(context.Context, id.ID, bool) error
}

func (f *pairFixture) manual() manualPairService {
	d := pairDoc{}.EntityDefinition()
	repo := document_repo.NewDocumentRepoForDefinition(d, postgres.ExtractDBColumns[pairDoc](), func() *pairDoc { return &pairDoc{} })
	return sdk.NewBaseDocumentService(sdk.BaseDocumentServiceConfig[*pairDoc]{Definition: &d, Repo: repo, Parts: document_repo.NewPartStore[*pairDoc](d), PostingEngine: f.engine, Numerator: numerator.New()})
}

func TestTypedRefManualServices(t *testing.T) {
	f := newPairFixture(t)
	svc := f.manual()
	def := pairCat{}.EntityDefinition()
	repo := catalog_repo.NewCatalogRepoForDefinition(def, postgres.ExtractDBColumns[pairCat](), func() *pairCat { return &pairCat{} })
	cat := sdk.NewCatalogService(sdk.CatalogServiceConfig[*pairCat]{Definition: &def, Repo: repo, Numerator: numerator.New()})
	missing := entity.NewTypedRef("PairCat", id.New())
	target, err := cat.GetByID(f.ctx, f.target.ID)
	require.NoError(t, err)
	target.Target = missing
	require.ErrorContains(t, cat.Update(f.ctx, target), "Объект не найден")
	d := &pairDoc{Document: entity.NewDocument(), Target: f.target, Lines: []pairLine{{Target: missing}}, register: f.reg, move: f.target}
	d.Number = "Manual"
	require.ErrorContains(t, svc.Create(f.ctx, d), "Объект не найден")
	b := entity.NewTypedRef("PairCat", id.New())
	_, err = f.db.Pool.Exec(f.ctx, "INSERT INTO cat_pair(id,name,code) VALUES ($1,'B','B')", b.ID)
	require.NoError(t, err)
	d.Lines[0].Target = b
	require.NoError(t, svc.PostAndSave(f.ctx, d))
	require.Equal(t, 409, apperror.GetHTTPStatus(cat.Delete(f.ctx, f.target.ID)))
	check := func(want entity.TypedRef, version int) {
		t.Helper()
		var n int
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT count(*) FROM reg_pair_movements WHERE recorder_id=$1", d.ID).Scan(&n))
		if version == 0 {
			require.Zero(t, n)
		} else {
			require.Equal(t, 1, n)
			require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT count(*) FROM reg_pair_movements WHERE recorder_id=$1 AND recorder_type='PairDoc' AND recorder_version=$2 AND target_type=$3 AND target_id=$4 AND units=1", d.ID, version, want.Type, want.ID).Scan(&n))
			require.Equal(t, 1, n)
		}
		for _, ref := range []entity.TypedRef{f.target, b} {
			var units int
			require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT count(*),coalesce(sum(units),0) FROM reg_pair_balances WHERE target_type=$1 AND target_id=$2", ref.Type, ref.ID).Scan(&n, &units))
			require.Equal(t, n, units)
			if ref == want {
				require.Equal(t, 1, n)
			} else {
				require.Zero(t, n)
			}
		}
	}
	check(f.target, 1)
	for i, ref := range []entity.TypedRef{b, f.target, missing} {
		saved, err := svc.GetByID(f.ctx, d.ID)
		require.NoError(t, err)
		saved.Posted = false
		saved.PostedVersion = 0
		saved.register = f.reg
		saved.move = ref
		err = svc.UpdateAndRepost(f.ctx, saved)
		if i == 2 {
			require.ErrorContains(t, err, "pair_register.target")
			check(f.target, 3)
		} else {
			require.NoError(t, err)
			check(ref, i+2)
		}
	}
	require.NoError(t, svc.Unpost(f.ctx, d.ID))
	check(entity.TypedRef{}, 0)
}

func TestTypedRefInvalidMovementHTTP(t *testing.T) {
	f := newPairFixture(t)
	d := &pairDoc{Document: entity.NewDocument()}
	d.Number = "Invalid"
	require.NoError(t, f.svc.Create(f.ctx, d))
	tests := []struct {
		name string
		give entity.TypedRef
		want string
	}{
		{name: "empty target", want: "не заполнено измерение «Target»"},
		{name: "forbidden target", give: entity.NewTypedRef("Forbidden", id.New()), want: "pair_register.target"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := f.postContext(d.ID, func(doc *pairDoc) {
				doc.invalid = true
				doc.move = tt.give
			})
			req := httptest.NewRequestWithContext(ctx, "POST", "/docs/"+d.ID.String()+"/post", nil)
			req.Header.Set("Idempotency-Key", id.New().String())
			w := httptest.NewRecorder()
			f.router.ServeHTTP(w, req)
			require.Equal(t, 400, w.Code, w.Body.String())
			require.Contains(t, w.Body.String(), tt.want)
		})
	}
}

type pairVisitor func(*pairDoc, *pairEntry)

func (pairVisitor) Name() string { return "change_pair" }
func (v pairVisitor) CollectMovements(_ context.Context, doc posting.Postable, set *posting.MovementSet) error {
	rows, ok := set.Movements("pair_register")
	if ok {
		v(doc.(*pairDoc), &rows.([]pairEntry)[0])
	}
	return nil
}

func TestTypedRefFinalMovements(t *testing.T) {
	f := newPairFixture(t)
	d := &pairDoc{Document: entity.NewDocument(), register: f.turnover, Target: f.target, move: entity.NewTypedRef("PairCat", id.New())}
	d.Number = "Turnover"
	require.ErrorContains(t, f.svc.PostAndSave(f.ctx, d), "pair_turn.target")
	var count int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT count(*) FROM reg_pair_turn_movements").Scan(&count))
	require.Zero(t, count)
	other := entity.NewTypedRef("PairCat", id.New())
	_, err := f.db.Pool.Exec(f.ctx, "INSERT INTO cat_pair(id,name,code) VALUES ($1,'B','B')", other.ID)
	require.NoError(t, err)
	receipt := &pairDoc{Document: entity.NewDocument(), Target: f.target, register: f.reg, move: f.target}
	receipt.Number = "Start"
	require.NoError(t, f.svc.PostAndSave(f.ctx, receipt))
	var mutate pairVisitor
	f.engine.AddVisitor(pairVisitor(func(doc *pairDoc, m *pairEntry) { mutate(doc, m) }))
	for name, change := range map[string]pairVisitor{
		"id":        func(_ *pairDoc, m *pairEntry) { m.RecorderID = id.New() },
		"type":      func(_ *pairDoc, m *pairEntry) { m.RecorderType = "Other" },
		"version":   func(_ *pairDoc, m *pairEntry) { m.RecorderVersion = 99 },
		"dimension": func(_ *pairDoc, m *pairEntry) { m.Target = other },
		"resource":  func(_ *pairDoc, m *pairEntry) { m.Units = 2 },
		"both": func(doc *pairDoc, m *pairEntry) {
			doc.Target = entity.NewTypedRef("PairCat", id.New())
			m.Target = doc.Target
		},
	} {
		t.Run(name, func(t *testing.T) {
			mutate = change
			expense := &pairDoc{Document: entity.NewDocument(), Target: f.target, Lines: []pairLine{{Target: other}}, register: f.reg, move: f.target, expense: true}
			expense.Number = "Attempt"
			require.ErrorContains(t, f.svc.PostAndSave(f.ctx, expense), "planned movements changed")
			var rows, units, docs int
			require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT (SELECT count(*) FROM reg_pair_movements),(SELECT units FROM reg_pair_balances WHERE target_id=$1),(SELECT count(*) FROM doc_pair)", f.target.ID).Scan(&rows, &units, &docs))
			require.Equal(t, []int{1, 1, 1}, []int{rows, units, docs})
		})
	}
}

type orderA struct{ entity.Catalog }
type orderB struct{ entity.Catalog }
type orderSource struct {
	entity.Catalog
	First  entity.TypedRef `json:"first" db:"first" meta:"refs:order_a"`
	Second entity.TypedRef `json:"second" db:"second" meta:"refs:order_b"`
}

func (orderA) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.CatalogKind, Key: "order_a", Name: "OrderA", Table: "cat_order_a", Route: "order-a"}
}

func (orderB) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.CatalogKind, Key: "order_b", Name: "OrderB", Table: "cat_order_b", Route: "order-b"}
}

func (orderSource) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.CatalogKind, Key: "order_source", Name: "OrderSource", Table: "cat_order_source", Route: "order-source"}
}

func TestTypedRefExtensionOrder(t *testing.T) {
	factories := NewFactoryRegistry()
	factories.RegisterCatalog(Catalog[orderA](metadata.Presentation{}))
	factories.RegisterCatalog(Catalog[orderB](metadata.Presentation{}))
	factories.RegisterCatalog(Catalog[orderSource](metadata.Presentation{}))
	factories.RegisterExtension(Extend[orderA, struct {
		LinkID *id.ID `json:"linkId" db:"link_id" meta:"ref:order_b"`
	}]("shop", "Shop"))
	ResolvePoints(factories)
	factories.ResolveMetadata()
	httpReg := BuildReadRegistry(factories)
	registerCatalogRoutes(gin.New().Group("/api"), RouterConfig{Numerator: numerator.New()}, factories, httpReg, nil)
	db := testsupport.NewSecurityTenants(t)[0]
	ctx, cancel := context.WithTimeout(db.Context(appctx.UserContext{IsAdmin: true}), 10*time.Second)
	defer cancel()
	a, b := id.New(), id.New()
	_, err := db.Pool.Exec(ctx, `CREATE TABLE cat_order_a(id uuid PRIMARY KEY,parent_id uuid,is_folder boolean default false,name text,code text,version int DEFAULT 1,deletion_mark bool DEFAULT true,created_by uuid,updated_by uuid,created_at timestamptz,updated_at timestamptz,attributes jsonb,_txid bigint default 0,_deleted_at timestamptz);
 CREATE TABLE cat_order_b(LIKE cat_order_a INCLUDING ALL);
 CREATE TABLE cat_order_a__shop(id uuid PRIMARY KEY,link_id uuid);
 CREATE TABLE cat_order_source(LIKE cat_order_a INCLUDING ALL,first_type text,first_id uuid,second_type text,second_id uuid);`)
	require.NoError(t, err)
	for table, key := range map[string]id.ID{"cat_order_a": a, "cat_order_b": b} {
		_, err = db.Pool.Exec(ctx, "INSERT INTO "+table+"(id,name,code) VALUES($1,'X','X')", key)
		require.NoError(t, err)
	}
	// The extension A -> B requires both registries to lock B before A.
	lock, err := db.Pool.Begin(ctx)
	require.NoError(t, err)
	defer rollbackTestLock(t, lock)
	var blocker int
	require.NoError(t, lock.QueryRow(ctx, "SELECT pg_backend_pid() FROM cat_order_a FOR UPDATE").Scan(&blocker))
	src := &orderSource{First: entity.NewTypedRef("OrderA", a), Second: entity.NewTypedRef("OrderB", b)}
	src.ID = id.New()
	done := make(chan error, 1)
	go func() {
		done <- db.Tx.RunInTransaction(ctx, func(tx context.Context) error {
			if err := postgres.NewTypedGuard(factories.typedRegistry, "OrderSource", nil).CheckWrite(tx, src, false); err != nil {
				return err
			}
			_, err := db.Tx.GetQuerier(tx).Exec(tx, "INSERT INTO cat_order_source(id,name,code,deletion_mark,first_type,first_id,second_type,second_id) VALUES($1,'Source','S',false,'OrderA',$2,'OrderB',$3)", src.ID, a, b)
			return err
		})
	}()
	waiting := func(owner int) int {
		var pid int
		require.Eventually(t, func() bool {
			return db.Pool.QueryRow(ctx, "SELECT pid FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid))", owner).Scan(&pid) == nil
		}, 3*time.Second, 10*time.Millisecond)
		return pid
	}
	writer := waiting(blocker)
	removed := make(chan error, 1)
	var result domain.DeleteMarkedResult
	go func() {
		var err error
		result, err = postgres.NewMarkedObjectsRepo(httpReg, nil).DeleteMarked(ctx, []domain.MarkedObjectRef{{EntityName: "OrderA", EntityID: a}, {EntityName: "OrderB", EntityID: b}})
		removed <- err
	}()
	waiting(writer)
	require.NoError(t, lock.Commit(ctx))
	require.NoError(t, <-done)
	require.NoError(t, <-removed)
	require.Equal(t, 2, result.Skipped)
	require.Zero(t, result.Deleted)
	require.Zero(t, result.Errors)
	def := orderB{}.EntityDefinition()
	cat := sdk.NewCatalogService(sdk.CatalogServiceConfig[*orderB]{Definition: &def, Repo: catalog_repo.NewCatalogRepoForDefinition(def, postgres.ExtractDBColumns[orderB](), func() *orderB { return &orderB{} })})
	delErr := cat.Delete(ctx, b)
	require.Equal(t, 409, apperror.GetHTTPStatus(delErr), "%v", delErr)
}

type orderInfoRow struct {
	information.RecordBase
	First  entity.TypedRef `db:"first" register:"dimension" meta:"refs:order_a"`
	Second entity.TypedRef `db:"second" register:"resource" meta:"refs:order_b"`
}

type orderPostingDoc struct {
	entity.Document
	OrderAID id.ID `db:"order_a_id" json:"orderAId" meta:"ref:order_a"`
	OrderBID id.ID `db:"order_b_id" json:"orderBId" meta:"ref:order_b"`
	reg      *information.Register[orderInfoRow]
}

func (orderPostingDoc) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.DocumentKind, Key: "order_posting_doc", Name: "OrderPostingDoc", Table: "doc_order_posting", Route: "order-posting-docs"}
}

func (*orderPostingDoc) GetDocumentType() string { return "OrderPostingDoc" }

func (d *orderPostingDoc) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	if d.reg != nil {
		d.reg.Record(out, orderInfoRow{
			First:  entity.NewTypedRef("OrderA", d.OrderAID),
			Second: entity.NewTypedRef("OrderB", d.OrderBID),
		})
	}
	return nil
}

func TestTypedRefRegisterLockOrder(t *testing.T) {
	setupOrderFixture := func(t *testing.T, mode information.Mode) (
		context.Context, *testsupport.SecurityTenant, *FactoryRegistry, *metadata.Registry, *information.Register[orderInfoRow], *domain.BaseDocumentService[*orderPostingDoc], *posting.Engine, id.ID, id.ID,
	) {
		t.Helper()
		reg := information.New[orderInfoRow](information.Definition{
			Key: "order_links_" + string(mode), Label: "Order Links", Table: "reg_order_links",
			Mode: mode, Periodicity: information.NonPeriodic,
		})
		engine := posting.NewEngine(postgres.NewDocLocker())
		var docSvc *domain.BaseDocumentService[*orderPostingDoc]
		factories := NewFactoryRegistry()
		factories.RegisterCatalog(Catalog[orderA](metadata.Presentation{}))
		factories.RegisterCatalog(Catalog[orderB](metadata.Presentation{}))
		docAuto := Document[orderPostingDoc](metadata.Presentation{}).Configure(func(s *domain.BaseDocumentService[*orderPostingDoc]) { docSvc = s })
		factories.RegisterDocument(docAuto)
		factories.RegisterInformation(reg)
		factories.RegisterExtension(Extend[orderA, struct {
			LinkID *id.ID `json:"linkId" db:"link_id" meta:"ref:order_b"`
		}]("shop", "Shop"))
		ResolvePoints(factories)
		factories.ResolveMetadata()
		reg.Bind(register_repo.NewInformationStore())
		if mode == information.Recorder {
			information.Install(engine, reg)
		}
		httpReg := BuildReadRegistry(factories)
		registerCatalogRoutes(gin.New().Group("/api"), RouterConfig{Numerator: numerator.New()}, factories, httpReg, nil)
		_ = docAuto.Build(DocumentDeps{BaseHandler: handlers.NewBaseHandler(), PostingEngine: engine, Numerator: numerator.New()})
		db := testsupport.NewSecurityTenants(t)[0]
		ctx, cancel := context.WithTimeout(db.Context(appctx.UserContext{IsAdmin: true}), 10*time.Second)
		t.Cleanup(cancel)
		a, b := id.New(), id.New()
		_, err := db.Pool.Exec(ctx, `
			CREATE TABLE cat_order_a(id uuid PRIMARY KEY,parent_id uuid,is_folder boolean default false,name text,code text,version int DEFAULT 1,deletion_mark bool DEFAULT true,created_by uuid,updated_by uuid,created_at timestamptz,updated_at timestamptz,attributes jsonb,_txid bigint default 0,_deleted_at timestamptz);
			CREATE TABLE cat_order_b(LIKE cat_order_a INCLUDING ALL);
			CREATE TABLE cat_order_a__shop(id uuid PRIMARY KEY,link_id uuid);
			CREATE TABLE doc_order_posting(id uuid PRIMARY KEY,number text UNIQUE,date timestamptz,posted bool DEFAULT false,posted_version int DEFAULT 0,description text,created_by uuid,updated_by uuid,created_at timestamptz,updated_at timestamptz,deletion_mark bool DEFAULT false,version int DEFAULT 1,attributes jsonb,_txid bigint default 0,_deleted_at timestamptz,order_a_id uuid NOT NULL,order_b_id uuid NOT NULL);
		`+migration.InformationDDL(reg.Schema()))
		require.NoError(t, err)
		for table, key := range map[string]id.ID{"cat_order_a": a, "cat_order_b": b} {
			_, err = db.Pool.Exec(ctx, "INSERT INTO "+table+"(id,name,code) VALUES($1,'X','X')", key)
			require.NoError(t, err)
		}
		return ctx, db, factories, httpReg, reg, docSvc, engine, a, b
	}

	t.Run("independent_information_vs_delete_marked", func(t *testing.T) {
		ctx, db, _, httpReg, reg, _, _, a, b := setupOrderFixture(t, information.Independent)
		// Extension orderA -> orderB puts cat_order_b before cat_order_a in globalOrder(),
		// opposite to alphabetical order. Hold cat_order_a so reg.Set must lock cat_order_b
		// first and wait on cat_order_a while DeleteMarked waits on cat_order_b (no deadlock).
		lock, err := db.Pool.Begin(ctx)
		require.NoError(t, err)
		defer rollbackTestLock(t, lock)
		var blocker int
		require.NoError(t, lock.QueryRow(ctx, "SELECT pg_backend_pid() FROM cat_order_a FOR UPDATE").Scan(&blocker))

		setDone := make(chan error, 1)
		go func() {
			setDone <- reg.Set(ctx, orderInfoRow{
				First:  entity.NewTypedRef("OrderA", a),
				Second: entity.NewTypedRef("OrderB", b),
			})
		}()
		waiting := func(owner int) int {
			var pid int
			require.Eventually(t, func() bool {
				return db.Pool.QueryRow(ctx, "SELECT pid FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid))", owner).Scan(&pid) == nil
			}, 3*time.Second, 10*time.Millisecond)
			return pid
		}
		writer := waiting(blocker)
		delDone := make(chan error, 1)
		var delRes domain.DeleteMarkedResult
		go func() {
			var err error
			delRes, err = postgres.NewMarkedObjectsRepo(httpReg, nil, reg).DeleteMarked(ctx, []domain.MarkedObjectRef{
				{EntityName: "OrderA", EntityID: a},
				{EntityName: "OrderB", EntityID: b},
			})
			delDone <- err
		}()
		waiting(writer)
		require.NoError(t, lock.Commit(ctx))
		require.NoError(t, <-setDone)
		require.NoError(t, <-delDone)
		require.Equal(t, 2, delRes.Skipped)
		require.Zero(t, delRes.Deleted)
		require.Zero(t, delRes.Errors)
	})

	t.Run("recorder_posting_vs_delete_marked", func(t *testing.T) {
		ctx, db, _, httpReg, reg, docSvc, engine, a, b := setupOrderFixture(t, information.Recorder)
		lock, err := db.Pool.Begin(ctx)
		require.NoError(t, err)
		defer rollbackTestLock(t, lock)
		var blocker int
		require.NoError(t, lock.QueryRow(ctx, "SELECT pg_backend_pid() FROM cat_order_a FOR UPDATE").Scan(&blocker))

		doc := &orderPostingDoc{
			Document: entity.NewDocument(),
			OrderAID: a,
			OrderBID: b,
			reg:      reg,
		}
		doc.Number = "OP-1"

		postDone := make(chan error, 1)
		go func() { postDone <- docSvc.PostAndSave(ctx, doc) }()
		waiting := func(owner int) int {
			var pid int
			require.Eventually(t, func() bool {
				return db.Pool.QueryRow(ctx, "SELECT pid FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid))", owner).Scan(&pid) == nil
			}, 3*time.Second, 10*time.Millisecond)
			return pid
		}
		writer := waiting(blocker)
		delDone := make(chan error, 1)
		var delRes domain.DeleteMarkedResult
		go func() {
			var err error
			delRes, err = postgres.NewMarkedObjectsRepo(httpReg, nil, reg).DeleteMarked(ctx, []domain.MarkedObjectRef{
				{EntityName: "OrderA", EntityID: a},
				{EntityName: "OrderB", EntityID: b},
			})
			delDone <- err
		}()
		waiting(writer)
		require.NoError(t, lock.Commit(ctx))
		require.NoError(t, <-postDone)
		require.NoError(t, <-delDone)
		require.Equal(t, 2, delRes.Skipped)
		require.Zero(t, delRes.Deleted)
		require.Zero(t, delRes.Errors)

		rows, err := reg.RecordsOf(ctx, doc.ID)
		require.NoError(t, err)
		require.Len(t, rows, 1)

		// Also verify direct Engine.Post (without typedGuard checkWrite) locks targets in globalOrder().
		require.NoError(t, docSvc.Unpost(ctx, doc.ID))
		saved, err := docSvc.GetByID(ctx, doc.ID)
		require.NoError(t, err)
		saved.reg = reg
		require.NoError(t, engine.Post(ctx, saved,
			func(tx context.Context) (posting.Postable, error) { return docSvc.GetByID(tx, saved.ID) },
			func(tx context.Context) error { return docSvc.Repo.Update(tx, saved) },
		))
		rows, err = reg.RecordsOf(ctx, doc.ID)
		require.NoError(t, err)
		require.Len(t, rows, 1)
	})

	t.Run("post_and_save_self_confirmed_refs_and_delete_guard", func(t *testing.T) {
		type extHeader struct {
			ExtCatID *id.ID `db:"ext_cat_id" json:"extCatId" meta:"ref:pair_cat"`
		}
		// A line extension holds no ordinary references, only composite ones.
		type extPart struct {
			PartCat entity.TypedRef `db:"part_cat" json:"partCat" meta:"refs:pair_cat"`
		}
		type addedNote struct {
			LineID    id.ID  `db:"line_id" json:"lineId" meta:"type:id"`
			LineNo    int    `db:"line_no" json:"lineNo"`
			NoteCatID *id.ID `db:"note_cat_id" json:"noteCatId" meta:"ref:pair_cat"`
		}
		recReg := information.New[confirmedInfoRow](information.Definition{
			Key: "confirmed_links", Label: "Confirmed", Table: "reg_confirmed_links",
			Mode: information.Recorder, Periodicity: information.NonPeriodic,
		})
		var unrelatedSvc *domain.CatalogService[*orderB]
		lineExt := ExtendPart[pairDoc, pairLine, extPart]("shop", "lines")
		unrelated := Catalog[orderB](metadata.Presentation{}).Configure(func(s *domain.CatalogService[*orderB]) { unrelatedSvc = s })
		f := newPairFixture(t, func(r *FactoryRegistry) {
			r.RegisterCatalog(unrelated)
			r.RegisterInformation(recReg)
			r.RegisterExtension(Extend[pairDoc, extHeader]("shop", "Shop"))
			r.RegisterExtension(lineExt)
			r.RegisterExtension(AddPart[pairDoc, addedNote]("shop", "notes", "Notes"))
		})
		unrelated.Build(CatalogDeps{BaseHandler: handlers.NewBaseHandler(), Numerator: numerator.New()})
		recReg.Bind(register_repo.NewInformationStore())
		information.Install(f.engine, recReg)
		_, err := f.db.Pool.Exec(f.ctx, `
			CREATE TABLE cat_order_b(id uuid PRIMARY KEY,parent_id uuid,is_folder boolean default false,name text,code text,version int DEFAULT 1,deletion_mark bool DEFAULT false,created_by uuid,updated_by uuid,created_at timestamptz,updated_at timestamptz,attributes jsonb,_txid bigint default 0,_deleted_at timestamptz);
			CREATE TABLE doc_pair__shop(id uuid PRIMARY KEY REFERENCES doc_pair ON DELETE CASCADE,ext_cat_id uuid);
			CREATE TABLE doc_pair__lines__shop(line_id uuid PRIMARY KEY REFERENCES doc_pair__lines ON DELETE CASCADE,part_cat_type text,part_cat_id uuid,CHECK ((part_cat_type IS NULL)=(part_cat_id IS NULL)));
			CREATE TABLE doc_pair__shop__notes(document_id uuid REFERENCES doc_pair ON DELETE CASCADE,line_id uuid PRIMARY KEY,line_no integer,note_cat_id uuid);
		`+migration.InformationDDL(recReg.Schema()))
		require.NoError(t, err)

		ordCat, extCat, partCat, noteCat, unrelatedID := id.New(), id.New(), id.New(), id.New(), id.New()
		for code, key := range map[string]id.ID{"ORD": ordCat, "EXT": extCat, "PRT": partCat, "NTE": noteCat} {
			_, err = f.db.Pool.Exec(f.ctx, "INSERT INTO cat_pair(id,name,code) VALUES($1,$2,$2)", key, code)
			require.NoError(t, err)
		}
		_, err = f.db.Pool.Exec(f.ctx, "INSERT INTO cat_order_b(id,name,code) VALUES($1,'Other','OTH')", unrelatedID)
		require.NoError(t, err)

		doc := &pairDoc{
			Document:   entity.NewDocument(),
			OrdinaryID: &ordCat,
			Lines:      []pairLine{{LineID: id.New(), LineNo: 1}},
			register:   f.reg,
			move:       entity.NewTypedRef("PairCat", ordCat),
		}
		doc.Number = "CONF-1"
		entity.ExtensionOf[extHeader](doc).ExtCatID = &extCat
		lineExt.OfLine(doc, doc.Lines[0].LineID).PartCat = entity.NewTypedRef("PairCat", partCat)
		*entity.ExtensionOf[[]addedNote](doc) = []addedNote{{LineID: id.New(), LineNo: 1, NoteCatID: &noteCat}}

		// Record movements referencing self (new doc!), the header and Extend regular refs, the ExtendPart composite ref and the AddPart regular ref.
		f.engine.AddVisitor(recordPairInfoVisitor{reg: recReg, ord: ordCat, ext: extCat, part: partCat, note: noteCat})
		require.NoError(t, f.svc.PostAndSave(f.ctx, doc))

		accRows, err := f.reg.Movements(f.ctx, doc.ID)
		require.NoError(t, err)
		require.Len(t, accRows, 1)
		require.Equal(t, entity.NewTypedRef("PairCat", ordCat), accRows[0].Target)

		infoRows, err := recReg.RecordsOf(f.ctx, doc.ID)
		require.NoError(t, err)
		require.Len(t, infoRows, 4)

		// CatalogService.Delete is blocked on a catalog referenced only by information register FieldTypedRef.
		require.Equal(t, 409, apperror.GetHTTPStatus(f.cat.Delete(f.ctx, extCat)))
		// CatalogService.Delete on an entity type not in AllowedRefTypes succeeds without blocking (#3).
		require.NoError(t, unrelatedSvc.Delete(f.ctx, unrelatedID))

		// A record that names another document as its recorder is refused
		// before the write: the reference to its own recorder is not looked up,
		// and CheckRecorder reads only the posted document's records.
		f.engine.AddVisitor(foreignRecorderVisitor{reg: recReg, owner: ordCat})
		foreign := &pairDoc{Document: entity.NewDocument(), OrdinaryID: &ordCat, register: f.reg, move: entity.NewTypedRef("PairCat", ordCat)}
		foreign.Number = "FOREIGN"
		require.ErrorContains(t, f.svc.PostAndSave(f.ctx, foreign), "confirmed_links: unexpected movement recorder")
		var stray int
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT count(*) FROM reg_confirmed_links WHERE recorder_id<>$1", doc.ID).Scan(&stray))
		require.Zero(t, stray)
	})
}

// foreignRecorderVisitor replaces the records of document FOREIGN with one
// that names a document that does not exist as its recorder and subject.
type foreignRecorderVisitor struct {
	reg   *information.Register[confirmedInfoRow]
	owner id.ID
}

func (foreignRecorderVisitor) Name() string { return "record_foreign_info" }

func (v foreignRecorderVisitor) CollectMovements(_ context.Context, doc posting.Postable, set *posting.MovementSet) error {
	d, ok := doc.(*pairDoc)
	if !ok || d.Number != "FOREIGN" {
		return nil
	}
	other := id.New()
	base := information.RecordBase{Period: d.Date, RecorderID: other, RecorderType: d.GetDocumentType()}
	set.SetMovements(v.reg.Key(), []confirmedInfoRow{{RecordBase: base, Subject: entity.NewTypedRef("PairDoc", other), Owner: entity.NewTypedRef("PairCat", v.owner)}})
	return nil
}

type confirmedInfoRow struct {
	information.RecordBase
	Subject entity.TypedRef `db:"subject" register:"dimension" meta:"refs:pair_doc|pair_cat"`
	Owner   entity.TypedRef `db:"owner" register:"resource" meta:"refs:pair_cat"`
}

type recordPairInfoVisitor struct {
	reg                  *information.Register[confirmedInfoRow]
	ord, ext, part, note id.ID
}

func (recordPairInfoVisitor) Name() string { return "record_confirmed_info" }

func (v recordPairInfoVisitor) CollectMovements(_ context.Context, doc posting.Postable, set *posting.MovementSet) error {
	d, ok := doc.(*pairDoc)
	if !ok {
		return nil
	}
	base := information.RecordBase{Period: d.Date, RecorderID: d.ID, RecorderType: d.GetDocumentType()}
	set.SetMovements(v.reg.Key(), []confirmedInfoRow{
		{RecordBase: base, Subject: entity.NewTypedRef("PairDoc", d.ID), Owner: entity.NewTypedRef("PairCat", v.ord)},
		{RecordBase: base, Subject: entity.NewTypedRef("PairCat", v.ext), Owner: entity.NewTypedRef("PairCat", v.ext)},
		{RecordBase: base, Subject: entity.NewTypedRef("PairCat", v.part), Owner: entity.NewTypedRef("PairCat", v.part)},
		{RecordBase: base, Subject: entity.NewTypedRef("PairCat", v.note), Owner: entity.NewTypedRef("PairCat", v.note)},
	})
	return nil
}
