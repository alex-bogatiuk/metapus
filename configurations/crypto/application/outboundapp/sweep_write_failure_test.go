package outboundapp

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/catalogs/token"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/catalogs/wallet"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/documents/crypto_sweep"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/numerator"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type sweepNumeratorStub struct {
	numerator.Generator
}

func (sweepNumeratorStub) GetNextNumber(context.Context, numerator.Config, time.Time) (string, error) {
	return "SWP-0001", nil
}

type sweepDocRepoStub struct {
	crypto_sweep.Repository
	doc *crypto_sweep.CryptoSweep
}

func (r *sweepDocRepoStub) Update(_ context.Context, doc *crypto_sweep.CryptoSweep) error {
	r.doc = doc
	return nil
}

type sweepRepoStub struct {
	SweepRepository
	doc                    *crypto_sweep.CryptoSweep
	ensureDocErr           error
	auth                   SigningAuthorizationRecord
	hasAuth                bool
	attemptStatus          string
	execStatus             string
	claimsReleased         int
	cancelAllocCalls       int
	markAttemptHeldCalls   int
	markAttemptFailedCalls int
	markAuthFailedCalls    int
	markAuthHeldCalls      int

	markAuthFailedErr    error
	markAuthHeldErr      error
	markAttemptHeldErr   error
	markAttemptFailedErr error
	markExecStatusErr    error
	cancelAllocErr       error
	releaseClaimsErr     error
}

func (r *sweepRepoStub) EnsureSweepExecutionDocument(_ context.Context, _ []id.ID, candidate *crypto_sweep.CryptoSweep, _ crypto_sweep.Repository) (*crypto_sweep.CryptoSweep, error) {
	if r.ensureDocErr != nil {
		return nil, r.ensureDocErr
	}
	if r.doc == nil {
		r.doc = candidate
	}
	return r.doc, nil
}
func (r *sweepRepoStub) GetSweepSigningAttempt(context.Context, SweepTask) (SigningAuthorizationRecord, bool, error) {
	return r.auth, r.hasAuth, nil
}
func (r *sweepRepoStub) MarkSigningAuthorizationBroadcast(context.Context, string, string) error {
	r.auth.Status = "broadcast"
	return nil
}
func (r *sweepRepoStub) MarkSigningAuthorizationFailed(context.Context, string, string) error {
	r.markAuthFailedCalls++
	if r.markAuthFailedErr != nil {
		return r.markAuthFailedErr
	}
	r.auth.Status = "failed"
	return nil
}
func (r *sweepRepoStub) MarkSigningAuthorizationHeld(context.Context, string, string) error {
	r.markAuthHeldCalls++
	if r.markAuthHeldErr != nil {
		return r.markAuthHeldErr
	}
	r.auth.Status = "held"
	return nil
}
func (r *sweepRepoStub) MarkSweepAttemptResourceReady(context.Context, id.ID) error {
	r.attemptStatus = "resource_ready"
	return nil
}
func (r *sweepRepoStub) MarkSweepAttemptSigning(context.Context, id.ID) error {
	r.attemptStatus = "signing"
	return nil
}
func (r *sweepRepoStub) MarkSweepAttemptBroadcast(context.Context, id.ID) error {
	r.attemptStatus = "broadcast"
	return nil
}
func (r *sweepRepoStub) MarkSweepAttemptHeld(context.Context, id.ID, string) error {
	r.markAttemptHeldCalls++
	if r.markAttemptHeldErr != nil {
		return r.markAttemptHeldErr
	}
	r.attemptStatus = "held"
	return nil
}
func (r *sweepRepoStub) MarkSweepAttemptFailed(context.Context, id.ID, string) error {
	r.markAttemptFailedCalls++
	if r.markAttemptFailedErr != nil {
		return r.markAttemptFailedErr
	}
	r.attemptStatus = "failed"
	return nil
}
func (r *sweepRepoStub) MarkSweepExecutionStatus(_ context.Context, _ id.ID, status string) error {
	if r.markExecStatusErr != nil {
		return r.markExecStatusErr
	}
	r.execStatus = status
	return nil
}
func (r *sweepRepoStub) CancelSweepAttemptAllocation(context.Context, id.ID, string, string) error {
	r.cancelAllocCalls++
	return r.cancelAllocErr
}
func (r *sweepRepoStub) RecordSweepLineBroadcast(context.Context, id.ID, id.ID, string, types.RawAmount) error {
	return nil
}
func (r *sweepRepoStub) ReleaseSweepClaims(_ context.Context, _ []id.ID) error {
	if r.releaseClaimsErr != nil {
		return r.releaseClaimsErr
	}
	r.claimsReleased++
	return nil
}

type sweepFeesStub struct {
	reservation        crypto.FeeReservation
	hasRsv             bool
	holdErr            error
	releaseErr         error
	releaseUnbroadErr  error
	holdCalls          int
	releaseCalls       int
	releaseUnbroadCall int
}

func (s *sweepFeesStub) Get(context.Context, string, id.ID, crypto.SigningPurpose, int) (crypto.FeeReservation, bool, error) {
	return s.reservation, s.hasRsv, nil
}
func (s *sweepFeesStub) LoadPolicy(context.Context, id.ID) (crypto.NetworkPolicy, error) {
	return crypto.NetworkPolicy{
		Enabled:              true,
		PerTransactionMaxFee: types.MustRawAmount("1000"),
		ExternalResources:    &crypto.ExternalResourcePolicy{Strategy: crypto.ResourcePreferRental},
	}, nil
}
func (s *sweepFeesStub) Reserve(_ context.Context, req FeeReservationRequest) (crypto.FeeReservation, error) {
	if !s.hasRsv {
		s.reservation = crypto.FeeReservation{
			ID:        id.New(),
			NetworkID: req.NetworkID,
			BasisType: req.BasisType,
			BasisID:   req.BasisID,
			Purpose:   req.Purpose,
			Attempt:   req.Attempt,
			Strategy:  req.Strategy,
			MaxFee:    req.MaxFee,
			Status:    crypto.FeeReservationReserved,
		}
		s.hasRsv = true
	}
	return s.reservation, nil
}
func (s *sweepFeesStub) BindUnsignedFingerprint(_ context.Context, _ id.ID, fp string) error {
	s.reservation.UnsignedFingerprint = fp
	return nil
}
func (s *sweepFeesStub) Hold(_ context.Context, _ id.ID, reason string) error {
	s.holdCalls++
	if s.holdErr != nil {
		return s.holdErr
	}
	s.reservation.Status = crypto.FeeReservationHeld
	s.reservation.HoldReason = reason
	return nil
}
func (s *sweepFeesStub) Release(_ context.Context, _ id.ID, reason string) error {
	s.releaseCalls++
	if s.releaseErr != nil {
		return s.releaseErr
	}
	s.reservation.Status = crypto.FeeReservationReleased
	s.reservation.HoldReason = reason
	return nil
}
func (s *sweepFeesStub) ReleaseUnbroadcast(_ context.Context, _ id.ID, reason string) error {
	s.releaseUnbroadCall++
	if s.releaseUnbroadErr != nil {
		return s.releaseUnbroadErr
	}
	s.reservation.Status = crypto.FeeReservationReleased
	s.reservation.HoldReason = reason
	return nil
}
func (s *sweepFeesStub) MarkBroadcast(_ context.Context, _ id.ID, fp, txHash string) error {
	s.reservation.Status = crypto.FeeReservationBroadcast
	s.reservation.UnsignedFingerprint = fp
	s.reservation.TxHash = txHash
	return nil
}

type sweepAuthStub struct {
	repo      *sweepRepoStub
	signedTx  crypto.SignedTxEnvelope
	signErr   error
	signCalls int
}

func (s *sweepAuthStub) PrepareTransferCustody(context.Context, crypto.TransferIntent, *id.ID) (*id.ID, error) {
	return nil, nil
}
func (s *sweepAuthStub) ResolveSigner(context.Context, *crypto.FamilySignerRegistry, crypto.NetworkRef) (crypto.PolicyAwareTransactionSigner, error) {
	return nil, nil
}
func (s *sweepAuthStub) Create(_ context.Context, input SigningAttemptInput) (SigningAuthorizationRecord, error) {
	rec := SigningAuthorizationRecord{
		ID: id.New(),
		Authorization: crypto.SigningAuthorization{
			AuthorizationID:     "sweep-auth-" + input.Intent.BasisID.String(),
			BasisType:           input.Intent.BasisType,
			BasisID:             input.Intent.BasisID,
			Purpose:             input.Intent.Purpose,
			Attempt:             input.Intent.Attempt,
			ChainFamily:         input.Intent.Network.Family,
			NetworkID:           input.Intent.Network.ID,
			UnsignedFingerprint: input.Unsigned.UnsignedFingerprint,
			AmountMinorUnits:    input.Intent.Amount,
		},
		UnsignedTx: input.Unsigned,
		Status:     "created",
	}
	s.repo.auth = rec
	s.repo.hasAuth = true
	return rec, nil
}
func (s *sweepAuthStub) SignOrReuse(_ context.Context, _ crypto.PolicyAwareTransactionSigner, _ SigningAuthorizationRecord) (crypto.SignedTxEnvelope, error) {
	s.signCalls++
	if s.signErr != nil {
		return crypto.SignedTxEnvelope{}, s.signErr
	}
	s.repo.auth.SignedTx = &s.signedTx
	s.repo.auth.Status = "signed"
	return s.signedTx, nil
}
func (s *sweepAuthStub) CheckCustodyDispatch(context.Context, crypto.SigningAuthorization, *crypto.FamilySignerRegistry) error {
	return nil
}

type sweepResourcePreparerStub struct {
	allocationID id.ID
	releaseErr   error
	releaseCalls int
}

func (s *sweepResourcePreparerStub) PrepareResource(context.Context, ResourceRequest) (ResourceReservationResult, error) {
	return ResourceReservationResult{AllocationID: s.allocationID, ResourceUsed: true}, nil
}
func (s *sweepResourcePreparerStub) MarkResourceBroadcast(context.Context, ResourceBroadcastCommand) error {
	return nil
}
func (s *sweepResourcePreparerStub) SettleResource(context.Context, string, crypto.ChainReceipt) error {
	return nil
}
func (s *sweepResourcePreparerStub) ReleaseResource(context.Context, id.ID, string) error {
	s.releaseCalls++
	return s.releaseErr
}
func (s *sweepResourcePreparerStub) MaintainResources(context.Context, string) error { return nil }

type sweepResourceResolverStub struct{ preparer ResourcePreparer }

func (r sweepResourceResolverStub) Resolve(crypto.ChainFamily) ResourcePreparer { return r.preparer }

func newSweepWriteTestHarness(t *testing.T, now time.Time) (
	*SweepExecutor,
	*sweepRepoStub,
	*sweepFeesStub,
	*sweepAuthStub,
	*nfBroadcasterStub,
	*sweepResourcePreparerStub,
	SweepTask,
) {
	t.Helper()
	networkID, tokenID, walletID, hotWalletID, attemptID := id.New(), id.New(), id.New(), id.New(), id.New()
	network := crypto.NetworkRef{ID: networkID, Code: "EVM-TEST", Family: crypto.ChainFamilyEVM, NetworkIdentifier: "11155111", NativeTokenID: tokenID, NativeDecimals: 18, RequiredConfirmations: 1, FinalityMode: crypto.FinalityByConfirmations}
	signed := crypto.SignedTxEnvelope{
		Family:              crypto.ChainFamilyEVM,
		UnsignedFingerprint: "fp-sweep-1",
		TxHash:              "0xsweephash1",
		Payload:             []byte(`{"raw":"signed"}`),
	}
	broadcaster := &nfBroadcasterStub{}
	driver := &nfDriverStub{
		network:  network,
		balances: fundingBalances{balance: types.MustRawAmount("10000")},
		txBuilder: &nfTxBuilderStub{
			quote: crypto.FeeQuote{
				EstimatedFee:         types.MustRawAmount("40"),
				MaxFee:               types.MustRawAmount("50"),
				ResourceRequirements: []crypto.ResourceRequirement{{Name: "bandwidth", Quantity: 1}},
			},
			unsigned: crypto.UnsignedTxEnvelope{
				Family:              crypto.ChainFamilyEVM,
				UnsignedFingerprint: "fp-sweep-1",
				Payload:             []byte(`{"raw":"unsigned"}`),
			},
		},
		broadcaster: broadcaster,
		finality:    fundingFinalityReader{},
	}
	drivers := crypto.NewChainDriverRegistry()
	require.NoError(t, drivers.Register(driver))

	repo := &sweepRepoStub{}
	fees := &sweepFeesStub{}
	auth := &sweepAuthStub{repo: repo, signedTx: signed}
	resPreparer := &sweepResourcePreparerStub{allocationID: id.New()}
	executor := NewSweepExecutor(SweepConfig{
		Drivers:        drivers,
		Signers:        crypto.NewFamilySignerRegistry(),
		Documents:      &sweepDocRepoStub{},
		Repository:     repo,
		Numerator:      sweepNumeratorStub{},
		Resources:      sweepResourceResolverStub{preparer: resPreparer},
		Fees:           fees,
		Authorizations: auth,
		TenantID:       "tenant-test",
		Now:            func() time.Time { return now },
	})
	task := SweepTask{
		AttemptID:             attemptID,
		WalletID:              walletID,
		TokenID:               tokenID,
		NetworkID:             networkID,
		NetworkCode:           "EVM-TEST",
		Address:               "0xPool",
		VaultKeyID:            "vault-pool",
		ContractAddress:       "0xToken",
		TokenStandard:         token.TokenStandard("erc20"),
		TokenDecimals:         6,
		ChainActivationStatus: wallet.ChainActivationActive,
		Balance:               types.MustRawAmount("500"),
		HotWalletID:           hotWalletID,
		HotWalletAddress:      "0xHot",
		HotWalletVaultKeyID:   "vault-hot",
	}
	return executor, repo, fees, auth, broadcaster, resPreparer, task
}

func TestSweepPropagatesWriteErrorsAndRecoversOnRetry(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

	tests := []struct {
		name string
		give func(t *testing.T)
	}{
		{
			name: "expired held authorization retries release and completes cleanup on recovery",
			give: func(t *testing.T) {
				executor, repo, fees, _, _, _, task := newSweepWriteTestHarness(t, now)
				repo.hasAuth = true
				repo.auth = SigningAuthorizationRecord{
					Authorization: crypto.SigningAuthorization{
						AuthorizationID: "auth-expired",
						BasisType:       _sweepAttemptBasisType,
						BasisID:         task.AttemptID,
						Purpose:         crypto.SigningPurposeSweep,
						Attempt:         1,
						ChainFamily:     crypto.ChainFamilyEVM,
						NetworkID:       task.NetworkID,
						ExpiresAt:       now.Add(-time.Minute),
					},
					Status: "created",
				}
				fees.hasRsv = true
				fees.reservation = crypto.FeeReservation{
					ID:         id.New(),
					Status:     crypto.FeeReservationHeld,
					HoldReason: "transient vault outage",
				}
				releaseErr := errors.New("release unbroadcast db error")
				fees.releaseUnbroadErr = releaseErr

				_, err := executor.BroadcastLine(t.Context(), task, task.HotWallet(), id.New())
				require.True(t, IsHeldExecutionError(err))
				require.ErrorIs(t, err, releaseErr)
				require.Equal(t, 1, fees.releaseUnbroadCall)
				require.Equal(t, 0, repo.markAuthFailedCalls, "auth must stay non-failed so retry is not blocked")
				require.Equal(t, 0, repo.markAttemptFailedCalls)

				// Retry once fee release succeeds, then fail allocation cancel to test idempotent second retry.
				fees.releaseUnbroadErr = nil
				cancelErr := errors.New("allocation cancel db error")
				repo.cancelAllocErr = cancelErr
				_, err = executor.BroadcastLine(t.Context(), task, task.HotWallet(), id.New())
				require.True(t, IsHeldExecutionError(err))
				require.ErrorIs(t, err, cancelErr)
				require.Equal(t, 2, fees.releaseUnbroadCall)
				require.Equal(t, crypto.FeeReservationReleased, fees.reservation.Status)
				require.Equal(t, 0, repo.markAuthFailedCalls)

				// Final retry must skip already-released reservation and finish auth/attempt failure.
				repo.cancelAllocErr = nil
				_, err = executor.BroadcastLine(t.Context(), task, task.HotWallet(), id.New())
				require.Error(t, err)
				require.False(t, IsHeldExecutionError(err))
				require.Equal(t, 2, fees.releaseUnbroadCall, "already-released reservation must not be released again")
				require.Equal(t, 1, repo.markAuthFailedCalls)
				require.Equal(t, 1, repo.markAttemptFailedCalls)
				require.Equal(t, "failed", repo.auth.Status)
				require.Equal(t, "failed", repo.attemptStatus)
			},
		},
		{
			name: "rejected broadcast holds until fee release succeeds and completes without rebroadcast",
			give: func(t *testing.T) {
				executor, repo, fees, _, broadcaster, _, task := newSweepWriteTestHarness(t, now)
				broadcaster.outcome = crypto.BroadcastOutcome{Status: crypto.BroadcastRejected, Reason: "intrinsic gas too low"}
				releaseErr := errors.New("fee release connection lost")
				fees.releaseErr = releaseErr

				err := executor.ExecuteGroup(t.Context(), []SweepTask{task})
				require.True(t, IsHeldExecutionError(err), "unreleased fee reservation must keep attempt held")
				require.ErrorIs(t, err, releaseErr)
				require.Equal(t, 0, repo.claimsReleased, "wallet claim must remain held while fee release failed")
				require.Equal(t, 0, repo.markAuthFailedCalls)
				require.Equal(t, "held", repo.attemptStatus)

				// Retry: release succeeds, but MarkSigningAuthorizationFailed fails.
				fees.releaseErr = nil
				markAuthErr := errors.New("mark auth failed db error")
				repo.markAuthFailedErr = markAuthErr
				err = executor.ExecuteGroup(t.Context(), []SweepTask{task})
				require.True(t, IsHeldExecutionError(err))
				require.ErrorIs(t, err, markAuthErr)
				require.Equal(t, 2, broadcaster.calls)
				require.Equal(t, 2, fees.releaseCalls)
				require.Equal(t, crypto.FeeReservationReleased, fees.reservation.Status)
				require.Equal(t, 0, repo.claimsReleased)

				// Final retry: sees released reservation, finishes auth/attempt failure without re-broadcasting.
				repo.markAuthFailedErr = nil
				err = executor.ExecuteGroup(t.Context(), []SweepTask{task})
				require.Error(t, err)
				require.False(t, IsHeldExecutionError(err))
				require.Equal(t, 2, broadcaster.calls, "released reservation retry must not re-broadcast")
				require.Equal(t, 2, fees.releaseCalls, "released reservation must not be released twice")
				require.Equal(t, "failed", repo.auth.Status)
				require.Equal(t, "failed", repo.attemptStatus)
				require.Equal(t, 1, repo.claimsReleased)
			},
		},
		{
			name: "uncertain broadcast propagates hold and attempt status write failures",
			give: func(t *testing.T) {
				executor, repo, fees, _, broadcaster, _, task := newSweepWriteTestHarness(t, now)
				broadcaster.err = errors.New("rpc socket closed")
				holdErr := errors.New("hold write failed")
				attemptHeldErr := errors.New("attempt held write failed")
				fees.holdErr = holdErr
				repo.markAttemptHeldErr = attemptHeldErr

				_, err := executor.BroadcastLine(t.Context(), task, task.HotWallet(), id.New())
				require.True(t, IsHeldExecutionError(err))
				require.ErrorIs(t, err, broadcaster.err)
				require.ErrorIs(t, err, holdErr)
				require.ErrorIs(t, err, attemptHeldErr)
				require.Equal(t, 1, fees.holdCalls)
				require.Equal(t, 1, repo.markAuthHeldCalls)
				require.Equal(t, 1, repo.markAttemptHeldCalls)

				// Retry once storage recovers cleanly holds fee and attempt.
				fees.holdErr = nil
				repo.markAttemptHeldErr = nil
				_, err = executor.BroadcastLine(t.Context(), task, task.HotWallet(), id.New())
				require.True(t, IsHeldExecutionError(err))
				require.Equal(t, crypto.FeeReservationHeld, fees.reservation.Status)
				require.Equal(t, "held", repo.attemptStatus)
			},
		},
		{
			name: "releaseClaims propagates attempt failure and claim release errors then succeeds on retry",
			give: func(t *testing.T) {
				executor, repo, _, _, _, _, task := newSweepWriteTestHarness(t, now)
				ensureErr := errors.New("draft lock contention")
				attemptErr := errors.New("mark attempt failed write error")
				claimsErr := errors.New("release sweep claims write error")
				repo.ensureDocErr = ensureErr
				repo.markAttemptFailedErr = attemptErr
				repo.releaseClaimsErr = claimsErr

				err := executor.ExecuteGroup(t.Context(), []SweepTask{task})
				require.ErrorIs(t, err, ensureErr)
				require.ErrorIs(t, err, attemptErr)
				require.ErrorIs(t, err, claimsErr)
				require.Equal(t, 0, repo.claimsReleased)

				repo.markAttemptFailedErr = nil
				repo.releaseClaimsErr = nil
				err = executor.ExecuteGroup(t.Context(), []SweepTask{task})
				require.ErrorIs(t, err, ensureErr)
				require.Equal(t, "failed", repo.attemptStatus)
				require.Equal(t, 1, repo.claimsReleased)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.give)
	}
}

// A signed TRON sweep whose envelope expired may still be on chain, not yet
// final: an expiry must not retire it or release its fee reservation.
func TestExpiredSignedSweepIsHeldNotRetired(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	for _, status := range []crypto.FeeReservationStatus{crypto.FeeReservationHeld, crypto.FeeReservationReserved} {
		t.Run(string(status), func(t *testing.T) {
			executor, repo, fees, _, broadcaster, _, task := newSweepWriteTestHarness(t, now)
			expired := []byte(fmt.Sprintf(`{"raw_data":{"expiration":%d}}`, now.Add(-time.Minute).UnixMilli()))
			repo.hasAuth = true
			repo.auth = SigningAuthorizationRecord{
				Authorization: crypto.SigningAuthorization{
					AuthorizationID: "auth-signed", BasisType: _sweepAttemptBasisType, BasisID: task.AttemptID,
					Purpose: crypto.SigningPurposeSweep, Attempt: 1, ChainFamily: crypto.ChainFamilyTRON, NetworkID: task.NetworkID,
					ExpiresAt: now.Add(-time.Minute),
				},
				UnsignedTx: crypto.UnsignedTxEnvelope{Family: crypto.ChainFamilyTRON, Payload: expired},
				SignedTx:   &crypto.SignedTxEnvelope{Family: crypto.ChainFamilyTRON, TxHash: "abc", Payload: expired},
				TxID:       "abc",
				Status:     "held",
			}
			fees.hasRsv = true
			fees.reservation = crypto.FeeReservation{ID: id.New(), Status: status, HoldReason: "broadcast sweep tx result is uncertain"}

			_, err := executor.BroadcastLine(t.Context(), task, task.HotWallet(), id.New())
			require.True(t, IsHeldExecutionError(err), "%v", err)
			require.Zero(t, fees.releaseUnbroadCall+fees.releaseCalls, "the fee reservation stays")
			require.Zero(t, repo.cancelAllocCalls)
			require.Zero(t, repo.markAuthFailedCalls)
			require.Zero(t, repo.markAttemptFailedCalls)
			require.Zero(t, broadcaster.calls)
			require.Equal(t, status, fees.reservation.Status)
		})
	}
}
