//go:build integration

package money_movement_repo

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/application/cryptoapp"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest/txtest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/tenant"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func integrationContext(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv("METAPUS_TEST_DATABASE_DSN")
	if dsn == "" {
		t.Fatal("METAPUS_TEST_DATABASE_DSN is required for integration tests")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	ctx := tenant.WithTenant(txtest.WithTxManager(context.Background(), sdktest.NewTxManager(pool)), &tenant.Tenant{ID: "policy-server-integration"})
	return ctx, pool
}

// Stage 2: an intent waiting for the policy server's people is stored
// without a decision, then completed once with the risk approval and two
// admin approvals from different approvers (level 3).
func TestPolicyServerArtifactsCompleteAWaitingIntent(t *testing.T) {
	ctx, _ := integrationContext(t)
	repo := New()
	basisID := id.New()
	digest := id.Compact(id.New()) + id.Compact(id.New())
	expires := time.Now().UTC().Add(120 * time.Hour).Truncate(time.Second)
	intent := crypto.MoneyMovementIntent{Purpose: crypto.SigningPurposeReceiptRefund, BasisType: "TreasuryWithdrawal", BasisID: basisID,
		PolicyVersion: "policy-v1", PolicyDigest: "policy-digest", AmountMinorUnits: types.NewRawAmountFromInt64(1), ExpiresAt: expires}
	pending := crypto.PendingApprovalArtifacts(crypto.SignedMoneyMovementIntent{Intent: intent, JWS: "intent.jws.sig", Digest: digest, PolicyJWS: "policy.jws.sig"})
	require.NoError(t, repo.SaveArtifacts(ctx, intent.BasisType, basisID, pending), "a refund intent waits for people")

	bundle, ok, err := repo.LoadBundle(ctx, intent.BasisType, basisID)
	require.NoError(t, err)
	require.True(t, ok)
	require.Empty(t, bundle.RiskAssessmentJWS)
	require.Empty(t, bundle.Approvals)

	decisionExpires := time.Now().UTC().Add(15 * time.Minute).Truncate(time.Second)
	approval := func(principal crypto.ApprovalPrincipal, who string) crypto.MoneyMovementApproval {
		return crypto.MoneyMovementApproval{IntentDigest: digest, PrincipalType: principal, PrincipalID: who,
			PolicyVersion: "policy-v1", PolicyDecisionDigest: "decision-digest", ExpiresAt: decisionExpires}
	}
	complete := pending
	complete.Bundle.RiskAssessmentJWS, complete.Bundle.PolicyDecisionJWS = "risk.jws.sig", "decision.jws.sig"
	complete.RequiredPrincipals = []crypto.ApprovalPrincipal{crypto.ApprovalPrincipalAdmin, crypto.ApprovalPrincipalRisk}
	complete.MatchedRuleIDs = []string{"refund"}
	complete.PolicyDecision.ExpiresAt = decisionExpires
	complete.Approvals = []crypto.MoneyMovementApproval{approval(crypto.ApprovalPrincipalRisk, "policy-server"),
		approval(crypto.ApprovalPrincipalAdmin, "alice"), approval(crypto.ApprovalPrincipalAdmin, "bob")}
	complete.Bundle.Approvals = []crypto.ApprovalBundleApproval{{PrincipalType: crypto.ApprovalPrincipalRisk, JWS: "risk-approval"},
		{PrincipalType: crypto.ApprovalPrincipalAdmin, JWS: "alice-approval"}, {PrincipalType: crypto.ApprovalPrincipalAdmin, JWS: "bob-approval"}}
	require.NoError(t, repo.CompletePolicyServerArtifacts(ctx, intent.BasisType, basisID, complete))

	bundle, _, err = repo.LoadBundle(ctx, intent.BasisType, basisID)
	require.NoError(t, err)
	require.Equal(t, "risk.jws.sig", bundle.RiskAssessmentJWS)
	require.Len(t, bundle.Approvals, 3)
	require.Error(t, repo.CompletePolicyServerArtifacts(ctx, intent.BasisType, basisID, complete), "an intent is completed once")
}

func TestWithdrawalAddressesAfterCursor(t *testing.T) {
	ctx, pool := integrationContext(t)
	merchantID, networkID := id.New(), id.New()
	suffix := id.Compact(merchantID)
	_, err := pool.Exec(ctx, `
		INSERT INTO cat_merchants(id,code,name) VALUES($1,$2,'Policy server sync merchant');
		INSERT INTO cat_blockchain_networks(id,code,name,chain_family,network_identifier,native_token_symbol,native_decimals,is_active)
		VALUES($3,$4,'Policy server sync network','tron',$5,'TRX',6,FALSE);
		INSERT INTO reg_withdrawal_addresses(merchant_id,network_id,address,address_key,created_at) VALUES
			($1,$3,$6,$6,'2026-12-01T09:00:00Z'),($1,$3,$7,$7,'2026-12-01T09:00:01Z');
		INSERT INTO reg_withdrawal_addresses(merchant_id,network_id,address,address_key,created_at,removed_at)
		VALUES($1,$3,$8,$8,'2026-12-01T09:00:02Z',NOW())
	`, pgx.QueryExecModeSimpleProtocol, merchantID, "PS-M-"+suffix, networkID, "PS-NET-"+suffix, "ps-"+suffix,
		"TPolicySyncFirst"+suffix, "TPolicySyncSecond"+suffix, "TPolicySyncDeleted"+suffix)
	require.NoError(t, err)

	all, err := New().WithdrawalAddressesAfter(ctx, cryptoapp.WithdrawalAddressCursor{}, 10_000)
	require.NoError(t, err)
	var mine []cryptoapp.WithdrawalAddress
	for _, a := range all {
		if a.MerchantID == merchantID {
			mine = append(mine, a)
		}
	}
	require.Len(t, mine, 2, "deleted addresses are not reported")
	require.Equal(t, "PS-NET-"+suffix, mine[0].NetworkCode)
	require.Equal(t, "TPolicySyncFirst"+suffix, mine[0].Address)

	rest, err := New().WithdrawalAddressesAfter(ctx, cryptoapp.WithdrawalAddressCursor{CreatedAt: mine[0].CreatedAt, ID: mine[0].ID}, 10_000)
	require.NoError(t, err)
	for _, a := range rest {
		require.NotEqual(t, mine[0].ID, a.ID, "the cursor is exclusive")
	}
}
