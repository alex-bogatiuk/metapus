package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSignAndVerifyRoundTrip(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	payload := []byte(`{
	  "schema_version": "policy_bundle.v1", "plugin": "tron",
	  "tenant_id": "00000000-0000-0000-0000-000000000001", "revision": 2,
	  "effective_from": "2026-12-01T00:00:00Z"
	}`)
	jws, summary, err := sign(payload, private)
	require.NoError(t, err)
	require.Contains(t, summary, "revision=2")
	require.Len(t, strings.Split(jws, "."), 3)

	verified, err := verify(jws, base64.RawURLEncoding.EncodeToString(public))
	require.NoError(t, err)
	require.Equal(t, summary, verified, "the digest covers the compacted payload the plugin receives")

	other, _, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	_, err = verify(jws, base64.RawURLEncoding.EncodeToString(other))
	require.ErrorContains(t, err, "does not verify")
}

func TestSignRejectsIncompleteBundle(t *testing.T) {
	_, private, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	_, _, err = sign([]byte(`{"schema_version":"policy_bundle.v1","plugin":"tron","tenant_id":"x","revision":1,"effective_from":"2026-12-01T00:00:00Z"}`), private)
	require.ErrorContains(t, err, "tenant UUID")
	_, _, err = sign([]byte(`not json`), private)
	require.ErrorContains(t, err, "not JSON")
}
