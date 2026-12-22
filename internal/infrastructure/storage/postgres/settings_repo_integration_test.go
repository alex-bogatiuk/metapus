//go:build integration

package postgres_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

func TestSettingsSaveOnlyAKnownTimezone(t *testing.T) {
	db := testsupport.NewSecurityTenants(t)[0]
	ctx := db.Context(appctx.UserContext{IsAdmin: true})
	repo := postgres.NewSettingsRepo()
	before, err := repo.Get(ctx)
	require.NoError(t, err)

	saved, err := repo.UpdateSection(ctx, "general", json.RawMessage(`{"timezone":"Asia/Shanghai"}`), before.Version)
	require.NoError(t, err)
	require.Equal(t, "Asia/Shanghai", saved.General.Timezone)
	location, err := postgres.TenantLocation(ctx)
	require.NoError(t, err)
	require.Equal(t, "Asia/Shanghai", location.String())

	for _, data := range []string{`{}`, `{"timezone":"Local"}`, `{"timezone":"Moscow"}`} {
		_, err = repo.UpdateSection(ctx, "general", json.RawMessage(data), saved.Version)
		appErr, ok := apperror.AsAppError(err)
		require.True(t, ok, data)
		require.Equal(t, http.StatusBadRequest, appErr.HTTPStatus, data)
	}
	after, err := repo.Get(ctx)
	require.NoError(t, err)
	require.Equal(t, saved, after)
}
