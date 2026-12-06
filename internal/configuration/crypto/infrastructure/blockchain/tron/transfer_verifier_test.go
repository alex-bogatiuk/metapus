package tron

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func TestExpectedTransferLocatorRequiresUniqueEconomics(t *testing.T) {
	for _, duplicate := range []bool{false, true} {
		block, receipts := blockFixture(t, 10, true)
		log := TransactionLog{Address: testTokenHex, Topics: []string{transferTopic, strings.Repeat("0", 24) + testFromHex[2:], strings.Repeat("0", 24) + testToHex[2:]}, Data: fmt.Sprintf("%064x", 100)}
		receipts[0].Log = []TransactionLog{{Topics: []string{"other"}}, log}
		if duplicate {
			receipts[0].Log = append(receipts[0].Log, log)
		}
		data, err := assembleBlock(block, receipts)
		require.NoError(t, err)
		d := Driver{network: crypto.NetworkRef{ID: id.New()}}
		events, err := decodeTransfers(d.network, data, crypto.FinalitySolidified, 21)
		require.NoError(t, err)
		expected := events[1]
		expected.EventIndex = -1
		sources := []crypto.VerificationSource{
			{ProviderID: "one", TrustGroup: "one", LatestProviderID: "one", Digest: data.Digest, SourceDigest: data.SourceDigest, DecoderVersion: 2, HeadHeight: 30, HeadHash: "head"},
			{ProviderID: "two", TrustGroup: "two", LatestProviderID: "two", Digest: data.Digest, SourceDigest: data.SourceDigest, DecoderVersion: 2, HeadHeight: 30, HeadHash: "head"},
		}
		proof, found, err := d.matchVerifiedTransfer(expected, data, sources)
		if duplicate {
			require.ErrorIs(t, err, crypto.ErrVerificationMismatch)
			require.False(t, found)
			continue
		}
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, int64(1), proof.Event.EventIndex)
		require.NotNil(t, proof.AccountingIdentity)
		require.NoError(t, proof.Validate())
	}
}

func TestTRONVerifierRejectsImplicitSchema(t *testing.T) {
	network := crypto.NetworkRef{ID: id.New(), Family: crypto.ChainFamilyTRON}
	// The driver has no RPC pool, so reaching a block read panics.
	driver := &Driver{network: network}
	tests := []struct {
		name       string
		giveSchema int
		giveKind   crypto.EventKind
		want       error
	}{
		{"native missing schema", 0, crypto.EventKindNativeValue, crypto.ErrDecoderVersionConflict},
		{"native foreign schema", crypto.TransferEvidenceSchemaV1, crypto.EventKindNativeValue, crypto.ErrDecoderVersionConflict},
		{"log missing schema", 0, crypto.EventKindContractLog, crypto.ErrDecoderVersionConflict},
		{"log foreign schema", crypto.TransferEvidenceSchemaV1, crypto.EventKindContractLog, crypto.ErrDecoderVersionConflict},
		{"missing kind", crypto.TRONTransferEvidenceSchema, "", crypto.ErrInvalidEventKind},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event := crypto.BlockchainEvent{
				NetworkID: network.ID, TxHash: strings.Repeat("a", 64),
				EventKind: tt.giveKind, DecoderVersion: tt.giveSchema, Amount: types.MustRawAmount("1"),
				FromAddress: testFromHex, ToAddress: testToHex, BlockNumber: 10,
			}
			_, err := driver.VerifyTransfer(t.Context(), event)
			require.ErrorIs(t, err, tt.want)
		})
	}

	t.Run("complete internal trace", func(t *testing.T) {
		block, receipts := blockFixture(t, 10, false)
		receipts[0].InternalTransactions = []InternalTransaction{traceFixture(t, "call", "b", 23)}
		data, err := assembleBlock(block, receipts)
		require.NoError(t, err)
		events, err := decodeTransfers(network, data, crypto.FinalitySolidified, 21)
		require.NoError(t, err)
		require.Len(t, events, 2)
		expected := events[1]
		require.Equal(t, crypto.EventKindInternalValue, expected.EventKind)
		require.NotEmpty(t, expected.TraceHash)
		require.NotNil(t, expected.TraceIndex)
		require.NotNil(t, expected.CallValueIndex)

		var receiptCalls atomic.Int32
		first := rpcBlockServer(t, block, receipts, "", &receiptCalls)
		defer first.Close()
		second := rpcBlockServer(t, block, receipts, "", &receiptCalls)
		defer second.Close()
		urls := []string{first.URL, second.URL}
		driver := &Driver{network: network, rpc: newTestRPCPool(t, urls, urls)}
		proof, err := driver.VerifyTransfer(t.Context(), expected)
		require.NoError(t, err)
		require.Len(t, proof.Sources, 2)
		require.Equal(t, expected.EconomicsHash(), proof.Event.EconomicsHash())
	})
}
