package backend

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
	"time"
	"vault-plugin-secrets-evm/internal/evm"
	"vault-plugin-secrets-evm/internal/json"

	gethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/hashicorp/vault/sdk/logical"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeClock struct {
	wall time.Time
	mono time.Duration
}

func (c *fakeClock) Now() time.Time           { return c.wall }
func (c *fakeClock) Monotonic() time.Duration { return c.mono }
func (c *fakeClock) advance(d time.Duration)  { c.wall, c.mono = c.wall.Add(d), c.mono+d }

// keySet holds every private key a tenant's artifacts are signed with.
type keySet struct {
	auth, policy, intent, risk, decision, admin, riskApproval ed25519.PrivateKey
}

func newKeySet(t *testing.T) keySet {
	t.Helper()
	gen := func() ed25519.PrivateKey {
		_, private, err := ed25519.GenerateKey(nil)
		require.NoError(t, err)
		return private
	}
	return keySet{gen(), gen(), gen(), gen(), gen(), gen(), gen()}
}

func pub(key ed25519.PrivateKey) string {
	return base64.RawURLEncoding.EncodeToString(key.Public().(ed25519.PublicKey))
}

type evmBundleFixture struct {
	b               *evmBackend
	storage         logical.Storage
	clock           *fakeClock
	bootstrap, next keySet
	kid             string
}

func newEVMBundleFixture(t *testing.T) *evmBundleFixture {
	t.Helper()
	ctx := context.Background()
	backend, storage := testEVMBackend(t, ctx)
	b := backend.(*evmBackend)
	clock := &fakeClock{wall: time.Now().UTC()}
	b.clock = clock
	f := &evmBundleFixture{b: b, storage: storage, clock: clock, bootstrap: newKeySet(t), next: newKeySet(t), kid: "transit/metapus-signing-auth-" + testTenantID + "/v1"}
	config := validEVMConfig(t)
	k := f.bootstrap
	config["authorization_keyring"] = map[string]any{f.kid: pub(k.auth)}
	config["policy_public_key"], config["intent_public_key"], config["risk_assessment_public_key"] = pub(k.policy), pub(k.intent), pub(k.risk)
	config["policy_decision_public_key"], config["admin_approval_public_key"], config["risk_approval_public_key"] = pub(k.decision), pub(k.admin), pub(k.riskApproval)
	resp, err := b.HandleRequest(ctx, &logical.Request{Operation: logical.UpdateOperation, Path: "tenants/" + testTenantID + "/config/authorization", Storage: storage, Data: config})
	require.NoError(t, err)
	require.False(t, resp.IsError(), resp.Error())
	require.False(t, configureEVMTransactionPolicy(t, ctx, b, storage, 1, nil).IsError())
	return f
}

func (f *evmBundleFixture) approvalPolicyJWS(t *testing.T, until time.Time) string {
	t.Helper()
	return signJWS(t, evm.ApprovalPolicyBundle{SchemaVersion: "approval_policy.v1", PolicyVersion: "money-movement-v1.0", TenantID: testTenantID,
		DefaultRequiredPrincipals: []evm.ApprovalPrincipal{evm.ApprovalPrincipalRisk}, EffectiveFrom: f.clock.wall.Add(-time.Hour), ExpiresAt: until}, f.bootstrap.policy, "")
}

func (f *evmBundleFixture) bundle(t *testing.T, revision int64) evm.PolicyBundle {
	t.Helper()
	n := f.next
	return evm.PolicyBundle{
		SchemaVersion: evm.PolicyBundleSchemaV1, Plugin: "evm", TenantID: testTenantID, Revision: revision, EffectiveFrom: f.clock.wall,
		Keys: evm.BundleKeys{PolicyPublicKey: pub(f.bootstrap.policy), IntentPublicKey: pub(n.intent), RiskAssessmentPublicKey: pub(n.risk),
			PolicyDecisionPublicKey: pub(n.decision), AdminApprovalPublicKey: pub(n.admin), RiskApprovalPublicKey: pub(n.riskApproval),
			AuthorizationKeyring: map[string]string{f.kid: pub(n.auth)}},
		ApprovalPolicyJWS: f.approvalPolicyJWS(t, f.clock.wall.Add(30*24*time.Hour)),
		TransactionPolicy: evm.TransactionPolicy{
			Chains:            map[string]evm.ChainPolicy{testChainID: {NetworkCode: testNetworkCode, ERC20Contracts: []string{testERC20Contract}, Testnet: true}},
			MaxPriorityFeeWei: evm.CeilingMaxPriorityFeeWei, MaxFeePerGasWei: evm.CeilingMaxFeePerGasWei, MaxGasLimitERC20: evm.CeilingGasLimitERC20,
			MaxGasLimitNative: evm.CeilingGasLimitNative, MaxTxFeeWei: evm.CeilingTxFeeWei, FeeWindowHourWei: evm.CeilingFeeWindowHourWei, FeeWindowDayWei: evm.CeilingFeeWindowDayWei,
		},
		TreasuryDestinations: map[string][]string{},
		WithdrawalWindows: evm.WithdrawalWindows{
			// Native ETH: 0.003 per hour, 0.01 per day, priced at $4 000.
			Tokens: []evm.TokenWindow{{Network: testChainID, Standard: evm.AssetStandardNative, Decimals: 18,
				HourMinor: evm.RawAmount("3000000000000000"), DayMinor: evm.RawAmount("10000000000000000"), USDCentsPerToken: 400_000}},
			TenantHourUSDCents: 2_000, TenantDayUSDCents: 10_000,
		},
	}
}

func (f *evmBundleFixture) uploadJWS(t *testing.T, jws string) *logical.Response {
	t.Helper()
	resp, err := f.b.HandleRequest(context.Background(), &logical.Request{Operation: logical.UpdateOperation,
		Path: "tenants/" + testTenantID + "/config/policy-bundle", Storage: f.storage, Data: map[string]any{"bundle_jws": jws}})
	require.NoError(t, err)
	require.NotNil(t, resp)
	return resp
}

func (f *evmBundleFixture) upload(t *testing.T, bundle evm.PolicyBundle) *logical.Response {
	t.Helper()
	return f.uploadJWS(t, signJWS(t, bundle, f.bootstrap.policy, ""))
}

func (f *evmBundleFixture) run(t *testing.T, d time.Duration) {
	t.Helper()
	for elapsed := time.Duration(0); elapsed < d; elapsed += time.Minute {
		f.clock.advance(time.Minute)
		require.NoError(t, f.b.periodic(context.Background(), &logical.Request{Storage: f.storage}))
	}
}

func (f *evmBundleFixture) active(t *testing.T) *storedBundle {
	t.Helper()
	state, err := f.b.getPolicyBundleState(context.Background(), f.storage, testTenantID)
	require.NoError(t, err)
	return state.Active
}

func (f *evmBundleFixture) activate(t *testing.T, bundle evm.PolicyBundle) {
	t.Helper()
	resp := f.upload(t, bundle)
	require.False(t, resp.IsError(), resp.Error())
	f.run(t, evm.PolicyActivationDelay+2*time.Minute)
	require.NotNil(t, f.active(t))
}

func (f *evmBundleFixture) derive(t *testing.T, index int) string {
	t.Helper()
	resp, err := f.b.HandleRequest(context.Background(), &logical.Request{Operation: logical.UpdateOperation, Path: "tenants/" + testTenantID + "/wallets/derive", Storage: f.storage,
		Data: map[string]any{"chain_id": testChainID, "derivation_path": fmt.Sprintf("m/44'/60'/0'/0/%d", index)}})
	require.NoError(t, err)
	require.False(t, resp.IsError(), resp.Error())
	return resp.Data["address"].(string)
}

type withdrawal struct {
	name, purpose, destination, valueWei, policyJWS string
	sourceIndex                                     int
	keys                                            keySet
}

// sign builds a native withdrawal or treasury withdrawal with a complete
// risk-approved chain and asks the plugin to sign it.
func (f *evmBundleFixture) sign(t *testing.T, w withdrawal) *logical.Response {
	t.Helper()
	now := f.clock.wall
	source := f.derive(t, w.sourceIndex)
	unsigned := evm.UnsignedTransaction{ChainID: testChainID, Nonce: "1", MaxPriorityFeePerGasWei: "1000000000", MaxFeePerGasWei: "3000000000", GasLimit: 21_000,
		To: w.destination, ValueWei: w.valueWei, Data: "0x", AccessList: gethtypes.AccessList{}}
	fingerprint, err := evm.UnsignedFingerprint(unsigned)
	require.NoError(t, err)
	envelope := evm.UnsignedEnvelope{Family: "evm", SchemaVersion: 1, UnsignedFingerprint: fingerprint, Generation: 1, NetworkSequence: "1", Payload: unsigned}
	merchant := "00000000-0000-0000-0000-0000000000f1"
	auth := evm.SigningAuthorization{SchemaVersion: evm.SigningAuthorizationSchemaVersion, AuthorizationID: "auth-" + w.name, TenantID: testTenantID, MerchantID: &merchant,
		Purpose: w.purpose, NetworkID: "11155111-0000-4000-8000-000000000001", NetworkCode: testNetworkCode, ChainFamily: "evm", NetworkIdentifier: testChainID,
		SourceAddress: source, FeePayerAddress: source, VaultKeyID: testTenantID + "/" + testChainID + fmt.Sprintf("/m/44'/60'/0'/0/%d", w.sourceIndex), DestinationAddress: w.destination,
		AssetStandard: evm.AssetStandardNative, AmountMinorUnits: evm.RawAmount(w.valueWei), MaxNetworkFeeMinor: evm.RawAmount("63000000000000"),
		UnsignedFingerprint: fingerprint, BasisType: "WithdrawalRequest", BasisID: "basis-" + w.name, Attempt: 1, Generation: 1, NetworkSequence: "1",
		IssuedAt: now, ExpiresAt: now.Add(10 * time.Minute), PolicyVersion: evm.SigningAuthorizationPolicyVersion}
	if w.purpose == "treasury_withdrawal" {
		auth.MerchantID, auth.BasisType = nil, "TreasuryWithdrawal"
	}

	policyDigest := payloadDigest(t, w.policyJWS)
	intent := evm.MoneyMovementIntent{SchemaVersion: "money_movement_intent.v1", IntentID: "intent-" + w.name, TenantID: testTenantID, Purpose: auth.Purpose,
		BasisType: auth.BasisType, BasisID: auth.BasisID, MerchantID: auth.MerchantID, NetworkCode: auth.NetworkCode, TokenID: "token", TokenStandard: auth.AssetStandard,
		AmountMinorUnits: auth.AmountMinorUnits, DestinationAddress: auth.DestinationAddress, AddressID: "address", PolicyVersion: "money-movement-v1.0",
		PolicyDigest: policyDigest, IssuedAt: now, ExpiresAt: now.Add(10 * time.Minute)}
	if w.purpose == "treasury_withdrawal" {
		intent.SourceAddress, intent.SourceVaultKeyID = auth.SourceAddress, auth.VaultKeyID
	}
	intentJWS := signJWS(t, intent, w.keys.intent, "")
	intentDigest := payloadDigest(t, intentJWS)
	riskJWS := signJWS(t, evm.RiskAssessment{SchemaVersion: "risk_assessment.v1", TenantID: testTenantID, IntentDigest: intentDigest, RiskLevel: "low", RiskScore: 1,
		Signals: []string{"test"}, AssessedAt: now, ExpiresAt: now.Add(15 * time.Minute)}, w.keys.risk, "")
	decisionJWS := signJWS(t, evm.ApprovalPolicyDecision{SchemaVersion: "approval_policy_decision.v1", TenantID: testTenantID, IntentDigest: intentDigest,
		PolicyVersion: "money-movement-v1.0", PolicyDigest: policyDigest, RequiredPrincipals: []evm.ApprovalPrincipal{evm.ApprovalPrincipalRisk},
		DecidedAt: now, ExpiresAt: now.Add(15 * time.Minute)}, w.keys.decision, "")
	approvalJWS := signJWS(t, evm.MoneyMovementApproval{SchemaVersion: "money_movement_approval.v1", ApprovalID: "approval-" + w.name, TenantID: testTenantID,
		IntentDigest: intentDigest, PrincipalType: evm.ApprovalPrincipalRisk, PrincipalID: "risk-engine", PolicyVersion: "money-movement-v1.0",
		PolicyDecisionDigest: payloadDigest(t, decisionJWS), RiskAssessmentDigest: payloadDigest(t, riskJWS), ApprovedAt: now, ExpiresAt: now.Add(15 * time.Minute)}, w.keys.riskApproval, "")
	bundle := evm.ApprovalBundle{PolicyBundleJWS: w.policyJWS, IntentJWS: intentJWS, RiskAssessmentJWS: riskJWS, PolicyDecisionJWS: decisionJWS,
		Approvals: []evm.ApprovalBundleApproval{{PrincipalType: evm.ApprovalPrincipalRisk, JWS: approvalJWS}}}
	bundlePayload, err := json.Marshal(bundle)
	require.NoError(t, err)
	sum := sha256.Sum256(bundlePayload)
	auth.ApprovalBundleDigest = hex.EncodeToString(sum[:])

	toMap := func(value any) map[string]any {
		encoded, err := json.Marshal(value)
		require.NoError(t, err)
		var out map[string]any
		require.NoError(t, json.Unmarshal(encoded, &out))
		return out
	}
	resp, err := f.b.HandleRequest(context.Background(), &logical.Request{Operation: logical.UpdateOperation, Path: "tenants/" + testTenantID + "/tx/sign", Storage: f.storage,
		Data: map[string]any{"authorization_jws": signJWS(t, auth, w.keys.auth, f.kid), "approval_bundle": toMap(bundle), "unsigned_envelope": toMap(envelope)}})
	require.NoError(t, err)
	require.NotNil(t, resp)
	return resp
}

func signJWS(t *testing.T, value any, key ed25519.PrivateKey, kid string) string {
	t.Helper()
	header := map[string]string{"alg": "EdDSA", "typ": "JWT"}
	if kid != "" {
		header["kid"] = kid
	}
	encodedHeader, err := json.Marshal(header)
	require.NoError(t, err)
	payload, err := json.Marshal(value)
	require.NoError(t, err)
	input := base64.RawURLEncoding.EncodeToString(encodedHeader) + "." + base64.RawURLEncoding.EncodeToString(payload)
	return input + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, []byte(input)))
}

func payloadDigest(t *testing.T, jws string) string {
	t.Helper()
	parts := strings.Split(jws, ".")
	require.Len(t, parts, 3)
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func externalAddress(i int) string {
	return fmt.Sprintf("0x%040x", 0x1000+i)
}

func TestEVMPolicyBundleRequiresOfflineSignatureGrowingRevisionAndLocksConfig(t *testing.T) {
	f := newEVMBundleFixture(t)
	forged := f.uploadJWS(t, signJWS(t, f.bundle(t, 1), f.next.policy, ""))
	require.True(t, forged.IsError())
	assert.Contains(t, forged.Error().Error(), "signature")

	require.False(t, f.upload(t, f.bundle(t, 3)).IsError())
	stale := f.upload(t, f.bundle(t, 3))
	require.True(t, stale.IsError())
	assert.Contains(t, stale.Error().Error(), "revision must be greater than 3")

	resp := configureEVMTransactionPolicy(t, context.Background(), f.b, f.storage, 2, nil)
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "managed by the policy bundle")
	auth, err := f.b.HandleRequest(context.Background(), &logical.Request{Operation: logical.UpdateOperation, Path: "tenants/" + testTenantID + "/config/authorization", Storage: f.storage, Data: validEVMConfig(t)})
	require.NoError(t, err)
	require.True(t, auth.IsError())
	assert.Contains(t, auth.Error().Error(), "managed by the policy bundle")
}

func TestEVMPolicyBundleWaitsSeventyTwoHoursOfUptime(t *testing.T) {
	f := newEVMBundleFixture(t)
	bundle := f.bundle(t, 1)
	bundle.EffectiveFrom = f.clock.wall.Add(-30 * 24 * time.Hour)
	require.False(t, f.upload(t, bundle).IsError())
	f.clock.wall = f.clock.wall.Add(100 * time.Hour)
	f.run(t, 71*time.Hour)
	require.Nil(t, f.active(t))
	// A ten-hour gap between ticks (the plugin was not running) credits at
	// most two minutes.
	f.clock.advance(10 * time.Hour)
	require.NoError(t, f.b.periodic(context.Background(), &logical.Request{Storage: f.storage}))
	require.Nil(t, f.active(t))
	f.run(t, 59*time.Minute)
	require.NotNil(t, f.active(t), "71 h + 2 min + 59 min of uptime")
}

func TestEVMActiveBundleReplacesKeysPolicyAndWindows(t *testing.T) {
	f := newEVMBundleFixture(t)
	bundle := f.bundle(t, 1)
	bundle.TreasuryDestinations = map[string][]string{testChainID: {externalAddress(99)}}
	f.activate(t, bundle)
	next := f.next

	old := f.sign(t, withdrawal{name: "old", purpose: "withdrawal", destination: externalAddress(1), valueWei: "1000000000000000", policyJWS: bundle.ApprovalPolicyJWS, sourceIndex: 1, keys: f.bootstrap})
	require.True(t, old.IsError(), "bootstrap keys are no longer trusted")

	laxer := f.sign(t, withdrawal{name: "laxer", purpose: "withdrawal", destination: externalAddress(2), valueWei: "1000000000000000",
		policyJWS: f.approvalPolicyJWS(t, f.clock.wall.Add(time.Hour)), sourceIndex: 1, keys: next})
	require.True(t, laxer.IsError())
	assert.Contains(t, laxer.Error().Error(), "not the one in the active policy bundle")

	first := f.sign(t, withdrawal{name: "w1", purpose: "withdrawal", destination: externalAddress(3), valueWei: "2000000000000000", policyJWS: bundle.ApprovalPolicyJWS, sourceIndex: 1, keys: next})
	require.False(t, first.IsError(), first.Error())
	f.clock.advance(2 * time.Minute)
	edge := f.sign(t, withdrawal{name: "w2", purpose: "withdrawal", destination: externalAddress(4), valueWei: "2000000000000000", policyJWS: bundle.ApprovalPolicyJWS, sourceIndex: 2, keys: next})
	require.True(t, edge.IsError())
	assert.Contains(t, edge.Error().Error(), "token hourly withdrawal window exhausted")

	treasury := f.sign(t, withdrawal{name: "t1", purpose: "treasury_withdrawal", destination: externalAddress(5), valueWei: "100000000000000", policyJWS: bundle.ApprovalPolicyJWS, sourceIndex: 3, keys: next})
	require.True(t, treasury.IsError())
	assert.Contains(t, treasury.Error().Error(), "treasury destination is not in the policy bundle")
}

func TestEVMMainnetChainRequiresMerchantCustody(t *testing.T) {
	ctx := context.Background()
	s := newEVMSigner(t)
	resp := configureEVMTransactionPolicy(t, ctx, s.b, s.storage, 2, nil)
	require.False(t, resp.IsError(), resp.Error())
	// Revision 3 drops the testnet flag: Sepolia is now treated as mainnet.
	resp, err := s.b.HandleRequest(ctx, &logical.Request{Operation: logical.UpdateOperation, Path: "tenants/" + testTenantID + "/config/transaction-policy", Storage: s.storage,
		Data: map[string]any{"schema_version": transactionPolicySchemaV1, "revision": 3, "chains": map[string]any{testChainID: map[string]any{"network_code": testNetworkCode}}}})
	require.NoError(t, err)
	require.False(t, resp.IsError(), resp.Error())
	signed := s.sign(t, funding(s, t, "00000000-0000-0000-0000-0000000000e1", "1", 1, "3000000000"))
	require.True(t, signed.IsError())
	assert.Contains(t, signed.Error().Error(), "merchant custody is mandatory on mainnet chain")
}
