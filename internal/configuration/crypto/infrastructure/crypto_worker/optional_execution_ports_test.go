package crypto_worker

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/application/outboundapp"
	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/domain/documents/crypto_network_operation"
	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/infrastructure/storage/postgres/crypto_document_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/tenant"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/tx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func TestOptionalExecutionFacadesFailClosedWhenAbsent(t *testing.T) {
	var funding *NativeFundingService
	ready, err := funding.Ensure(t.Context(), nil, crypto.NetworkPolicy{}, NativeFundingRequest{}, nil, types.ZeroRawAmount())
	require.False(t, ready)
	require.ErrorIs(t, err, ErrNativeFundingHeld)
	const notConfigured = "crypto network operation coordinator is not configured"
	var operations *outboundapp.NetworkOperationCoordinator
	_, err = operations.EnsureActivationBroadcast(t.Context(), AccountActivationTask{}, "saved-hash")
	require.EqualError(t, err, notConfigured)
	_, err = operations.FinalizeActivation(t.Context(), id.New(), id.New(), crypto.ChainReceipt{})
	require.EqualError(t, err, notConfigured)

	repo := crypto_document_repo.NewCryptoNetworkOperationRepo()
	t.Run("missing network operation service", func(t *testing.T) {
		txm := &activationTransactionSpy{}
		ctx := tenant.WithTxManager(t.Context(), txm)
		operations := newNetworkOperationCoordinator(repo, nil, NewFeeBudgetManager())

		_, err := operations.EnsureActivationBroadcast(ctx, AccountActivationTask{}, "saved-hash")
		require.EqualError(t, err, notConfigured)
		_, err = operations.RecoverActivationBroadcast(ctx, AccountActivationTask{}, "saved-hash")
		require.EqualError(t, err, notConfigured)
		require.Zero(t, txm.calls)
	})
	t.Run("missing fee budget manager", func(t *testing.T) {
		txm := &activationTransactionSpy{}
		ctx := tenant.WithTxManager(t.Context(), txm)
		service := crypto_network_operation.NewService(repo, nil, nil, nil)
		operations := newNetworkOperationCoordinator(repo, service, nil)
		activationID, reservationID := id.New(), id.New()
		receipt := crypto.ChainReceipt{
			Status:       crypto.ReceiptSucceeded,
			Canonicality: crypto.CanonicalityCanonical,
			Finality:     crypto.FinalitySolidified,
		}

		_, err := operations.FinalizeActivation(ctx, activationID, reservationID, receipt)
		require.EqualError(t, err, notConfigured)
		_, err = operations.FinalizeActivationRepair(ctx, outboundapp.ActivationCostRepairTask{ActivationID: activationID}, reservationID, receipt)
		require.EqualError(t, err, notConfigured)
		require.Zero(t, txm.calls)
	})
}

type activationTransactionSpy struct {
	tx.Manager
	calls int
}

func (s *activationTransactionSpy) RunInTransaction(context.Context, func(context.Context) error) error {
	s.calls++
	return errors.New("unexpected activation transaction")
}
