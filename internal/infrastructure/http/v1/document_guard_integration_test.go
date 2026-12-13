//go:build integration

package v1

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/command"
	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// Each CommandRepository.Acquire attempts one insert, even on conflict.
type acquireCounter struct{ calls int }

func (counter *acquireCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if strings.Contains(data.SQL, "INSERT INTO sys_idempotency") {
		counter.calls++
	}
	return ctx
}

func (*acquireCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

type guardedDocumentStore struct {
	domain.DocumentService[*entity.Document]
	doc *entity.Document
}

func (s *guardedDocumentStore) Create(_ context.Context, d *entity.Document) error {
	s.doc = d
	return nil
}

func (s *guardedDocumentStore) GetByID(context.Context, id.ID) (*entity.Document, error) {
	return s.doc, nil
}

type requiredHandler struct {
	*handlers.BaseDocumentHandler[*entity.Document, struct{}, struct{}]
}

func (requiredHandler) RequiresCommandIdempotency() bool { return true }

func TestRequiredDocumentIdempotencyIsNotWrappedTwice(t *testing.T) {
	db := testsupport.NewSecurityTenants(t)[0]
	cfg := db.Pool.Config()
	counter := new(acquireCounter)
	cfg.ConnConfig.Tracer = counter
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	require.NoError(t, err)
	defer pool.Close()
	db.Tx = postgres.NewTxManagerFromRawPool(pool)
	reg := metadata.NewRegistry()
	def := metadata.Inspect(entity.Document{}, "Guarded", metadata.TypeDocument)
	def.Key, def.TableName, def.ReadPermission = "guarded", "doc_guarded", "guarded:read"
	reg.Register(def)
	ctx := readaccess.WithService(db.Context(appctx.UserContext{UserID: id.New().String(), IsAdmin: true}), postgres.NewAuthorizedReadService(reg, nil))
	store := new(guardedDocumentStore)
	h := requiredHandler{handlers.NewBaseDocumentHandler(handlers.NewBaseHandler(), handlers.BaseDocumentHandlerConfig[*entity.Document, struct{}, struct{}]{
		EntityName: def.Key, Service: store,
		MapCreateDTO: func(struct{}) (*entity.Document, error) { d := entity.NewDocument(); return &d, nil },
		MapToDTO:     func(d *entity.Document) any { return d },
	})}
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	RegisterDocumentRoutes(router.Group("/guarded"), h, "guarded", metadata.DocumentCapabilities{Create: true})
	run := func(key string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(ctx, "POST", "/guarded", strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	missing := run("")
	require.Equal(t, 400, missing.Code)
	require.Contains(t, missing.Body.String(), "IDEMPOTENCY_KEY_REQUIRED")
	require.Zero(t, counter.calls)
	first := run("required")
	require.Equal(t, 201, first.Code, first.Body.String())
	require.Equal(t, 1, counter.calls)
	result, err := h.ReplayPresenter()(ctx, command.Result{ResourceID: store.doc.ID.String()})
	require.NoError(t, err)
	require.JSONEq(t, first.Body.String(), string(result.Payload))
}
