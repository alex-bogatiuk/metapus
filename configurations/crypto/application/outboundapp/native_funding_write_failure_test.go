package outboundapp

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type nfTxBuilderStub struct {
	quote    crypto.FeeQuote
	quoteErr error
	unsigned crypto.UnsignedTxEnvelope
	buildErr error
}

func (s *nfTxBuilderStub) QuoteFee(context.Context, crypto.TransferIntent) (crypto.FeeQuote, error) {
	return s.quote, s.quoteErr
}
func (s *nfTxBuilderStub) Build(context.Context, crypto.TransferIntent, crypto.FeeQuote) (crypto.UnsignedTxEnvelope, error) {
	return s.unsigned, s.buildErr
}

type nfBroadcasterStub struct {
	outcome crypto.BroadcastOutcome
	err     error
	calls   int
}

func (s *nfBroadcasterStub) Broadcast(context.Context, crypto.SignedTxEnvelope) (crypto.BroadcastOutcome, error) {
	s.calls++
	return s.outcome, s.err
}

type nfDriverStub struct {
	network     crypto.NetworkRef
	balances    crypto.BalanceReader
	txBuilder   crypto.TransactionBuilder
	broadcaster crypto.Broadcaster
	finality    crypto.FinalityReader
}

func (d *nfDriverStub) Network() crypto.NetworkRef { return d.network }
func (d *nfDriverStub) Capabilities() crypto.ChainFamilyCapabilities {
	return crypto.ChainFamilyCapabilities{
		Family:               d.network.Family,
		WalletProvisioning:   crypto.WalletProvisioningUnsupported,
		RequiredRPCRoles:     []string{"rpc"},
		ExternalResourceMode: crypto.ExternalResourceOptional,
		SequenceModel:        crypto.SequenceAccount,
		CheckpointTimeUnit:   crypto.CheckpointUnixSeconds,
		TokenAccountModel:    crypto.TokenAccountSameAddress,
		MinWatcherLagSeconds: 60,
	}
}
func (d *nfDriverStub) Watchers() crypto.WatcherFactory             { return nil }
func (d *nfDriverStub) Transactions() crypto.TransactionBuilder     { return d.txBuilder }
func (d *nfDriverStub) Broadcaster() crypto.Broadcaster             { return d.broadcaster }
func (d *nfDriverStub) Finality() crypto.FinalityReader             { return d.finality }
func (d *nfDriverStub) Balances() crypto.BalanceReader              { return d.balances }
func (d *nfDriverStub) Wallets() crypto.WalletDeriver               { return nil }
func (d *nfDriverStub) Accounts() crypto.AccountLifecycle           { return nil }
func (d *nfDriverStub) TokenAccounts() crypto.TokenAccountLifecycle { return nil }
func (d *nfDriverStub) Addresses() crypto.AddressCodec              { return nil }

type nfStoreStub struct {
	funding          crypto.NativeFunding
	hasFunding       bool
	auth             SigningAuthorizationRecord
	hasAuth          bool
	destWallet       HotWallet
	setStatusErr     error
	failSetStatusFor string
	setStatusCall    int
	lastStatus       string
	retryCalls       int
}

func (s *nfStoreStub) Lookup(context.Context, string, id.ID, int) (crypto.NativeFunding, bool, error) {
	return s.funding, s.hasFunding, nil
}
func (s *nfStoreStub) Create(_ context.Context, funding crypto.NativeFunding) (crypto.NativeFunding, error) {
	if !s.hasFunding || s.funding.Attempt != funding.Attempt {
		funding.Status = "created"
		s.funding = funding
		s.hasFunding = true
	}
	return s.funding, nil
}
func (s *nfStoreStub) LoadWallet(context.Context, id.ID, id.ID, string) (HotWallet, error) {
	return s.destWallet, nil
}
func (s *nfStoreStub) OperatingBalance(context.Context, id.ID, id.ID) (types.RawAmount, bool, error) {
	return types.ZeroRawAmount(), false, nil
}
func (s *nfStoreStub) LinkReservation(_ context.Context, _ id.ID, reservationID id.ID) error {
	s.funding.FeeReservationID = &reservationID
	s.funding.Status = "reserved"
	return nil
}
func (s *nfStoreStub) RetryBeforeAuthorization(context.Context, id.ID) error {
	s.retryCalls++
	s.funding.Status = "created"
	s.funding.LastError = ""
	return nil
}
func (s *nfStoreStub) SetStatus(_ context.Context, _ id.ID, status, reason, fingerprint string, authID *id.ID) error {
	s.setStatusCall++
	if s.setStatusErr != nil && (s.failSetStatusFor == "" || s.failSetStatusFor == status) {
		return s.setStatusErr
	}
	s.lastStatus = status
	s.funding.Status = status
	s.funding.LastError = reason
	if fingerprint != "" {
		s.funding.UnsignedFingerprint = fingerprint
	}
	if authID != nil {
		s.funding.SigningAuthorizationID = authID
	}
	return nil
}
func (s *nfStoreStub) MarkBroadcast(_ context.Context, _ id.ID, txHash, fingerprint string) error {
	s.funding.Status = "broadcast"
	s.funding.TxHash = txHash
	s.funding.UnsignedFingerprint = fingerprint
	return nil
}
func (s *nfStoreStub) GetSigningAttempt(context.Context, string, id.ID, crypto.SigningPurpose, int, int) (SigningAuthorizationRecord, bool, error) {
	return s.auth, s.hasAuth, nil
}
func (s *nfStoreStub) MarkSigningAuthorizationBroadcast(context.Context, string, string) error {
	s.auth.Status = "broadcast"
	return nil
}

type nfFeesStub struct {
	reservation crypto.FeeReservation
	hasRsv      bool
	reserveErr  error
	holdErr     error
	releaseErr  error
	holdCalls   int
	releaseCall int
}

func (s *nfFeesStub) Get(context.Context, string, id.ID, crypto.SigningPurpose, int) (crypto.FeeReservation, bool, error) {
	return s.reservation, s.hasRsv, nil
}
func (s *nfFeesStub) LoadPolicy(context.Context, id.ID) (crypto.NetworkPolicy, error) {
	return crypto.NetworkPolicy{Enabled: true}, nil
}
func (s *nfFeesStub) Reserve(_ context.Context, req FeeReservationRequest) (crypto.FeeReservation, error) {
	if s.reserveErr != nil {
		return crypto.FeeReservation{}, s.reserveErr
	}
	if !s.hasRsv {
		s.reservation = crypto.FeeReservation{
			ID:                id.New(),
			NetworkID:         req.NetworkID,
			PayerWalletID:     req.PayerWalletID,
			NativeTokenID:     req.NativeTokenID,
			OperationTokenID:  req.OperationTokenID,
			ReservedPrincipal: req.ReservedPrincipal,
			BasisType:         req.BasisType,
			BasisID:           req.BasisID,
			Purpose:           req.Purpose,
			Attempt:           req.Attempt,
			Strategy:          req.Strategy,
			MaxFee:            req.MaxFee,
			Status:            crypto.FeeReservationReserved,
		}
		s.hasRsv = true
	}
	return s.reservation, nil
}
func (s *nfFeesStub) BindUnsignedFingerprint(_ context.Context, _ id.ID, fp string) error {
	s.reservation.UnsignedFingerprint = fp
	return nil
}
func (s *nfFeesStub) Hold(_ context.Context, _ id.ID, reason string) error {
	s.holdCalls++
	if s.holdErr != nil {
		return s.holdErr
	}
	s.reservation.Status = crypto.FeeReservationHeld
	s.reservation.HoldReason = reason
	return nil
}
func (s *nfFeesStub) Release(_ context.Context, _ id.ID, reason string) error {
	s.releaseCall++
	if s.releaseErr != nil {
		return s.releaseErr
	}
	s.reservation.Status = crypto.FeeReservationReleased
	s.reservation.HoldReason = reason
	return nil
}
func (s *nfFeesStub) ReleaseUnbroadcast(ctx context.Context, reservationID id.ID, reason string) error {
	return s.Release(ctx, reservationID, reason)
}
func (s *nfFeesStub) MarkBroadcast(_ context.Context, _ id.ID, fp, txHash string) error {
	s.reservation.Status = crypto.FeeReservationBroadcast
	s.reservation.UnsignedFingerprint = fp
	s.reservation.TxHash = txHash
	return nil
}

type nfAuthStub struct {
	store     *nfStoreStub
	signedTx  crypto.SignedTxEnvelope
	signCalls int
}

func (s *nfAuthStub) PrepareTransferCustody(context.Context, crypto.TransferIntent, *id.ID) (*id.ID, error) {
	return nil, nil
}
func (s *nfAuthStub) ResolveSigner(context.Context, *crypto.FamilySignerRegistry, crypto.NetworkRef) (crypto.PolicyAwareTransactionSigner, error) {
	return nil, nil
}
func (s *nfAuthStub) Create(_ context.Context, input SigningAttemptInput) (SigningAuthorizationRecord, error) {
	rec := SigningAuthorizationRecord{
		ID: id.New(),
		Authorization: crypto.SigningAuthorization{
			AuthorizationID:     "auth-" + input.Intent.BasisID.String(),
			BasisType:           input.Intent.BasisType,
			BasisID:             input.Intent.BasisID,
			Purpose:             input.Intent.Purpose,
			Attempt:             input.Intent.Attempt,
			NetworkID:           input.Intent.Network.ID,
			UnsignedFingerprint: input.Unsigned.UnsignedFingerprint,
			AmountMinorUnits:    input.Intent.Amount,
		},
		UnsignedTx: input.Unsigned,
		Status:     "created",
	}
	s.store.auth = rec
	s.store.hasAuth = true
	return rec, nil
}
func (s *nfAuthStub) SignOrReuse(_ context.Context, _ crypto.PolicyAwareTransactionSigner, _ SigningAuthorizationRecord) (crypto.SignedTxEnvelope, error) {
	s.signCalls++
	s.store.auth.SignedTx = &s.signedTx
	s.store.auth.Status = "signed"
	return s.signedTx, nil
}
func (s *nfAuthStub) CheckCustodyDispatch(context.Context, crypto.SigningAuthorization, *crypto.FamilySignerRegistry) error {
	return nil
}
func (s *nfAuthStub) CheckCustody(context.Context, crypto.SigningAuthorization) error {
	return nil
}
func (s *nfAuthStub) CheckCustodySigner(context.Context, crypto.NetworkRef, crypto.PolicyAwareTransactionSigner) error {
	return nil
}

func newNativeFundingWriteTestHarness(t *testing.T) (
	*NativeFundingService,
	*nfStoreStub,
	*nfFeesStub,
	*nfAuthStub,
	*nfBroadcasterStub,
	*nfDriverStub,
	crypto.NetworkPolicy,
	NativeFundingRequest,
	types.RawAmount,
) {
	t.Helper()
	networkID, tokenID, feeWalletID, destWalletID := id.New(), id.New(), id.New(), id.New()
	network := crypto.NetworkRef{ID: networkID, Code: "EVM-TEST", Family: crypto.ChainFamilyEVM, NetworkIdentifier: "11155111", NativeTokenID: tokenID, NativeDecimals: 18}
	policy := crypto.NetworkPolicy{
		Enabled:              true,
		PerTransactionMaxFee: types.MustRawAmount("1000"),
		FeeFunding: crypto.FeeFundingPolicy{
			Mode:                    crypto.FeeFundingJIT,
			MinSourceWalletResidual: types.MustRawAmount("10"),
			MaxFundingAmount:        types.MustRawAmount("10000"),
		},
	}
	request := NativeFundingRequest{
		BasisType: "CryptoSweepAttempt",
		BasisID:   id.New(),
		NetworkID: networkID,
		WalletID:  destWalletID,
		Address:   "0xDest",
	}
	store := &nfStoreStub{destWallet: HotWallet{ID: destWalletID, Address: "0xDest", VaultKeyID: "vault-dest"}}
	fees := &nfFeesStub{}
	signed := crypto.SignedTxEnvelope{
		Family:              crypto.ChainFamilyEVM,
		UnsignedFingerprint: "fp-nf-1",
		TxHash:              "0xnfhash1",
		Payload:             []byte(`{"raw":"signed"}`),
	}
	auth := &nfAuthStub{store: store, signedTx: signed}
	broadcaster := &nfBroadcasterStub{}
	driver := &nfDriverStub{
		network:  network,
		balances: fundingBalances{balance: types.ZeroRawAmount()},
		txBuilder: &nfTxBuilderStub{
			quote: crypto.FeeQuote{
				EstimatedFee: types.MustRawAmount("40"),
				MaxFee:       types.MustRawAmount("50"),
			},
			unsigned: crypto.UnsignedTxEnvelope{
				Family:              crypto.ChainFamilyEVM,
				UnsignedFingerprint: "fp-nf-1",
				Payload:             []byte(`{"raw":"unsigned"}`),
			},
		},
		broadcaster: broadcaster,
		finality:    fundingFinalityReader{},
	}
	service := NewNativeFundingService(
		store,
		fundingSource{wallet: HotWallet{ID: feeWalletID, Address: "0xFee", VaultKeyID: "vault-fee"}},
		fees,
		auth,
		&fundingSettlementStub{},
		nil,
		fundingEvidenceStub{},
	)
	return service, store, fees, auth, broadcaster, driver, policy, request, types.MustRawAmount("100")
}

func TestNativeFundingPropagatesWriteErrorsAndRecoversOnRetry(t *testing.T) {
	tests := []struct {
		name string
		give func(t *testing.T)
	}{
		{
			name: "ambiguous broadcast propagates hold and status errors then recovers on retry",
			give: func(t *testing.T) {
				service, store, fees, _, broadcaster, driver, policy, req, reqFee := newNativeFundingWriteTestHarness(t)
				holdErr := errors.New("fee hold write failed")
				statusErr := errors.New("funding status write failed")
				broadcaster.outcome = crypto.BroadcastOutcome{Status: crypto.BroadcastAmbiguous, Reason: "rpc timeout"}
				fees.holdErr = holdErr
				store.setStatusErr = statusErr
				store.failSetStatusFor = "held"

				ready, err := service.Ensure(t.Context(), driver, policy, req, nil, reqFee)
				require.False(t, ready)
				require.ErrorIs(t, err, ErrNativeFundingHeld)
				require.ErrorIs(t, err, holdErr)
				require.ErrorIs(t, err, statusErr)
				require.Equal(t, 1, fees.holdCalls)
				require.Equal(t, "signed", store.funding.Status, "status must remain signed until held write succeeds")

				// Storage recovers; subsequent attempt broadcasts cleanly and reaches pending.
				fees.holdErr = nil
				store.setStatusErr = nil
				broadcaster.outcome = crypto.BroadcastOutcome{Status: crypto.BroadcastAccepted, TxHash: "0xnfhash1"}
				ready, err = service.Ensure(t.Context(), driver, policy, req, nil, reqFee)
				require.False(t, ready)
				require.ErrorIs(t, err, ErrNativeFundingPending)
				require.Equal(t, "broadcast", store.funding.Status)
				require.Equal(t, crypto.FeeReservationBroadcast, fees.reservation.Status)
			},
		},
		{
			name: "rejected broadcast retries release when initial release write fails",
			give: func(t *testing.T) {
				service, store, fees, _, broadcaster, driver, policy, req, reqFee := newNativeFundingWriteTestHarness(t)
				releaseErr := errors.New("fee release write failed")
				broadcaster.outcome = crypto.BroadcastOutcome{Status: crypto.BroadcastRejected, Reason: "nonce too low"}
				fees.releaseErr = releaseErr

				ready, err := service.Ensure(t.Context(), driver, policy, req, nil, reqFee)
				require.False(t, ready)
				require.ErrorIs(t, err, ErrNativeFundingHeld)
				require.ErrorIs(t, err, releaseErr)
				require.Equal(t, 1, fees.releaseCall)
				require.Equal(t, "signed", store.funding.Status, "must not mark failed while reservation release failed")
				require.Equal(t, crypto.FeeReservationReserved, fees.reservation.Status)

				fees.releaseErr = nil
				ready, err = service.Ensure(t.Context(), driver, policy, req, nil, reqFee)
				require.False(t, ready)
				require.ErrorIs(t, err, ErrNativeFundingHeld)
				require.Equal(t, 2, fees.releaseCall)
				require.Equal(t, "failed", store.funding.Status)
				require.Equal(t, crypto.FeeReservationReleased, fees.reservation.Status)
			},
		},
		{
			name: "rejected broadcast with released reservation finishes failed status on retry without re-broadcasting",
			give: func(t *testing.T) {
				service, store, fees, auth, broadcaster, driver, policy, req, reqFee := newNativeFundingWriteTestHarness(t)
				statusErr := errors.New("funding failed status write failed")
				broadcaster.outcome = crypto.BroadcastOutcome{Status: crypto.BroadcastRejected, Reason: "insufficient balance"}
				store.setStatusErr = statusErr
				store.failSetStatusFor = "failed"

				ready, err := service.Ensure(t.Context(), driver, policy, req, nil, reqFee)
				require.False(t, ready)
				require.ErrorIs(t, err, ErrNativeFundingHeld)
				require.ErrorIs(t, err, statusErr)
				require.Equal(t, 1, broadcaster.calls)
				require.Equal(t, 1, auth.signCalls)
				require.Equal(t, crypto.FeeReservationReleased, fees.reservation.Status)
				require.Equal(t, "signed", store.funding.Status)

				// Retry after DB recovery must complete status=failed without re-signing or re-broadcasting.
				store.setStatusErr = nil
				ready, err = service.Ensure(t.Context(), driver, policy, req, nil, reqFee)
				require.False(t, ready)
				require.ErrorIs(t, err, ErrNativeFundingHeld)
				require.Equal(t, 1, broadcaster.calls, "released reservation retry must not re-broadcast")
				require.Equal(t, 1, auth.signCalls, "released reservation retry must not re-sign")
				require.Equal(t, 1, fees.releaseCall, "released reservation must not be released twice")
				require.Equal(t, "failed", store.funding.Status)
			},
		},
		{
			name: "reserve failure propagates setStatus error and retries cleanly",
			give: func(t *testing.T) {
				service, store, fees, _, broadcaster, driver, policy, req, reqFee := newNativeFundingWriteTestHarness(t)
				reserveErr := errors.New("daily budget saturated")
				statusErr := errors.New("persist held failed")
				fees.reserveErr = reserveErr
				store.setStatusErr = statusErr

				ready, err := service.Ensure(t.Context(), driver, policy, req, nil, reqFee)
				require.False(t, ready)
				require.ErrorIs(t, err, ErrNativeFundingHeld)
				require.ErrorIs(t, err, reserveErr)
				require.ErrorIs(t, err, statusErr)
				require.Equal(t, "created", store.funding.Status)

				fees.reserveErr = nil
				store.setStatusErr = nil
				broadcaster.outcome = crypto.BroadcastOutcome{Status: crypto.BroadcastAccepted, TxHash: "0xnfhash1"}
				ready, err = service.Ensure(t.Context(), driver, policy, req, nil, reqFee)
				require.False(t, ready)
				require.ErrorIs(t, err, ErrNativeFundingPending)
				require.Equal(t, "broadcast", store.funding.Status)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.give)
	}
}
