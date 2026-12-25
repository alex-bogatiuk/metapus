package cryptoapp

import (
	"context"
	"errors"
	"testing"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/application/checkout"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/tenant"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
	"github.com/stretchr/testify/require"
)

type paymentLinkRepoStub struct {
	decimalPlaces int
	tokenErr      error
	saved         []string
}

func (r *paymentLinkRepoStub) GetWithdrawalTokenContext(context.Context, id.ID) (PortalWithdrawalToken, error) {
	return PortalWithdrawalToken{DecimalPlaces: r.decimalPlaces}, r.tokenErr
}

func (r *paymentLinkRepoStub) CreatePaymentLink(_ context.Context, _, _, _ id.ID, amount types.RawAmount, _ string, _ bool, _, _ int, _ *id.ID, _ string) error {
	r.saved = append(r.saved, amount.String())
	return nil
}

type checkoutRefsStub struct {
	checkout.Repository
	reserved int
}

func (r *checkoutRefsStub) Reserve(context.Context, checkout.Reference) error {
	r.reserved++
	return nil
}
func (r *checkoutRefsStub) Activate(context.Context, string) error { return nil }

type registryStub struct{ tenant.Registry }

func TestPaymentLinkTakesTheAmountInUnitsOfTheToken(t *testing.T) {
	cases := []struct {
		name          string
		amount        string
		decimalPlaces int
		tokenErr      error
		saved         string // empty: refused
	}{
		{name: "whole amount", amount: "50", decimalPlaces: 6, saved: "50000000"},
		{name: "fraction", amount: "10.5", decimalPlaces: 6, saved: "10500000"},
		{name: "more than int64", amount: "50.000000000000000001", decimalPlaces: 18, saved: "50000000000000000001"},
		{name: "too many decimal places", amount: "0.0000001", decimalPlaces: 6},
		{name: "zero", amount: "0.00", decimalPlaces: 6},
		{name: "negative", amount: "-1", decimalPlaces: 6},
		{name: "exponent", amount: "1e999999999", decimalPlaces: 6},
		{name: "unknown token", amount: "50", decimalPlaces: 6, tokenErr: errors.New("no rows")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &paymentLinkRepoStub{decimalPlaces: tc.decimalPlaces, tokenErr: tc.tokenErr}
			refsRepo := &checkoutRefsStub{}
			refs, err := checkout.NewService(checkout.Config{Repo: refsRepo, Registry: registryStub{}, PublicBaseURL: "http://127.0.0.1:8080"})
			require.NoError(t, err)
			service, err := NewPaymentLinkService(PaymentLinkServiceConfig{Repo: repo, Refs: refs})
			require.NoError(t, err)

			ctx := tenant.WithTenant(t.Context(), &tenant.Tenant{ID: "tenant-a"})
			_, err = service.Create(ctx, CreatePaymentLinkInput{MerchantID: id.New(), TokenID: id.New(), Amount: tc.amount, MaxUses: 1, TTLMinutes: 60})
			if tc.saved == "" {
				require.Error(t, err)
				require.Empty(t, repo.saved)
				require.Zero(t, refsRepo.reserved, "a refused amount must not leave a reserved public reference")
				return
			}
			require.NoError(t, err)
			require.Equal(t, []string{tc.saved}, repo.saved)
		})
	}
}
