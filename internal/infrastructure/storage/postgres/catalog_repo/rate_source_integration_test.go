//go:build integration

package catalog_repo_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/catalogs/rate_source"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

func TestRateSourceRepoRejectsForeignPools(t *testing.T) {
	tenant := testsupport.NewSecurityTenants(t)[0]
	ctx := tenant.Context(appctx.UserContext{})
	pool := func(code, provider string, marked bool) id.ID {
		t.Helper()
		uid := id.New()
		_, err := tenant.Pool.Exec(ctx, `INSERT INTO cat_integration_pools(id,code,name,provider,deletion_mark) VALUES($1,$2,$2,$3,$4)`, uid, code, provider, marked)
		require.NoError(t, err)
		return uid
	}
	newSource := func(code, name, sourceType string) *rate_source.RateSource {
		source := &rate_source.RateSource{Catalog: entity.NewCatalog(code, name), SourceType: rate_source.SourceType(sourceType), IsActive: true}
		source.Normalize()
		return source
	}
	good := pool("CG", "coingecko_demo", false)
	repo := catalog_repo.NewRateSourceRepo()
	existing := newSource("EXISTING", "Source", "coingecko")
	existing.IntegrationPoolID = &good
	require.NoError(t, tenant.Tx.RunInTransaction(ctx, func(ctx context.Context) error { return repo.Create(ctx, existing) }))

	tests := []struct {
		name     string
		giveType string
		givePool id.ID
	}{
		{name: "wrong provider", giveType: "coingecko", givePool: pool("OTHER", "getblock_net", false)},
		{name: "marked pool", giveType: "coingecko", givePool: pool("MARKED", "coingecko_demo", true)},
		{name: "manual source", giveType: "manual", givePool: good},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			invalid := newSource("INVALID", "Invalid", tt.giveType)
			invalid.IntegrationPoolID = &tt.givePool
			err := tenant.Tx.RunInTransaction(ctx, func(ctx context.Context) error { return repo.Create(ctx, invalid) })
			var appErr *apperror.AppError
			require.ErrorAs(t, err, &appErr)
			require.Equal(t, apperror.CodeValidation, appErr.Code)
			_, err = repo.GetByID(ctx, invalid.ID)
			require.True(t, apperror.IsNotFound(err), "%v", err)

			updated := *existing
			updated.SourceType = rate_source.SourceType(tt.giveType)
			updated.IntegrationPoolID = &tt.givePool
			err = tenant.Tx.RunInTransaction(ctx, func(ctx context.Context) error { return repo.Update(ctx, &updated) })
			require.ErrorAs(t, err, &appErr)
			require.Equal(t, apperror.CodeValidation, appErr.Code)
			stored, err := repo.GetByID(ctx, existing.ID)
			require.NoError(t, err)
			require.Equal(t, &good, stored.IntegrationPoolID)
			require.Equal(t, existing.SourceType, stored.SourceType)
			require.Equal(t, existing.Version, stored.Version)
		})
	}
}
