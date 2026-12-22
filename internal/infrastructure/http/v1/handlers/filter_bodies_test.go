package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type filterBodyService struct {
	domain.DocumentService[struct{}]
	listCalls, listIDCalls []domain.ListFilter
}

func (s *filterBodyService) List(_ context.Context, f domain.ListFilter) (domain.CursorListResult[struct{}], error) {
	s.listCalls = append(s.listCalls, f)
	return domain.CursorListResult[struct{}]{}, nil
}

func (s *filterBodyService) ListIDs(_ context.Context, f domain.ListFilter, _ int) ([]id.ID, error) {
	s.listIDCalls = append(s.listIDCalls, f)
	return nil, nil
}

func TestFilterBodiesRejectUnknownItemKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const (
		quantity = "922337203685477.5807"
		item     = `"filter":[{"field":"quantity","operator":"eq","value":`
	)
	routes := []struct {
		name       string
		path       string
		fields     string
		listMethod bool
	}{
		{"export", "/docs/export", `"columns":[{"key":"quantity","label":"Quantity"}]`, true},
		{"batch", "/docs/batch-action-by-filter", `"action":"post"`, false},
	}
	tests := []struct {
		name                string
		giveFilter          string
		giveWithoutRequired bool
		wantStatus          int
		wantValue           any
		wantMessage         string
	}{
		{"rejects scale", item + quantity + `,"scale":10000}]`, false, http.StatusBadRequest, nil, "invalid request body"},
		{"rejects unknown operator", `"filter":[{"field":"quantity","operator":"near","value":1}]`, false, http.StatusBadRequest, nil, "invalid filter"},
		{"keeps exact number", item + quantity + `}]`, false, http.StatusOK, json.Number(quantity), ""},
		{"keeps exact string", item + `"` + quantity + `"}]`, false, http.StatusOK, quantity, ""},
		{"accepts omitted filter", "", false, http.StatusOK, nil, ""},
		{"accepts null filter", `"filter":null`, false, http.StatusOK, nil, ""},
		{"validates required fields", item + quantity + `}]`, true, http.StatusBadRequest, nil, "invalid request body"},
	}

	for _, route := range routes {
		t.Run(route.name, func(t *testing.T) {
			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					service := &filterBodyService{}
					h := NewBaseDocumentHandler(NewBaseHandler(), BaseDocumentHandlerConfig[struct{}, struct{}, struct{}]{EntityName: "fixture", Service: service})
					router := gin.New()
					router.Use(middleware.ErrorHandler(), func(c *gin.Context) {
						c.Set("permissions_set", map[string]struct{}{"document:fixture:post": {}})
						c.Request = c.Request.WithContext(appctx.WithUser(withDocumentReader(c.Request.Context()), &appctx.UserContext{UserID: id.New().String(), Permissions: []string{"document:fixture:read"}}))
					})
					h.ConfigureRouteAccess("document:fixture", metadata.DocumentCapabilities{Post: true})
					router.POST("/docs/export", h.ExportList)
					router.POST("/docs/batch-action-by-filter", h.BatchActionByFilter)

					fields := make([]string, 0, 2)
					if !tt.giveWithoutRequired {
						fields = append(fields, route.fields)
					}
					if tt.giveFilter != "" {
						fields = append(fields, tt.giveFilter)
					}
					body := "{" + strings.Join(fields, ",") + "}"
					req := httptest.NewRequest(http.MethodPost, route.path, strings.NewReader(body))
					req.Header.Set("Content-Type", "application/json")
					rec := httptest.NewRecorder()
					router.ServeHTTP(rec, req)

					require.Equal(t, tt.wantStatus, rec.Code)
					if tt.wantStatus == http.StatusBadRequest {
						require.Empty(t, service.listCalls)
						require.Empty(t, service.listIDCalls)
						var problem struct {
							Code    string `json:"code"`
							Message string `json:"message"`
						}
						require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &problem))
						require.Equal(t, "VALIDATION_ERROR", problem.Code)
						require.Equal(t, tt.wantMessage, problem.Message)
						return
					}

					calls := service.listIDCalls
					if route.listMethod {
						require.Empty(t, service.listIDCalls)
						calls = service.listCalls
					} else {
						require.Empty(t, service.listCalls)
					}
					require.Len(t, calls, 1)
					var wantFilters []filter.Item
					if tt.wantValue != nil {
						wantFilters = []filter.Item{{Field: "quantity", Operator: filter.Equal, Value: tt.wantValue}}
					}
					require.Equal(t, wantFilters, calls[0].AdvancedFilters)
				})
			}
		})
	}
}
