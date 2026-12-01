// Command crypto-policy-bundle signs and inspects the offline policy bundles
// of the Vault signing plugins (P001 S2). Run it on the air-gapped machine
// that holds the offline policy key; it does no network calls.
//
//	crypto-policy-bundle sign -payload bundle.json -key policy.key > bundle.jws
//	crypto-policy-bundle verify -jws bundle.jws -public-key <base64>
//
// The plugin activates an uploaded bundle only after 72 hours of uptime, so
// every bundle is announced in readiness long before it takes effect.
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/jsontext"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
)

const schemaV1 = "policy_bundle.v1"

var tenantPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: crypto-policy-bundle sign|verify [flags]")
	}
	switch args[0] {
	case "sign":
		flags := flag.NewFlagSet("sign", flag.ContinueOnError)
		payloadPath := flags.String("payload", "", "policy_bundle.v1 JSON file")
		keyPath := flags.String("key", "", "file with the offline Ed25519 policy private key")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		payload, err := os.ReadFile(*payloadPath)
		if err != nil {
			return fmt.Errorf("read payload: %w", err)
		}
		rawKey, err := os.ReadFile(*keyPath)
		if err != nil {
			return fmt.Errorf("read key: %w", err)
		}
		key, err := crypto.ParseEd25519PrivateKey(string(rawKey))
		if err != nil {
			return err
		}
		jws, summary, err := sign(payload, key)
		if err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, summary)
		_, err = fmt.Fprintln(out, jws)
		return err
	case "verify":
		flags := flag.NewFlagSet("verify", flag.ContinueOnError)
		jwsPath := flags.String("jws", "", "file with the signed bundle")
		publicKey := flags.String("public-key", "", "offline policy public key the plugin trusts now (base64)")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		raw, err := os.ReadFile(*jwsPath)
		if err != nil {
			return fmt.Errorf("read bundle: %w", err)
		}
		summary, err := verify(strings.TrimSpace(string(raw)), *publicKey)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, summary)
		return err
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

type header struct {
	SchemaVersion string    `json:"schema_version"`
	Plugin        string    `json:"plugin"`
	TenantID      string    `json:"tenant_id"`
	Revision      int64     `json:"revision"`
	EffectiveFrom time.Time `json:"effective_from"`
}

// sign compacts the payload, checks the fields the plugin binds the bundle
// to, and returns the JWS with a summary for the ceremony record.
func sign(payload []byte, key ed25519.PrivateKey) (string, string, error) {
	compact := jsontext.Value(bytes.Clone(payload))
	if err := compact.Compact(); err != nil {
		return "", "", fmt.Errorf("payload is not JSON: %w", err)
	}
	h, err := parseHeader(compact)
	if err != nil {
		return "", "", err
	}
	protected := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"EdDSA","typ":"JWT"}`))
	input := protected + "." + base64.RawURLEncoding.EncodeToString([]byte(compact))
	jws := input + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, []byte(input)))
	return jws, describe(h, []byte(compact), key.Public().(ed25519.PublicKey)), nil
}

func verify(jws, publicKey string) (string, error) {
	key, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(strings.TrimSpace(publicKey), "="))
	if err != nil {
		key, err = base64.StdEncoding.DecodeString(strings.TrimSpace(publicKey))
	}
	if err != nil || len(key) != ed25519.PublicKeySize {
		return "", errors.New("public key must be a base64 Ed25519 key")
	}
	parts := strings.Split(jws, ".")
	if len(parts) != 3 {
		return "", errors.New("bundle is not a compact JWS")
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !ed25519.Verify(key, []byte(parts[0]+"."+parts[1]), signature) {
		return "", errors.New("signature does not verify with this public key")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", fmt.Errorf("decode payload: %w", err)
	}
	h, err := parseHeader(payload)
	if err != nil {
		return "", err
	}
	return describe(h, payload, key), nil
}

func parseHeader(payload []byte) (header, error) {
	var h header
	if err := json.Unmarshal(payload, &h); err != nil {
		return h, fmt.Errorf("decode bundle: %w", err)
	}
	if h.SchemaVersion != schemaV1 || (h.Plugin != "tron" && h.Plugin != "evm") || !tenantPattern.MatchString(h.TenantID) || h.Revision <= 0 || h.EffectiveFrom.IsZero() {
		return h, errors.New("bundle needs schema_version policy_bundle.v1, plugin tron or evm, a tenant UUID, a positive revision and effective_from")
	}
	return h, nil
}

func describe(h header, payload []byte, key ed25519.PublicKey) string {
	sum := sha256.Sum256(payload)
	return fmt.Sprintf("plugin=%s tenant=%s revision=%d effective_from=%s payload_sha256=%s signer=%s",
		h.Plugin, h.TenantID, h.Revision, h.EffectiveFrom.UTC().Format(time.RFC3339), hex.EncodeToString(sum[:]), base64.RawURLEncoding.EncodeToString(key))
}
