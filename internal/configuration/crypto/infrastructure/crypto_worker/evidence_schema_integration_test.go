//go:build integration

package crypto_worker

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/infrastructure/storage/postgres/crypto_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/logger"
)

func TestChainObservationRejectsImplicitPayload(t *testing.T) {
	f := newPaymentE2EFixture(t)
	event := f.transfer(100, e2eBlockHash("b"), crypto.FinalityProvisional)
	repo := crypto_repo.NewChainObservationRepo()
	event.DecoderVersion = 0
	payload, err := json.Marshal(event)
	require.NoError(t, err)
	processor := &CryptoProcessor{
		log: logger.Default(), workerID: "implicit-payload-test",
		eventProcessor: crypto.NewEventProcessor(crypto.EventProcessorConfig{
			TxManager: contextTxManager{},
			ExpectedTransfers: captureExpectedTransfer(func(context.Context, crypto.BlockchainEvent) (bool, error) {
				t.Fatal("invalid persisted event reached the event processor")
				return true, nil
			}),
		}),
	}
	// Insert at the storage boundary to exercise replay of malformed JSONB.
	var observationID id.ID
	require.NoError(t, f.pool.QueryRow(f.ctx, `INSERT INTO reg_crypto_chain_observations
		(network_id,source_stream,tx_hash,event_kind,event_index,block_number,block_hash,payload_hash,payload,status,attempts,lease_owner,lease_expires_at)
		VALUES($1,'test',$2,$3,$4,$5,$6,'implicit-schema',$7::jsonb,'processing',1,$8,$9) RETURNING id`,
		event.NetworkID, event.TxHash, event.EventKind, event.EventIndex, event.BlockNumber, event.BlockHash,
		string(payload), processor.workerID, time.Now().Add(time.Minute)).Scan(&observationID))
	var observation crypto_repo.ChainObservation
	observation.ID, observation.NetworkID, observation.Attempts = observationID, f.network, 1
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT payload FROM reg_crypto_chain_observations WHERE id=$1`, observationID).Scan(&observation.Payload))
	require.NoError(t, processor.processClaimedChainObservation(f.ctx, repo, observation))
	var status, lastError string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT status,last_error FROM reg_crypto_chain_observations WHERE id=$1`, observationID).Scan(&status, &lastError))
	require.Equal(t, "pending", status)
	require.Contains(t, lastError, crypto.ErrDecoderVersionConflict.Error())
}
