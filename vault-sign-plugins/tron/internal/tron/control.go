package tron

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Control actions of the plugin control plane (P001 I6, I8).
const (
	ControlActionOverride      = "override"
	ControlActionUnpause       = "reconcile-and-unpause"
	ControlActionCancelPending = "cancel-pending-policy"
	ControlActionSwitchStandby = "switch-ps-standby"
)

// Control assertions may be signed at most this long before Vault checks
// them and may live at most MaxControlTTL.
const (
	MaxControlAge = 5 * time.Minute
	MaxControlTTL = 15 * time.Minute
)

// ControlApprover is a person allowed to approve: one approver_id with its
// passkeys (a primary and a spare phone).
type ControlApprover struct {
	ApproverID  string              `json:"approver_id"`
	Credentials []PasskeyCredential `json:"credentials"`
}

// ControlPolicy is the part of the policy bundle that governs the control
// plane and approver passkeys.
type ControlPolicy struct {
	RPID             string              `json:"rp_id"`
	ControlOrigin    string              `json:"control_origin"`
	ApproveOrigin    string              `json:"approve_origin"`
	Approvers        []ControlApprover   `json:"approvers"`
	OwnerControlKeys []PasskeyCredential `json:"owner_control_keys"`
	// OwnerMayUnpauseAlone is the stage-1 mode: before approvers exist the
	// owner's passkey alone reconciles and unpauses. The stage-2 bundle
	// turns it off.
	OwnerMayUnpauseAlone bool `json:"owner_may_unpause_alone"`
	// RequireApproverAssertion is the stage-2 switch: every admin approval
	// must carry an approver's passkey assertion the plugin verifies.
	RequireApproverAssertion bool `json:"require_approver_assertion"`
	// StandbyKeys are the emergency policy-server keys. Switching to them is
	// irreversible and allowed once per bundle revision.
	StandbyKeys *StandbyKeys `json:"standby_keys,omitempty"`
}

// StandbyKeys replace the four policy-server approval keys.
type StandbyKeys struct {
	RiskAssessmentPublicKey string `json:"risk_assessment_public_key"`
	PolicyDecisionPublicKey string `json:"policy_decision_public_key"`
	AdminApprovalPublicKey  string `json:"admin_approval_public_key"`
	RiskApprovalPublicKey   string `json:"risk_approval_public_key"`
}

// Enabled reports whether the bundle configures the control plane. Without
// it the plugin keeps the pre-P001 behaviour: it starts armed.
func (c ControlPolicy) Enabled() bool { return len(c.OwnerControlKeys) > 0 }

func (c ControlPolicy) validate() error {
	if !c.Enabled() {
		if len(c.Approvers) > 0 || c.RPID != "" {
			return fmt.Errorf("approvers need owner control keys and an RP ID")
		}
		return nil
	}
	if c.RPID == "" || strings.Contains(c.RPID, "/") || !strings.HasPrefix(c.ControlOrigin, "https://") || !strings.HasPrefix(c.ApproveOrigin, "https://") || c.ControlOrigin == c.ApproveOrigin {
		return fmt.Errorf("RP ID and distinct https control and approve origins are required")
	}
	seen := map[string]bool{}
	approvers := map[string]bool{}
	for _, approver := range c.Approvers {
		if approver.ApproverID == "" || approver.ApproverID == OwnerApproverID || approvers[approver.ApproverID] || len(approver.Credentials) == 0 {
			return fmt.Errorf("invalid or duplicate approver %q", approver.ApproverID)
		}
		approvers[approver.ApproverID] = true
		for _, credential := range approver.Credentials {
			if err := ValidatePasskeyCredential(credential); err != nil || seen[credential.CredentialID] {
				return fmt.Errorf("invalid or duplicate credential of approver %s", approver.ApproverID)
			}
			seen[credential.CredentialID] = true
		}
	}
	for _, credential := range c.OwnerControlKeys {
		if err := ValidatePasskeyCredential(credential); err != nil || seen[credential.CredentialID] {
			return fmt.Errorf("invalid or duplicate owner control key")
		}
		seen[credential.CredentialID] = true
	}
	if c.RequireApproverAssertion && len(c.Approvers) == 0 {
		return fmt.Errorf("approver assertions need registered approvers")
	}
	if c.StandbyKeys != nil {
		keys := []string{c.StandbyKeys.RiskAssessmentPublicKey, c.StandbyKeys.PolicyDecisionPublicKey, c.StandbyKeys.AdminApprovalPublicKey, c.StandbyKeys.RiskApprovalPublicKey}
		for _, key := range keys {
			if _, err := ParseEd25519PublicKey(key); err != nil {
				return fmt.Errorf("invalid standby key: %w", err)
			}
		}
	}
	return nil
}

// OwnerApproverID is the principal of the owner's control key.
const OwnerApproverID = "owner"

// ControlRequest is what a control call carries next to its action
// parameters: the time window the people signed and their assertions.
type ControlRequest struct {
	IssuedAt   time.Time           `json:"issued_at"`
	ExpiresAt  time.Time           `json:"expires_at"`
	Assertions []WebAuthnAssertion `json:"assertions"`
}

// ControlChallenge is the exact byte string people sign for a control call:
// SHA-256 over the plugin, tenant, the current control epoch and nonce, the
// action, the digest of its parameters and the time window. A new nonce
// after every verified call and the epoch in Raft make every assertion
// single-use, also after a snapshot rollback.
func ControlChallenge(plugin, tenantID string, epoch int64, nonce, action, paramsDigest string, issuedAt, expiresAt time.Time) []byte {
	parts := []string{"metapus-control-v1", plugin, tenantID, strconv.FormatInt(epoch, 10), nonce, action, paramsDigest,
		issuedAt.UTC().Format(time.RFC3339), expiresAt.UTC().Format(time.RFC3339)}
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return sum[:]
}

// CheckControlWindow bounds when a control assertion is accepted.
func CheckControlWindow(request ControlRequest, now time.Time) error {
	if request.IssuedAt.IsZero() || request.ExpiresAt.IsZero() {
		return fmt.Errorf("control request needs issued_at and expires_at")
	}
	if request.IssuedAt.After(now.Add(ArtifactClockSkew)) || now.Sub(request.IssuedAt) > MaxControlAge {
		return fmt.Errorf("control request must be signed within the last %s", MaxControlAge)
	}
	if !now.Before(request.ExpiresAt) || request.ExpiresAt.Sub(request.IssuedAt) > MaxControlTTL {
		return fmt.Errorf("control request is expired or lives longer than %s", MaxControlTTL)
	}
	return nil
}

// Signer is one verified signature on a control call.
type Signer struct {
	ApproverID   string
	CredentialID string
}

// VerifyControlAssertions checks every assertion against the challenge and
// returns the distinct principals that signed: approver IDs and, for the
// owner's key, OwnerApproverID. Revoked credentials and unknown keys fail.
func VerifyControlAssertions(policy ControlPolicy, revoked []string, origin string, challenge []byte, assertions []WebAuthnAssertion) ([]Signer, error) {
	var signers []Signer
	for _, assertion := range assertions {
		if slices.Contains(revoked, assertion.CredentialID) {
			return nil, fmt.Errorf("credential is revoked")
		}
		approverID, credential, ok := policy.credential(assertion.CredentialID)
		if !ok {
			return nil, fmt.Errorf("unknown credential")
		}
		if err := VerifyAssertion(assertion, credential, policy.RPID, origin, challenge); err != nil {
			return nil, err
		}
		if slices.ContainsFunc(signers, func(s Signer) bool { return s.ApproverID == approverID }) {
			return nil, fmt.Errorf("two assertions from one principal count once; a second person is required")
		}
		signers = append(signers, Signer{ApproverID: approverID, CredentialID: assertion.CredentialID})
	}
	if len(signers) == 0 {
		return nil, fmt.Errorf("at least one assertion is required")
	}
	return signers, nil
}

func (c ControlPolicy) credential(id string) (string, PasskeyCredential, bool) {
	for _, approver := range c.Approvers {
		for _, credential := range approver.Credentials {
			if credential.CredentialID == id {
				return approver.ApproverID, credential, true
			}
		}
	}
	for _, credential := range c.OwnerControlKeys {
		if credential.CredentialID == id {
			return OwnerApproverID, credential, true
		}
	}
	return "", PasskeyCredential{}, false
}

// ApproverCredentials returns the credentials of one approver.
func (c ControlPolicy) ApproverCredentials(approverID string) []PasskeyCredential {
	for _, approver := range c.Approvers {
		if approver.ApproverID == approverID {
			return approver.Credentials
		}
	}
	if approverID == OwnerApproverID {
		return c.OwnerControlKeys
	}
	return nil
}

// OwnerOf returns the principal a credential belongs to.
func (c ControlPolicy) OwnerOf(credentialID string) (string, bool) {
	id, _, ok := c.credential(credentialID)
	return id, ok
}

// Origin returns the configured origin for "control" (the static control
// page in D_owner) or "approve" (the policy server's approval page).
func (c ControlPolicy) Origin(kind string) string {
	switch kind {
	case "control":
		return c.ControlOrigin
	case "approve":
		return c.ApproveOrigin
	default:
		return ""
	}
}
