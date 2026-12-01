package backend

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"testing"
	"time"
	"vault-plugin-secrets-evm/internal/evm"
	"vault-plugin-secrets-evm/internal/json"

	"github.com/hashicorp/vault/sdk/logical"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testRPID          = "metapus-security.example"
	testControlOrigin = "https://control.metapus-security.example"
	testApproveOrigin = "https://approve.metapus-security.example"
)

type passkey struct {
	key        *ecdsa.PrivateKey
	credential evm.PasskeyCredential
}

func newPasskey(t *testing.T, id string) passkey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	spki, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	require.NoError(t, err)
	return passkey{key: key, credential: evm.PasskeyCredential{
		CredentialID: base64.RawURLEncoding.EncodeToString([]byte(id)), PublicKey: base64.RawURLEncoding.EncodeToString(spki)}}
}

func (p passkey) assert(t *testing.T, origin string, challenge []byte) evm.WebAuthnAssertion {
	t.Helper()
	rpIDHash := sha256.Sum256([]byte(testRPID))
	authData := append(append([]byte{}, rpIDHash[:]...), 0x05, 0, 0, 0, 0)
	clientData, err := json.Marshal(map[string]any{"type": "webauthn.get", "challenge": base64.RawURLEncoding.EncodeToString(challenge), "origin": origin})
	require.NoError(t, err)
	clientHash := sha256.Sum256(clientData)
	digest := sha256.Sum256(append(append([]byte{}, authData...), clientHash[:]...))
	signature, err := ecdsa.SignASN1(rand.Reader, p.key, digest[:])
	require.NoError(t, err)
	return evm.WebAuthnAssertion{CredentialID: p.credential.CredentialID, AuthenticatorData: base64.RawURLEncoding.EncodeToString(authData),
		ClientDataJSON: base64.RawURLEncoding.EncodeToString(clientData), Signature: base64.RawURLEncoding.EncodeToString(signature)}
}

type evmControlFixture struct {
	*evmBundleFixture
	alice, bob, owner passkey
	bundle            evm.PolicyBundle
}

func newEVMControlFixture(t *testing.T) *evmControlFixture {
	t.Helper()
	f := &evmControlFixture{evmBundleFixture: newEVMBundleFixture(t), alice: newPasskey(t, "alice"), bob: newPasskey(t, "bob"), owner: newPasskey(t, "owner")}
	f.bundle = f.evmBundleFixture.bundle(t, 1)
	f.bundle.Control = evm.ControlPolicy{RPID: testRPID, ControlOrigin: testControlOrigin, ApproveOrigin: testApproveOrigin,
		Approvers: []evm.ControlApprover{
			{ApproverID: "alice", Credentials: []evm.PasskeyCredential{f.alice.credential}},
			{ApproverID: "bob", Credentials: []evm.PasskeyCredential{f.bob.credential}},
		},
		OwnerControlKeys: []evm.PasskeyCredential{f.owner.credential}}
	f.activate(t, f.bundle)
	return f
}

func (f *evmControlFixture) unpause(t *testing.T, payload reconcilePayload, signers ...passkey) *logical.Response {
	t.Helper()
	state, err := f.b.getControlState(context.Background(), f.storage, testTenantID)
	require.NoError(t, err)
	digest, err := digestParams(payload)
	require.NoError(t, err)
	issued := f.clock.wall.Truncate(time.Second)
	expires := issued.Add(10 * time.Minute)
	challenge := evm.ControlChallenge("evm", testTenantID, state.Epoch, f.b.nonce(testTenantID), evm.ControlActionUnpause, digest, issued, expires)
	var assertions []evm.WebAuthnAssertion
	for _, signer := range signers {
		assertions = append(assertions, signer.assert(t, testControlOrigin, challenge))
	}
	encoded := func(value any) any {
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		var out any
		require.NoError(t, json.Unmarshal(raw, &out))
		return out
	}
	resp, err := f.b.HandleRequest(context.Background(), &logical.Request{Operation: logical.UpdateOperation,
		Path: "tenants/" + testTenantID + "/control/reconcile-and-unpause", Storage: f.storage, Data: map[string]any{
			"issued_at": issued.Format(time.RFC3339), "expires_at": expires.Format(time.RFC3339),
			"assertions": encoded(assertions), "reconcile": encoded(payload)}})
	require.NoError(t, err)
	require.NotNil(t, resp)
	return resp
}

func (f *evmControlFixture) withdraw(t *testing.T, name string) *logical.Response {
	t.Helper()
	return f.sign(t, withdrawal{name: name, purpose: "withdrawal", destination: externalAddress(len(name)), valueWei: "1000000000000000",
		policyJWS: f.bundle.ApprovalPolicyJWS, sourceIndex: 1, keys: f.next})
}

func TestEVMSignerStartsDisarmedAndTwoPeopleArmIt(t *testing.T) {
	f := newEVMControlFixture(t)
	resp := f.withdraw(t, "disarmed")
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "signer disarmed")

	alone := f.unpause(t, reconcilePayload{}, f.alice)
	require.True(t, alone.IsError())
	assert.Contains(t, alone.Error().Error(), "two people")

	require.False(t, f.unpause(t, reconcilePayload{}, f.alice, f.bob).IsError())
	resp = f.withdraw(t, "armed")
	require.False(t, resp.IsError(), resp.Error())
	// The response carries the non-secret audit fields (P001 I9).
	assert.Equal(t, "withdrawal", resp.Data["purpose"])
	assert.Equal(t, false, resp.Data["reused"])
	assert.NotEmpty(t, resp.Data["intent_digest"])
	assert.EqualValues(t, 400, resp.Data["usd_cents"], "0.001 ETH at $4 000, rounded up")
}

func TestEVMPauseBlocksSigning(t *testing.T) {
	f := newEVMControlFixture(t)
	require.False(t, f.unpause(t, reconcilePayload{}, f.alice, f.owner).IsError())
	resp, err := f.b.HandleRequest(context.Background(), &logical.Request{Operation: logical.UpdateOperation,
		Path: "tenants/" + testTenantID + "/control/pause", Storage: f.storage, Data: map[string]any{"reason": "drill"}})
	require.NoError(t, err)
	require.False(t, resp.IsError())
	signed := f.withdraw(t, "paused")
	require.True(t, signed.IsError())
	assert.Contains(t, signed.Error().Error(), "paused")
}
