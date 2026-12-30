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
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/settings"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
)

type stubSettingsRepo struct {
	current *settings.Settings
}

func (s *stubSettingsRepo) Get(context.Context) (*settings.Settings, error) {
	return s.current, nil
}

func (s *stubSettingsRepo) UpdateSection(_ context.Context, section string, data json.RawMessage, _ int) (*settings.Settings, error) {
	if section == "general" {
		var general settings.GeneralSettings
		if err := json.Unmarshal(data, &general); err != nil {
			return nil, err
		}
		s.current.General = general
		s.current.Version++
	}
	return s.current, nil
}

func TestSettingsGeneralReadableByNonAdminAndAdminOnlyEndpointsLocalized403(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &stubSettingsRepo{
		current: &settings.Settings{
			General: settings.GeneralSettings{Timezone: "Europe/Moscow"},
			Version: 1,
		},
	}

	buildRouter := func(user *appctx.UserContext) *gin.Engine {
		r := gin.New()
		r.Use(middleware.ErrorHandler())
		r.Use(func(c *gin.Context) {
			ctx := appctx.WithUser(c.Request.Context(), user)
			c.Request = c.Request.WithContext(ctx)
			permSet := make(map[string]struct{}, len(user.Permissions))
			for _, p := range user.Permissions {
				permSet[p] = struct{}{}
			}
			c.Set("permissions_set", permSet)
			c.Next()
		})
		NewSettingsHandler(NewBaseHandler(), repo).RegisterRoutes(r.Group("/api/v1"))
		return r
	}

	nonAdmin := &appctx.UserContext{
		UserID:      "01960000-0000-7000-8000-000000000001",
		Email:       "manager@metapus.io",
		Roles:       []string{"manager"},
		Permissions: []string{"document:work_order:read"},
		IsAdmin:     false,
	}

	// Non-admin user can read /settings/general to format & submit document dates in tenant TZ.
	rUser := buildRouter(nonAdmin)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/settings/general", nil)
	rUser.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	var general settings.GeneralSettings
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &general))
	require.Equal(t, "Europe/Moscow", general.Timezone)

	// Non-admin user is denied full /settings with localized Russian copy.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil)
	rUser.ServeHTTP(rec, req)
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Contains(t, rec.Body.String(), "Недостаточно прав для этого действия")
	require.NotContains(t, rec.Body.String(), "insufficient")

	// Non-admin user is denied PATCH /settings/general with localized Russian copy.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/settings/general", strings.NewReader(`{"data":{"timezone":"UTC"},"version":1}`))
	req.Header.Set("Content-Type", "application/json")
	rUser.ServeHTTP(rec, req)
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Contains(t, rec.Body.String(), "Недостаточно прав для этого действия")
}
