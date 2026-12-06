package crypto

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func TestTransferEvidenceKeepsOrdinaryEconomicsAndBindsInternalTrace(t *testing.T) {
	event := BlockchainEvent{TxHash: strings.Repeat("a", 64), EventKind: EventKindNativeValue, DecoderVersion: TransferEvidenceSchemaV1, FromAddress: "from", ToAddress: "to", Amount: types.NewRawAmountFromInt64(23)}
	original := event.EconomicsHash()
	event.DecoderVersion = TRONTransferEvidenceSchema
	require.Equal(t, original, event.EconomicsHash())
	event.EventKind = EventKindContractLog
	event.DecoderVersion = TransferEvidenceSchemaV1
	original = event.EconomicsHash()
	event.DecoderVersion = TRONTransferEvidenceSchema
	require.Equal(t, original, event.EconomicsHash())
	event.EventKind = EventKindInternalValue
	event.TraceHash = strings.Repeat("a", 64)
	index := int64(0)
	event.CallValueIndex = &index
	original = event.EconomicsHash()
	rawPosition := int64(99)
	event.TraceIndex = &rawPosition
	require.Equal(t, original, event.EconomicsHash(), "source position is audit-only")
	event.TraceHash = strings.Repeat("b", 64)
	require.NotEqual(t, original, event.EconomicsHash(), "same amount and scalar index cannot alias another trace")
}

func TestTransferEvidenceSchemaForFixesSchemaByFamily(t *testing.T) {
	schema, err := TransferEvidenceSchemaFor(ChainFamilyTRON)
	require.NoError(t, err)
	require.Equal(t, TRONTransferEvidenceSchema, schema)
	schema, err = TransferEvidenceSchemaFor(ChainFamilyEVM)
	require.NoError(t, err)
	require.Equal(t, TransferEvidenceSchemaV1, schema)
	for _, family := range []ChainFamily{ChainFamilyTON, ChainFamilySolana, "", "Tron"} {
		_, err = TransferEvidenceSchemaFor(family)
		require.ErrorIs(t, err, ErrUnsupportedEvidenceFamily, family)
	}
}

func TestValidateEvidenceFormRequiresSchemaAndKind(t *testing.T) {
	tests := []struct {
		name       string
		giveSchema int
		giveKind   EventKind
		want       error
	}{
		{"EVM native", TransferEvidenceSchemaV1, EventKindNativeValue, nil},
		{"EVM log", TransferEvidenceSchemaV1, EventKindContractLog, nil},
		{"TRON native", TRONTransferEvidenceSchema, EventKindNativeValue, nil},
		{"TRON log", TRONTransferEvidenceSchema, EventKindContractLog, nil},
		{"TRON internal", TRONTransferEvidenceSchema, EventKindInternalValue, nil},
		{"missing schema", 0, EventKindNativeValue, ErrDecoderVersionConflict},
		{"unknown schema", 3, EventKindNativeValue, ErrDecoderVersionConflict},
		{"negative schema", -1, EventKindNativeValue, ErrDecoderVersionConflict},
		{"schema 1 internal", TransferEvidenceSchemaV1, EventKindInternalValue, ErrDecoderVersionConflict},
		{"missing kind", TransferEvidenceSchemaV1, "", ErrInvalidEventKind},
		{"unknown kind", TransferEvidenceSchemaV1, "other", ErrInvalidEventKind},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event := BlockchainEvent{DecoderVersion: tt.giveSchema, EventKind: tt.giveKind}
			require.ErrorIs(t, event.ValidateEvidenceForm(), tt.want)
		})
	}
}

func TestTransferVerificationRejectsImplicitSchema(t *testing.T) {
	tests := []struct {
		name       string
		giveSchema int
		change     func(*TransferVerification)
		want       error
	}{
		{"EVM explicit", TransferEvidenceSchemaV1, nil, nil},
		{"TRON explicit", TRONTransferEvidenceSchema, nil, nil},
		{"absence explicit", TransferEvidenceSchemaV1, func(v *TransferVerification) {
			v.Event.Canonicality, v.Event.EventType = CanonicalityOrphaned, EventTypeReorg
			v.Outcome, v.ExecutionStatus = "absent", ReceiptPending
		}, nil},
		{"omitted event schema", TransferEvidenceSchemaV1, func(v *TransferVerification) { v.Event.DecoderVersion = 0 }, ErrDecoderVersionConflict},
		{"omitted second source schema", TransferEvidenceSchemaV1, func(v *TransferVerification) { v.Sources[1].DecoderVersion = 0 }, ErrDecoderVersionConflict},
		{"TRON source in EVM proof", TransferEvidenceSchemaV1, func(v *TransferVerification) { v.Sources[1].DecoderVersion = TRONTransferEvidenceSchema }, ErrDecoderVersionConflict},
		{"EVM source in TRON proof", TRONTransferEvidenceSchema, func(v *TransferVerification) { v.Sources[1].DecoderVersion = TransferEvidenceSchemaV1 }, ErrDecoderVersionConflict},
		{"omitted proof schema", TransferEvidenceSchemaV1, func(v *TransferVerification) { v.DecoderVersion = 0 }, ErrDecoderVersionConflict},
		{"mismatched proof schema", TransferEvidenceSchemaV1, func(v *TransferVerification) { v.DecoderVersion = TRONTransferEvidenceSchema }, ErrDecoderVersionConflict},
		{"omitted event kind", TransferEvidenceSchemaV1, func(v *TransferVerification) { v.Event.EventKind = "" }, ErrInvalidEventKind},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			proof := TransferVerification{
				DecoderVersion: tt.giveSchema, VerifiedAt: time.Unix(1750000000, 0), Outcome: "verified", ExecutionStatus: ReceiptSucceeded,
				Event: BlockchainEvent{
					NetworkID: id.New(), TxHash: "tx", EventKind: EventKindNativeValue, DecoderVersion: tt.giveSchema,
					FromAddress: "sender", ToAddress: "receiver", Amount: types.MustRawAmount("23"),
					BlockHash: "block", BlockNumber: 100, Confirmations: 20,
					Finality: FinalitySolidified, Canonicality: CanonicalityCanonical, EventType: EventTypeTransfer,
				},
				Sources: []VerificationSource{
					{ProviderID: "one", LatestProviderID: "one", TrustGroup: "one", Digest: "digest", SourceDigest: "source", HeadHash: "head", HeadHeight: 119, DecoderVersion: tt.giveSchema},
					{ProviderID: "two", LatestProviderID: "two", TrustGroup: "two", Digest: "digest", SourceDigest: "source", HeadHash: "head", HeadHeight: 119, DecoderVersion: tt.giveSchema},
				},
			}
			if tt.change != nil {
				tt.change(&proof)
			}
			require.ErrorIs(t, proof.Validate(), tt.want)
		})
	}

	t.Run("network fee sources may omit transfer schema", func(t *testing.T) {
		proof := networkFeeGolden()
		require.Len(t, proof.Sources, 2)
		for _, source := range proof.Sources {
			require.Zero(t, source.DecoderVersion)
		}
		require.NoError(t, proof.Validate())
		payload, err := json.Marshal(VerificationSource{})
		require.NoError(t, err)
		require.NotContains(t, string(payload), "decoderVersion")
	})
}

func TestRebuildBlockchainEventRequiresPayload(t *testing.T) {
	row := InboundChainEvent{
		TxHash: "tx", EventKind: EventKindInternalValue, Confirmations: 20, RequiredConfs: 19,
		FinalityStatus: string(FinalitySolidified), Canonicality: string(CanonicalityCanonical),
	}
	tests := []struct {
		name string
		give string
		want error
	}{
		{"empty payload", "", nil},
		{"empty object", "{}", nil},
		{"null", "null", nil},
		{"missing transaction hash", `{"eventKind":"internal_value","decoderVersion":2}`, nil},
		{"missing schema", `{"txHash":"tx","eventKind":"internal_value","decoderVersion":0}`, ErrDecoderVersionConflict},
		{"missing kind", `{"txHash":"tx","decoderVersion":2}`, ErrInvalidEventKind},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			row.Payload = json.RawMessage(tt.give)
			_, err := RebuildBlockchainEvent(row)
			require.Error(t, err)
			if tt.want != nil {
				require.ErrorIs(t, err, tt.want)
			}
		})
	}
	traceIndex, callIndex := int64(4), int64(0)
	original := BlockchainEvent{
		TxHash: "tx", EventKind: EventKindInternalValue, DecoderVersion: TRONTransferEvidenceSchema,
		TraceHash: strings.Repeat("a", 64), TraceIndex: &traceIndex, CallValueIndex: &callIndex,
		Confirmations: 1, RequiredConfs: 4, Finality: FinalityProvisional, Canonicality: CanonicalityOrphaned,
	}
	payload, err := json.Marshal(original)
	require.NoError(t, err)
	row.Payload = payload
	event, err := RebuildBlockchainEvent(row)
	require.NoError(t, err)
	original.Confirmations, original.RequiredConfs = 20, 19
	original.Finality, original.Canonicality = FinalitySolidified, CanonicalityCanonical
	require.Equal(t, original, event)
}
