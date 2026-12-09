package tron

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	approveRP     = "metapus-security.example"
	approveOrigin = "https://approve.metapus-security.example"
)

type adminSig struct {
	key        testPasskey
	approverID string
	origin     string
	flags      byte
	noAssert   bool
}

// signWithAdmins builds a withdrawal whose policy requires minAdmins people
// and attaches one admin approval per signature.
func signWithAdmins(t *testing.T, trust *ApproverTrust, minAdmins int, admins ...adminSig) error {
	t.Helper()
	return signPurposeWithAdmins(t, "withdrawal", trust, minAdmins, admins...)
}

// testRefundReceipt is the incoming transfer the test refunds.
var testRefundReceipt = &MoneyMovementReceipt{TxHash: "c0ffee", EventKind: "contract_log", EventIndex: 0}

func signPurposeWithAdmins(t *testing.T, purpose string, trust *ApproverTrust, minAdmins int, admins ...adminSig) error {
	t.Helper()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	keys := newTestSigningKeys(t)
	source, destination := mustGenerateWallet(t), mustGenerateWallet(t)
	auth := makeTestAuthorization(source.Address, destination.Address, 1_000_000, now.Add(10*time.Minute))
	if purpose != "withdrawal" {
		auth.Purpose, auth.MerchantID, auth.BasisType = purpose, nil, "CryptoReceiptRefund"
	}
	unsigned := makeNativeUnsignedTx(t, source.Address, destination.Address, 1_000_000, now.Add(5*time.Minute))
	bindUnsignedFingerprint(t, &auth, unsigned)

	policy := ApprovalPolicyBundle{SchemaVersion: "approval_policy.v1", PolicyVersion: "money-movement-v1.0", TenantID: auth.TenantID,
		DefaultRequiredPrincipals: []ApprovalPrincipal{ApprovalPrincipalAdmin},
		Rules:                     []ApprovalPolicyRule{{ID: "people", RequiredPrincipals: []ApprovalPrincipal{ApprovalPrincipalAdmin}, MinAdminApprovers: minAdmins}},
		EffectiveFrom:             now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour)}
	policyJWS := signTestPayload(t, policy, keys.policyPriv)
	intent := MoneyMovementIntent{SchemaVersion: "money_movement_intent.v1", IntentID: "intent", TenantID: auth.TenantID, Purpose: auth.Purpose,
		BasisType: auth.BasisType, BasisID: auth.BasisID, MerchantID: auth.MerchantID, NetworkCode: auth.NetworkCode, TokenID: "token",
		TokenStandard: auth.AssetStandard, AmountMinorUnits: auth.AmountMinorUnits, DestinationAddress: auth.DestinationAddress, AddressID: "a",
		PolicyVersion: policy.PolicyVersion, PolicyDigest: testJWSPayloadDigest(t, policyJWS), IssuedAt: now, ExpiresAt: auth.ExpiresAt}
	if purpose == PurposeRefund {
		intent.SourceAddress, intent.SourceVaultKeyID = auth.SourceAddress, auth.VaultKeyID
		intent.Receipt = testRefundReceipt
	}
	intentJWS := signTestPayload(t, intent, keys.intentPriv)
	intentDigest := testJWSPayloadDigest(t, intentJWS)
	riskJWS := signTestPayload(t, RiskAssessment{SchemaVersion: "risk_assessment.v1", TenantID: auth.TenantID, IntentDigest: intentDigest,
		RiskLevel: "high", RiskScore: 90, Signals: []string{"level 3"}, AssessedAt: now, ExpiresAt: now.Add(15 * time.Minute)}, keys.riskPriv)
	decisionJWS := signTestPayload(t, ApprovalPolicyDecision{SchemaVersion: "approval_policy_decision.v1", TenantID: auth.TenantID,
		IntentDigest: intentDigest, PolicyVersion: policy.PolicyVersion, PolicyDigest: intent.PolicyDigest, MatchedRuleIDs: []string{"people"},
		RequiredPrincipals: []ApprovalPrincipal{ApprovalPrincipalAdmin}, DecidedAt: now, ExpiresAt: now.Add(15 * time.Minute)}, keys.decisionPriv)
	decisionDigest := testJWSPayloadDigest(t, decisionJWS)

	bundle := ApprovalBundle{PolicyBundleJWS: policyJWS, IntentJWS: intentJWS, RiskAssessmentJWS: riskJWS, PolicyDecisionJWS: decisionJWS}
	for i, admin := range admins {
		approval := MoneyMovementApproval{SchemaVersion: "money_movement_approval.v1", ApprovalID: "approval-" + string(rune('a'+i)), TenantID: auth.TenantID,
			IntentDigest: intentDigest, PrincipalType: ApprovalPrincipalAdmin, PrincipalID: admin.approverID, PolicyVersion: policy.PolicyVersion,
			PolicyDecisionDigest: decisionDigest, StepUpProofDigest: "step-up", ApproverID: admin.approverID, ApprovedAt: now, ExpiresAt: now.Add(15 * time.Minute)}
		if !admin.noAssert {
			origin, flags := admin.origin, admin.flags
			if origin == "" {
				origin = approveOrigin
			}
			if flags == 0 {
				flags = authenticatorFlagUP | authenticatorFlagUV
			}
			challenge := ApprovalChallenge(auth.TenantID, intentDigest, decisionDigest, approval.ApprovedAt, approval.ExpiresAt)
			assertion := admin.key.assert(t, assertionOptions{rpID: approveRP, origin: origin, flags: flags, challenge: challenge})
			approval.Assertion = &assertion
		}
		bundle.Approvals = append(bundle.Approvals, ApprovalBundleApproval{PrincipalType: ApprovalPrincipalAdmin, JWS: signTestPayload(t, approval, keys.adminApprovalPriv)})
	}
	bundleDigest, err := digestJSON(bundle)
	require.NoError(t, err)
	auth.ApprovalBundleDigest = bundleDigest
	approvalKeys := keys.approvalPublicKeys()
	approvalKeys.Approvers = trust
	_, _, err = SignAuthorizedTransaction(source.PrivateKey, keys.authPub, signTestAuthorization(t, auth, keys.authPriv), bundle, approvalKeys, unsigned, now, auth.VaultKeyID, auth.TenantID)
	return err
}

func TestAdminApprovalNeedsApproverPasskeysAndDifferentPeople(t *testing.T) {
	alice, aliceSpare, bob, owner := newTestPasskey(t, "alice-a"), newTestPasskey(t, "alice-b"), newTestPasskey(t, "bob-a"), newTestPasskey(t, "owner-a")
	control := ControlPolicy{RPID: approveRP, ControlOrigin: "https://control.metapus-security.example", ApproveOrigin: approveOrigin,
		Approvers: []ControlApprover{{ApproverID: "alice", Credentials: []PasskeyCredential{alice.credential, aliceSpare.credential}},
			{ApproverID: "bob", Credentials: []PasskeyCredential{bob.credential}}},
		OwnerControlKeys: []PasskeyCredential{owner.credential}, RequireApproverAssertion: true}
	trust := &ApproverTrust{Control: control}

	require.NoError(t, signWithAdmins(t, trust, 2, adminSig{key: alice, approverID: "alice"}, adminSig{key: bob, approverID: "bob"}))

	for _, test := range []struct {
		name      string
		trust     *ApproverTrust
		minAdmins int
		admins    []adminSig
		error     string
	}{
		{"no assertion", trust, 1, []adminSig{{key: alice, approverID: "alice", noAssert: true}}, "passkey assertion"},
		{"control origin", trust, 1, []adminSig{{key: alice, approverID: "alice", origin: "https://control.metapus-security.example"}}, "origin"},
		{"no user verification", trust, 1, []adminSig{{key: alice, approverID: "alice", flags: authenticatorFlagUP}}, "user verification"},
		{"credential of someone else", trust, 1, []adminSig{{key: bob, approverID: "alice"}}, "does not belong"},
		{"one person two phones", trust, 2, []adminSig{{key: alice, approverID: "alice"}, {key: aliceSpare, approverID: "alice"}}, "second person"},
		{"one person for level 3", trust, 2, []adminSig{{key: alice, approverID: "alice"}}, "needs 2 different approvers"},
		{"owner at level 2", trust, 1, []adminSig{{key: owner, approverID: OwnerApproverID}}, "below level 3"},
		{"owner with two active approvers", trust, 2, []adminSig{{key: alice, approverID: "alice"}, {key: owner, approverID: OwnerApproverID}}, "fewer than two approvers"},
		{"revoked phone", &ApproverTrust{Control: control, Revoked: []string{bob.credential.CredentialID}}, 1, []adminSig{{key: bob, approverID: "bob"}}, "revoked"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := signWithAdmins(t, test.trust, test.minAdmins, test.admins...)
			require.Error(t, err)
			require.True(t, strings.Contains(err.Error(), test.error), err.Error())
		})
	}

	// While an approver is replaced (bob revoked), the owner's key is the
	// second signature of level 3.
	replacing := &ApproverTrust{Control: control, Revoked: []string{bob.credential.CredentialID}}
	require.NoError(t, signWithAdmins(t, replacing, 2, adminSig{key: alice, approverID: "alice"}, adminSig{key: owner, approverID: OwnerApproverID}))
}

func TestRefundNeedsTwoApproverPasskeysAndPlatformSource(t *testing.T) {
	alice, bob := newTestPasskey(t, "alice-a"), newTestPasskey(t, "bob-a")
	control := ControlPolicy{RPID: approveRP, ControlOrigin: "https://control.metapus-security.example", ApproveOrigin: approveOrigin,
		Approvers: []ControlApprover{{ApproverID: "alice", Credentials: []PasskeyCredential{alice.credential}},
			{ApproverID: "bob", Credentials: []PasskeyCredential{bob.credential}}},
		OwnerControlKeys: []PasskeyCredential{newTestPasskey(t, "owner").credential}, RequireApproverAssertion: true}
	trust := &ApproverTrust{Control: control}
	require.NoError(t, signPurposeWithAdmins(t, PurposeRefund, trust, 1, adminSig{key: alice, approverID: "alice"}, adminSig{key: bob, approverID: "bob"}))
	require.ErrorContains(t, signPurposeWithAdmins(t, PurposeRefund, trust, 1, adminSig{key: alice, approverID: "alice"}), "needs 2 different approvers")
	require.ErrorContains(t, signPurposeWithAdmins(t, PurposeRefund, nil, 1, adminSig{key: alice, approverID: "alice"}, adminSig{key: bob, approverID: "bob"}), "stage 2")

	// A refund that does not name the transfer it returns cannot have been
	// checked by the policy server.
	saved := testRefundReceipt
	defer func() { testRefundReceipt = saved }()
	for _, receipt := range []*MoneyMovementReceipt{nil, {TxHash: "c0ffee", EventKind: "internal_value"}, {TxHash: "", EventKind: "contract_log"}, {TxHash: "c0ffee", EventKind: "contract_log", EventIndex: -1}} {
		testRefundReceipt = receipt
		require.ErrorContains(t, signPurposeWithAdmins(t, PurposeRefund, trust, 1, adminSig{key: alice, approverID: "alice"}, adminSig{key: bob, approverID: "bob"}), "incoming transfer")
	}
}

// A receipt on anything but a refund is refused: the field must not let an
// intent look like what it is not.
func TestOnlyRefundsNameAReceipt(t *testing.T) {
	intent := MoneyMovementIntent{Purpose: "withdrawal", Receipt: &MoneyMovementReceipt{TxHash: "c0ffee", EventKind: "contract_log"}}
	require.ErrorContains(t, validReceipt(intent), "only a refund")
}
