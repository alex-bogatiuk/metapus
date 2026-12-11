package cryptoapp

import (
	"context"
	"crypto/ed25519"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/tenant"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// localJWSSigner signs approval artifacts with in-memory keys per role.
type localJWSSigner map[crypto.ApprovalSigningRole]ed25519.PrivateKey

func (s localJWSSigner) SignApprovalJWS(_ context.Context, _ string, role crypto.ApprovalSigningRole, payload any) (string, error) {
	key, ok := s[role]
	if !ok {
		return "", errors.New("the application holds no key for " + string(role))
	}
	return crypto.SignEdDSAJWS(payload, key)
}

// stage2Provider is the application at stage 2: it signs only intents and
// verifies with the policy server's keys.
type stage2Provider struct {
	signer *crypto.MoneyMovementApprovalSigner
	keys   crypto.ApprovalPublicKeys
}

func (p stage2Provider) SignerForTenant(string) (*crypto.MoneyMovementApprovalSigner, error) {
	return p.signer, nil
}
func (p stage2Provider) PublicKeysForTenant(string) (crypto.ApprovalPublicKeys, error) {
	return p.keys, nil
}

// fakePolicyServer decides with its own keys, like the real one.
type fakePolicyServer struct {
	t         *testing.T
	keys      map[crypto.ApprovalSigningRole]ed25519.PrivateKey
	policy    crypto.SignedApprovalPolicy
	state     string
	submitted []string
	approved  map[string]PolicyServerDecision
	digestFor func(string) string
}

func (f *fakePolicyServer) SubmitIntent(_ context.Context, intentJWS string) (PolicyServerDecision, error) {
	f.submitted = append(f.submitted, intentJWS)
	digest, err := crypto.JWSPayloadDigest(intentJWS)
	require.NoError(f.t, err)
	if f.digestFor != nil {
		digest = f.digestFor(digest)
	}
	if f.state != PolicyServerApproved {
		return PolicyServerDecision{IntentDigest: digest, State: f.state, Tier: 3, Reasons: []string{"unconfirmed address"}}, nil
	}
	return f.sign(intentJWS, digest, crypto.ApprovalRiskLevelLow, nil), nil
}

func (f *fakePolicyServer) IntentDecision(_ context.Context, digest string) (PolicyServerDecision, error) {
	if decision, ok := f.approved[digest]; ok {
		return decision, nil
	}
	return PolicyServerDecision{IntentDigest: digest, State: f.state, Tier: 3}, nil
}

func (f *fakePolicyServer) ProposeAddress(context.Context, PolicyServerAddress) error { return nil }

func (f *fakePolicyServer) RequestRefundProof(context.Context, PolicyServerRefundProof) (PolicyServerRefundProofLink, error) {
	return PolicyServerRefundProofLink{}, nil
}

// sign issues the risk assessment, the decision and the approvals the
// policy requires: risk automatically, admin by passkey-carrying approvers.
func (f *fakePolicyServer) sign(intentJWS, digest string, level crypto.ApprovalRiskLevel, approvers []string) PolicyServerDecision {
	intent := decodeIntent(f.t, intentJWS)
	now := time.Now().UTC()
	risk := crypto.RiskAssessment{SchemaVersion: crypto.RiskAssessmentSchemaV1, TenantID: intent.TenantID, IntentDigest: digest,
		RiskLevel: level, RiskScore: 10, Signals: []string{"policy_server"}, AssessedAt: now, ExpiresAt: now.Add(15 * time.Minute)}
	riskJWS, err := crypto.SignEdDSAJWS(risk, f.keys[crypto.ApprovalSigningRoleRiskAssessment])
	require.NoError(f.t, err)
	riskDigest, _ := crypto.JWSPayloadDigest(riskJWS)
	required, matched, err := f.policy.Policy.RequiredPrincipals(intent, risk)
	require.NoError(f.t, err)
	decision := crypto.ApprovalPolicyDecision{SchemaVersion: crypto.PolicyDecisionSchemaV1, TenantID: intent.TenantID, IntentDigest: digest,
		PolicyVersion: f.policy.Policy.PolicyVersion, PolicyDigest: f.policy.Digest, MatchedRuleIDs: matched, RequiredPrincipals: required,
		DecidedAt: now, ExpiresAt: now.Add(15 * time.Minute)}
	decisionJWS, err := crypto.SignEdDSAJWS(decision, f.keys[crypto.ApprovalSigningRolePolicyDecision])
	require.NoError(f.t, err)
	decisionDigest, _ := crypto.JWSPayloadDigest(decisionJWS)
	out := PolicyServerDecision{IntentDigest: digest, State: PolicyServerApproved, Tier: 1, RiskAssessmentJWS: riskJWS, PolicyDecisionJWS: decisionJWS}
	for _, principal := range required {
		approval := crypto.MoneyMovementApproval{SchemaVersion: crypto.MoneyMovementApprovalV1, ApprovalID: id.New().String(),
			TenantID: intent.TenantID, IntentDigest: digest, PrincipalType: principal, PrincipalID: "policy-server",
			PolicyVersion: decision.PolicyVersion, PolicyDecisionDigest: decisionDigest, ApprovedAt: now, ExpiresAt: decision.ExpiresAt}
		role := crypto.ApprovalSigningRoleRiskApproval
		if principal == crypto.ApprovalPrincipalRisk {
			approval.RiskAssessmentDigest = riskDigest
			jws, err := crypto.SignEdDSAJWS(approval, f.keys[role])
			require.NoError(f.t, err)
			out.Approvals = append(out.Approvals, crypto.ApprovalBundleApproval{PrincipalType: principal, JWS: jws})
			continue
		}
		role = crypto.ApprovalSigningRoleAdminApproval
		for _, approver := range approvers {
			approval.ApprovalID, approval.PrincipalID, approval.ApproverID = id.New().String(), approver, approver
			approval.Assertion = &crypto.ApprovalAssertion{CredentialID: "cred-" + approver, AuthenticatorData: "a", ClientDataJSON: "c", Signature: "s"}
			jws, err := crypto.SignEdDSAJWS(approval, f.keys[role])
			require.NoError(f.t, err)
			out.Approvals = append(out.Approvals, crypto.ApprovalBundleApproval{PrincipalType: principal, JWS: jws})
		}
	}
	return out
}

type memoryApprovalRepo struct {
	bundle    crypto.ApprovalBundle
	completed *crypto.MoneyMovementApprovalArtifacts
}

func (r *memoryApprovalRepo) SaveArtifacts(_ context.Context, _ string, _ id.ID, a crypto.MoneyMovementApprovalArtifacts) error {
	r.bundle = a.Bundle
	return nil
}
func (r *memoryApprovalRepo) SaveApproval(context.Context, string, id.ID, string, crypto.MoneyMovementApproval, string) error {
	return errors.New("stage 2 must not save an application-signed approval")
}
func (r *memoryApprovalRepo) LoadBundle(context.Context, string, id.ID) (crypto.ApprovalBundle, bool, error) {
	return r.bundle, r.bundle.IntentJWS != "", nil
}
func (r *memoryApprovalRepo) CompletePolicyServerArtifacts(_ context.Context, _ string, _ id.ID, a crypto.MoneyMovementApprovalArtifacts) error {
	r.completed = &a
	return nil
}

type allowStepUp struct{}

func (allowStepUp) HasFreshStepUp(context.Context, id.ID, id.ID, string, string, time.Time) (bool, error) {
	return true, nil
}

type stage2 struct {
	tenantID string
	service  *MoneyMovementApprovalService
	server   *fakePolicyServer
	repo     *memoryApprovalRepo
	intent   crypto.MoneyMovementIntent
	appKeys  localJWSSigner
}

func newStage2(t *testing.T, amount int64) *stage2 {
	t.Helper()
	tenantID := id.New().String()
	keyFor := func() ed25519.PrivateKey {
		_, key, err := ed25519.GenerateKey(nil)
		require.NoError(t, err)
		return key
	}
	policyKey := keyFor()
	policyJWS, err := crypto.SignEdDSAJWS(crypto.DefaultMoneyMovementApprovalPolicy(tenantID, time.Now().UTC()), policyKey)
	require.NoError(t, err)
	policy, err := crypto.NewSignedApprovalPolicy(policyJWS, policyKey.Public().(ed25519.PublicKey), time.Now().UTC())
	require.NoError(t, err)
	psKeys := map[crypto.ApprovalSigningRole]ed25519.PrivateKey{}
	for _, role := range []crypto.ApprovalSigningRole{crypto.ApprovalSigningRoleRiskAssessment, crypto.ApprovalSigningRolePolicyDecision,
		crypto.ApprovalSigningRoleAdminApproval, crypto.ApprovalSigningRoleRiskApproval} {
		psKeys[role] = keyFor()
	}
	appKeys := localJWSSigner{crypto.ApprovalSigningRoleIntent: keyFor()}
	keys := crypto.ApprovalPublicKeys{
		PolicyPublicKey:        policyKey.Public().(ed25519.PublicKey),
		IntentPublicKey:        appKeys[crypto.ApprovalSigningRoleIntent].Public().(ed25519.PublicKey),
		RiskPublicKey:          psKeys[crypto.ApprovalSigningRoleRiskAssessment].Public().(ed25519.PublicKey),
		DecisionPublicKey:      psKeys[crypto.ApprovalSigningRolePolicyDecision].Public().(ed25519.PublicKey),
		AdminApprovalPublicKey: psKeys[crypto.ApprovalSigningRoleAdminApproval].Public().(ed25519.PublicKey),
		RiskApprovalPublicKey:  psKeys[crypto.ApprovalSigningRoleRiskApproval].Public().(ed25519.PublicKey),
	}
	signer, err := crypto.NewMoneyMovementApprovalSigner(appKeys, keys, policy)
	require.NoError(t, err)
	server := &fakePolicyServer{t: t, keys: psKeys, policy: policy, state: PolicyServerApproved, approved: map[string]PolicyServerDecision{}}
	repo := &memoryApprovalRepo{}
	merchant := id.New()
	return &stage2{
		tenantID: tenantID, server: server, repo: repo, appKeys: appKeys,
		service: NewMoneyMovementApprovalService(repo, stage2Provider{signer: signer, keys: keys}, allowStepUp{},
			PolicyServerLink{Mode: PolicyServerEnforce, Server: server}),
		intent: crypto.MoneyMovementIntent{SchemaVersion: crypto.MoneyMovementIntentV1, Purpose: crypto.SigningPurposeWithdrawal,
			BasisType: "WithdrawalRequest", BasisID: id.New(), MerchantID: &merchant, NetworkCode: "TRON-NILE", TokenID: id.New(),
			TokenStandard: "TRC-20", ContractAddress: "TXYZopYRdj2D9XRtbG411XZZ3kM5VkAeBf",
			AmountMinorUnits: types.NewRawAmountFromInt64(amount), DestinationAddress: "TQZiVXDjShcTrAKbkYuoH6dVvnpcZANw7V", AddressID: id.New()},
	}
}

func (s *stage2) ctx(t *testing.T) context.Context {
	return appctx.WithUser(tenant.WithTenant(t.Context(), &tenant.Tenant{ID: s.tenantID}),
		&appctx.UserContext{UserID: id.New().String(), SessionID: id.New().String()})
}

// Stage 2, level 1: the application signs only the intent; the automatic
// approval comes from the policy server, verified against its keys.
func TestStage2AutomaticApprovalComesFromThePolicyServer(t *testing.T) {
	s := newStage2(t, 50_000_000)
	artifacts, err := s.service.PrepareSigning(s.ctx(t), s.intent)
	require.NoError(t, err)
	require.Len(t, s.server.submitted, 1)
	require.Equal(t, s.server.submitted[0], artifacts.Bundle.IntentJWS)
	require.False(t, s.service.RequiresAdmin(artifacts))
	require.Equal(t, []crypto.ApprovalPrincipal{crypto.ApprovalPrincipalRisk}, artifacts.RequiredPrincipals)
	require.Len(t, artifacts.Approvals, 1)
	intent := decodeIntent(t, artifacts.Bundle.IntentJWS)
	require.Equal(t, PolicyServerIntentTTL, intent.ExpiresAt.Sub(intent.IssuedAt), "people approve within the 120-hour intent")
}

// Attack: artifacts signed with any key but the policy server's — for
// example the application's old approval keys — are refused.
func TestStage2RefusesArtifactsNotSignedByThePolicyServer(t *testing.T) {
	s := newStage2(t, 50_000_000)
	_, forged, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	s.server.keys[crypto.ApprovalSigningRoleRiskApproval] = forged
	_, err = s.service.PrepareSigning(s.ctx(t), s.intent)
	require.ErrorContains(t, err, "verify policy server artifacts")

	s = newStage2(t, 50_000_000)
	s.server.digestFor = func(string) string { return "another-intent" }
	_, err = s.service.PrepareSigning(s.ctx(t), s.intent)
	require.ErrorContains(t, err, "another intent")
}

// Levels 2 and 3 wait for people: the intent is stored without a decision,
// and the application's own admin key is never used.
func TestStage2PeopleApproveOnThePolicyServer(t *testing.T) {
	s := newStage2(t, 50_000_000)
	s.server.state = PolicyServerPending
	artifacts, err := s.service.PrepareSigning(s.ctx(t), s.intent)
	require.NoError(t, err)
	require.True(t, s.service.RequiresAdmin(artifacts))
	require.Empty(t, artifacts.Bundle.RiskAssessmentJWS)
	require.NoError(t, s.service.SaveArtifacts(s.ctx(t), artifacts))

	actor := id.New()
	ctx := appctx.WithUser(tenant.WithTenant(t.Context(), &tenant.Tenant{ID: s.tenantID}), &appctx.UserContext{UserID: actor.String(), SessionID: id.New().String()})
	current := artifacts.Intent
	_, err = s.service.PrepareAdminApproval(ctx, current.BasisType, current.BasisID, current, actor)
	appErr, ok := apperror.AsAppError(err)
	require.True(t, ok, "%v", err)
	require.Equal(t, apperror.CodeConflict, appErr.Code, "the operator cannot approve before the policy server's approvers")

	// Two approvers approve with passkeys on the policy server.
	s.server.approved[artifacts.IntentDigest] = s.server.sign(artifacts.Bundle.IntentJWS, artifacts.IntentDigest, crypto.ApprovalRiskLevelHigh, []string{"alice", "bob"})
	prepared, err := s.service.PrepareAdminApproval(ctx, current.BasisType, current.BasisID, current, actor)
	require.NoError(t, err)
	require.NotNil(t, prepared.PolicyServer)
	require.Len(t, prepared.PolicyServer.Approvals, 3, "risk plus two approvers")
	require.NoError(t, s.service.SavePreparedApproval(ctx, current.BasisType, current.BasisID, prepared))
	require.NotNil(t, s.repo.completed)

	// Attack: the policy server reports "approved" without the approvers'
	// approvals; the application refuses to record it.
	s.server.approved[artifacts.IntentDigest] = s.server.sign(artifacts.Bundle.IntentJWS, artifacts.IntentDigest, crypto.ApprovalRiskLevelHigh, nil)
	_, err = s.service.PrepareAdminApproval(ctx, current.BasisType, current.BasisID, current, actor)
	require.ErrorContains(t, err, "missing required admin approval")
}

func decodeIntent(t *testing.T, jws string) crypto.MoneyMovementIntent {
	t.Helper()
	payload, err := crypto.DecodeJWSPayload(jws)
	require.NoError(t, err)
	var intent crypto.MoneyMovementIntent
	require.NoError(t, json.Unmarshal(payload, &intent))
	return intent
}

// The policy server refuses: no artifacts, and the job fails for review.
func TestStage2RejectedMovementIsNotStored(t *testing.T) {
	s := newStage2(t, 50_000_000)
	s.server.state = PolicyServerRejected
	_, err := s.service.PrepareSigning(s.ctx(t), s.intent)
	require.ErrorContains(t, err, "policy server refused")
}

// Stage 1 (shadow): the application approves exactly as before and the
// policy server sees the same intent.
func TestShadowModeKeepsApplicationApprovals(t *testing.T) {
	tenantID := id.New().String()
	appKeys := localJWSSigner{}
	for _, role := range []crypto.ApprovalSigningRole{crypto.ApprovalSigningRoleIntent, crypto.ApprovalSigningRoleRiskAssessment,
		crypto.ApprovalSigningRolePolicyDecision, crypto.ApprovalSigningRoleAdminApproval, crypto.ApprovalSigningRoleRiskApproval, "policy"} {
		_, key, err := ed25519.GenerateKey(nil)
		require.NoError(t, err)
		appKeys[role] = key
	}
	public := func(role crypto.ApprovalSigningRole) ed25519.PublicKey {
		return appKeys[role].Public().(ed25519.PublicKey)
	}
	policyJWS, err := crypto.SignEdDSAJWS(crypto.DefaultMoneyMovementApprovalPolicy(tenantID, time.Now().UTC()), appKeys["policy"])
	require.NoError(t, err)
	policy, err := crypto.NewSignedApprovalPolicy(policyJWS, public("policy"), time.Now().UTC())
	require.NoError(t, err)
	keys := crypto.ApprovalPublicKeys{PolicyPublicKey: public("policy"), IntentPublicKey: public(crypto.ApprovalSigningRoleIntent),
		RiskPublicKey: public(crypto.ApprovalSigningRoleRiskAssessment), DecisionPublicKey: public(crypto.ApprovalSigningRolePolicyDecision),
		AdminApprovalPublicKey: public(crypto.ApprovalSigningRoleAdminApproval), RiskApprovalPublicKey: public(crypto.ApprovalSigningRoleRiskApproval)}
	signer, err := crypto.NewMoneyMovementApprovalSigner(appKeys, keys, policy)
	require.NoError(t, err)
	server := &fakePolicyServer{t: t, state: PolicyServerPending}
	service := NewMoneyMovementApprovalService(&memoryApprovalRepo{}, stage2Provider{signer: signer, keys: keys}, nil,
		PolicyServerLink{Mode: PolicyServerShadow, Server: server})
	merchant := id.New()
	intent := crypto.MoneyMovementIntent{SchemaVersion: crypto.MoneyMovementIntentV1, Purpose: crypto.SigningPurposeWithdrawal,
		BasisType: "WithdrawalRequest", BasisID: id.New(), MerchantID: &merchant, NetworkCode: "TRON-NILE", TokenID: id.New(),
		TokenStandard: "TRC-20", AmountMinorUnits: types.NewRawAmountFromInt64(50_000_000),
		DestinationAddress: "TQZiVXDjShcTrAKbkYuoH6dVvnpcZANw7V", AddressID: id.New()}
	ctx := tenant.WithTenant(t.Context(), &tenant.Tenant{ID: tenantID})

	artifacts, err := service.PrepareSigning(ctx, intent)
	require.NoError(t, err)
	require.Empty(t, server.submitted, "shadow mode submits only after the application published its decision")
	_, err = crypto.VerifyApprovalBundle(artifacts.Bundle, keys, time.Now().UTC())
	require.NoError(t, err, "the application's own approvals are complete")

	decision, observed, err := service.ObserveInShadow(ctx, artifacts)
	require.NoError(t, err)
	require.True(t, observed)
	require.Equal(t, PolicyServerPending, decision.State)
	require.Equal(t, []string{artifacts.Bundle.IntentJWS}, server.submitted)
}

func TestPolicyServerModeNeedsAClient(t *testing.T) {
	for _, value := range []string{"", "off", "shadow", "enforce"} {
		_, err := ParsePolicyServerMode(value)
		require.NoError(t, err, value)
	}
	_, err := ParsePolicyServerMode("on")
	require.Error(t, err)
	require.Error(t, PolicyServerLink{Mode: PolicyServerEnforce}.Validate())
	require.NoError(t, PolicyServerLink{}.Validate())
}
