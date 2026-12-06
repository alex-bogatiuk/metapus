//go:build integration

package crypto_repo

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/domain/documents/crypto_payment"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func seedEvidenceNetwork(t *testing.T, ctx context.Context, pool *pgxpool.Pool, family crypto.ChainFamily) id.ID {
	t.Helper()
	network := id.New()
	_, err := pool.Exec(ctx, `INSERT INTO cat_blockchain_networks(id,code,name,chain_family,network_identifier,native_token_symbol,native_decimals)
		VALUES($1,$2,'Explicit evidence fixture',$3,$2,'NATIVE',6)`, network, id.Compact(network), family)
	require.NoError(t, err)
	return network
}

func schemaTestEvent(network id.ID, version int) crypto.BlockchainEvent {
	return crypto.BlockchainEvent{
		NetworkID: network, TxHash: strings.Repeat("a", 64),
		EventKind: crypto.EventKindNativeValue, EventType: crypto.EventTypeTransfer, DecoderVersion: version,
		FromAddress: "sender", ToAddress: "receiver", Amount: types.MustRawAmount("23"),
		BlockNumber: 100, BlockHash: strings.Repeat("b", 64), Confirmations: 20, RequiredConfs: 19,
		Finality: crypto.FinalitySolidified, Canonicality: crypto.CanonicalityCanonical, Timestamp: time.Unix(1750000000, 0).UTC(),
	}
}

func schemaTestProof(event crypto.BlockchainEvent) crypto.TransferVerification {
	return crypto.TransferVerification{
		Event: event, DecoderVersion: event.DecoderVersion, VerifiedAt: time.Unix(1750000030, 0).UTC(),
		Outcome: "verified", ExecutionStatus: crypto.ReceiptSucceeded,
		Sources: []crypto.VerificationSource{
			{ProviderID: "one", LatestProviderID: "one", TrustGroup: "one", Digest: "digest", SourceDigest: "source", HeadHash: "head", HeadHeight: 119, DecoderVersion: event.DecoderVersion},
			{ProviderID: "two", LatestProviderID: "two", TrustGroup: "two", Digest: "digest", SourceDigest: "source", HeadHash: "head", HeadHeight: 119, DecoderVersion: event.DecoderVersion},
		},
	}
}

func TestEvidenceSchemaObservationCaptureRejectsImplicitForm(t *testing.T) {
	ctx, pool := amlTestDatabase(t)
	repo := NewChainObservationRepo()
	tests := []struct {
		name, wantStatus string
		capture          func(context.Context, crypto.BlockchainEvent) error
	}{
		{"Capture", "pending", repo.Capture},
		{"CaptureShadow", "processed", repo.CaptureShadow},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			network := seedEvidenceNetwork(t, ctx, pool, crypto.ChainFamilyEVM)
			valid := schemaTestEvent(network, crypto.TransferEvidenceSchemaV1)
			noSchema := valid
			noSchema.DecoderVersion = 0
			require.ErrorIs(t, tt.capture(ctx, noSchema), crypto.ErrDecoderVersionConflict)
			noKind := valid
			noKind.EventKind = ""
			require.ErrorIs(t, tt.capture(ctx, noKind), crypto.ErrInvalidEventKind)
			var count int
			require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM reg_crypto_chain_observations WHERE network_id=$1`, network).Scan(&count))
			require.Zero(t, count)

			require.NoError(t, tt.capture(ctx, valid))
			var schema, status string
			require.NoError(t, pool.QueryRow(ctx, `SELECT payload->>'decoderVersion',status FROM reg_crypto_chain_observations WHERE network_id=$1`, network).Scan(&schema, &status))
			require.Equal(t, "1", schema)
			require.Equal(t, tt.wantStatus, status)
		})
	}

	network := seedEvidenceNetwork(t, ctx, pool, crypto.ChainFamilyEVM)
	_, err := pool.Exec(ctx, `INSERT INTO reg_crypto_chain_observations(network_id,source_stream,tx_hash,event_kind,event_index,block_number,block_hash,payload_hash,payload)
		VALUES($1,'test','tx','other',0,1,'block','payload','{}')`, network)
	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "23514", pgErr.Code)
	require.Equal(t, "reg_crypto_chain_observations_event_kind_check", pgErr.ConstraintName)
}

func TestEvidenceSchemaVerificationFollowsNetworkFamily(t *testing.T) {
	ctx, pool := amlTestDatabase(t)
	evm := seedEvidenceNetwork(t, ctx, pool, crypto.ChainFamilyEVM)
	tron := seedEvidenceNetwork(t, ctx, pool, crypto.ChainFamilyTRON)
	tronWithIngestion := seedEvidenceNetwork(t, ctx, pool, crypto.ChainFamilyTRON)
	ton := seedEvidenceNetwork(t, ctx, pool, crypto.ChainFamilyTON)
	_, err := pool.Exec(ctx, `INSERT INTO sys_crypto_block_ingestion(network_id,start_height,start_hash,start_timestamp,mode,decoder_version)
		VALUES($1,0,'fixture',0,'shadow',$2)`, tronWithIngestion, crypto.TRONTransferEvidenceSchema)
	require.NoError(t, err)

	tests := []struct {
		name        string
		giveNetwork id.ID
		giveSchema  int
		want        error
	}{
		{"EVM schema 1", evm, crypto.TransferEvidenceSchemaV1, nil},
		{"EVM schema 2", evm, crypto.TRONTransferEvidenceSchema, crypto.ErrDecoderVersionConflict},
		{"TRON without ingestion schema 1", tron, crypto.TransferEvidenceSchemaV1, crypto.ErrDecoderVersionConflict},
		{"TRON without ingestion schema 2", tron, crypto.TRONTransferEvidenceSchema, crypto.ErrDecoderVersionConflict},
		{"TRON with ingestion schema 2", tronWithIngestion, crypto.TRONTransferEvidenceSchema, nil},
		{"TRON with ingestion schema 1", tronWithIngestion, crypto.TransferEvidenceSchemaV1, crypto.ErrDecoderVersionConflict},
		{"unsupported TON", ton, crypto.TransferEvidenceSchemaV1, crypto.ErrUnsupportedEvidenceFamily},
		{"network missing", id.New(), crypto.TransferEvidenceSchemaV1, pgx.ErrNoRows},
	}
	repo := NewBlockIngestionRepo()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event := schemaTestEvent(tt.giveNetwork, tt.giveSchema)
			// A rejected proof must not deduplicate against an earlier valid proof.
			event.TxHash = id.Compact(id.New())
			proof := schemaTestProof(event)
			require.NoError(t, proof.Validate())
			proofID, err := repo.SaveVerification(ctx, proof)
			require.ErrorIs(t, err, tt.want)
			if tt.want != nil {
				require.True(t, id.IsNil(proofID))
				var count int
				require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM reg_crypto_transfer_verifications WHERE network_id=$1 AND tx_hash=$2`,
					tt.giveNetwork, event.TxHash).Scan(&count))
				require.Zero(t, count)
				return
			}
			var stored int
			require.NoError(t, pool.QueryRow(ctx, `SELECT (evidence->>'decoderVersion')::int FROM reg_crypto_transfer_verifications WHERE id=$1`, proofID).Scan(&stored))
			require.Equal(t, tt.giveSchema, stored)
		})
	}
}

func TestEvidenceSchemaExpectedTransferCarriesFamilySchema(t *testing.T) {
	ctx, pool := amlTestDatabase(t)
	repo := NewBlockIngestionRepo()
	tests := []struct {
		name       string
		giveFamily crypto.ChainFamily
		giveKind   crypto.EventKind
		standard   string
		contract   string
		wantSchema int
	}{
		{"EVM native", crypto.ChainFamilyEVM, crypto.EventKindNativeValue, "native", "", crypto.TransferEvidenceSchemaV1},
		{"TRON log", crypto.ChainFamilyTRON, crypto.EventKindContractLog, "trc20", "contract", crypto.TRONTransferEvidenceSchema},
		{"TRON internal", crypto.ChainFamilyTRON, crypto.EventKindInternalValue, "native", "", crypto.TRONTransferEvidenceSchema},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			network := seedEvidenceNetwork(t, ctx, pool, tt.giveFamily)
			wallet, token := id.New(), id.New()
			event := schemaTestEvent(network, tt.wantSchema)
			event.EventKind, event.TokenContract = tt.giveKind, tt.contract
			_, err := pool.Exec(ctx, `INSERT INTO cat_tokens(id,code,name,network_id,symbol,decimal_places,token_standard,contract_address)
				VALUES($1,$2,'Evidence token',$3,'TOKEN',6,$4,$5)`, token, id.Compact(token), network, tt.standard, tt.contract)
			require.NoError(t, err)
			_, err = pool.Exec(ctx, `INSERT INTO cat_wallets(id,code,name,network_id,address,vault_key_id)
				VALUES($1,$2,'Evidence wallet',$3,$4,'fixture')`, wallet, id.Compact(wallet), network, event.ToAddress)
			require.NoError(t, err)
			payment := &crypto_payment.CryptoPayment{
				NetworkID: network, WalletID: wallet, TokenID: token, TxHash: event.TxHash, EventKind: string(event.EventKind),
				EventIndex: event.EventIndex, FromAddress: event.FromAddress, Amount: event.Amount,
				BlockNumber: event.BlockNumber, BlockHash: event.BlockHash, RequiredConfs: event.RequiredConfs,
			}
			expected := func() (crypto.BlockchainEvent, error) {
				return repo.ExpectedAccountingTransfer(ctx, accountingPaymentBasis(payment))
			}
			if tt.giveKind != crypto.EventKindInternalValue {
				got, err := expected()
				require.NoError(t, err)
				require.Equal(t, tt.wantSchema, got.DecoderVersion)
				if tt.giveFamily == crypto.ChainFamilyEVM {
					// An explicit ingestion schema lets the test distinguish the
					// stored proof version from the EVM family default.
					_, err = pool.Exec(ctx, `INSERT INTO sys_crypto_block_ingestion(network_id,start_height,start_hash,start_timestamp,mode,decoder_version)
						VALUES($1,0,'fixture',0,'shadow',$2)`, network, crypto.TRONTransferEvidenceSchema)
					require.NoError(t, err)
					event.DecoderVersion = crypto.TRONTransferEvidenceSchema
					proofID, err := repo.SaveVerification(ctx, schemaTestProof(event))
					require.NoError(t, err)
					payment.VerificationID = &proofID
					got, err = expected()
					require.NoError(t, err)
					require.Equal(t, event.DecoderVersion, got.DecoderVersion)
				}
				return
			}

			_, err = expected()
			require.ErrorIs(t, err, pgx.ErrNoRows)
			row, err := crypto.NewInboundChainEvent(event, &wallet, &token)
			require.NoError(t, err)
			stored, inserted, err := NewChainEventInboxRepo().Upsert(ctx, row)
			require.NoError(t, err)
			require.True(t, inserted)
			_, err = expected()
			require.ErrorContains(t, err, "trace identity")

			traceIndex, callIndex := int64(4), int64(0)
			event.TraceHash, event.TraceIndex, event.CallValueIndex = strings.Repeat("c", 64), &traceIndex, &callIndex
			payload, err := json.Marshal(event)
			require.NoError(t, err)
			_, err = pool.Exec(ctx, `UPDATE reg_crypto_inbound_chain_events SET payload=$2::jsonb WHERE id=$1`, stored.ID, string(payload))
			require.NoError(t, err)
			got, err := expected()
			require.NoError(t, err)
			require.Equal(t, tt.wantSchema, got.DecoderVersion)
			require.Equal(t, event.TraceHash, got.TraceHash)
			require.Equal(t, event.TraceIndex, got.TraceIndex)
			require.Equal(t, event.CallValueIndex, got.CallValueIndex)
			require.Equal(t, event.EconomicsHash(), got.EconomicsHash())

			_, err = pool.Exec(ctx, `INSERT INTO sys_crypto_block_ingestion(network_id,start_height,start_hash,start_timestamp,mode,decoder_version)
				VALUES($1,0,'fixture',0,'shadow',$2)`, network, tt.wantSchema)
			require.NoError(t, err)
			proof := schemaTestProof(event)
			proof.Event.TraceHash = strings.Repeat("d", 64)
			proofID, err := repo.SaveVerification(ctx, proof)
			require.NoError(t, err)
			payment.VerificationID = &proofID
			got, err = expected()
			require.NoError(t, err)
			require.Equal(t, proof.DecoderVersion, got.DecoderVersion)
			require.Equal(t, proof.Event.TraceHash, got.TraceHash)
			require.Equal(t, proof.Event.TraceIndex, got.TraceIndex)
			require.Equal(t, proof.Event.CallValueIndex, got.CallValueIndex)
		})
	}
}

func TestRouteExpectedTransferRejectsInvalidEventKind(t *testing.T) {
	ctx, _ := amlTestDatabase(t)
	event := schemaTestEvent(id.New(), crypto.TransferEvidenceSchemaV1)
	for _, kind := range []crypto.EventKind{"", "other"} {
		event.EventKind = kind
		require.NoError(t, postgres.MustGetTxManager(ctx).RunInTransaction(ctx, func(txCtx context.Context) error {
			matched, err := NewExpectedTransferRepo().RouteExpectedTransfer(txCtx, event)
			require.False(t, matched)
			require.ErrorIs(t, err, crypto.ErrInvalidEventKind)
			return nil
		}))
	}
}
