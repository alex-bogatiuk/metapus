package backend

import (
	"context"
	"encoding/base64"
	"fmt"
	"testing"
	"time"
	"vault-plugin-secrets-tron/internal/json"
	"vault-plugin-secrets-tron/internal/tron"

	"github.com/hashicorp/vault/sdk/logical"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const bundleTenant = "00000000-0000-0000-0000-000000000001"

type fakeClock struct {
	wall time.Time
	mono time.Duration
}

func (c *fakeClock) Now() time.Time           { return c.wall }
func (c *fakeClock) Monotonic() time.Duration { return c.mono }

// advance moves both clocks, the way a running plugin sees time pass.
func (c *fakeClock) advance(d time.Duration) { c.wall, c.mono = c.wall.Add(d), c.mono+d }

type bundleFixture struct {
	b       *tronBackend
	storage logical.Storage
	clock   *fakeClock
	// bootstrap are the keys in config/authorization; the offline policy key
	// among them signs bundles. next are the keys the bundle introduces.
	bootstrap, next backendSigningKeys
}

func newBundleFixture(t *testing.T) *bundleFixture {
	t.Helper()
	ctx := context.Background()
	backend, storage := testBackend(t, ctx)
	b := backend.(*tronBackend)
	clock := &fakeClock{wall: time.Now().UTC()}
	b.clock = clock
	bootstrap, _ := configureTenant(t, ctx, backend, storage, bundleTenant)
	return &bundleFixture{b: b, storage: storage, clock: clock, bootstrap: bootstrap, next: newBackendSigningKeys(t)}
}

func (f *bundleFixture) bundle(t *testing.T, revision int64, effectiveFrom time.Time) tron.PolicyBundle {
	t.Helper()
	encode := func(key []byte) string { return base64.RawURLEncoding.EncodeToString(key) }
	return tron.PolicyBundle{
		SchemaVersion: tron.PolicyBundleSchemaV1, Plugin: "tron", TenantID: bundleTenant, Revision: revision, EffectiveFrom: effectiveFrom,
		Keys: tron.BundleKeys{
			// The offline key stays the same; the approval and authorization
			// keys rotate, so the test can tell which set signing trusts.
			PolicyPublicKey: encode(f.bootstrap.policyPub), IntentPublicKey: encode(f.next.intentPub),
			RiskAssessmentPublicKey: encode(f.next.riskPub), PolicyDecisionPublicKey: encode(f.next.decisionPub),
			AdminApprovalPublicKey: encode(f.next.adminApprovalPub), RiskApprovalPublicKey: encode(f.next.riskApprovalPub),
			AuthorizationKeyring: map[string]string{testAuthorizationKID(bundleTenant): encode(f.next.authPub)},
		},
		// The approval policy must outlive the 72-hour activation wait.
		ApprovalPolicyJWS: signBackendPayload(t, tron.ApprovalPolicyBundle{SchemaVersion: "approval_policy.v1", PolicyVersion: "money-movement-v1.0",
			TenantID: bundleTenant, DefaultRequiredPrincipals: []tron.ApprovalPrincipal{tron.ApprovalPrincipalRisk},
			EffectiveFrom: f.clock.wall.Add(-time.Hour), ExpiresAt: f.clock.wall.Add(30 * 24 * time.Hour)}, f.bootstrap.policyPriv),
		TransactionPolicy: tron.TransactionPolicy{
			TRC20Contracts: map[string][]string{"tron_nile": {testTRC20Contract}},
			MaxFeeLimitSun: tron.CeilingFeeLimitSun, MaxActivationCostSun: tron.CeilingActivationCostSun, MaxNativeFundingSun: tron.CeilingNativeFundingSun,
			FeeWindowHourSun: tron.CeilingFeeWindowHourSun, FeeWindowDaySun: tron.CeilingFeeWindowDaySun,
		},
		TreasuryDestinations: map[string][]string{},
		WithdrawalWindows: tron.WithdrawalWindows{
			// Native TRX: 3 TRX per hour, 10 per day; $1 per TRX is the
			// conservative price for the tenant window of $4 per hour.
			Tokens: []tron.TokenWindow{{Network: "tron_nile", Standard: tron.AssetStandardNative, Decimals: 6,
				HourMinor: tron.NewRawAmountFromInt64(3_000_000), DayMinor: tron.NewRawAmountFromInt64(10_000_000), USDCentsPerToken: 100}},
			TenantHourUSDCents: 400, TenantDayUSDCents: 2_000,
		},
	}
}

func (f *bundleFixture) upload(t *testing.T, bundle tron.PolicyBundle) *logical.Response {
	t.Helper()
	return f.uploadJWS(t, signBackendPayload(t, bundle, f.bootstrap.policyPriv))
}

func (f *bundleFixture) uploadJWS(t *testing.T, jws string) *logical.Response {
	t.Helper()
	resp, err := f.b.HandleRequest(context.Background(), &logical.Request{Operation: logical.UpdateOperation,
		Path: "tenants/" + bundleTenant + "/config/policy-bundle", Storage: f.storage, Data: map[string]any{"bundle_jws": jws}})
	require.NoError(t, err)
	require.NotNil(t, resp)
	return resp
}

// run ticks the periodic function once a minute for d of plugin uptime.
func (f *bundleFixture) run(t *testing.T, d time.Duration) {
	t.Helper()
	for elapsed := time.Duration(0); elapsed < d; elapsed += time.Minute {
		f.clock.advance(time.Minute)
		require.NoError(t, f.b.periodic(context.Background(), &logical.Request{Storage: f.storage}))
	}
}

func (f *bundleFixture) state(t *testing.T) policyBundleState {
	t.Helper()
	state, err := f.b.getPolicyBundleState(context.Background(), f.storage, bundleTenant)
	require.NoError(t, err)
	return state
}

func (f *bundleFixture) activate(t *testing.T, bundle tron.PolicyBundle) {
	t.Helper()
	require.False(t, f.upload(t, bundle).IsError())
	f.run(t, tron.PolicyActivationDelay+2*time.Minute)
	require.NotNil(t, f.state(t).Active)
}

func TestPolicyBundleRequiresOfflineSignatureAndGrowingRevision(t *testing.T) {
	f := newBundleFixture(t)
	forged := signBackendPayload(t, f.bundle(t, 1, f.clock.wall), f.next.policyPriv)
	resp := f.uploadJWS(t, forged)
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "signature")

	require.False(t, f.upload(t, f.bundle(t, 5, f.clock.wall)).IsError())
	for _, revision := range []int64{5, 4} {
		resp := f.upload(t, f.bundle(t, revision, f.clock.wall))
		require.True(t, resp.IsError())
		assert.Contains(t, resp.Error().Error(), "revision must be greater than 5")
	}

	other := f.bundle(t, 6, f.clock.wall)
	other.TenantID = "00000000-0000-0000-0000-000000000002"
	require.True(t, f.upload(t, other).IsError())
}

func TestPolicyBundleRejectsUnknownSignedFields(t *testing.T) {
	f := newBundleFixture(t)
	bundle := f.bundle(t, 1, f.clock.wall)
	encoded, err := json.Marshal(bundle)
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(encoded, &payload))
	payload["max_withdrawal_override"] = "unlimited"
	resp := f.uploadJWS(t, signBackendPayload(t, payload, f.bootstrap.policyPriv))
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "decode policy bundle")
}

// Attack: write keys straight into config/authorization or loosen the
// transaction policy once bundle management has started.
func TestConfigIsLockedAfterFirstBundle(t *testing.T) {
	f := newBundleFixture(t)
	require.False(t, f.upload(t, f.bundle(t, 1, f.clock.wall)).IsError())

	resp := configureTransactionPolicy(t, context.Background(), f.b, f.storage, bundleTenant, 2, map[string]any{}, nil)
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "managed by the policy bundle")

	resp, err := f.b.HandleRequest(context.Background(), &logical.Request{Operation: logical.UpdateOperation,
		Path: "tenants/" + bundleTenant + "/config/authorization", Storage: f.storage, Data: map[string]any{
			"schema_version": tenantSigningConfigSchemaV3, "authorization_keyring": map[string]any{testAuthorizationKID(bundleTenant): encodePublicKey(f.next.authPub)},
			"policy_public_key": encodePublicKey(f.next.policyPub), "intent_public_key": encodePublicKey(f.next.intentPub),
			"risk_assessment_public_key": encodePublicKey(f.next.riskPub), "policy_decision_public_key": encodePublicKey(f.next.decisionPub),
			"admin_approval_public_key": encodePublicKey(f.next.adminApprovalPub), "risk_approval_public_key": encodePublicKey(f.next.riskApprovalPub),
			"hd_seed": base64.RawURLEncoding.EncodeToString(testSeed())}})
	require.NoError(t, err)
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "managed by the policy bundle")
}

// Attack: an old bundle with effective_from in the past, or moving the wall
// clock forward while the plugin is down, does not shorten the 72-hour wait.
func TestPolicyBundleWaitsSeventyTwoHoursOfUptime(t *testing.T) {
	f := newBundleFixture(t)
	require.False(t, f.upload(t, f.bundle(t, 1, f.clock.wall.Add(-30*24*time.Hour))).IsError())
	readiness := f.readiness(t)
	require.NotNil(t, readiness["pending_policy"], "a pending bundle is published")

	f.clock.wall = f.clock.wall.Add(100 * time.Hour) // wall clock jumps
	f.run(t, 71*time.Hour)
	require.Nil(t, f.state(t).Active)

	// Restart: a new process starts with no monotonic reference, and the
	// downtime in between is not credited.
	restarted, err := Factory(context.Background(), &logical.BackendConfig{StorageView: f.storage})
	require.NoError(t, err)
	f.b = restarted.(*tronBackend)
	f.b.clock = &fakeClock{wall: f.clock.wall.Add(24 * time.Hour), mono: 0}
	f.clock = f.b.clock.(*fakeClock)
	f.run(t, 59*time.Minute)
	require.Nil(t, f.state(t).Active)

	f.run(t, 3*time.Minute)
	state := f.state(t)
	require.NotNil(t, state.Active)
	assert.Nil(t, state.Pending)
	assert.Equal(t, int64(1), state.Active.Bundle.Revision)
}

func TestPolicyBundleGapsBetweenTicksAreNotCredited(t *testing.T) {
	f := newBundleFixture(t)
	require.False(t, f.upload(t, f.bundle(t, 1, f.clock.wall)).IsError())
	// One tick an hour: only maxTickCredit of each hour counts.
	for range 72 {
		f.clock.advance(time.Hour)
		require.NoError(t, f.b.periodic(context.Background(), &logical.Request{Storage: f.storage}))
	}
	state := f.state(t)
	require.Nil(t, state.Active)
	assert.LessOrEqual(t, state.Pending.UptimeMillis, (72 * maxTickCredit).Milliseconds())
}

func TestPolicyBundleWaitsForEffectiveFrom(t *testing.T) {
	f := newBundleFixture(t)
	require.False(t, f.upload(t, f.bundle(t, 1, f.clock.wall.Add(80*time.Hour))).IsError())
	f.run(t, 73*time.Hour)
	require.Nil(t, f.state(t).Active)
	f.run(t, 8*time.Hour)
	require.NotNil(t, f.state(t).Active)
}

func TestActiveBundleReplacesKeysAndApprovalPolicy(t *testing.T) {
	f := newBundleFixture(t)
	bundle := f.bundle(t, 1, f.clock.wall)
	f.activate(t, bundle)
	now := f.clock.wall

	source := deriveWallet(t, context.Background(), f.b, f.storage, bundleTenant, "tron_nile", "m/44'/195'/0'/0/80")
	destination := mustGenerateWallet(t)
	sign := func(name string, keys backendSigningKeys, policyJWS string) *logical.Response {
		auth := testAuthorization("auth-bundle-"+name, bundleTenant, source["address"], destination.Address, source["vault_key_id"], 1_000_000, now.Add(10*time.Minute))
		approval := attachBackendApprovalBundleWithPolicy(t, &auth, keys, now, policyJWS)
		unsigned := makeNativeUnsignedTx(t, source["address"], destination.Address, auth.AmountMinorUnits, now.Add(5*time.Minute))
		bindBackendFingerprint(t, &auth, unsigned)
		return signTx(t, context.Background(), f.b, f.storage, bundleTenant, signAuthorization(t, auth, keys.authPriv), approval, unsigned)
	}

	old := sign("old-keys", f.bootstrap, bundle.ApprovalPolicyJWS)
	require.True(t, old.IsError(), "bootstrap keys are no longer trusted")

	next := f.next
	next.policyPriv = f.bootstrap.policyPriv
	laxer := sign("other-policy", next, testApprovalPolicyJWS(t, bundleTenant, f.bootstrap.policyPriv, now.Add(-time.Minute)))
	require.True(t, laxer.IsError())
	assert.Contains(t, laxer.Error().Error(), "not the one in the active policy bundle")

	ok := sign("bundle-keys", next, bundle.ApprovalPolicyJWS)
	require.False(t, ok.IsError(), ok.Error())
}

// Attack: two withdrawals of V at the window edge, and a token without a
// window in the bundle.
func TestWithdrawalWindowsFromBundle(t *testing.T) {
	f := newBundleFixture(t)
	bundle := f.bundle(t, 1, f.clock.wall)
	f.activate(t, bundle)
	next := f.next
	next.policyPriv = f.bootstrap.policyPriv
	source := deriveWallet(t, context.Background(), f.b, f.storage, bundleTenant, "tron_nile", "m/44'/195'/0'/0/81")

	withdraw := func(i int, amount int64) *logical.Response {
		now := f.clock.wall
		destination := mustGenerateWallet(t)
		auth := testAuthorization(fmt.Sprintf("auth-window-%d", i), bundleTenant, source["address"], destination.Address, source["vault_key_id"], amount, now.Add(10*time.Minute))
		approval := attachBackendApprovalBundleWithPolicy(t, &auth, next, now, bundle.ApprovalPolicyJWS)
		unsigned := makeNativeUnsignedTx(t, source["address"], destination.Address, auth.AmountMinorUnits, now.Add(5*time.Minute))
		bindBackendFingerprint(t, &auth, unsigned)
		return signTx(t, context.Background(), f.b, f.storage, bundleTenant, signAuthorization(t, auth, next.authPriv), approval, unsigned)
	}

	require.False(t, withdraw(1, 2_000_000).IsError())
	f.clock.advance(2 * time.Minute)
	second := withdraw(2, 2_000_000)
	require.True(t, second.IsError())
	assert.Contains(t, second.Error().Error(), "token hourly withdrawal window exhausted")

	f.clock.advance(time.Hour)
	require.False(t, withdraw(3, 2_000_000).IsError(), "the hour has passed")

	// The tenant window ($4/h at $1/TRX) is tighter than three more TRX.
	tight := bundle
	tight.Revision = 2
	tight.WithdrawalWindows.Tokens[0].HourMinor = tron.NewRawAmountFromInt64(9_000_000)
	tight.WithdrawalWindows.Tokens[0].DayMinor = tron.NewRawAmountFromInt64(9_000_000)
	f.activate(t, tight)
	f.clock.advance(time.Hour + time.Minute)
	require.False(t, withdraw(4, 3_000_000).IsError())
	tenant := withdraw(5, 1_500_000)
	require.True(t, tenant.IsError())
	assert.Contains(t, tenant.Error().Error(), "tenant hourly withdrawal window exhausted")
}

func TestTreasuryDestinationMustBeInBundle(t *testing.T) {
	f := newBundleFixture(t)
	bundle := f.bundle(t, 1, f.clock.wall)
	allowed := mustGenerateWallet(t)
	bundle.TreasuryDestinations = map[string][]string{"tron_nile": {allowed.Address}}
	f.activate(t, bundle)
	next := f.next
	next.policyPriv = f.bootstrap.policyPriv
	source := deriveWallet(t, context.Background(), f.b, f.storage, bundleTenant, "tron_nile", "m/44'/195'/0'/0/82")
	now := f.clock.wall

	treasury := func(name, destination string) *logical.Response {
		auth := testAuthorization("auth-treasury-"+name, bundleTenant, source["address"], destination, source["vault_key_id"], 1_000_000, now.Add(10*time.Minute))
		auth.Purpose, auth.MerchantID, auth.BasisType = "treasury_withdrawal", nil, "TreasuryWithdrawal"
		approval := attachBackendApprovalBundleWithPolicy(t, &auth, next, now, bundle.ApprovalPolicyJWS)
		unsigned := makeNativeUnsignedTx(t, source["address"], destination, auth.AmountMinorUnits, now.Add(5*time.Minute))
		bindBackendFingerprint(t, &auth, unsigned)
		return signTx(t, context.Background(), f.b, f.storage, bundleTenant, signAuthorization(t, auth, next.authPriv), approval, unsigned)
	}
	other := treasury("other", mustGenerateWallet(t).Address)
	require.True(t, other.IsError())
	assert.Contains(t, other.Error().Error(), "treasury destination is not in the policy bundle")
}

func TestMainnetSigningRequiresMerchantCustody(t *testing.T) {
	ctx := context.Background()
	b, storage := testBackend(t, ctx)
	keys, _ := configureTenant(t, ctx, b, storage, bundleTenant)
	source := deriveWallet(t, ctx, b, storage, bundleTenant, "tron_mainnet", "m/44'/195'/0'/0/90")
	destination := deriveWallet(t, ctx, b, storage, bundleTenant, "tron_mainnet", "m/44'/195'/0'/0/91")
	now := time.Now().UTC()
	auth := testAuthorization("auth-mainnet", bundleTenant, source["address"], destination["address"], source["vault_key_id"], 1_000_000, now.Add(10*time.Minute))
	auth.Purpose, auth.MerchantID, auth.BasisType = "native_funding", nil, "CryptoNativeFunding"
	auth.NetworkCode, auth.NetworkIdentifier = "TRON-MAINNET", "mainnet"
	unsigned := makeNativeUnsignedTx(t, source["address"], destination["address"], auth.AmountMinorUnits, now.Add(5*time.Minute))
	bindBackendFingerprint(t, &auth, unsigned)
	resp := signTx(t, ctx, b, storage, bundleTenant, signAuthorization(t, auth, keys.authPriv), tron.ApprovalBundle{}, unsigned)
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "mandatory on tron_mainnet")

	readiness, err := b.HandleRequest(ctx, &logical.Request{Operation: logical.ReadOperation, Path: "tenants/" + bundleTenant + "/config/readiness", Storage: storage})
	require.NoError(t, err)
	assert.Equal(t, []string{"tron_mainnet"}, readiness.Data["merchant_custody_required_networks"])
}

func (f *bundleFixture) readiness(t *testing.T) map[string]any {
	t.Helper()
	resp, err := f.b.HandleRequest(context.Background(), &logical.Request{Operation: logical.ReadOperation, Path: "tenants/" + bundleTenant + "/config/readiness", Storage: f.storage})
	require.NoError(t, err)
	require.False(t, resp.IsError(), resp.Error())
	return resp.Data
}

func TestRefundWindowAndDisabledRefunds(t *testing.T) {
	ctx := context.Background()
	storage := &logical.InmemStorage{}
	token := tron.TokenWindow{Network: "tron_nile", Standard: tron.AssetStandardNative, Decimals: 6,
		HourMinor: tron.NewRawAmountFromInt64(100_000_000), DayMinor: tron.NewRawAmountFromInt64(100_000_000), USDCentsPerToken: 100}
	windows := tron.WithdrawalWindows{Tokens: []tron.TokenWindow{token}, TenantHourUSDCents: 1_000_000, TenantDayUSDCents: 1_000_000, RefundDayUSDCents: 300}
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	require.NoError(t, reserveWithdrawal(ctx, storage, bundleTenant, windows, token, tron.NewRawAmountFromInt64(2_000_000), true, now))
	require.ErrorContains(t, reserveWithdrawal(ctx, storage, bundleTenant, windows, token, tron.NewRawAmountFromInt64(2_000_000), true, now), "refund window")
	require.NoError(t, reserveWithdrawal(ctx, storage, bundleTenant, windows, token, tron.NewRawAmountFromInt64(2_000_000), false, now), "withdrawals have their own windows")
	windows.RefundDayUSDCents = 0
	require.ErrorContains(t, reserveWithdrawal(ctx, &logical.InmemStorage{}, bundleTenant, windows, token, tron.NewRawAmountFromInt64(1), true, now), "refund window")
}
