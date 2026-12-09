package cryptoapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/tenant"
)

// MoneyMovementApprovalRepository is the persistence port for immutable
// movement intents and signed approvals.
type MoneyMovementApprovalRepository interface {
	SaveArtifacts(context.Context, string, id.ID, crypto.MoneyMovementApprovalArtifacts) error
	SaveApproval(context.Context, string, id.ID, string, crypto.MoneyMovementApproval, string) error
	LoadBundle(context.Context, string, id.ID) (crypto.ApprovalBundle, bool, error)
	CompletePolicyServerArtifacts(context.Context, string, id.ID, crypto.MoneyMovementApprovalArtifacts) error
}

// FreshStepUpChecker is the application boundary for object-bound step-up.
type FreshStepUpChecker interface {
	HasFreshStepUp(context.Context, id.ID, id.ID, string, string, time.Time) (bool, error)
}

type PreparedMoneyMovementApproval struct {
	Intent       crypto.MoneyMovementIntent
	IntentDigest string
	Signed       crypto.MoneyMovementSignedApproval
	// PolicyServer holds the artifacts the policy server issued once its
	// approvers approved (stage 2); Signed is empty then.
	PolicyServer *crypto.MoneyMovementApprovalArtifacts
}

// MoneyMovementApprovalService centralizes immutable-intent verification and
// maker-checker proof construction. HTTP handlers never sign or persist
// financial authorization artifacts directly.
type MoneyMovementApprovalService struct {
	repo    MoneyMovementApprovalRepository
	signers crypto.MoneyMovementApprovalSignerProvider
	stepUp  FreshStepUpChecker
	policy  PolicyServerLink
	now     func() time.Time
}

func NewMoneyMovementApprovalService(
	repo MoneyMovementApprovalRepository,
	signers crypto.MoneyMovementApprovalSignerProvider,
	stepUp FreshStepUpChecker,
	policy PolicyServerLink,
) *MoneyMovementApprovalService {
	if repo == nil || signers == nil {
		panic("cryptoapp.NewMoneyMovementApprovalService: repository and signer provider are required")
	}
	if err := policy.Validate(); err != nil {
		panic("cryptoapp.NewMoneyMovementApprovalService: " + err.Error())
	}
	return &MoneyMovementApprovalService{repo: repo, signers: signers, stepUp: stepUp, policy: policy, now: time.Now}
}

// PrepareSigning builds what the signing job stores for a frozen intent.
// Without the policy server enforced the application signs every artifact
// (BuildArtifacts). At stage 2 it signs only the intent and submits it: an
// automatic approval comes back signed and verified against the keys the
// plugins trust; a movement for people is stored as a waiting intent.
func (s *MoneyMovementApprovalService) PrepareSigning(ctx context.Context, intent crypto.MoneyMovementIntent) (crypto.MoneyMovementApprovalArtifacts, error) {
	if !s.policy.enforced() {
		return s.BuildArtifacts(ctx, intent)
	}
	tenantID, err := requiredTenantID(ctx)
	if err != nil {
		return crypto.MoneyMovementApprovalArtifacts{}, err
	}
	intent.TenantID = tenantID
	signer, err := s.signers.SignerForTenant(tenantID)
	if err != nil {
		return crypto.MoneyMovementApprovalArtifacts{}, apperror.NewInternal(fmt.Errorf("resolve money movement signer: %w", err))
	}
	signed, err := signer.SignIntent(ctx, intent, PolicyServerIntentTTL)
	if err != nil {
		return crypto.MoneyMovementApprovalArtifacts{}, err
	}
	decision, err := s.policy.Server.SubmitIntent(ctx, signed.JWS)
	if err != nil {
		return crypto.MoneyMovementApprovalArtifacts{}, fmt.Errorf("submit intent to the policy server: %w", err)
	}
	if decision.IntentDigest != signed.Digest {
		return crypto.MoneyMovementApprovalArtifacts{}, fmt.Errorf("policy server answered for another intent")
	}
	switch decision.State {
	case PolicyServerApproved:
		return s.verifiedPolicyServerArtifacts(tenantID, signed.PolicyJWS, signed.JWS, decision)
	case PolicyServerPending:
		return crypto.PendingApprovalArtifacts(signed), nil
	default:
		return crypto.MoneyMovementApprovalArtifacts{}, fmt.Errorf("policy server refused the money movement (level %d): %s", decision.Tier, strings.Join(decision.Reasons, "; "))
	}
}

func (s *MoneyMovementApprovalService) verifiedPolicyServerArtifacts(tenantID, policyJWS, intentJWS string, decision PolicyServerDecision) (crypto.MoneyMovementApprovalArtifacts, error) {
	keys, err := s.signers.PublicKeysForTenant(tenantID)
	if err != nil {
		return crypto.MoneyMovementApprovalArtifacts{}, fmt.Errorf("resolve money movement verifier: %w", err)
	}
	bundle := crypto.ApprovalBundle{PolicyBundleJWS: policyJWS, IntentJWS: intentJWS,
		RiskAssessmentJWS: decision.RiskAssessmentJWS, PolicyDecisionJWS: decision.PolicyDecisionJWS, Approvals: decision.Approvals}
	artifacts, err := crypto.VerifiedApprovalArtifacts(bundle, keys, s.now().UTC())
	if err != nil {
		return crypto.MoneyMovementApprovalArtifacts{}, fmt.Errorf("verify policy server artifacts: %w", err)
	}
	return artifacts, nil
}

// ObserveInShadow submits an intent the application approved itself to the
// policy server, which only records its own decision (stage 1). The caller
// compares and logs; a policy server failure never stops a withdrawal.
func (s *MoneyMovementApprovalService) ObserveInShadow(ctx context.Context, artifacts crypto.MoneyMovementApprovalArtifacts) (PolicyServerDecision, bool, error) {
	if s.policy.Mode != PolicyServerShadow || s.policy.Server == nil {
		return PolicyServerDecision{}, false, nil
	}
	decision, err := s.policy.Server.SubmitIntent(ctx, artifacts.Bundle.IntentJWS)
	if err != nil {
		return PolicyServerDecision{}, false, err
	}
	return decision, true, nil
}

func (s *MoneyMovementApprovalService) BuildArtifacts(ctx context.Context, intent crypto.MoneyMovementIntent) (crypto.MoneyMovementApprovalArtifacts, error) {
	tenantID, err := requiredTenantID(ctx)
	if err != nil {
		return crypto.MoneyMovementApprovalArtifacts{}, err
	}
	intent.TenantID = tenantID
	signer, err := s.signers.SignerForTenant(tenantID)
	if err != nil {
		return crypto.MoneyMovementApprovalArtifacts{}, apperror.NewInternal(fmt.Errorf("resolve money movement signer: %w", err))
	}
	return signer.BuildArtifacts(ctx, intent, nil, "")
}

func (s *MoneyMovementApprovalService) SaveArtifacts(ctx context.Context, artifacts crypto.MoneyMovementApprovalArtifacts) error {
	return s.repo.SaveArtifacts(ctx, artifacts.Intent.BasisType, artifacts.Intent.BasisID, artifacts)
}

func (s *MoneyMovementApprovalService) RequiresAdmin(artifacts crypto.MoneyMovementApprovalArtifacts) bool {
	return slices.Contains(artifacts.RequiredPrincipals, crypto.ApprovalPrincipalAdmin)
}

func (s *MoneyMovementApprovalService) PrepareAdminApproval(
	ctx context.Context,
	basisType string,
	basisID id.ID,
	current crypto.MoneyMovementIntent,
	actorID id.ID,
) (PreparedMoneyMovementApproval, error) {
	intent, bundle, digest, err := s.loadAndVerify(ctx, basisType, basisID)
	if err != nil || !MoneyMovementIntentMatches(intent, current) {
		if err == nil {
			err = fmt.Errorf("stored money movement intent does not match current financial command")
		}
		return PreparedMoneyMovementApproval{}, err
	}
	actionCode := MoneyMovementApprovalActionCode(digest)
	stepUpActorID, sessionID, tenantID, err := s.RequireStepUp(ctx, actionCode)
	if err != nil {
		return PreparedMoneyMovementApproval{}, err
	}
	if stepUpActorID != actorID {
		return PreparedMoneyMovementApproval{}, apperror.NewForbidden("approval actor does not match the authenticated step-up principal")
	}
	if s.policy.enforced() {
		// Stage 2: the operator's approval records the business decision;
		// the signatures come from the policy server's approvers.
		artifacts, err := s.policyServerApprovals(ctx, tenantID, bundle, digest)
		if err != nil {
			return PreparedMoneyMovementApproval{}, err
		}
		return PreparedMoneyMovementApproval{Intent: intent, IntentDigest: digest, PolicyServer: &artifacts}, nil
	}
	signer, err := s.signers.SignerForTenant(tenantID)
	if err != nil {
		return PreparedMoneyMovementApproval{}, apperror.NewInternal(fmt.Errorf("resolve money movement signer: %w", err))
	}
	proofDigest := stepUpProofDigest(tenantID, actorID.String(), sessionID.String(), actionCode)
	signed, err := signer.BuildAdminApprovalForBundle(ctx, bundle, actorID, proofDigest)
	if err != nil {
		return PreparedMoneyMovementApproval{}, apperror.NewInternal(err)
	}
	return PreparedMoneyMovementApproval{Intent: intent, IntentDigest: digest, Signed: signed}, nil
}

// VerifyLockedIntent must be called again after the business row is locked.
func (s *MoneyMovementApprovalService) VerifyLockedIntent(
	ctx context.Context,
	basisType string,
	basisID id.ID,
	current crypto.MoneyMovementIntent,
	expectedDigest string,
) error {
	intent, _, digest, err := s.loadAndVerify(ctx, basisType, basisID)
	if err != nil {
		return err
	}
	if digest != expectedDigest || !MoneyMovementIntentMatches(intent, current) {
		return fmt.Errorf("stored money movement intent does not match locked financial command")
	}
	return nil
}

func (s *MoneyMovementApprovalService) SavePreparedApproval(ctx context.Context, basisType string, basisID id.ID, prepared PreparedMoneyMovementApproval) error {
	if prepared.PolicyServer != nil {
		return s.repo.CompletePolicyServerArtifacts(ctx, basisType, basisID, *prepared.PolicyServer)
	}
	return s.repo.SaveApproval(ctx, basisType, basisID, prepared.Intent.PolicyDigest, prepared.Signed.Approval, prepared.Signed.Bundle.JWS)
}

// policyServerApprovals reads the policy server's answer for a waiting
// intent. Until its approvers approve, the operator cannot approve here.
func (s *MoneyMovementApprovalService) policyServerApprovals(ctx context.Context, tenantID string, bundle crypto.ApprovalBundle, digest string) (crypto.MoneyMovementApprovalArtifacts, error) {
	if bundle.RiskAssessmentJWS != "" || bundle.PolicyDecisionJWS != "" {
		return crypto.MoneyMovementApprovalArtifacts{}, apperror.NewConflict("money movement already has a complete approval bundle")
	}
	decision, err := s.policy.Server.IntentDecision(ctx, digest)
	if err != nil {
		return crypto.MoneyMovementApprovalArtifacts{}, apperror.NewInternal(fmt.Errorf("read policy server decision: %w", err))
	}
	switch decision.State {
	case PolicyServerApproved:
	case PolicyServerRejected:
		return crypto.MoneyMovementApprovalArtifacts{}, apperror.NewConflict("the policy server refused this money movement; reject it").
			WithDetail("tier", decision.Tier)
	default:
		return crypto.MoneyMovementApprovalArtifacts{}, apperror.NewConflict("the policy server's approvers have not approved this money movement yet").
			WithDetail("tier", decision.Tier)
	}
	if decision.IntentDigest != digest {
		return crypto.MoneyMovementApprovalArtifacts{}, apperror.NewInternal(fmt.Errorf("policy server answered for another intent"))
	}
	artifacts, err := s.verifiedPolicyServerArtifacts(tenantID, bundle.PolicyBundleJWS, bundle.IntentJWS, decision)
	if err != nil {
		return crypto.MoneyMovementApprovalArtifacts{}, apperror.NewInternal(err)
	}
	return artifacts, nil
}

func (s *MoneyMovementApprovalService) RequireStepUp(ctx context.Context, actionCode string) (id.ID, id.ID, string, error) {
	return requireFreshStepUp(ctx, s.stepUp, actionCode, s.now().UTC())
}

func requireFreshStepUp(ctx context.Context, checker FreshStepUpChecker, actionCode string, now time.Time) (id.ID, id.ID, string, error) {
	if checker == nil {
		return id.Nil(), id.Nil(), "", apperror.NewInternal(fmt.Errorf("step-up checker is not configured"))
	}
	user := appctx.GetUser(ctx)
	if user == nil || user.UserID == "" {
		return id.Nil(), id.Nil(), "", apperror.NewUnauthorized("user context is required")
	}
	userID, err := id.Parse(user.UserID)
	if err != nil || id.IsNil(userID) {
		return id.Nil(), id.Nil(), "", apperror.NewUnauthorized("invalid user identity").WithCause(err)
	}
	sessionID, err := id.Parse(user.SessionID)
	if err != nil || id.IsNil(sessionID) {
		return id.Nil(), id.Nil(), "", apperror.NewUnauthorized("invalid session")
	}
	tenantID, err := requiredTenantID(ctx)
	if err != nil {
		return id.Nil(), id.Nil(), "", err
	}
	ok, err := checker.HasFreshStepUp(ctx, sessionID, userID, tenantID, actionCode, now)
	if err != nil {
		return id.Nil(), id.Nil(), "", apperror.NewInternal(err)
	}
	if !ok {
		return id.Nil(), id.Nil(), "", apperror.NewStepUpRequired(actionCode)
	}
	return userID, sessionID, tenantID, nil
}

func (s *MoneyMovementApprovalService) loadAndVerify(ctx context.Context, basisType string, basisID id.ID) (crypto.MoneyMovementIntent, crypto.ApprovalBundle, string, error) {
	var intent crypto.MoneyMovementIntent
	bundle, ok, err := s.repo.LoadBundle(ctx, basisType, basisID)
	if err != nil {
		return intent, bundle, "", err
	}
	if !ok {
		// The intent is signed asynchronously after creation (pending_signature).
		// Approving before that is a retryable state conflict, not a server error.
		return intent, bundle, "", apperror.NewConflict("money movement is not ready for approval: its intent is still being signed").
			WithDetail("basisType", basisType).WithDetail("basisId", basisID.String())
	}
	tenantID, err := requiredTenantID(ctx)
	if err != nil {
		return intent, bundle, "", err
	}
	keys, err := s.signers.PublicKeysForTenant(tenantID)
	if err != nil {
		return intent, bundle, "", fmt.Errorf("resolve money movement verifier: %w", err)
	}
	if _, err := crypto.VerifyEdDSAJWS(bundle.IntentJWS, keys.IntentPublicKey, &intent); err != nil {
		return intent, bundle, "", fmt.Errorf("verify stored money movement intent: %w", err)
	}
	if intent.TenantID != tenantID {
		return intent, bundle, "", fmt.Errorf("stored money movement intent tenant mismatch")
	}
	digest, err := crypto.JWSPayloadDigest(bundle.IntentJWS)
	return intent, bundle, digest, err
}

func requiredTenantID(ctx context.Context) (string, error) {
	tenantID := tenant.GetTenantID(ctx)
	if tenantID == "" {
		tenantID = appctx.GetTenantID(ctx)
	}
	if tenantID == "" {
		return "", apperror.NewValidation("tenant context is required for money movement approval")
	}
	return tenantID, nil
}

// MoneyMovementIntentMatches reports whether the frozen intent still
// describes the current document: the same money, destination and source,
// and for money_movement_intent.v2 the same risk class, explicit risk
// acceptance and exact source lines.
func MoneyMovementIntentMatches(frozen, current crypto.MoneyMovementIntent) bool {
	if frozen.SchemaVersion != current.SchemaVersion || frozen.RiskClass != current.RiskClass ||
		frozen.RiskAccepted != current.RiskAccepted || !slices.EqualFunc(frozen.SourceLines, current.SourceLines, sameSourceLine) {
		return false
	}
	if frozen.TenantID != current.TenantID || frozen.Purpose != current.Purpose ||
		frozen.BasisType != current.BasisType || frozen.BasisID != current.BasisID ||
		frozen.NetworkCode != current.NetworkCode || frozen.TokenID != current.TokenID ||
		frozen.TokenStandard != current.TokenStandard || frozen.ContractAddress != current.ContractAddress ||
		!frozen.AmountMinorUnits.Equal(current.AmountMinorUnits) ||
		frozen.DestinationAddress != current.DestinationAddress || frozen.AddressID != current.AddressID ||
		frozen.SourceAddress != current.SourceAddress || frozen.SourceVaultKeyID != current.SourceVaultKeyID {
		return false
	}
	if frozen.MerchantID == nil || current.MerchantID == nil {
		return frozen.MerchantID == nil && current.MerchantID == nil
	}
	return *frozen.MerchantID == *current.MerchantID
}

func sameSourceLine(a, b crypto.MoneyMovementSourceLine) bool {
	return a.LineID == b.LineID && a.WalletID == b.WalletID && a.SourceAddress == b.SourceAddress &&
		a.SourceVaultKeyID == b.SourceVaultKeyID && a.AmountMinorUnits.Equal(b.AmountMinorUnits) &&
		a.RiskRevision == b.RiskRevision && a.ScopeVersion == b.ScopeVersion && a.EvidenceHash == b.EvidenceHash
}

func MoneyMovementApprovalActionCode(intentDigest string) string {
	return "money_movement.approve:" + intentDigest
}

func stepUpProofDigest(parts ...string) string {
	h := sha256.New()
	for _, part := range parts {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}
