// Package policyserver is the application's client of the P001 policy
// server: it submits signed intents, reads decisions back and reports
// merchant withdrawal addresses. It holds only the application's token; the
// policy server signs with keys the application never has.
package policyserver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/application/cryptoapp"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
)

const (
	requestTimeout   = 10 * time.Second
	maxResponseBytes = 1 << 20
)

var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Config reads the policy server's address and the application's token.
type Config struct {
	URL       string
	TokenFile string
	// Client is for tests; the default has a timeout and no redirects.
	Client *http.Client
}

// Client implements cryptoapp.PolicyServer over HTTPS.
type Client struct {
	base   *url.URL
	token  string
	client *http.Client
}

// New checks the address and reads the token file once.
func New(cfg Config) (*Client, error) {
	base, err := url.Parse(strings.TrimSpace(cfg.URL))
	if err != nil || base.Host == "" || (base.Scheme != "https" && base.Scheme != "http") {
		return nil, fmt.Errorf("CRYPTO_POLICY_SERVER_URL must be an absolute http(s) URL")
	}
	raw, err := os.ReadFile(strings.TrimSpace(cfg.TokenFile))
	if err != nil {
		return nil, fmt.Errorf("read CRYPTO_POLICY_SERVER_TOKEN_FILE: %w", err)
	}
	token := strings.TrimSpace(string(raw))
	if token == "" {
		return nil, fmt.Errorf("CRYPTO_POLICY_SERVER_TOKEN_FILE is empty")
	}
	client := cfg.Client
	if client == nil {
		client = &http.Client{Timeout: requestTimeout, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}}
	}
	return &Client{base: base, token: token, client: client}, nil
}

type decisionBody struct {
	IntentDigest      string                          `json:"intent_digest"`
	State             string                          `json:"state"`
	Tier              int                             `json:"tier"`
	Reasons           []string                        `json:"reasons"`
	RiskAssessmentJWS string                          `json:"risk_assessment_jws"`
	PolicyDecisionJWS string                          `json:"policy_decision_jws"`
	Approvals         []crypto.ApprovalBundleApproval `json:"approvals"`
}

func (b decisionBody) decision() (cryptoapp.PolicyServerDecision, error) {
	switch b.State {
	case cryptoapp.PolicyServerApproved, cryptoapp.PolicyServerPending, cryptoapp.PolicyServerRejected:
	default:
		return cryptoapp.PolicyServerDecision{}, fmt.Errorf("policy server returned unknown state %q", b.State)
	}
	return cryptoapp.PolicyServerDecision{IntentDigest: b.IntentDigest, State: b.State, Tier: b.Tier, Reasons: b.Reasons,
		RiskAssessmentJWS: b.RiskAssessmentJWS, PolicyDecisionJWS: b.PolicyDecisionJWS, Approvals: b.Approvals}, nil
}

// SubmitIntent sends an intent the API signed. Submitting it again returns
// the recorded answer.
func (c *Client) SubmitIntent(ctx context.Context, intentJWS string) (cryptoapp.PolicyServerDecision, error) {
	var body decisionBody
	if err := c.do(ctx, http.MethodPost, "/v1/intents", map[string]string{"intent_jws": intentJWS}, &body); err != nil {
		return cryptoapp.PolicyServerDecision{}, err
	}
	return body.decision()
}

// IntentDecision reads the state of a submitted intent.
func (c *Client) IntentDecision(ctx context.Context, intentDigest string) (cryptoapp.PolicyServerDecision, error) {
	if !digestPattern.MatchString(intentDigest) {
		return cryptoapp.PolicyServerDecision{}, fmt.Errorf("invalid intent digest")
	}
	var body decisionBody
	if err := c.do(ctx, http.MethodGet, "/v1/intents/"+intentDigest, nil, &body); err != nil {
		return cryptoapp.PolicyServerDecision{}, err
	}
	return body.decision()
}

// ProposeAddress reports a merchant withdrawal address; a known one is
// accepted again without effect.
func (c *Client) ProposeAddress(ctx context.Context, address cryptoapp.PolicyServerAddress) error {
	request := map[string]string{"tenant_id": address.TenantID, "merchant_id": address.MerchantID,
		"network": address.Network, "address": address.Address}
	err := c.do(ctx, http.MethodPost, "/v1/addresses", request, nil)
	var status *statusError
	if errors.As(err, &status) && status.code == http.StatusConflict {
		return cryptoapp.ErrPolicyServerFrozen
	}
	return err
}

type statusError struct {
	code int
	path string
}

func (e *statusError) Error() string {
	return fmt.Sprintf("policy server %s: HTTP %d", e.path, e.code)
}

func (c *Client) do(ctx context.Context, method, path string, requestBody, target any) error {
	var reader io.Reader
	if requestBody != nil {
		raw, err := json.Marshal(requestBody)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.base.JoinPath(path).String(), reader)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	if requestBody != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.client.Do(request)
	if err != nil {
		return fmt.Errorf("policy server %s: %w", path, err)
	}
	defer func() { _ = response.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("policy server %s: %w", path, err)
	}
	if len(raw) > maxResponseBytes {
		return fmt.Errorf("policy server %s: response too large", path)
	}
	if response.StatusCode != http.StatusOK {
		return &statusError{code: response.StatusCode, path: path}
	}
	if target == nil {
		return nil
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("policy server %s: decode response: %w", path, err)
	}
	return nil
}

var _ cryptoapp.PolicyServer = (*Client)(nil)
