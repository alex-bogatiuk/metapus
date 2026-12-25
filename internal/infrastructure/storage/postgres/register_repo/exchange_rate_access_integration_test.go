//go:build integration

package register_repo_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/exchangerateapp"
	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	er "github.com/alex-bogatiuk/metapus/internal/domain/registers/exchange_rate"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
	"github.com/alex-bogatiuk/metapus/internal/platformcontent"
)

// rateReader is a user who may read the register, with the reads of the
// platform's own metadata.
func rateReader(t *testing.T, ctx context.Context) context.Context {
	t.Helper()
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(engine.Stop)
	factories := v1.NewFactoryRegistry()
	platformcontent.Register(factories, platformcontent.Integrations{})
	ctx = readaccess.WithService(ctx, postgres.NewAuthorizedReadService(v1.BuildReadRegistry(factories), engine))
	ctx = security.WithDataScope(ctx, &security.DataScope{})
	return appctx.WithUser(ctx, &appctx.UserContext{UserID: id.New().String(), Permissions: []string{"register:exchange_rate:read"}})
}

// The pages of the register apply the reader's security profile: hidden fields
// are left out, denied records are absent, and nothing is selected by a hidden
// field.
func TestExchangeRatePagesApplyTheSecurityProfile(t *testing.T) {
	ctx, pool, repo, cfg, m := rateFixture(t)
	stamp := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	for i, price := range []string{"1.000000000000000001", "2"} {
		due(t, ctx, pool, cfg)
		token := id.New()
		ok, err := repo.Claim(ctx, cfg, token)
		require.NoError(t, err)
		require.True(t, ok)
		_, err = repo.Finish(ctx, cfg, token, er.FetchResult{Requested: 1, Observations: []er.Observation{observation(m, stamp.Add(time.Duration(i)*time.Second), price)}})
		require.NoError(t, err)
	}
	app := exchangerateapp.NewRegisterService(repo, register_repo.RateSnapshot)
	reader := rateReader(t, ctx)
	current := func(ctx context.Context, status er.Status) []er.Resolution {
		t.Helper()
		page, err := app.Current(ctx, exchangerateapp.CurrentRequest{CurrencyID: &m.Currency.ID, Status: status})
		require.NoError(t, err)
		return page.Items
	}
	history := func(ctx context.Context) (exchangerateapp.HistoryPage, error) {
		return app.History(ctx, exchangerateapp.HistoryRequest{CurrencyID: m.Currency.ID})
	}
	hide := func(columns ...string) context.Context {
		allowed := []string{"*"}
		for _, column := range columns {
			allowed = append(allowed, "-"+column)
		}
		return security.WithFieldPolicies(reader, map[string]*security.FieldPolicy{
			er.RegisterKey + ":read": {EntityName: er.RegisterKey, Action: "read", AllowedFields: allowed},
		})
	}
	requireCode := func(t *testing.T, err error, status int) {
		t.Helper()
		appErr, ok := apperror.AsAppError(err)
		require.True(t, ok, "%v", err)
		require.Equal(t, status, appErr.HTTPStatus)
	}

	items := current(reader, "")
	require.Len(t, items, 1)
	require.Equal(t, er.StatusFresh, items[0].Status)
	latest := *items[0].SelectedQuote
	require.Equal(t, "2", latest.Rate.String())
	page, err := history(reader)
	require.NoError(t, err)
	require.Len(t, page.Items, 2)
	require.Equal(t, "1.000000000000000001", page.Items[1].Rate.String())

	t.Run("no permission", func(t *testing.T) {
		stranger := appctx.WithUser(reader, &appctx.UserContext{UserID: id.New().String()})
		_, err := app.Quote(stranger, latest.ID)
		requireCode(t, err, http.StatusForbidden)
	})
	t.Run("hidden rate", func(t *testing.T) {
		ctx := hide("rate")
		item := current(ctx, "")[0]
		require.Equal(t, er.StatusFresh, item.Status)
		require.NotNil(t, item.FreshUntil)
		for _, quote := range []*er.Quote{item.SelectedQuote, item.LastKnownQuote} {
			require.True(t, quote.Rate.IsZero())
			require.Equal(t, latest.Version, quote.Version)
		}
		page, err := history(ctx)
		require.NoError(t, err)
		require.Len(t, page.Items, 2)
		require.True(t, page.Items[0].Rate.IsZero())
		quote, err := app.Quote(ctx, latest.ID)
		require.NoError(t, err)
		require.True(t, quote.Rate.IsZero())
		require.Equal(t, latest.Currency, quote.Currency)
	})
	t.Run("hidden time of the rate", func(t *testing.T) {
		ctx := hide("provider_updated_at")
		item := current(ctx, "")[0]
		require.True(t, item.SelectedQuote.ProviderUpdatedAt.IsZero())
		require.Nil(t, item.FreshUntil, "it is the time of the rate plus a constant")
		_, err := history(ctx)
		requireCode(t, err, http.StatusForbidden)
	})
	t.Run("hidden currency", func(t *testing.T) {
		ctx := hide("currency_id")
		item := current(ctx, "")[0]
		require.Equal(t, er.StatusMissing, item.Status)
		require.Nil(t, item.LastKnownQuote)
		_, err := history(ctx)
		requireCode(t, err, http.StatusForbidden)
	})
	t.Run("hidden source", func(t *testing.T) {
		ctx := hide("rate_source_id")
		page, err := history(ctx)
		require.NoError(t, err)
		require.Zero(t, page.Items[0].Source)
		_, err = app.History(ctx, exchangerateapp.HistoryRequest{CurrencyID: m.Currency.ID, SourceID: &cfg.Source.ID})
		requireCode(t, err, http.StatusForbidden)
	})
	t.Run("denied records", func(t *testing.T) {
		ctx := security.WithPolicyRules(reader, []security.PolicyRule{&security_profile.PolicyRule{
			ID: id.New(), EntityName: er.RegisterKey, Expression: "doc.id == '" + latest.ID.String() + "'", Actions: []string{"read"}, Effect: "deny", Enabled: true,
		}})
		item := current(ctx, "")[0]
		require.Equal(t, er.StatusMissing, item.Status)
		require.Nil(t, item.SelectedQuote)
		require.Nil(t, item.LastKnownQuote)
		require.Empty(t, current(ctx, er.StatusFresh), "the filter must not disclose the denied record")
		page, err := history(ctx)
		require.NoError(t, err)
		require.Len(t, page.Items, 1)
		require.NotEqual(t, latest.ID, page.Items[0].ID)
		_, err = app.Quote(ctx, latest.ID)
		requireCode(t, err, http.StatusNotFound)
	})
}
