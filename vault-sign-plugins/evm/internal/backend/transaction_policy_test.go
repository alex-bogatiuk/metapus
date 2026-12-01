package backend

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"testing"
	"time"
	"vault-plugin-secrets-evm/internal/evm"
	"vault-plugin-secrets-evm/internal/json"

	gethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/hashicorp/vault/sdk/logical"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type evmSigner struct {
	b       logical.Backend
	storage logical.Storage
	private ed25519.PrivateKey
	kid     string
}

// newEVMSigner configures a tenant whose authorization key the test holds,
// with the default transaction policy (revision 1).
func newEVMSigner(t *testing.T) evmSigner {
	t.Helper()
	ctx := t.Context()
	b, storage := testEVMBackend(t, ctx)
	public, private, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	config := validEVMConfig(t)
	kid := "transit/metapus-signing-auth-" + testTenantID + "/v1"
	config["authorization_keyring"] = map[string]any{kid: base64.RawURLEncoding.EncodeToString(public)}
	resp, err := b.HandleRequest(ctx, &logical.Request{Operation: logical.UpdateOperation, Path: "tenants/" + testTenantID + "/config/authorization", Storage: storage, Data: config})
	require.NoError(t, err)
	require.False(t, resp.IsError(), resp.Error())
	require.False(t, configureEVMTransactionPolicy(t, ctx, b, storage, 1, nil).IsError())
	return evmSigner{b: b, storage: storage, private: private, kid: kid}
}

func (s evmSigner) derive(t *testing.T, index int) string {
	t.Helper()
	resp, err := s.b.HandleRequest(t.Context(), &logical.Request{Operation: logical.UpdateOperation, Path: "tenants/" + testTenantID + "/wallets/derive", Storage: s.storage,
		Data: map[string]any{"chain_id": testChainID, "derivation_path": fmt.Sprintf("m/44'/60'/0'/0/%d", index)}})
	require.NoError(t, err)
	require.False(t, resp.IsError(), resp.Error())
	return resp.Data["address"].(string)
}

type evmSignRequest struct {
	purpose, basisID, nonce     string
	sourceIndex                 int
	destination                 string
	generation                  int
	tipWei, feeCapWei           string
	authorizationID, merchantID string
}

func (s evmSigner) sign(t *testing.T, r evmSignRequest) *logical.Response {
	t.Helper()
	source := s.derive(t, r.sourceIndex)
	unsigned := evm.UnsignedTransaction{ChainID: testChainID, Nonce: r.nonce, MaxPriorityFeePerGasWei: r.tipWei, MaxFeePerGasWei: r.feeCapWei, GasLimit: 21_000,
		To: r.destination, ValueWei: "1000000000000000", Data: "0x", AccessList: gethtypes.AccessList{}}
	fingerprint, err := evm.UnsignedFingerprint(unsigned)
	require.NoError(t, err)
	envelope := evm.UnsignedEnvelope{Family: "evm", SchemaVersion: 1, UnsignedFingerprint: fingerprint, Generation: r.generation, NetworkSequence: r.nonce, Payload: unsigned}
	auth := evm.SigningAuthorization{SchemaVersion: evm.SigningAuthorizationSchemaVersion, AuthorizationID: r.authorizationID, TenantID: testTenantID,
		Purpose: r.purpose, NetworkID: "11155111-0000-4000-8000-000000000001", NetworkCode: testNetworkCode, ChainFamily: "evm", NetworkIdentifier: testChainID,
		SourceAddress: source, FeePayerAddress: source, VaultKeyID: testTenantID + "/" + testChainID + fmt.Sprintf("/m/44'/60'/0'/0/%d", r.sourceIndex), DestinationAddress: r.destination,
		AssetStandard: evm.AssetStandardNative, AmountMinorUnits: evm.RawAmount("1000000000000000"), MaxNetworkFeeMinor: evm.RawAmount("10000000000000000"),
		UnsignedFingerprint: fingerprint, BasisType: "CryptoNativeFunding", BasisID: r.basisID, Attempt: 1, Generation: r.generation, NetworkSequence: r.nonce,
		IssuedAt: time.Now().UTC(), ExpiresAt: time.Now().UTC().Add(5 * time.Minute), PolicyVersion: evm.SigningAuthorizationPolicyVersion}
	if r.merchantID != "" {
		auth.MerchantID = &r.merchantID
	}
	header, err := json.Marshal(map[string]string{"alg": "EdDSA", "typ": "JWT", "kid": s.kid})
	require.NoError(t, err)
	payload, err := json.Marshal(auth)
	require.NoError(t, err)
	input := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	jws := input + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(s.private, []byte(input)))
	encoded, err := json.Marshal(envelope)
	require.NoError(t, err)
	var envelopeMap map[string]any
	require.NoError(t, json.Unmarshal(encoded, &envelopeMap))
	resp, err := s.b.HandleRequest(t.Context(), &logical.Request{Operation: logical.UpdateOperation, Path: "tenants/" + testTenantID + "/tx/sign", Storage: s.storage,
		Data: map[string]any{"authorization_jws": jws, "unsigned_envelope": envelopeMap}})
	require.NoError(t, err)
	require.NotNil(t, resp)
	return resp
}

func funding(s evmSigner, t *testing.T, basis string, nonce string, generation int, feeCapWei string) evmSignRequest {
	return evmSignRequest{purpose: "native_funding", basisID: basis, nonce: nonce, sourceIndex: 1, destination: s.derive(t, 2), generation: generation,
		tipWei: "1000000000", feeCapWei: feeCapWei, authorizationID: fmt.Sprintf("%s-%s-%d", basis, nonce, generation)}
}

func TestEVMSignFailsClosedWithoutTransactionPolicy(t *testing.T) {
	s := newEVMSigner(t)
	require.NoError(t, s.storage.Delete(t.Context(), transactionPolicyConfigKey(testTenantID)))
	resp := s.sign(t, funding(s, t, "00000000-0000-0000-0000-0000000000a1", "1", 1, "3000000000"))
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "transaction policy is not configured")
}

func TestEVMTransactionPolicyRejectsChainOutsideAllowlist(t *testing.T) {
	s := newEVMSigner(t)
	resp, err := s.b.HandleRequest(t.Context(), &logical.Request{Operation: logical.UpdateOperation, Path: "tenants/" + testTenantID + "/config/transaction-policy", Storage: s.storage,
		Data: map[string]any{"schema_version": transactionPolicySchemaV1, "revision": 2, "chains": map[string]any{"1": map[string]any{"network_code": "ETHEREUM-MAINNET"}}}})
	require.NoError(t, err)
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "not in allowed_chain_ids")
}

// Slow drain across transactions: each one is under the per-transaction cap,
// the tenant window stops the series.
func TestEVMFeeWindowStopsSlowDrain(t *testing.T) {
	s := newEVMSigner(t)
	// 21 000 gas × 100 gwei = 0.0021 ETH per transaction; allow two.
	require.False(t, configureEVMTransactionPolicy(t, t.Context(), s.b, s.storage, 2, map[string]any{"fee_window_hour_wei": int64(5_000_000_000_000_000)}).IsError())
	for i, wantError := range []bool{false, false, true} {
		resp := s.sign(t, funding(s, t, fmt.Sprintf("00000000-0000-0000-0000-0000000000b%d", i), fmt.Sprint(10+i), 1, "100000000000"))
		if wantError {
			require.True(t, resp.IsError())
			assert.Contains(t, resp.Error().Error(), "hourly fee window exhausted")
		} else {
			require.False(t, resp.IsError(), resp.Error())
		}
	}
}

// Replacement generations share one nonce, so only one can be mined: the
// window takes only the increase, and a lower-fee generation adds nothing.
func TestEVMReplacementChargesOnlyFeeIncrease(t *testing.T) {
	s := newEVMSigner(t)
	// Window 0.005 ETH. Generation 1 at 100 gwei = 0.0021; generation 2 at
	// 200 gwei = 0.0042 (delta 0.0021); generation 3 back at 100 gwei adds 0.
	require.False(t, configureEVMTransactionPolicy(t, t.Context(), s.b, s.storage, 2, map[string]any{"fee_window_hour_wei": int64(5_000_000_000_000_000)}).IsError())
	basis := "00000000-0000-0000-0000-0000000000c1"
	for _, step := range []struct {
		generation int
		feeCap     string
	}{{1, "100000000000"}, {2, "200000000000"}, {3, "100000000000"}} {
		resp := s.sign(t, funding(s, t, basis, "20", step.generation, step.feeCap))
		require.False(t, resp.IsError(), "generation %d: %v", step.generation, resp.Error())
	}
	// Counted so far: 0.0042 ETH. A new transaction of 0.0021 would exceed 0.005.
	resp := s.sign(t, funding(s, t, "00000000-0000-0000-0000-0000000000c2", "21", 1, "100000000000"))
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "hourly fee window exhausted")
	// But 0.0008 ETH (≈38 gwei) still fits.
	resp = s.sign(t, funding(s, t, "00000000-0000-0000-0000-0000000000c3", "22", 1, "38000000000"))
	require.False(t, resp.IsError(), resp.Error())
}

func TestEVMTreasuryWithdrawalOnlyToExternalAddress(t *testing.T) {
	s := newEVMSigner(t)
	managed := s.derive(t, 9)
	resp := s.sign(t, evmSignRequest{purpose: "treasury_withdrawal", basisID: "00000000-0000-0000-0000-0000000000d1", nonce: "1", sourceIndex: 8,
		destination: managed, generation: 1, tipWei: "1", feeCapWei: "2", authorizationID: "treasury-managed"})
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "external to managed custody")
}
