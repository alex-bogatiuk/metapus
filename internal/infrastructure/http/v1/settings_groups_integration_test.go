//go:build integration

package v1

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/settings"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/auth_repo"
)

// The settings of a configuration are read and saved over HTTP, conflict by
// version, leave an event and keep the object they refer to.
func TestConfigurationSettings(t *testing.T) {
	type values struct {
		Days int    `json:"days" meta:"label:Дней"`
		Pair *id.ID `json:"pair" meta:"label:Цель,ref:pair_cat"`
	}
	group := settings.NewGroup(settings.GroupDefinition{Key: "pairs", Label: "Пары"}, values{Days: 3})
	var factories *FactoryRegistry
	f := newPairFixture(t, func(r *FactoryRegistry) { factories = r; r.RegisterSettings(group) })
	const route = "/settings/configuration"
	// The step-up itself is the guard's concern; the mounted route has it.
	handlers.NewSettingsGroupHandler(handlers.NewBaseHandler(), settings.NewGroupService(factories.SettingsGroups(), postgres.NewEventLogRepo())).
		RegisterRoutes(f.router.Group(""), func(c *gin.Context) { c.Next() })
	RegisterSettingsGroupRoutes(f.router.Group("/guarded"), RouterConfig{MFARepo: auth_repo.NewMFARepo(), EventLogRepo: postgres.NewEventLogRepo()}, factories)
	call := func(method, path, body string, status int) []byte {
		req := httptest.NewRequestWithContext(f.ctx, method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.Bytes()
	}
	var groups []dto.SettingsGroupResponse
	require.NoError(t, json.Unmarshal(call("GET", route, "", 200), &groups))
	require.Len(t, groups, 1)
	require.Equal(t, "Пары", groups[0].Label)
	require.Zero(t, groups[0].Version)
	require.JSONEq(t, `{"days":3,"pair":null}`, string(groups[0].Values))
	require.Equal(t, "pair_cat", groups[0].Fields[1].ReferenceType)

	send := func(days int, pair string, version, status int) string {
		return string(call("PUT", route+"/pairs", fmt.Sprintf(`{"version":%d,"values":{"days":%d,"pair":%s}}`, version, days, pair), status))
	}
	target := fmt.Sprintf("%q", f.target.ID)
	call("PUT", "/guarded"+route+"/pairs", `{"version":0,"values":{"days":9,"pair":null}}`, 401) // no confirmed session
	call("PUT", route+"/unknown", `{"version":0,"values":{}}`, 404)
	call("PUT", route+"/pairs", `{"values":{}}`, 400)
	require.Contains(t, send(5, fmt.Sprintf("%q", id.New()), 0, 400), "pair")
	require.Contains(t, send(3, "null", 0, 200), `"version":0`, "nothing changed")
	require.Contains(t, send(5, target, 0, 200), `"version":1`)
	send(6, target, 0, 409)
	require.Contains(t, send(6, target, 1, 200), `"version":2`)
	send(7, target, 1, 409)
	got, err := group.Get(f.ctx)
	require.NoError(t, err)
	require.Equal(t, values{Days: 6, Pair: &f.target.ID}, got)

	rows, err := f.db.Pool.Query(f.ctx, `SELECT message, details::text FROM sys_event_log WHERE event_type = 'system.settings_changed' ORDER BY id`)
	require.NoError(t, err)
	var events []string
	for rows.Next() {
		var message, details string
		require.NoError(t, rows.Scan(&message, &details))
		require.Equal(t, "Настройки «Пары» изменены", message)
		events = append(events, details)
	}
	require.NoError(t, rows.Err())
	require.Len(t, events, 2)
	require.JSONEq(t, `{"key":"pairs","changes":[{"field":"days","label":"Дней","from":5,"to":6}]}`, events[1])

	// The chosen object can be neither deleted nor purged while it is chosen.
	refs, err := postgres.NewRefFinderRepo(f.meta).WithSettings(group).RegisterReferences(f.ctx, domain.FindReferencesRequest{EntityName: "PairCat", EntityID: f.target.ID})
	require.NoError(t, err)
	require.Equal(t, []domain.RegisterReference{{RegisterKey: "settings:pairs", RegisterLabel: "Настройки: Пары", Field: "pair", FieldLabel: "Цель", Count: 1}}, refs)
	require.ErrorContains(t, f.cat.Delete(f.ctx, f.target.ID), "Объект выбран в настройках: «Пары», поле «Цель»")
	_, err = f.db.Pool.Exec(f.ctx, "UPDATE cat_pair SET deletion_mark = true")
	require.NoError(t, err)
	marked := []domain.MarkedObjectRef{{EntityName: "PairCat", EntityID: f.target.ID}}
	deleter := postgres.NewMarkedObjectsRepo(f.meta, nil).WithSettings(group)
	plan, err := deleter.PlanDeletion(f.ctx, marked)
	require.NoError(t, err)
	require.Equal(t, 1, plan.Blocked)
	require.Equal(t, domain.SourceKindSettings, plan.Items[0].BlockedBy.SourceEntityType)
	require.Equal(t, "Настройки: Пары", plan.Items[0].BlockedBy.Presentation)
	result, err := deleter.DeleteMarked(f.ctx, marked)
	require.NoError(t, err)
	require.Equal(t, 1, result.Skipped)

	send(6, "null", 2, 200)
	result, err = deleter.DeleteMarked(f.ctx, marked)
	require.NoError(t, err)
	require.Equal(t, 1, result.Deleted, result)
}

// A default nobody has saved keeps its object too.
func TestConfigurationSettingsDefaultKeepsItsObject(t *testing.T) {
	type values struct {
		Pair id.ID `json:"pair" meta:"label:Цель,ref:pair_cat" binding:"required"`
	}
	chosen := id.New()
	group := settings.NewGroup(settings.GroupDefinition{Key: "pairs", Label: "Пары"}, values{Pair: chosen})
	f := newPairFixture(t, func(r *FactoryRegistry) { r.RegisterSettings(group) })
	_, err := f.db.Pool.Exec(f.ctx, "INSERT INTO cat_pair(id,name,code) VALUES ($1,'По умолчанию','DEF')", chosen)
	require.NoError(t, err)
	require.ErrorContains(t, f.cat.Delete(f.ctx, chosen), "Объект выбран в настройках")
	require.NoError(t, f.cat.Delete(f.ctx, f.target.ID))
}

func TestSettingsDeclarationRejectsMisuse(t *testing.T) {
	type values struct {
		Pair *id.ID `json:"pair" meta:"label:Цель,ref:missing"`
	}
	group := settings.NewGroup(settings.GroupDefinition{Key: "pairs", Label: "Пары"}, values{})
	reg := NewFactoryRegistry()
	reg.RegisterSettings(group)
	require.PanicsWithValue(t, "duplicate settings group: pairs", func() { reg.RegisterSettings(group) })
	require.PanicsWithValue(t, `settings group "pairs": field pair refers to unknown type "missing"`, reg.ResolveMetadata)
}
