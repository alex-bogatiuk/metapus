package cryptoapp

import (
	"time"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto"
)

// PolicyServerMode says how the application uses the policy server, which
// decides who approves a money movement outside the application (P001).
type PolicyServerMode string

const (
	// PolicyServerOff: the application signs every approval artifact itself.
	PolicyServerOff PolicyServerMode = "off"
	// PolicyServerShadow (stage 1): the application approves as before and
	// also sends every intent and withdrawal address to the policy server,
	// whose decisions are only compared and logged.
	PolicyServerShadow PolicyServerMode = "shadow"
	// PolicyServerEnforce (stage 2): the application signs only intents. The
	// risk assessment, the decision and every approval come from the policy
	// server; the plugins trust only its keys.
	PolicyServerEnforce PolicyServerMode = "enforce"
)

// ParsePolicyServerMode reads CRYPTO_POLICY_SERVER_MODE; empty is off.
func ParsePolicyServerMode(value string) (PolicyServerMode, error) {
	switch mode := PolicyServerMode(strings.TrimSpace(value)); mode {
	case "", PolicyServerOff:
		return PolicyServerOff, nil
	case PolicyServerShadow, PolicyServerEnforce:
		return mode, nil
	default:
		return "", fmt.Errorf("invalid policy server mode %q: use off, shadow or enforce", value)
	}
}

// States of an intent on the policy server.
const (
	PolicyServerApproved = "approved"
	PolicyServerPending  = "pending"
	PolicyServerRejected = "rejected"
)

// PolicyServerDecision is the policy server's answer about an intent. The
// signed artifacts are present only when the state is approved.
type PolicyServerDecision struct {
	IntentDigest      string
	State             string
	Tier              int
	Reasons           []string
	RiskAssessmentJWS string
	PolicyDecisionJWS string
	Approvals         []crypto.ApprovalBundleApproval
}

// PolicyServerAddress is a merchant withdrawal address the application
// reports; the owner confirms it on the policy server's own page.
type PolicyServerAddress struct {
	TenantID   string
	MerchantID string
	Network    string // the network code, e.g. TRON-NILE
	Address    string
}

// PolicyServerRefundProof asks the sender of a refunded transfer to sign
// for another refund address (P001 I5).
type PolicyServerRefundProof struct {
	TenantID   string
	Network    string
	TxHash     string
	EventKind  string
	EventIndex int64
	Address    string
}

// PolicyServerRefundProofLink is the policy server's page where the sender
// signs, with the message and the sender it read on its RPCs.
type PolicyServerRefundProofLink struct {
	URL       string
	Sender    string
	Message   string
	ExpiresAt time.Time
}

// PolicyServerRefusedError is the policy server's final refusal with its
// reason for the operator.
type PolicyServerRefusedError struct{ Reason string }

func (e *PolicyServerRefusedError) Error() string { return "policy server refused: " + e.Reason }

// ErrPolicyServerFrozen means the policy server froze adding addresses for
// the tenant or the merchant; two approvers lift it there.
var ErrPolicyServerFrozen = errors.New("policy server froze adding withdrawal addresses")

// PolicyServer is the outbound port to the policy server.
type PolicyServer interface {
	SubmitIntent(ctx context.Context, intentJWS string) (PolicyServerDecision, error)
	IntentDecision(ctx context.Context, intentDigest string) (PolicyServerDecision, error)
	ProposeAddress(ctx context.Context, address PolicyServerAddress) error
	RequestRefundProof(ctx context.Context, proof PolicyServerRefundProof) (PolicyServerRefundProofLink, error)
}

// PolicyServerLink is the mode with the client it needs; the zero value is
// off.
type PolicyServerLink struct {
	Mode   PolicyServerMode
	Server PolicyServer
}

// Validate refuses a mode without a client.
func (l PolicyServerLink) Validate() error {
	if l.Mode != "" && l.Mode != PolicyServerOff && l.Server == nil {
		return fmt.Errorf("policy server mode %s needs CRYPTO_POLICY_SERVER_URL and CRYPTO_POLICY_SERVER_TOKEN_FILE", l.Mode)
	}
	return nil
}

func (l PolicyServerLink) enforced() bool { return l.Mode == PolicyServerEnforce && l.Server != nil }

// Active reports whether the application talks to the policy server.
func (l PolicyServerLink) Active() bool {
	return (l.Mode == PolicyServerShadow || l.Mode == PolicyServerEnforce) && l.Server != nil
}

// PolicyServerIntentTTL is the intent lifetime at stage 2: people approve
// within it (P001, «Кто что подписывает»).
const PolicyServerIntentTTL = crypto.MaxPolicyServerIntentTTL
