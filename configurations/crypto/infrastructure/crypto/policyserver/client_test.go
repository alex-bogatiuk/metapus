package policyserver

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/application/cryptoapp"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto"
)

func newClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	tokenFile := filepath.Join(t.TempDir(), "token")
	require.NoError(t, os.WriteFile(tokenFile, []byte("app-token\n"), 0o600))
	client, err := New(Config{URL: server.URL + "/ps/", TokenFile: tokenFile})
	require.NoError(t, err)
	return client
}

const digest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestClientSubmitsIntentAndReadsDecision(t *testing.T) {
	client := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer app-token", r.Header.Get("Authorization"))
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/ps/v1/intents":
			body, _ := io.ReadAll(r.Body)
			require.JSONEq(t, `{"intent_jws":"a.b.c"}`, string(body))
			_, _ = w.Write([]byte(`{"intent_digest":"` + digest + `","state":"approved","tier":1,"reasons":["automatic"],
				"risk_assessment_jws":"r","policy_decision_jws":"d","approvals":[{"principal_type":"risk","jws":"x"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/ps/v1/intents/"+digest:
			_, _ = w.Write([]byte(`{"intent_digest":"` + digest + `","state":"pending","tier":3,"reasons":["two approvers"]}`))
		default:
			http.NotFound(w, r)
		}
	})
	decision, err := client.SubmitIntent(t.Context(), "a.b.c")
	require.NoError(t, err)
	require.Equal(t, cryptoapp.PolicyServerDecision{IntentDigest: digest, State: cryptoapp.PolicyServerApproved, Tier: 1,
		Reasons: []string{"automatic"}, RiskAssessmentJWS: "r", PolicyDecisionJWS: "d",
		Approvals: []crypto.ApprovalBundleApproval{{PrincipalType: crypto.ApprovalPrincipalRisk, JWS: "x"}}}, decision)

	decision, err = client.IntentDecision(t.Context(), digest)
	require.NoError(t, err)
	require.Equal(t, cryptoapp.PolicyServerPending, decision.State)

	_, err = client.IntentDecision(t.Context(), "../operator/owners")
	require.Error(t, err, "a digest never becomes a path")
}

func TestClientMapsFreezeAndRefusesUnknownState(t *testing.T) {
	client := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ps/v1/addresses" {
			http.Error(w, "frozen", http.StatusConflict)
			return
		}
		_, _ = w.Write([]byte(`{"intent_digest":"` + digest + `","state":"maybe"}`))
	})
	err := client.ProposeAddress(t.Context(), cryptoapp.PolicyServerAddress{TenantID: "t", MerchantID: "m", Network: "TRON-NILE", Address: "T1"})
	require.True(t, errors.Is(err, cryptoapp.ErrPolicyServerFrozen), "%v", err)
	_, err = client.SubmitIntent(t.Context(), "a.b.c")
	require.ErrorContains(t, err, "unknown state")
}

func TestClientDoesNotFollowRedirects(t *testing.T) {
	client := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://elsewhere.example/v1/intents", http.StatusTemporaryRedirect)
	})
	_, err := client.SubmitIntent(t.Context(), "a.b.c")
	require.ErrorContains(t, err, "HTTP 307")
}

func TestNewRequiresURLAndToken(t *testing.T) {
	_, err := New(Config{URL: "policy-server", TokenFile: "/nonexistent"})
	require.Error(t, err)
	empty := filepath.Join(t.TempDir(), "token")
	require.NoError(t, os.WriteFile(empty, []byte(" \n"), 0o600))
	_, err = New(Config{URL: "https://ps.example", TokenFile: empty})
	require.ErrorContains(t, err, "empty")
}

func TestClientRequestsARefundProof(t *testing.T) {
	refuse := false
	client := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/ps/v1/refund-proofs", r.URL.Path)
		if refuse {
			http.Error(w, "refund refused: the sender's own address needs no proof", http.StatusUnprocessableEntity)
			return
		}
		body, _ := io.ReadAll(r.Body)
		require.JSONEq(t, `{"tenant_id":"t","network":"TRON-NILE","address":"Tnew",
			"receipt":{"tx_hash":"abc","event_kind":"contract_log","event_index":3}}`, string(body))
		_, _ = w.Write([]byte(`{"url":"https://approve.example/refund/s3cret","sender":"Tsender","message":"m",
			"expires_at":"2026-12-18T12:00:00Z"}`))
	})
	request := cryptoapp.PolicyServerRefundProof{TenantID: "t", Network: "TRON-NILE", TxHash: "abc", EventKind: "contract_log", EventIndex: 3, Address: "Tnew"}
	link, err := client.RequestRefundProof(t.Context(), request)
	require.NoError(t, err)
	require.Equal(t, "https://approve.example/refund/s3cret", link.URL)
	require.Equal(t, "Tsender", link.Sender)

	refuse = true
	_, err = client.RequestRefundProof(t.Context(), request)
	var refused *cryptoapp.PolicyServerRefusedError
	require.True(t, errors.As(err, &refused), "%v", err)
	require.Equal(t, "refund refused: the sender's own address needs no proof", refused.Reason)
}
