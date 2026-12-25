//go:build integration

package handlers_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tx"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/numerator"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/document_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type replayDocument struct{ entity.Document }

func (*replayDocument) GetDocumentType() string { return "ReplayDocument" }

func (d *replayDocument) GetRLSDimensions() map[string]string {
	return map[string]string{"document": d.ID.String()}
}

type replayInput struct {
	Description string `json:"description"`
}

type replayHandler struct {
	*handlers.BaseDocumentHandler[*replayDocument, replayInput, replayInput]
	service domain.DocumentService[*replayDocument]
	calls   int
	outer   bool
}

func (h *replayHandler) Create(c *gin.Context) {
	h.calls++
	ctx := c.Request.Context()
	h.outer = postgres.MustGetTxManager(ctx).GetTx(ctx) != nil
	h.BaseDocumentHandler.Create(c)
}

func (h *replayHandler) Copy(c *gin.Context) {
	ctx := c.Request.Context()
	uid, err := id.Parse(c.Param("id"))
	if err != nil {
		h.Error(c, err)
		return
	}
	src, err := h.service.GetByID(ctx, uid)
	if err != nil {
		h.Error(c, err)
		return
	}
	doc := &replayDocument{entity.NewDocument()}
	doc.Description = src.Description
	if err := h.service.Create(ctx, doc); err != nil {
		h.Error(c, err)
		return
	}
	c.JSON(201, doc)
}

type independentHandler struct{ *replayHandler }

func (independentHandler) KeepsOwnCommandBoundary() bool { return true }

type documentFixture struct {
	db             *testsupport.SecurityTenant
	ctx            context.Context
	router         *gin.Engine
	h              *replayHandler
	fail           bool
	failEnrichment bool
	enrichCalls    int
	resolved       string
	commits        int
}

func newDocumentFixture(t *testing.T) *documentFixture {
	t.Helper()
	f := &documentFixture{db: testsupport.NewSecurityTenants(t)[0], router: gin.New()}
	def := entity.Definition{Key: "replay_document", Name: "ReplayDocument", Table: "doc_replay", Route: "replay-document", Kind: entity.DocumentKind}
	reg := metadata.NewRegistry()
	meta := metadata.Inspect(replayDocument{}, def.Name, metadata.TypeDocument)
	meta.Key, meta.TableName, meta.ReadPermission = def.Key, def.Table, "doc:read"
	reg.Register(meta)
	principal := appctx.UserContext{UserID: id.New().String(), Permissions: []string{"doc:read", "doc:create", "doc:update", "doc:delete"}}
	f.ctx = readaccess.WithService(f.db.Context(principal), postgres.NewAuthorizedReadService(reg, nil))
	f.exec(t, `CREATE TABLE doc_replay(id uuid PRIMARY KEY, number text UNIQUE, date timestamptz, posted bool, posted_version int,
 basis_type text, basis_id uuid, description text, created_by uuid, updated_by uuid, created_at timestamptz, updated_at timestamptz,
 deletion_mark bool, version int, attributes jsonb)`)
	f.exec(t, "INSERT INTO auth_users(id,email,password_hash) VALUES ($1,'replay@test','fixture')", principal.UserID)
	repo := document_repo.NewDocumentRepoForDefinition(def, postgres.ExtractDBColumns[replayDocument](), func() *replayDocument { return new(replayDocument) })
	service := domain.NewBaseDocumentService(domain.BaseDocumentServiceConfig[*replayDocument]{Definition: &def, Repo: repo, Numerator: numerator.New()})
	service.GetHooks().On(domain.TransactionCreate, func(ctx context.Context, d *replayDocument) error {
		_, err := f.db.Tx.GetQuerier(ctx).Exec(ctx, "INSERT INTO sys_outbox(id,aggregate_type,aggregate_id,event_type,payload) VALUES ($1,'document',$2,'create','{}')", id.New(), d.ID)
		if err != nil {
			return err
		}
		return tx.OnCommit(ctx, func(context.Context) { f.commits++ })
	})
	service.RecordEvents(postgres.NewEventLogRepo(), nil)
	logged := domain.WithFailureLog[*replayDocument](def.Key, postgres.NewEventLogRepo())(service)
	h := handlers.NewBaseDocumentHandler(handlers.NewBaseHandler(), handlers.BaseDocumentHandlerConfig[*replayDocument, replayInput, replayInput]{
		EntityName: def.Key, Service: logged,
		MapCreateDTO: func(in replayInput) (*replayDocument, error) {
			d := &replayDocument{entity.NewDocument()}
			d.Description = in.Description
			return d, nil
		},
		MapUpdateDTO: func(in replayInput, d *replayDocument) (*replayDocument, error) {
			d.Description = in.Description
			return d, nil
		},
		MapToDTO: func(d *replayDocument) any { return d },
		EnrichReadResponse: func(_ context.Context, _ *replayDocument, response any) (any, error) {
			f.enrichCalls++
			if f.failEnrichment {
				return nil, errors.New("enrichment failure")
			}
			return response, nil
		},
		ResolveRefs: func(_ context.Context, docs ...*replayDocument) (any, error) {
			f.resolved = docs[0].Description
			if f.fail {
				return nil, errors.New("reference failure")
			}
			return nil, nil
		},
	})
	f.h = &replayHandler{BaseDocumentHandler: h, service: logged}
	f.router.Use(middleware.ErrorHandler(), func(c *gin.Context) {
		set := map[string]struct{}{}
		for _, p := range appctx.GetUser(c.Request.Context()).Permissions {
			set[p] = struct{}{}
		}
		c.Set("permissions_set", set)
		c.Next()
	})
	caps := metadata.DocumentCapabilities{List: true, ExportList: true, Create: true, Read: true, Update: true, Copy: true, SetDeletionMark: true, BatchAction: true}
	v1.RegisterDocumentRoutes(f.router.Group("/docs"), f.h, "doc", caps)
	v1.RegisterDocumentRoutes(f.router.Group("/own"), independentHandler{f.h}, "doc", caps)
	return f
}

func (f *documentFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := f.db.Pool.Exec(f.ctx, sql, args...)
	require.NoError(t, err)
}

func (f *documentFixture) count(t *testing.T, sql string) int {
	t.Helper()
	var n int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, sql).Scan(&n))
	return n
}

func (f *documentFixture) serve(ctx context.Context, method, path, key string, body io.Reader) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(ctx, method, path, body)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Idempotency-Key", key)
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	return w
}

func (f *documentFixture) call(t *testing.T, ctx context.Context, method, path, key, body string, want int) *httptest.ResponseRecorder {
	t.Helper()
	w := f.serve(ctx, method, path, key, strings.NewReader(body))
	require.Equal(t, want, w.Code, w.Body.String())
	return w
}

func replayID(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var out struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	require.NotEmpty(t, out.ID)
	return out.ID
}

func (f *documentFixture) masked() context.Context {
	return security.WithFieldPolicies(f.ctx, map[string]*security.FieldPolicy{"replay_document:read": {AllowedFields: []string{"*", "-description"}}})
}

const _privateDoc = `{"description":"private-note"}`

func TestDocumentCommandReplay(t *testing.T) {
	t.Run("copy", func(t *testing.T) {
		f := newDocumentFixture(t)
		src := replayID(t, f.call(t, f.ctx, "POST", "/docs", "", _privateDoc, 201))
		copyDoc := func() *httptest.ResponseRecorder {
			return f.call(t, f.ctx, "POST", "/docs/"+src+"/copy", "copy", "", 201)
		}
		first := replayID(t, copyDoc())
		require.NotEqual(t, src, first)
		second := copyDoc()
		require.Equal(t, first, replayID(t, second))
		require.Equal(t, "true", second.Header().Get("Idempotent-Replayed"))
		require.Equal(t, 2, f.count(t, "SELECT count(*) FROM doc_replay"))
		require.Equal(t, 2, f.count(t, "SELECT sum(current_val) FROM sys_sequences"))
		require.Equal(t, 2, f.count(t, "SELECT count(*) FROM sys_event_log"))
		require.Equal(t, 2, f.commits)
	})
}

func TestDocumentReplayReauthorizes(t *testing.T) {
	for _, tt := range []struct {
		name   string
		fields []string
	}{
		{"hidden_id", []string{"*", "-id"}},
		{"hidden_id_and_version", []string{"*", "-id", "-version"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newDocumentFixture(t)
			masked := security.WithFieldPolicies(f.ctx, map[string]*security.FieldPolicy{"replay_document:read": {AllowedFields: tt.fields}})
			create := func(ctx context.Context) *httptest.ResponseRecorder {
				return f.call(t, ctx, "POST", "/docs", "masked", _privateDoc, 201)
			}
			first := create(masked)
			var uid string
			var version int
			require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT id::text,version FROM doc_replay").Scan(&uid, &version))
			require.NotEqual(t, id.Nil().String(), uid)
			require.Positive(t, version)
			require.NotContains(t, first.Body.String(), uid)
			if tt.name == "hidden_id_and_version" {
				var projected replayDocument
				require.NoError(t, json.Unmarshal(first.Body.Bytes(), &projected))
				require.Zero(t, projected.Version)
			}
			var resourceID string
			var resourceVersion int
			require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT resource_id,resource_version FROM sys_idempotency WHERE idempotency_key='masked'").Scan(&resourceID, &resourceVersion))
			require.Equal(t, uid, resourceID)
			require.Equal(t, version, resourceVersion)
			checkReplay := func() {
				t.Helper()
				replay := create(f.ctx)
				require.Equal(t, "true", replay.Header().Get("Idempotent-Replayed"))
				require.Equal(t, uid, replayID(t, replay))
				require.Equal(t, 1, f.h.calls)
				require.Equal(t, 1, f.count(t, "SELECT count(*) FROM doc_replay"))
			}
			checkReplay()
			f.exec(t, "UPDATE sys_idempotency SET archived_at=now(),application_result='{}'")
			checkReplay()
		})
	}

	f := newDocumentFixture(t)
	run := func(ctx context.Context, want int) *httptest.ResponseRecorder {
		return f.call(t, ctx, "POST", "/docs", "create", _privateDoc, want)
	}
	first := run(f.ctx, 201)
	require.Contains(t, first.Body.String(), "private-note")
	require.Equal(t, 1, f.count(t, "SELECT count(*) FROM sys_idempotency WHERE application_result::text LIKE '%private-note%'"))
	user := *appctx.GetUser(f.ctx)
	user.Permissions = []string{"doc:create"}
	run(appctx.WithUser(f.ctx, &user), 403)
	run(security.WithDataScope(f.ctx, &security.DataScope{Dimensions: map[string][]string{"document": {}}}), 403)
	masked := run(f.masked(), 201)
	require.Equal(t, "true", masked.Header().Get("Idempotent-Replayed"))
	require.NotContains(t, masked.Body.String(), "description")
	require.Empty(t, f.resolved)
	f.exec(t, "UPDATE doc_replay SET description='fresh'")
	f.exec(t, "UPDATE sys_idempotency SET archived_at=now(),application_result='{}'")
	require.Contains(t, run(f.ctx, 201).Body.String(), "fresh")
	other := *appctx.GetUser(f.ctx)
	other.UserID = id.New().String()
	f.exec(t, "INSERT INTO auth_users(id,email,password_hash) VALUES ($1,'second@test','fixture')", other.UserID)
	next := run(appctx.WithUser(f.ctx, &other), 201)
	require.Empty(t, next.Header().Get("Idempotent-Replayed"))
	require.NotEqual(t, replayID(t, first), replayID(t, next))
	require.Equal(t, 2, f.count(t, "SELECT count(*) FROM doc_replay"))
}

func TestDocumentResponseFailureOnGet(t *testing.T) {
	f := newDocumentFixture(t)
	uid := replayID(t, f.call(t, f.ctx, "POST", "/docs", "", _privateDoc, 201))
	path := "/docs/" + uid
	f.fail = true
	failed := f.call(t, f.ctx, "GET", path, "", "", 500)
	require.NotContains(t, failed.Body.String(), "private-note")
	f.fail = false
	require.Equal(t, uid, replayID(t, f.call(t, f.ctx, "GET", path, "", "", 200)))
}

func TestDocumentResponseFailureRollsBack(t *testing.T) {
	for _, key := range []string{"", "key"} {
		t.Run("key="+key, func(t *testing.T) {
			f := newDocumentFixture(t)
			f.fail = true
			f.call(t, f.ctx, "POST", "/docs", key, _privateDoc, 500)
			for _, table := range []string{"doc_replay", "sys_sequences", "sys_outbox", "sys_idempotency", "sys_event_log"} {
				require.Zero(t, f.count(t, "SELECT count(*) FROM "+table), table)
			}
			require.Zero(t, f.commits)
			f.fail = false
			uid := replayID(t, f.call(t, f.ctx, "POST", "/docs", key, _privateDoc, 201))
			require.Equal(t, 1, f.commits)
			require.Equal(t, 1, f.count(t, "SELECT count(*) FROM sys_outbox"))
			version := f.count(t, "SELECT version FROM doc_replay")
			f.fail = true
			f.call(t, f.ctx, "PUT", "/docs/"+uid, key, `{"description":"changed"}`, 500)
			require.Equal(t, version, f.count(t, "SELECT version FROM doc_replay"))
			require.Equal(t, 1, f.count(t, "SELECT count(*) FROM doc_replay WHERE description='private-note'"))
		})
	}
}

func TestDocumentCommandBody(t *testing.T) {
	f := newDocumentFixture(t)
	for _, key := range []string{"", "size"} {
		for _, tt := range []struct{ give, want int }{{7, 201}, {9, 413}} {
			body := "{}" + strings.Repeat(" ", (tt.give<<20)-2)
			before := f.h.calls
			f.call(t, f.ctx, "POST", "/docs", key, body, tt.want)
			if tt.want == 413 {
				require.Equal(t, before, f.h.calls)
			} else {
				require.Equal(t, before+1, f.h.calls)
			}
		}
	}
	reader, writer := io.Pipe()
	defer func() { require.NoError(t, writer.Close()) }()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- f.serve(f.ctx, "POST", "/docs", "", reader) }()
	_, err := io.WriteString(writer, "{")
	require.NoError(t, err)
	require.Zero(t, f.count(t, "SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND xact_start IS NOT NULL"))
	_, err = io.WriteString(writer, "}")
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	require.Equal(t, 201, (<-done).Code)
}

func TestDocumentIdempotencyScope(t *testing.T) {
	t.Run("enrichment_after_commit", func(t *testing.T) {
		f := newDocumentFixture(t)
		f.failEnrichment = true
		// An independent handler has no platform replay. The client retries only
		// on a transient error, so a committed write must return its success.
		send := func() *httptest.ResponseRecorder {
			return f.serve(f.masked(), "POST", "/own", "own", strings.NewReader(_privateDoc))
		}
		w := send()
		if w.Code >= 500 {
			w = send()
		}
		require.Equal(t, 201, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "description")
		require.False(t, f.h.outer)
		require.Zero(t, f.enrichCalls)
		require.Equal(t, 1, f.h.calls)
		require.Equal(t, 1, f.count(t, "SELECT count(*) FROM doc_replay"))
		require.Zero(t, f.count(t, "SELECT count(*) FROM sys_idempotency"))
	})
	t.Run("enrichment_in_transaction", func(t *testing.T) {
		f := newDocumentFixture(t)
		f.failEnrichment = true
		for _, key := range []string{"", "enrich"} {
			before := f.enrichCalls
			f.call(t, f.ctx, "POST", "/docs", key, _privateDoc, 500)
			require.True(t, f.h.outer)
			require.Equal(t, before+1, f.enrichCalls)
			require.Zero(t, f.count(t, "SELECT count(*) FROM doc_replay"))
			require.Zero(t, f.count(t, "SELECT count(*) FROM sys_idempotency"))
			require.Zero(t, f.commits)
		}
		f.failEnrichment = false
		run := func() *httptest.ResponseRecorder {
			return f.call(t, f.ctx, "POST", "/docs", "enrich", _privateDoc, 201)
		}
		first := run()
		replay := run()
		require.Equal(t, replayID(t, first), replayID(t, replay))
		require.Equal(t, "true", replay.Header().Get("Idempotent-Replayed"))
		require.Equal(t, 1, f.count(t, "SELECT count(*) FROM doc_replay"))
		require.Equal(t, 1, f.commits)
	})

	f := newDocumentFixture(t)
	uid := replayID(t, f.call(t, f.ctx, "POST", "/docs", "control", _privateDoc, 201))
	require.True(t, f.h.outer)
	require.Equal(t, 1, f.count(t, "SELECT count(*) FROM sys_idempotency WHERE idempotency_key='control'"))
	f.call(t, f.ctx, "POST", "/docs/batch-action", "batch", fmt.Sprintf(`{"ids":[%q],"action":"setDeletionMark"}`, uid), 200)
	require.Equal(t, 1, f.count(t, "SELECT count(*) FROM doc_replay WHERE deletion_mark"))
	f.fail = true
	for _, key := range []string{"", "own"} {
		before := f.count(t, "SELECT count(*) FROM doc_replay")
		w := f.call(t, f.masked(), "POST", "/own", key, _privateDoc, 201)
		require.False(t, f.h.outer)
		require.NotContains(t, w.Body.String(), "description")
		require.Empty(t, f.resolved)
		require.Equal(t, before+1, f.count(t, "SELECT count(*) FROM doc_replay"))
	}
	require.Equal(t, 1, f.count(t, "SELECT count(*) FROM sys_idempotency"))
}

func TestDocumentListReferenceFailure(t *testing.T) {
	f := newDocumentFixture(t)
	f.call(t, f.ctx, "POST", "/docs", "", _privateDoc, 201)
	f.fail = true
	for _, req := range []struct{ method, path, body string }{
		{"GET", "/docs", ""},
		{"POST", "/docs/export-list", `{"columns":[{"key":"description","label":"Description"}]}`},
	} {
		f.resolved = "unexpected"
		failed := f.call(t, f.masked(), req.method, req.path, "", req.body, 500)
		require.Empty(t, f.resolved)
		require.Empty(t, failed.Header().Get("Content-Disposition"))
		require.NotContains(t, failed.Body.String(), "private-note")
	}
}
