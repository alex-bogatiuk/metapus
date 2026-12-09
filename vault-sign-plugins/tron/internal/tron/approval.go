package tron

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"
	"vault-plugin-secrets-tron/internal/json"
)

type ApprovalPrincipal string

const (
	ApprovalPrincipalAdmin ApprovalPrincipal = "admin"
	ApprovalPrincipalRisk  ApprovalPrincipal = "risk"
)

type RiskLevel string

type ApprovalPolicyBundle struct {
	SchemaVersion             string               `json:"schema_version"`
	PolicyVersion             string               `json:"policy_version"`
	TenantID                  string               `json:"tenant_id"`
	DefaultRequiredPrincipals []ApprovalPrincipal  `json:"default_required_principals"`
	Rules                     []ApprovalPolicyRule `json:"rules"`
	EffectiveFrom             time.Time            `json:"effective_from"`
	ExpiresAt                 time.Time            `json:"expires_at"`
}

type ApprovalPolicyRule struct {
	ID                 string              `json:"id"`
	Purpose            string              `json:"purpose,omitempty"`
	AmountMinorLTE     *RawAmount          `json:"amount_minor_lte,omitempty"`
	AmountMinorGTE     *RawAmount          `json:"amount_minor_gte,omitempty"`
	NetworkCode        string              `json:"network_code,omitempty"`
	TokenID            string              `json:"token_id,omitempty"`
	RiskLevelIn        []RiskLevel         `json:"risk_level_in,omitempty"`
	RequiredPrincipals []ApprovalPrincipal `json:"required_principals"`
	// MinAdminApprovers is how many different people must approve (level 3
	// = 2). The maximum over matched rules applies.
	MinAdminApprovers int `json:"min_admin_approvers,omitempty"`
}

type MoneyMovementIntent struct {
	SchemaVersion      string                    `json:"schema_version"`
	IntentID           string                    `json:"intent_id"`
	TenantID           string                    `json:"tenant_id"`
	Purpose            string                    `json:"purpose"`
	BasisType          string                    `json:"basis_type"`
	BasisID            string                    `json:"basis_id"`
	MerchantID         *string                   `json:"merchant_id,omitempty"`
	NetworkCode        string                    `json:"network_code"`
	TokenID            string                    `json:"token_id"`
	TokenStandard      string                    `json:"token_standard"`
	ContractAddress    string                    `json:"contract_address"`
	AmountMinorUnits   RawAmount                 `json:"amount_minor_units"`
	DestinationAddress string                    `json:"destination_address"`
	AddressID          string                    `json:"address_id"`
	SourceAddress      string                    `json:"source_address,omitempty"`
	SourceVaultKeyID   string                    `json:"source_vault_key_id,omitempty"`
	RiskClass          string                    `json:"risk_class,omitempty"`
	RiskAccepted       bool                      `json:"risk_accepted,omitzero"`
	SourceLines        []MoneyMovementSourceLine `json:"source_lines,omitempty"`
	PolicyVersion      string                    `json:"policy_version"`
	PolicyDigest       string                    `json:"policy_digest"`
	// Receipt is the incoming transfer a refund returns (P001 I5). The
	// policy server checks it on two RPCs before it decides; only refunds
	// carry it.
	Receipt   *MoneyMovementReceipt `json:"receipt,omitempty"`
	IssuedAt  time.Time             `json:"issued_at"`
	ExpiresAt time.Time             `json:"expires_at"`
}

// MoneyMovementReceipt names one transfer event of a transaction, as the
// application's ingestion numbers it.
type MoneyMovementReceipt struct {
	TxHash     string `json:"tx_hash"`
	EventKind  string `json:"event_kind"`
	EventIndex int64  `json:"event_index"`
}

// validReceipt requires the receipt on refunds and forbids it elsewhere.
func validReceipt(intent MoneyMovementIntent) error {
	if intent.Purpose != PurposeRefund {
		if intent.Receipt != nil {
			return fmt.Errorf("only a refund intent names a receipt")
		}
		return nil
	}
	r := intent.Receipt
	if r == nil || r.TxHash == "" || len(r.TxHash) > 130 || r.EventIndex < 0 || (r.EventKind != "native_value" && r.EventKind != "contract_log") {
		return fmt.Errorf("a refund intent must name the incoming transfer it returns")
	}
	return nil
}

type MoneyMovementSourceLine struct {
	LineID           string    `json:"line_id"`
	WalletID         string    `json:"wallet_id"`
	SourceAddress    string    `json:"source_address"`
	SourceVaultKeyID string    `json:"source_vault_key_id"`
	AmountMinorUnits RawAmount `json:"amount_minor_units"`
	RiskRevision     int64     `json:"risk_revision"`
	ScopeVersion     int64     `json:"scope_version"`
	EvidenceHash     string    `json:"evidence_hash"`
}

func (intent MoneyMovementIntent) authorizesSource(auth SigningAuthorization) bool {
	if intent.SchemaVersion == "money_movement_intent.v1" {
		return auth.BasisType != "CryptoAMLWithdrawalLine" && intent.RiskClass == "" && !intent.RiskAccepted && len(intent.SourceLines) == 0 && intent.BasisType == auth.BasisType && intent.BasisID == auth.BasisID && intent.AmountMinorUnits.Equal(auth.AmountMinorUnits)
	}
	if intent.SchemaVersion != "money_movement_intent.v2" || intent.Purpose != "withdrawal" || intent.BasisType != "WithdrawalRequest" || intent.BasisID == "" || auth.BasisType != "CryptoAMLWithdrawalLine" || auth.Attempt != 1 || auth.Generation != 1 || len(intent.SourceLines) == 0 || len(intent.SourceLines) > 1000 {
		return false
	}
	if intent.RiskClass != "low" && intent.RiskClass != "medium" && intent.RiskClass != "high" && intent.RiskClass != "unknown" {
		return false
	}
	if (intent.RiskClass == "high" || intent.RiskClass == "unknown") && !intent.RiskAccepted {
		return false
	}
	total := new(big.Int)
	ids, wallets := map[string]bool{}, map[string]bool{}
	matches := false
	for _, line := range intent.SourceLines {
		if line.LineID == "" || line.WalletID == "" || ids[line.LineID] || wallets[line.WalletID] || line.SourceAddress == "" || line.SourceVaultKeyID == "" || !line.AmountMinorUnits.IsPositive() || line.RiskRevision <= 0 || line.ScopeVersion <= 0 {
			return false
		}
		ids[line.LineID], wallets[line.WalletID] = true, true
		amount, err := line.AmountMinorUnits.BigInt()
		if err != nil {
			return false
		}
		total.Add(total, amount)
		if line.LineID == auth.BasisID && line.SourceAddress == auth.SourceAddress && line.SourceVaultKeyID == auth.VaultKeyID && line.AmountMinorUnits.Equal(auth.AmountMinorUnits) {
			matches = true
		}
	}
	expected, err := intent.AmountMinorUnits.BigInt()
	return err == nil && total.Cmp(expected) == 0 && matches
}

type RiskAssessment struct {
	SchemaVersion       string    `json:"schema_version"`
	TenantID            string    `json:"tenant_id"`
	IntentDigest        string    `json:"intent_digest"`
	RiskLevel           RiskLevel `json:"risk_level"`
	RiskScore           int       `json:"risk_score"`
	Signals             []string  `json:"signals"`
	DestinationAgeHours *int      `json:"destination_age_hours,omitempty"`
	AssessedAt          time.Time `json:"assessed_at"`
	ExpiresAt           time.Time `json:"expires_at"`
}

type ApprovalPolicyDecision struct {
	SchemaVersion      string              `json:"schema_version"`
	TenantID           string              `json:"tenant_id"`
	IntentDigest       string              `json:"intent_digest"`
	PolicyVersion      string              `json:"policy_version"`
	PolicyDigest       string              `json:"policy_digest"`
	MatchedRuleIDs     []string            `json:"matched_rule_ids"`
	RequiredPrincipals []ApprovalPrincipal `json:"required_principals"`
	DecidedAt          time.Time           `json:"decided_at"`
	ExpiresAt          time.Time           `json:"expires_at"`
}

type MoneyMovementApproval struct {
	SchemaVersion        string            `json:"schema_version"`
	ApprovalID           string            `json:"approval_id"`
	TenantID             string            `json:"tenant_id"`
	IntentDigest         string            `json:"intent_digest"`
	PrincipalType        ApprovalPrincipal `json:"principal_type"`
	PrincipalID          string            `json:"principal_id"`
	PolicyVersion        string            `json:"policy_version"`
	PolicyDecisionDigest string            `json:"policy_decision_digest"`
	RiskAssessmentDigest string            `json:"risk_assessment_digest,omitempty"`
	StepUpProofDigest    string            `json:"step_up_proof_digest,omitempty"`
	// ApproverID and Assertion carry the approver's passkey signature over
	// the approval (P001 I2, stage 2).
	ApproverID string             `json:"approver_id,omitempty"`
	Assertion  *WebAuthnAssertion `json:"assertion,omitempty"`
	ApprovedAt time.Time          `json:"approved_at"`
	ExpiresAt  time.Time          `json:"expires_at"`
}

type ApprovalBundleApproval struct {
	PrincipalType ApprovalPrincipal `json:"principal_type"`
	JWS           string            `json:"jws"`
}

type ApprovalBundle struct {
	PolicyBundleJWS   string                   `json:"policy_bundle_jws"`
	IntentJWS         string                   `json:"intent_jws"`
	RiskAssessmentJWS string                   `json:"risk_assessment_jws"`
	PolicyDecisionJWS string                   `json:"policy_decision_jws"`
	Approvals         []ApprovalBundleApproval `json:"approvals"`
}

// ApproverTrust makes the plugin check approvers' passkeys itself: every
// admin approval must carry an assertion of a registered, unrevoked
// approver, and level 3 needs different people (P001 I2, stage 2).
type ApproverTrust struct {
	Control ControlPolicy
	Revoked []string
}

type ApprovalPublicKeys struct {
	Approvers              *ApproverTrust
	PolicyPublicKey        ed25519.PublicKey
	IntentPublicKey        ed25519.PublicKey
	RiskPublicKey          ed25519.PublicKey
	DecisionPublicKey      ed25519.PublicKey
	AdminApprovalPublicKey ed25519.PublicKey
	RiskApprovalPublicKey  ed25519.PublicKey
}

func ValidateApprovalPublicKeys(keys ApprovalPublicKeys) error {
	publicKeys := []struct {
		name string
		key  ed25519.PublicKey
	}{
		{"policy", keys.PolicyPublicKey},
		{"intent", keys.IntentPublicKey},
		{"risk_assessment", keys.RiskPublicKey},
		{"policy_decision", keys.DecisionPublicKey},
		{"admin_approval", keys.AdminApprovalPublicKey},
		{"risk_approval", keys.RiskApprovalPublicKey},
	}
	seen := make(map[string]string, len(publicKeys))
	for _, item := range publicKeys {
		if len(item.key) != ed25519.PublicKeySize {
			return fmt.Errorf("%s public key must be %d bytes", item.name, ed25519.PublicKeySize)
		}
		fingerprint := string(item.key)
		if previous, ok := seen[fingerprint]; ok {
			return fmt.Errorf("%s public key duplicates %s public key", item.name, previous)
		}
		seen[fingerprint] = item.name
	}
	return nil
}

// PurposeRefund returns money received by the company to its sender (P001
// I5). It needs two approvers' passkeys and a platform source wallet.
const PurposeRefund = "treasury_receipt_refund"

// IsOutflow reports purposes that send money out of the company and need a
// full approval bundle.
func IsOutflow(purpose string) bool {
	return purpose == "withdrawal" || purpose == "treasury_withdrawal" || purpose == PurposeRefund
}

func ValidateApprovalBundle(bundle ApprovalBundle, keys ApprovalPublicKeys, auth SigningAuthorization, now time.Time) error {
	if !IsOutflow(auth.Purpose) {
		return nil
	}
	if auth.Purpose == PurposeRefund && keys.Approvers == nil {
		return fmt.Errorf("refunds need the approvers' passkeys verified by the plugin (stage 2)")
	}
	if auth.ApprovalBundleDigest == "" {
		return fmt.Errorf("authorization missing approval_bundle_digest")
	}
	bundleDigest, err := digestJSON(bundle)
	if err != nil {
		return fmt.Errorf("digest approval bundle: %w", err)
	}
	if bundleDigest != auth.ApprovalBundleDigest {
		return fmt.Errorf("approval bundle digest does not match authorization")
	}
	var policy ApprovalPolicyBundle
	policyPayload, err := verifyEdDSAJWS(bundle.PolicyBundleJWS, keys.PolicyPublicKey, &policy)
	if err != nil {
		return fmt.Errorf("verify approval policy: %w", err)
	}
	policyDigest := digestBytes(policyPayload)
	if policy.SchemaVersion != "approval_policy.v1" || policy.TenantID != auth.TenantID || policy.PolicyVersion == "" {
		return fmt.Errorf("approval policy does not match authorization tenant")
	}
	if policy.ExpiresAt.IsZero() || !now.Before(policy.ExpiresAt) {
		return fmt.Errorf("approval policy expired")
	}
	if policy.EffectiveFrom.IsZero() || now.Before(policy.EffectiveFrom) {
		return fmt.Errorf("approval policy is not yet effective")
	}

	var intent MoneyMovementIntent
	intentPayload, err := verifyEdDSAJWS(bundle.IntentJWS, keys.IntentPublicKey, &intent)
	if err != nil {
		return fmt.Errorf("verify money movement intent: %w", err)
	}
	intentDigest := digestBytes(intentPayload)
	if err := validateIntentAgainstAuthorization(intent, auth, policy, policyDigest, now); err != nil {
		return err
	}

	var risk RiskAssessment
	riskPayload, err := verifyEdDSAJWS(bundle.RiskAssessmentJWS, keys.RiskPublicKey, &risk)
	if err != nil {
		return fmt.Errorf("verify risk assessment: %w", err)
	}
	riskDigest := digestBytes(riskPayload)
	if intent.SchemaVersion == "money_movement_intent.v2" && (((intent.RiskClass == "high" || intent.RiskClass == "unknown") && risk.RiskLevel != "high") || (intent.RiskClass == "medium" && risk.RiskLevel == "low")) {
		return fmt.Errorf("approval risk understates selected asset class")
	}

	if risk.TenantID != auth.TenantID || risk.IntentDigest != intentDigest || risk.ExpiresAt.IsZero() || !now.Before(risk.ExpiresAt) {
		return fmt.Errorf("risk assessment does not match intent")
	}
	if err := checkLifetime("risk assessment", risk.AssessedAt, risk.ExpiresAt, now, MaxRiskAssessmentTTL); err != nil {
		return err
	}

	var decision ApprovalPolicyDecision
	decisionPayload, err := verifyEdDSAJWS(bundle.PolicyDecisionJWS, keys.DecisionPublicKey, &decision)
	if err != nil {
		return fmt.Errorf("verify approval policy decision: %w", err)
	}
	decisionDigest := digestBytes(decisionPayload)
	required, matched, minAdmins, err := requiredPrincipals(policy, intent, risk)
	if err != nil {
		return err
	}
	decisionRequired, err := normalizePrincipals(decision.RequiredPrincipals)
	if err != nil {
		return err
	}
	slices.Sort(matched)
	slices.Sort(decision.MatchedRuleIDs)
	if decision.TenantID != auth.TenantID || decision.IntentDigest != intentDigest ||
		decision.PolicyVersion != policy.PolicyVersion || decision.PolicyDigest != policyDigest ||
		decision.ExpiresAt.IsZero() || !now.Before(decision.ExpiresAt) ||
		!slices.Equal(required, decisionRequired) || !slices.Equal(matched, decision.MatchedRuleIDs) {
		return fmt.Errorf("policy decision does not match approval policy")
	}
	if err := checkLifetime("policy decision", decision.DecidedAt, decision.ExpiresAt, now, MaxPolicyDecisionTTL); err != nil {
		return err
	}

	seen := make(map[ApprovalPrincipal]bool, len(bundle.Approvals))
	var people []string // distinct admin approvers; "owner" for the owner's control key
	for _, item := range bundle.Approvals {
		var key ed25519.PublicKey
		switch item.PrincipalType {
		case ApprovalPrincipalAdmin:
			key = keys.AdminApprovalPublicKey
		case ApprovalPrincipalRisk:
			key = keys.RiskApprovalPublicKey
		default:
			return fmt.Errorf("unsupported approval principal: %s", item.PrincipalType)
		}
		var approval MoneyMovementApproval
		if _, err := verifyEdDSAJWS(item.JWS, key, &approval); err != nil {
			return fmt.Errorf("verify %s approval: %w", item.PrincipalType, err)
		}
		if approval.SchemaVersion != "money_movement_approval.v1" || approval.PrincipalType != item.PrincipalType ||
			approval.TenantID != auth.TenantID || approval.IntentDigest != intentDigest ||
			approval.PolicyVersion != policy.PolicyVersion || approval.PolicyDecisionDigest != decisionDigest ||
			approval.ExpiresAt.IsZero() || !now.Before(approval.ExpiresAt) {
			return fmt.Errorf("%s approval does not match policy decision", item.PrincipalType)
		}
		maxTTL := MaxRiskApprovalTTL
		if approval.PrincipalType == ApprovalPrincipalAdmin {
			maxTTL = MaxAdminApprovalTTL
		}
		if err := checkLifetime(string(item.PrincipalType)+" approval", approval.ApprovedAt, approval.ExpiresAt, now, maxTTL); err != nil {
			return err
		}
		if approval.PrincipalType == ApprovalPrincipalAdmin {
			person, err := verifyApprover(keys.Approvers, approval)
			if err != nil {
				return err
			}
			if slices.Contains(people, person) {
				return fmt.Errorf("two admin approvals from one person count once; a second person is required")
			}
			people = append(people, person)
		}
		if approval.PrincipalType == ApprovalPrincipalRisk && approval.RiskAssessmentDigest != riskDigest {
			return fmt.Errorf("risk approval risk_assessment_digest does not match risk assessment")
		}
		seen[approval.PrincipalType] = true
	}
	for _, principal := range required {
		if !seen[principal] {
			return fmt.Errorf("missing required %s approval", principal)
		}
	}
	if auth.Purpose == PurposeRefund {
		minAdmins = max(minAdmins, 2)
	}
	return checkApprovers(keys.Approvers, people, required, minAdmins)
}

// ApprovalChallenge is what an approver's passkey signs for a withdrawal.
func ApprovalChallenge(tenantID, intentDigest, decisionDigest string, approvedAt, expiresAt time.Time) []byte {
	sum := sha256.Sum256([]byte(strings.Join([]string{"metapus-approve-v1", tenantID, intentDigest, decisionDigest,
		approvedAt.UTC().Format(time.RFC3339), expiresAt.UTC().Format(time.RFC3339)}, "|")))
	return sum[:]
}

// verifyApprover returns the person behind an admin approval. Without
// approver trust (stage 1) that is the step-up principal; with it, the
// approval must carry a passkey assertion from the approve origin.
func verifyApprover(trust *ApproverTrust, approval MoneyMovementApproval) (string, error) {
	if trust == nil {
		if approval.StepUpProofDigest == "" {
			return "", fmt.Errorf("admin approval missing step_up_proof_digest")
		}
		return approval.PrincipalID, nil
	}
	if approval.Assertion == nil {
		return "", fmt.Errorf("admin approval needs the approver's passkey assertion")
	}
	if slices.Contains(trust.Revoked, approval.Assertion.CredentialID) {
		return "", fmt.Errorf("approver credential is revoked")
	}
	person, ok := trust.Control.OwnerOf(approval.Assertion.CredentialID)
	if !ok || person != approval.ApproverID {
		return "", fmt.Errorf("assertion credential does not belong to approver %q", approval.ApproverID)
	}
	credentials := trust.Control.ApproverCredentials(person)
	index := slices.IndexFunc(credentials, func(c PasskeyCredential) bool { return c.CredentialID == approval.Assertion.CredentialID })
	challenge := ApprovalChallenge(approval.TenantID, approval.IntentDigest, approval.PolicyDecisionDigest, approval.ApprovedAt, approval.ExpiresAt)
	if err := VerifyAssertion(*approval.Assertion, credentials[index], trust.Control.RPID, trust.Control.ApproveOrigin, challenge); err != nil {
		return "", fmt.Errorf("approver assertion: %w", err)
	}
	return person, nil
}

// checkApprovers enforces the number of different people. The owner's
// control key counts only as the second signature of level 3, and only
// while fewer than two approvers have an active passkey.
func checkApprovers(trust *ApproverTrust, people []string, required []ApprovalPrincipal, minAdmins int) error {
	need := minAdmins
	if need == 0 && slices.Contains(required, ApprovalPrincipalAdmin) {
		need = 1
	}
	if slices.Contains(people, OwnerApproverID) {
		if trust == nil || need < 2 {
			return fmt.Errorf("the owner's control key cannot approve below level 3")
		}
		active := 0
		for _, approver := range trust.Control.Approvers {
			if slices.ContainsFunc(approver.Credentials, func(c PasskeyCredential) bool { return !slices.Contains(trust.Revoked, c.CredentialID) }) {
				active++
			}
		}
		if active >= 2 {
			return fmt.Errorf("the owner's control key approves only while fewer than two approvers are active")
		}
	}
	if len(people) < need {
		return fmt.Errorf("needs %d different approvers, got %d", need, len(people))
	}
	return nil
}

// ValidateApprovalBundleAndGetIntentDigest validates the complete approval
// chain and returns the SHA-256 digest of the exact IntentJWS payload bytes.
func ValidateApprovalBundleAndGetIntentDigest(bundle ApprovalBundle, keys ApprovalPublicKeys, auth SigningAuthorization, now time.Time) (string, error) {
	if err := ValidateApprovalBundle(bundle, keys, auth, now); err != nil {
		return "", err
	}
	if !IsOutflow(auth.Purpose) {
		return "", nil
	}
	return IntentJWSPayloadDigest(bundle.IntentJWS)
}

// ApprovalBundleDigest returns the canonical digest bound into a signing
// authorization. It is safe to compare before temporal validation when
// looking up an already-consumed, immutable intent.
func ApprovalBundleDigest(bundle ApprovalBundle) (string, error) {
	return digestJSON(bundle)
}

// IntentJWSPayloadDigest hashes the exact decoded payload bytes rather than a
// re-marshalled JSON value.
func IntentJWSPayloadDigest(intentJWS string) (string, error) {
	parts := strings.Split(intentJWS, ".")
	if len(parts) != 3 {
		return "", fmt.Errorf("invalid money movement intent JWS")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", fmt.Errorf("decode money movement intent payload: %w", err)
	}
	return digestBytes(payload), nil
}

func validateIntentAgainstAuthorization(intent MoneyMovementIntent, auth SigningAuthorization, policy ApprovalPolicyBundle, policyDigest string, now time.Time) error {
	if !intent.authorizesSource(auth) ||
		intent.TenantID != auth.TenantID ||
		intent.Purpose != auth.Purpose ||
		intent.NetworkCode != auth.NetworkCode ||
		intent.TokenStandard != auth.AssetStandard ||
		intent.ContractAddress != auth.ContractAddress ||
		intent.DestinationAddress != auth.DestinationAddress ||
		intent.PolicyVersion != policy.PolicyVersion ||
		intent.PolicyDigest != policyDigest {
		return fmt.Errorf("money movement intent does not match authorization")
	}
	if auth.Purpose == "withdrawal" {
		if auth.MerchantID == nil || intent.MerchantID == nil || *auth.MerchantID != *intent.MerchantID {
			return fmt.Errorf("withdrawal intent merchant_id does not match authorization")
		}
	}
	if auth.Purpose == "treasury_withdrawal" || auth.Purpose == PurposeRefund {
		if intent.SourceAddress != auth.SourceAddress || intent.SourceVaultKeyID != auth.VaultKeyID {
			return fmt.Errorf("treasury intent source wallet does not match authorization")
		}
	}
	if err := validReceipt(intent); err != nil {
		return err
	}
	if intent.ExpiresAt.IsZero() || !now.Before(intent.ExpiresAt) {
		return fmt.Errorf("money movement intent expired")
	}
	return checkLifetime("money movement intent", intent.IssuedAt, intent.ExpiresAt, now, MaxIntentTTL)
}

func requiredPrincipals(policy ApprovalPolicyBundle, intent MoneyMovementIntent, risk RiskAssessment) ([]ApprovalPrincipal, []string, int, error) {
	var required []ApprovalPrincipal
	minAdmins := 0
	matched := make([]string, 0, len(policy.Rules))
	for _, rule := range policy.Rules {
		if !ruleMatches(rule, intent, risk) {
			continue
		}
		ruleRequired, err := normalizePrincipals(rule.RequiredPrincipals)
		if err != nil {
			return nil, nil, 0, err
		}
		required = unionPrincipals(required, ruleRequired)
		minAdmins = max(minAdmins, rule.MinAdminApprovers)
		matched = append(matched, rule.ID)
	}
	if len(matched) == 0 {
		var err error
		required, err = normalizePrincipals(policy.DefaultRequiredPrincipals)
		if err != nil {
			return nil, nil, 0, err
		}
	}
	return required, matched, minAdmins, nil
}

func ruleMatches(rule ApprovalPolicyRule, intent MoneyMovementIntent, risk RiskAssessment) bool {
	if rule.Purpose != "" && rule.Purpose != intent.Purpose {
		return false
	}
	if rule.NetworkCode != "" && rule.NetworkCode != intent.NetworkCode {
		return false
	}
	if rule.TokenID != "" && rule.TokenID != intent.TokenID {
		return false
	}
	if rule.AmountMinorLTE != nil && intent.AmountMinorUnits.Cmp(*rule.AmountMinorLTE) > 0 {
		return false
	}
	if rule.AmountMinorGTE != nil && intent.AmountMinorUnits.Cmp(*rule.AmountMinorGTE) < 0 {
		return false
	}
	if len(rule.RiskLevelIn) > 0 && !slices.Contains(rule.RiskLevelIn, risk.RiskLevel) {
		return false
	}
	return true
}

func normalizePrincipals(in []ApprovalPrincipal) ([]ApprovalPrincipal, error) {
	if len(in) == 0 {
		return nil, fmt.Errorf("required principals cannot be empty")
	}
	seen := map[ApprovalPrincipal]bool{}
	out := make([]ApprovalPrincipal, 0, len(in))
	for _, principal := range in {
		if principal != ApprovalPrincipalAdmin && principal != ApprovalPrincipalRisk {
			return nil, fmt.Errorf("unsupported principal: %s", principal)
		}
		if seen[principal] {
			continue
		}
		seen[principal] = true
		out = append(out, principal)
	}
	slices.Sort(out)
	return out, nil
}

func unionPrincipals(left, right []ApprovalPrincipal) []ApprovalPrincipal {
	seen := map[ApprovalPrincipal]bool{}
	out := make([]ApprovalPrincipal, 0, len(left)+len(right))
	for _, principal := range append(left, right...) {
		if seen[principal] {
			continue
		}
		seen[principal] = true
		out = append(out, principal)
	}
	slices.Sort(out)
	return out
}

func digestJSON(v any) (string, error) {
	payload, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return digestBytes(payload), nil
}

func digestBytes(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}
