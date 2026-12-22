package outboundapp

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/workerjob"
)

// panickingBroadcaster hands the transaction to the network and panics before
// the caller can record the outcome, once.
type panickingBroadcaster struct{ sent []crypto.SignedTxEnvelope }

func (b *panickingBroadcaster) Broadcast(_ context.Context, signed crypto.SignedTxEnvelope) (crypto.BroadcastOutcome, error) {
	b.sent = append(b.sent, signed)
	if len(b.sent) == 1 {
		panic("defect after the network accepted the transaction")
	}
	return crypto.BroadcastOutcome{Status: crypto.BroadcastAlreadyKnown, TxHash: signed.TxHash}, nil
}

// newSignature gives every signature its own hash, so that a second signature
// cannot pass for the saved one.
func newSignature(signed crypto.SignedTxEnvelope, call int) crypto.SignedTxEnvelope {
	signed.TxHash = fmt.Sprintf("%s-%d", signed.TxHash, call)
	signed.Payload = fmt.Appendf(nil, `{"signature":%d}`, call)
	return signed
}

// The authorization doubles keep the contract of
// SigningAuthorizationService.SignOrReuse: a saved envelope is returned as is
// (its first check of record.SignedTx).
type replayingFundingAuth struct{ *nfAuthStub }

func (s replayingFundingAuth) SignOrReuse(ctx context.Context, signer crypto.PolicyAwareTransactionSigner, record SigningAuthorizationRecord) (crypto.SignedTxEnvelope, error) {
	if record.SignedTx != nil {
		return *record.SignedTx, nil
	}
	s.signedTx = newSignature(s.signedTx, s.signCalls+1)
	return s.nfAuthStub.SignOrReuse(ctx, signer, record)
}

type replayingSweepAuth struct{ *sweepAuthStub }

func (s replayingSweepAuth) SignOrReuse(ctx context.Context, signer crypto.PolicyAwareTransactionSigner, record SigningAuthorizationRecord) (crypto.SignedTxEnvelope, error) {
	if record.SignedTx != nil {
		return *record.SignedTx, nil
	}
	s.signedTx = newSignature(s.signedTx, s.signCalls+1)
	return s.sweepAuthStub.SignOrReuse(ctx, signer, record)
}

func requireSameTransaction(t *testing.T, sent []crypto.SignedTxEnvelope) {
	t.Helper()
	require.NotEmpty(t, sent)
	for _, signed := range sent {
		require.Equal(t, sent[0], signed, "a restart may only repeat the saved transaction, byte for byte")
	}
}

func TestNativeFundingAfterPanicSendsOnlyTheSavedTransaction(t *testing.T) {
	service, store, _, auth, _, driver, policy, req, fee := newNativeFundingWriteTestHarness(t)
	network := &panickingBroadcaster{}
	driver.broadcaster = network
	service.authorizations = replayingFundingAuth{auth}
	ensure := func(ctx context.Context) error {
		_, err := service.Ensure(ctx, driver, policy, req, nil, fee)
		return err
	}
	require.ErrorContains(t, workerjob.Protect(t.Context(), ensure), "panic: ")
	require.Equal(t, "signed", store.funding.Status)

	require.ErrorIs(t, workerjob.Protect(t.Context(), ensure), ErrNativeFundingPending)
	require.Equal(t, 1, auth.signCalls)
	require.Len(t, network.sent, 2)
	requireSameTransaction(t, network.sent)
	require.Equal(t, "broadcast", store.funding.Status)
	require.Equal(t, network.sent[0].TxHash, store.funding.TxHash)
}

func TestSweepAfterPanicSendsOnlyTheSavedTransaction(t *testing.T) {
	executor, repo, _, auth, _, _, task := newSweepWriteTestHarness(t, time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC))
	driver, err := executor.drivers.Resolve(task.NetworkID)
	require.NoError(t, err)
	network := &panickingBroadcaster{}
	driver.(*nfDriverStub).broadcaster = network
	executor.authorizations = replayingSweepAuth{auth}
	sweepID := id.New()
	broadcast := func(ctx context.Context) error {
		_, err := executor.BroadcastLine(ctx, task, task.HotWallet(), sweepID)
		return err
	}
	require.ErrorContains(t, workerjob.Protect(t.Context(), broadcast), "panic: ")
	require.Equal(t, "signed", repo.auth.Status)

	require.NoError(t, workerjob.Protect(t.Context(), broadcast))
	require.Equal(t, 1, auth.signCalls)
	require.Len(t, network.sent, 2)
	requireSameTransaction(t, network.sent)
	require.Equal(t, "broadcast", repo.attemptStatus)
}
