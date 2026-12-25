package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/listview"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type savedViews struct {
	listview.Repository
	views []*listview.ListView
}

func (s savedViews) GetList(context.Context, string, uuid.UUID) ([]*listview.ListView, error) {
	return s.views, nil
}

// The configuration's views come before the saved ones, with an id that stays
// the same, and not to a reader who may not see the field they filter by.
func TestListViewsOfTheConfiguration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	reg := metadata.NewRegistry()
	reg.Register(metadata.EntityDef{
		Key: "order", Name: "Order", Type: metadata.TypeDocument,
		Fields: []metadata.FieldDef{{Name: "status", PolicyKey: "status"}, {Name: "posted", PolicyKey: "posted"}},
		ListViews: []metadata.ListViewDef{
			{Key: "open", Name: "Открытые", Filters: map[string]metadata.ListViewFilter{"status": {Operator: "eq", Value: "open"}}},
			{Key: "posted", Name: "Проведённые", Filters: map[string]metadata.ListViewFilter{"posted": {Operator: "eq", Value: true}}},
		},
	})
	saved := &listview.ListView{ID: uuid.New(), EntityType: "order", Name: "Мой", Visibility: listview.VisibilityPersonal, Version: 1, Config: listview.Config{Filters: json.RawMessage(`{}`)}}
	handler := NewListViewHandler(NewBaseHandler(), listview.NewService(savedViews{views: []*listview.ListView{saved}}), reg)
	router := gin.New()
	router.GET("/me/list-views/:entityType", handler.GetList)
	get := func(ctx context.Context, entity string) []dto.ListViewResponse {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/me/list-views/"+entity, nil))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var views []dto.ListViewResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &views))
		return views
	}
	names := func(views []dto.ListViewResponse) []string {
		var out []string
		for _, view := range views {
			out = append(out, view.Name)
		}
		return out
	}

	ctx := appctx.WithUser(t.Context(), &appctx.UserContext{UserID: uuid.NewString()})
	views := get(ctx, "order")
	require.Equal(t, []string{"Открытые", "Проведённые", "Мой"}, names(views))
	require.True(t, views[0].BuiltIn)
	require.Equal(t, listview.VisibilitySystem, views[0].Visibility)
	require.JSONEq(t, `{"status":{"operator":"eq","value":"open"}}`, string(views[0].Config.Filters))
	require.False(t, views[2].BuiltIn)
	require.Equal(t, views[0].ID, get(ctx, "order")[0].ID)
	require.NotEqual(t, views[0].ID, views[1].ID)

	blind := security.WithFieldPolicies(ctx, map[string]*security.FieldPolicy{"order:read": {EntityName: "order", Action: "read", AllowedFields: []string{"*", "-status"}}})
	require.Equal(t, []string{"Проведённые", "Мой"}, names(get(blind, "order")))
	require.Equal(t, []string{"Мой"}, names(get(ctx, "unknown")))
}
