package backend

import (
	"context"
	"encoding/hex"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"testing"
	"time"
	"vault-plugin-secrets-tron/internal/json"
	"vault-plugin-secrets-tron/internal/tron"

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
	credential tron.PasskeyCredential
}

func newPasskey(t *testing.T, id string) passkey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	spki, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	require.NoError(t, err)
	return passkey{key: key, credential: tron.PasskeyCredential{
		CredentialID: base64.RawURLEncoding.EncodeToString([]byte(id)), PublicKey: base64.RawURLEncoding.EncodeToString(spki)}}
}

// assert signs the challenge the way a phone does after biometrics.
func (p passkey) assert(t *testing.T, origin string, challenge []byte) tron.WebAuthnAssertion {
	t.Helper()
	rpIDHash := sha256.Sum256([]byte(testRPID))
	authData := append(append([]byte{}, rpIDHash[:]...), 0x05, 0, 0, 0, 0)
	clientData, err := json.Marshal(map[string]any{"type": "webauthn.get", "challenge": base64.RawURLEncoding.EncodeToString(challenge), "origin": origin})
	require.NoError(t, err)
	clientHash := sha256.Sum256(clientData)
	digest := sha256.Sum256(append(append([]byte{}, authData...), clientHash[:]...))
	signature, err := ecdsa.SignASN1(rand.Reader, p.key, digest[:])
	require.NoError(t, err)
	return tron.WebAuthnAssertion{CredentialID: p.credential.CredentialID, AuthenticatorData: base64.RawURLEncoding.EncodeToString(authData),
		ClientDataJSON: base64.RawURLEncoding.EncodeToString(clientData), Signature: base64.RawURLEncoding.EncodeToString(signature)}
}

type controlFixture struct {
	*bundleFixture
	alicePhone, aliceSpare, bobPhone, owner passkey
	bundle                                  tron.PolicyBundle
}

// newControlFixture activates a bundle with the control plane: approvers
// alice (two phones) and bob (one), and the owner's control key.
func newControlFixture(t *testing.T, ownerAlone bool) *controlFixture {
	t.Helper()
	f := &controlFixture{bundleFixture: newBundleFixture(t), alicePhone: newPasskey(t, "alice-a"), aliceSpare: newPasskey(t, "alice-b"),
		bobPhone: newPasskey(t, "bob-a"), owner: newPasskey(t, "owner-a")}
	f.bundle = f.bundleFixture.bundle(t, 1, f.clock.wall)
	f.bundle.Control = tron.ControlPolicy{RPID: testRPID, ControlOrigin: testControlOrigin, ApproveOrigin: testApproveOrigin,
		Approvers: []tron.ControlApprover{
			{ApproverID: "alice", Credentials: []tron.PasskeyCredential{f.alicePhone.credential, f.aliceSpare.credential}},
			{ApproverID: "bob", Credentials: []tron.PasskeyCredential{f.bobPhone.credential}},
		},
		OwnerControlKeys:     []tron.PasskeyCredential{f.owner.credential},
		OwnerMayUnpauseAlone: ownerAlone,
		StandbyKeys: &tron.StandbyKeys{RiskAssessmentPublicKey: encodePublicKey(f.next.riskPub), PolicyDecisionPublicKey: encodePublicKey(f.next.decisionPub),
			AdminApprovalPublicKey: encodePublicKey(f.next.adminApprovalPub), RiskApprovalPublicKey: encodePublicKey(f.next.riskApprovalPub)},
	}
	f.activate(t, f.bundle)
	return f
}

// control calls a control endpoint with assertions over the challenge for
// the current epoch and nonce.
func (f *controlFixture) control(t *testing.T, action string, params any, data map[string]any, origin string, signers ...passkey) *logical.Response {
	t.Helper()
	return f.controlWith(t, action, params, data, f.sign(t, action, params, origin, signers...))
}

type signedControl struct {
	issuedAt, expiresAt time.Time
	assertions          []tron.WebAuthnAssertion
}

func (f *controlFixture) sign(t *testing.T, action string, params any, origin string, signers ...passkey) signedControl {
	t.Helper()
	state, err := f.b.getControlState(context.Background(), f.storage, bundleTenant)
	require.NoError(t, err)
	digest, err := digestParams(params)
	require.NoError(t, err)
	issued := f.clock.wall.Truncate(time.Second)
	expires := issued.Add(10 * time.Minute)
	challenge := tron.ControlChallenge("tron", bundleTenant, state.Epoch, f.b.nonce(bundleTenant), action, digest, issued, expires)
	signed := signedControl{issuedAt: issued, expiresAt: expires}
	for _, signer := range signers {
		signed.assertions = append(signed.assertions, signer.assert(t, origin, challenge))
	}
	return signed
}

func (f *controlFixture) controlWith(t *testing.T, action string, _ any, data map[string]any, signed signedControl) *logical.Response {
	t.Helper()
	request := map[string]any{"issued_at": signed.issuedAt.Format(time.RFC3339), "expires_at": signed.expiresAt.Format(time.RFC3339), "assertions": toAny(t, signed.assertions)}
	for key, value := range data {
		request[key] = value
	}
	resp, err := f.b.HandleRequest(context.Background(), &logical.Request{Operation: logical.UpdateOperation,
		Path: "tenants/" + bundleTenant + "/control/" + action, Storage: f.storage, Data: request})
	require.NoError(t, err)
	require.NotNil(t, resp)
	return resp
}

func toAny(t *testing.T, value any) any {
	t.Helper()
	payload, err := json.Marshal(value)
	require.NoError(t, err)
	var out any
	require.NoError(t, json.Unmarshal(payload, &out))
	return out
}

func (f *controlFixture) unpause(t *testing.T, payload reconcilePayload, signers ...passkey) *logical.Response {
	t.Helper()
	return f.control(t, tron.ControlActionUnpause, payload, map[string]any{"reconcile": toAny(t, payload)}, testControlOrigin, signers...)
}

func (f *controlFixture) withdraw(t *testing.T, name string) (*logical.Response, string) {
	t.Helper()
	return f.withdrawTo(t, name, mustGenerateWallet(t).Address)
}

func (f *controlFixture) withdrawTo(t *testing.T, name, destination string) (*logical.Response, string) {
	t.Helper()
	next := f.next
	next.policyPriv = f.bootstrap.policyPriv
	now := f.clock.wall
	source := deriveWallet(t, context.Background(), f.b, f.storage, bundleTenant, "tron_nile", "m/44'/195'/0'/0/70")
	auth := testAuthorization("auth-control-"+name, bundleTenant, source["address"], destination, source["vault_key_id"], 1_000_000, now.Add(10*time.Minute))
	approval := attachBackendApprovalBundleWithPolicy(t, &auth, next, now, f.bundle.ApprovalPolicyJWS)
	unsigned := makeNativeUnsignedTx(t, source["address"], destination, auth.AmountMinorUnits, now.Add(5*time.Minute))
	bindBackendFingerprint(t, &auth, unsigned)
	jws := signAuthorization(t, auth, next.authPriv)
	return signTx(t, context.Background(), f.b, f.storage, bundleTenant, jws, approval, unsigned), backendJWSPayloadDigest(t, approval.IntentJWS)
}

func TestSignerStartsDisarmedAndTwoPeopleArmIt(t *testing.T) {
	f := newControlFixture(t, false)
	resp, _ := f.withdraw(t, "disarmed")
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "signer disarmed")

	alone := f.unpause(t, reconcilePayload{}, f.alicePhone)
	require.True(t, alone.IsError())
	assert.Contains(t, alone.Error().Error(), "two people")
	twoKeysOnePerson := f.unpause(t, reconcilePayload{}, f.alicePhone, f.aliceSpare)
	require.True(t, twoKeysOnePerson.IsError())
	assert.Contains(t, twoKeysOnePerson.Error().Error(), "second person")

	armed := f.unpause(t, reconcilePayload{}, f.alicePhone, f.owner)
	require.False(t, armed.IsError(), armed.Error())
	resp, _ = f.withdraw(t, "armed")
	require.False(t, resp.IsError(), resp.Error())
}

func TestStageOneOwnerUnpausesAlone(t *testing.T) {
	f := newControlFixture(t, true)
	require.False(t, f.unpause(t, reconcilePayload{}, f.owner).IsError())
}

// Attack: replay an executed package after a Vault snapshot restore. The
// reconcile payload from the audit store marks the intent consumed again.
func TestReplayAfterRestoreIsRejected(t *testing.T) {
	f := newControlFixture(t, false)
	snapshot := copyStorage(t, f.storage)
	require.False(t, f.unpause(t, reconcilePayload{}, f.alicePhone, f.bobPhone).IsError())
	destination := mustGenerateWallet(t).Address
	signed, intentDigest := f.withdrawTo(t, "restored", destination)
	require.False(t, signed.IsError(), signed.Error())

	// Restore the snapshot taken before the signature and restart.
	f.storage = snapshot
	restarted, err := Factory(context.Background(), &logical.BackendConfig{StorageView: f.storage})
	require.NoError(t, err)
	clock := f.clock
	f.b = restarted.(*tronBackend)
	f.b.clock = clock
	require.False(t, f.unpause(t, reconcilePayload{ConsumedIntents: []string{intentDigest}}, f.alicePhone, f.bobPhone).IsError())
	replay, _ := f.withdrawTo(t, "restored", destination)
	require.True(t, replay.IsError(), "%v", replay.Data)
	assert.Contains(t, replay.Error().Error(), "already consumed")
}

// Attack: reuse assertions after the snapshot is rolled back to the same
// epoch. The nonce lives in memory and changed with the restart.
func TestAssertionReplayAfterRollbackIsRejected(t *testing.T) {
	f := newControlFixture(t, false)
	snapshot := copyStorage(t, f.storage)
	payload := reconcilePayload{}
	signed := f.sign(t, tron.ControlActionUnpause, payload, testControlOrigin, f.alicePhone, f.bobPhone)
	require.False(t, f.controlWith(t, tron.ControlActionUnpause, payload, map[string]any{"reconcile": toAny(t, payload)}, signed).IsError())
	again := f.controlWith(t, tron.ControlActionUnpause, payload, map[string]any{"reconcile": toAny(t, payload)}, signed)
	require.True(t, again.IsError(), "the nonce rotated")

	// Rollback without a process restart (a Raft snapshot restore): the
	// epoch is back, but the nonce in memory rotated after the first use.
	f.storage = copyStorage(t, snapshot)
	rolledBack := f.controlWith(t, tron.ControlActionUnpause, payload, map[string]any{"reconcile": toAny(t, payload)}, signed)
	require.True(t, rolledBack.IsError())
	assert.Contains(t, rolledBack.Error().Error(), "challenge")

	// Rollback with a restart: a new process has a new nonce.
	f.storage = snapshot
	restarted, err := Factory(context.Background(), &logical.BackendConfig{StorageView: f.storage})
	require.NoError(t, err)
	clock := f.clock
	f.b = restarted.(*tronBackend)
	f.b.clock = clock
	rolledBack = f.controlWith(t, tron.ControlActionUnpause, payload, map[string]any{"reconcile": toAny(t, payload)}, signed)
	require.True(t, rolledBack.IsError())
	assert.Contains(t, rolledBack.Error().Error(), "challenge")
}

// Attack: a compromised policy server spams pause while people collect
// assertions for the standby switch. Pausing changes neither epoch nor nonce.
func TestPauseSpamDoesNotBlockStandbySwitch(t *testing.T) {
	f := newControlFixture(t, false)
	signed := f.sign(t, tron.ControlActionSwitchStandby, map[string]string{}, testControlOrigin, f.alicePhone, f.bobPhone, f.owner)
	for range 5 {
		resp, err := f.b.HandleRequest(context.Background(), &logical.Request{Operation: logical.UpdateOperation,
			Path: "tenants/" + bundleTenant + "/control/pause", Storage: f.storage, Data: map[string]any{"reason": "spam"}})
		require.NoError(t, err)
		require.False(t, resp.IsError())
	}
	switched := f.controlWith(t, tron.ControlActionSwitchStandby, map[string]string{}, nil, signed)
	require.False(t, switched.IsError(), switched.Error())

	again := f.control(t, tron.ControlActionSwitchStandby, map[string]string{}, nil, testControlOrigin, f.alicePhone, f.bobPhone, f.owner)
	require.True(t, again.IsError())
	assert.Contains(t, again.Error().Error(), "already switched")
}

func TestOneApproverCannotLowerLimitsOrRevokeAnotherLastKey(t *testing.T) {
	f := newControlFixture(t, false)
	lower := overrideParams{Operation: "lower_windows", Params: map[string]any{"withdrawal_windows": toAny(t, tron.WithdrawalWindows{
		Tokens: f.bundle.WithdrawalWindows.Tokens, TenantHourUSDCents: 100, TenantDayUSDCents: 100})}}
	resp := f.control(t, tron.ControlActionOverride, lower, map[string]any{"operation": lower.Operation, "params": lower.Params}, testControlOrigin, f.alicePhone)
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "two approvers or the owner")

	revokeBob := overrideParams{Operation: "revoke_credential", Params: map[string]any{"credential_id": f.bobPhone.credential.CredentialID}}
	resp = f.control(t, tron.ControlActionOverride, revokeBob, map[string]any{"operation": revokeBob.Operation, "params": revokeBob.Params}, testControlOrigin, f.alicePhone)
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "last credential of another approver")

	// Alice may revoke her own lost phone alone.
	revokeOwn := overrideParams{Operation: "revoke_credential", Params: map[string]any{"credential_id": f.aliceSpare.credential.CredentialID}}
	resp = f.control(t, tron.ControlActionOverride, revokeOwn, map[string]any{"operation": revokeOwn.Operation, "params": revokeOwn.Params}, testControlOrigin, f.alicePhone)
	require.False(t, resp.IsError(), resp.Error())
	// The revoked phone no longer counts.
	resp = f.unpause(t, reconcilePayload{}, f.aliceSpare, f.bobPhone)
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "revoked")

	// Raising a limit through an override is refused even for the owner.
	higher := overrideParams{Operation: "lower_windows", Params: map[string]any{"withdrawal_windows": toAny(t, tron.WithdrawalWindows{
		Tokens: f.bundle.WithdrawalWindows.Tokens, TenantHourUSDCents: 1_000_000, TenantDayUSDCents: 1_000_000})}}
	resp = f.control(t, tron.ControlActionOverride, higher, map[string]any{"operation": higher.Operation, "params": higher.Params}, testControlOrigin, f.owner)
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "only tighten")
}

func TestCancelPendingNeedsApproverAssertion(t *testing.T) {
	f := newControlFixture(t, false)
	pending := f.bundle
	pending.Revision = 2
	require.False(t, f.upload(t, pending).IsError())
	resp := f.control(t, tron.ControlActionCancelPending, map[string]string{}, nil, testApproveOrigin)
	require.True(t, resp.IsError(), "no assertion")
	resp = f.control(t, tron.ControlActionCancelPending, map[string]string{}, nil, "https://evil.example", f.alicePhone)
	require.True(t, resp.IsError(), "foreign origin")
	resp = f.control(t, tron.ControlActionCancelPending, map[string]string{}, nil, testApproveOrigin, f.bobPhone)
	require.False(t, resp.IsError(), resp.Error())
	assert.Nil(t, f.state(t).Pending)
}

func TestClockGuardPausesOnJumpAndBehindClock(t *testing.T) {
	f := newControlFixture(t, false)
	require.False(t, f.unpause(t, reconcilePayload{}, f.alicePhone, f.bobPhone).IsError())
	f.run(t, 3*time.Minute)
	f.clock.wall = f.clock.wall.Add(10 * time.Minute) // jump while running
	f.run(t, time.Minute)
	resp, _ := f.withdraw(t, "after-jump")
	require.True(t, resp.IsError())
	assert.Contains(t, resp.Error().Error(), "paused")

	g := newControlFixture(t, false)
	require.False(t, g.unpause(t, reconcilePayload{}, g.alicePhone, g.bobPhone).IsError())
	g.run(t, 2*time.Minute)
	restarted, err := Factory(context.Background(), &logical.BackendConfig{StorageView: g.storage})
	require.NoError(t, err)
	g.b = restarted.(*tronBackend)
	g.clock = &fakeClock{wall: g.clock.wall.Add(-5 * time.Minute)}
	g.b.clock = g.clock
	g.run(t, time.Minute) // first tick after start: the clock is four minutes behind
	control, err := g.b.getControlState(context.Background(), g.storage, bundleTenant)
	require.NoError(t, err)
	assert.True(t, control.Paused)
}

func TestWalletsInventoryHasNoKeys(t *testing.T) {
	f := newControlFixture(t, false)
	deriveWallet(t, context.Background(), f.b, f.storage, bundleTenant, "tron_nile", "m/44'/195'/0'/0/5")
	resp, err := f.b.HandleRequest(context.Background(), &logical.Request{Operation: logical.ReadOperation, Path: "tenants/" + bundleTenant + "/wallets/inventory", Storage: f.storage})
	require.NoError(t, err)
	require.False(t, resp.IsError(), resp.Error())
	encoded, err := json.Marshal(resp.Data)
	require.NoError(t, err)
	assert.Contains(t, string(encoded), "tron_nile")
	assert.NotContains(t, string(encoded), "private")
	assert.NotContains(t, string(encoded), "vault_key_id")
}

func copyStorage(t *testing.T, storage logical.Storage) logical.Storage {
	t.Helper()
	ctx := context.Background()
	copied := &logical.InmemStorage{}
	var walk func(prefix string)
	walk = func(prefix string) {
		keys, err := storage.List(ctx, prefix)
		require.NoError(t, err)
		for _, key := range keys {
			if key[len(key)-1] == '/' {
				walk(prefix + key)
				continue
			}
			entry, err := storage.Get(ctx, prefix+key)
			require.NoError(t, err)
			require.NoError(t, copied.Put(ctx, entry))
		}
	}
	walk("")
	return copied
}

// The control page computes the same digest in the browser with sorted keys
// and JSON.stringify; this vector is checked there too.
func TestControlParamsDigestIsCanonicalJSON(t *testing.T) {
	digest, err := digestParams(map[string]any{"b": 1, "a": "x<y&z", "n": map[string]any{"d": []any{2, 1}, "c": nil}})
	require.NoError(t, err)
	assert.Equal(t, "1545dbb89f5844f61135079b7e12a7a359161168118916551eb36fa816ed10c4", digest)
}

func TestControlChallengeVector(t *testing.T) {
	digest, err := digestParams(map[string]string{})
	require.NoError(t, err)
	issued, expires := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC), time.Date(2026, 12, 1, 12, 10, 0, 0, time.UTC)
	challenge := tron.ControlChallenge("tron", "00000000-0000-0000-0000-000000000001", 3, "00112233445566778899aabbccddeeff", tron.ControlActionUnpause, digest, issued, expires)
	assert.Equal(t, "2522a042c279e3c53878411a12ccfa97af57b5b808610d8979ec525756fa2fb2", hex.EncodeToString(challenge), "deployments/d-owner/site/webauthn.test.mjs checks the same vector")
}
