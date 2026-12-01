package tron

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"strings"
	"vault-plugin-secrets-tron/internal/json"
)

// WebAuthnAssertion is a passkey assertion (navigator.credentials.get) as the
// browser returns it, each byte field base64url-encoded.
type WebAuthnAssertion struct {
	CredentialID      string `json:"credential_id"`
	AuthenticatorData string `json:"authenticator_data"`
	ClientDataJSON    string `json:"client_data_json"`
	Signature         string `json:"signature"`
}

// PasskeyCredential is a registered P-256 passkey: its credential ID and the
// PKIX (SubjectPublicKeyInfo) public key, both base64url.
type PasskeyCredential struct {
	CredentialID string `json:"credential_id"`
	PublicKey    string `json:"public_key"`
}

const (
	authenticatorFlagUP = 0x01
	authenticatorFlagUV = 0x04
)

// VerifyAssertion checks a WebAuthn assertion exactly as P001 I2 requires:
// the credential, type webauthn.get, the challenge bytes, the origin, the RP
// ID hash, user presence and user verification, and the P-256 signature over
// authenticatorData ‖ SHA-256(clientDataJSON).
func VerifyAssertion(assertion WebAuthnAssertion, credential PasskeyCredential, rpID, origin string, challenge []byte) error {
	if assertion.CredentialID == "" || assertion.CredentialID != credential.CredentialID {
		return fmt.Errorf("assertion is for another credential")
	}
	publicKey, err := parsePasskeyPublicKey(credential.PublicKey)
	if err != nil {
		return err
	}
	authData, err := base64.RawURLEncoding.DecodeString(assertion.AuthenticatorData)
	if err != nil || len(authData) < 37 {
		return fmt.Errorf("invalid authenticator data")
	}
	clientDataJSON, err := base64.RawURLEncoding.DecodeString(assertion.ClientDataJSON)
	if err != nil {
		return fmt.Errorf("invalid client data")
	}
	signature, err := base64.RawURLEncoding.DecodeString(assertion.Signature)
	if err != nil {
		return fmt.Errorf("invalid assertion signature encoding")
	}
	var clientData struct {
		Type        string `json:"type"`
		Challenge   string `json:"challenge"`
		Origin      string `json:"origin"`
		CrossOrigin bool   `json:"crossOrigin"`
	}
	if err := json.Unmarshal(clientDataJSON, &clientData); err != nil {
		return fmt.Errorf("invalid client data")
	}
	if clientData.Type != "webauthn.get" {
		return fmt.Errorf("client data type must be webauthn.get")
	}
	presented, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(clientData.Challenge, "="))
	if err != nil || !bytes.Equal(presented, challenge) {
		return fmt.Errorf("assertion challenge does not match")
	}
	if clientData.Origin != origin || clientData.CrossOrigin {
		return fmt.Errorf("assertion origin is not allowed")
	}
	rpIDHash := sha256.Sum256([]byte(rpID))
	if !bytes.Equal(authData[:32], rpIDHash[:]) {
		return fmt.Errorf("assertion RP ID does not match")
	}
	if authData[32]&authenticatorFlagUP == 0 || authData[32]&authenticatorFlagUV == 0 {
		return fmt.Errorf("assertion requires user presence and user verification")
	}
	clientDataHash := sha256.Sum256(clientDataJSON)
	signed := sha256.Sum256(append(append([]byte{}, authData...), clientDataHash[:]...))
	if !ecdsa.VerifyASN1(publicKey, signed[:], signature) {
		return fmt.Errorf("assertion signature verification failed")
	}
	return nil
}

func parsePasskeyPublicKey(encoded string) (*ecdsa.PublicKey, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(encoded, "="))
	if err != nil {
		return nil, fmt.Errorf("invalid passkey public key encoding")
	}
	parsed, err := x509.ParsePKIXPublicKey(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid passkey public key: %w", err)
	}
	key, ok := parsed.(*ecdsa.PublicKey)
	if !ok || key.Curve.Params().Name != "P-256" {
		return nil, fmt.Errorf("passkey public key must be P-256")
	}
	return key, nil
}

// ValidatePasskeyCredential checks a credential before it enters a bundle.
func ValidatePasskeyCredential(credential PasskeyCredential) error {
	if credential.CredentialID == "" {
		return fmt.Errorf("credential_id is required")
	}
	if _, err := base64.RawURLEncoding.DecodeString(credential.CredentialID); err != nil {
		return fmt.Errorf("credential_id must be base64url")
	}
	_, err := parsePasskeyPublicKey(credential.PublicKey)
	return err
}
