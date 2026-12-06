//go:build integration

package crypto_worker

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/infrastructure/storage/postgres/crypto_repo"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/logger"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

// A permanently undecodable observation must be dead-lettered on its 8th
// failed attempt: needs_review and one open network hold commit together.
func TestBrokenChainObservationNeedsReviewOpensNetworkHold(t *testing.T) {
	runSweepCoordinationFixture(t, true, func(ctx context.Context, tm *sdktest.TxManager, f sweepCoordinationFixture) {
		pool, err := pgxpool.New(ctx, os.Getenv("METAPUS_TEST_DATABASE_DSN"))
		require.NoError(t, err)
		t.Cleanup(pool.Close)
		// Payload is immutable once captured, so the broken evidence is inserted
		// as it would arrive: a JSON shape BlockchainEvent can never decode.
		var observation crypto_repo.ChainObservation
		require.NoError(t, pool.QueryRow(ctx, `INSERT INTO reg_crypto_chain_observations
 (network_id,source_stream,tx_hash,event_kind,event_index,block_number,block_hash,payload_hash,payload)
 VALUES ($1::uuid,'contract_log:',$2,'contract_log',0,10,$3,$4,jsonb_build_object('networkId',$1::uuid::text,'txHash',$2::text,'decoderVersion','broken'))
 RETURNING id,payload`, f.network, strings.Repeat("c", 64), strings.Repeat("d", 64), strings.Repeat("e", 64)).Scan(&observation.ID, &observation.Payload))
		observation.NetworkID = f.network
		repo := crypto_repo.NewChainObservationRepo()
		processor := &CryptoProcessor{workerID: "observation-review-test", log: logger.Default(),
			eventProcessor: crypto.NewEventProcessor(crypto.EventProcessorConfig{TxManager: tm})}
		for attempt := 1; attempt <= 8; attempt++ {
			_, err := pool.Exec(ctx, `UPDATE reg_crypto_chain_observations SET status='processing',attempts=$3,lease_owner=$2,lease_expires_at=clock_timestamp()+interval '1 hour' WHERE id=$1`, observation.ID, processor.workerID, attempt)
			require.NoError(t, err)
			observation.Attempts = attempt
			require.NoError(t, processor.processClaimedChainObservation(ctx, repo, observation))
			var status, lastError string
			require.NoError(t, pool.QueryRow(ctx, `SELECT status,last_error FROM reg_crypto_chain_observations WHERE id=$1`, observation.ID).Scan(&status, &lastError))
			require.NotEmpty(t, lastError)
			if attempt < 8 {
				require.Equal(t, "pending", status, "attempt %d", attempt)
			} else {
				require.Equal(t, "needs_review", status)
			}
		}
		var holds int
		var reason, ownerType, ownerID, status string
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) OVER (),reason,owner_type,owner_id,status FROM reg_crypto_network_holds WHERE network_id=$1`, f.network).
			Scan(&holds, &reason, &ownerType, &ownerID, &status))
		require.Equal(t, 1, holds)
		require.Equal(t, "chain_observation_needs_review", reason)
		require.Equal(t, "chain_observation", ownerType)
		require.Equal(t, observation.ID.String(), ownerID)
		require.Equal(t, "open", status)
	})
}
