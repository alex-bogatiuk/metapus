//go:build integration

package crypto_worker

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/application/cryptoapp"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/infrastructure/storage/postgres/crypto_repo"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/infrastructure/storage/postgres/money_movement_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/tenant"
)

// A refund intent names the transfer it returns, exactly as ingestion
// verified it, so the policy server can read it back (P001 I5).
func TestRefundIntentNamesTheVerifiedReceipt(t *testing.T) {
	runSweepCoordinationFixture(t, true, func(ctx context.Context, tm *sdktest.TxManager, c sweepCoordinationFixture) {
		f, receipt := newTreasuryRefundFixture(t, ctx, tm, c)
		var want crypto.MoneyMovementReceipt
		require.NoError(t, tm.GetQuerier(ctx).QueryRow(ctx, `SELECT v.tx_hash,v.event_kind,v.event_index
			FROM doc_crypto_custody_receipts cr JOIN reg_crypto_transfer_verifications v ON v.id=cr.verification_id WHERE cr.id=$1`, receipt).
			Scan(&want.TxHash, &want.EventKind, &want.EventIndex))
		repo := money_movement_repo.New()
		stored, err := repo.BuildTreasuryIntent(ctx, tenant.GetTenantID(ctx), f.doc.ID)
		require.NoError(t, err)
		require.Equal(t, crypto.SigningPurposeReceiptRefund, stored.Purpose)
		require.Equal(t, &want, stored.Receipt)
		created, err := repo.BuildTreasuryIntentForCreate(ctx, tenant.GetTenantID(ctx), f.doc)
		require.NoError(t, err)
		require.Equal(t, &want, created.Receipt)

		// The sender's proof request names the same transfer (P001 I5).
		transfer, err := crypto_repo.NewTreasuryWorkflowRepo().GetRefundTransfer(ctx, receipt)
		require.NoError(t, err)
		require.Equal(t, cryptoapp.RefundTransfer{NetworkCode: stored.NetworkCode, TxHash: want.TxHash, EventKind: want.EventKind,
			EventIndex: want.EventIndex}, transfer)

		revenue := newTreasuryFinalFixture(t, ctx, tm, c)
		plain, err := repo.BuildTreasuryIntent(ctx, tenant.GetTenantID(ctx), revenue.doc.ID)
		require.NoError(t, err)
		require.Nil(t, plain.Receipt, "a revenue withdrawal names no receipt")
	})
}
