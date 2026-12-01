package tron

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"testing"
	"vault-plugin-secrets-tron/internal/json"

	"github.com/stretchr/testify/require"
)

// testPasskey plays the authenticator: it signs assertions the way a phone
// does after biometric confirmation.
type testPasskey struct {
	key        *ecdsa.PrivateKey
	credential PasskeyCredential
}

func newTestPasskey(t *testing.T, id string) testPasskey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	spki, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	require.NoError(t, err)
	return testPasskey{key: key, credential: PasskeyCredential{
		CredentialID: base64.RawURLEncoding.EncodeToString([]byte(id)), PublicKey: base64.RawURLEncoding.EncodeToString(spki)}}
}

type assertionOptions struct {
	rpID, origin, clientType string
	flags                    byte
	challenge                []byte
}

func (p testPasskey) assert(t *testing.T, o assertionOptions) WebAuthnAssertion {
	t.Helper()
	if o.clientType == "" {
		o.clientType = "webauthn.get"
	}
	rpIDHash := sha256.Sum256([]byte(o.rpID))
	authData := append(append([]byte{}, rpIDHash[:]...), o.flags, 0, 0, 0, 0)
	clientData, err := json.Marshal(map[string]any{"type": o.clientType, "challenge": base64.RawURLEncoding.EncodeToString(o.challenge), "origin": o.origin})
	require.NoError(t, err)
	clientHash := sha256.Sum256(clientData)
	digest := sha256.Sum256(append(append([]byte{}, authData...), clientHash[:]...))
	signature, err := ecdsa.SignASN1(rand.Reader, p.key, digest[:])
	require.NoError(t, err)
	return WebAuthnAssertion{CredentialID: p.credential.CredentialID, AuthenticatorData: base64.RawURLEncoding.EncodeToString(authData),
		ClientDataJSON: base64.RawURLEncoding.EncodeToString(clientData), Signature: base64.RawURLEncoding.EncodeToString(signature)}
}

func TestVerifyAssertion(t *testing.T) {
	passkey := newTestPasskey(t, "approver-1-phone-a")
	challenge := []byte("challenge-bytes")
	good := assertionOptions{rpID: "metapus-security.example", origin: "https://control.metapus-security.example", flags: authenticatorFlagUP | authenticatorFlagUV, challenge: challenge}
	require.NoError(t, VerifyAssertion(passkey.assert(t, good), passkey.credential, good.rpID, good.origin, challenge))

	for _, test := range []struct {
		name   string
		change func(*assertionOptions)
		error  string
	}{
		{"other challenge", func(o *assertionOptions) { o.challenge = []byte("other") }, "challenge"},
		{"other origin", func(o *assertionOptions) { o.origin = "https://approve.metapus-security.example" }, "origin"},
		{"other RP ID", func(o *assertionOptions) { o.rpID = "metapus.example" }, "RP ID"},
		{"no user verification", func(o *assertionOptions) { o.flags = authenticatorFlagUP }, "user verification"},
		{"registration type", func(o *assertionOptions) { o.clientType = "webauthn.create" }, "webauthn.get"},
	} {
		t.Run(test.name, func(t *testing.T) {
			options := good
			test.change(&options)
			require.ErrorContains(t, VerifyAssertion(passkey.assert(t, options), passkey.credential, good.rpID, good.origin, challenge), test.error)
		})
	}

	other := newTestPasskey(t, "approver-2-phone-a")
	forged := other.assert(t, good)
	forged.CredentialID = passkey.credential.CredentialID
	require.ErrorContains(t, VerifyAssertion(forged, passkey.credential, good.rpID, good.origin, challenge), "signature")
	require.ErrorContains(t, VerifyAssertion(other.assert(t, good), passkey.credential, good.rpID, good.origin, challenge), "another credential")
}
