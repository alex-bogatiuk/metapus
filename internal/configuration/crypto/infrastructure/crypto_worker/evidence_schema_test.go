package crypto_worker

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/domain/documents/crypto_payment"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/logger"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/tx"
)

func TestExpectedInboxTransferKeepsPayloadIdentity(t *testing.T) {
	traceIndex, callIndex := int64(4), int64(0)
	event := crypto.BlockchainEvent{
		NetworkID: id.New(), TxHash: strings.Repeat("a", 64),
		EventKind: crypto.EventKindInternalValue, DecoderVersion: crypto.TRONTransferEvidenceSchema,
		TraceHash: strings.Repeat("b", 64), TraceIndex: &traceIndex, CallValueIndex: &callIndex,
		Direction: crypto.TransferDirectionUnknown,
	}
	payload, err := json.Marshal(event)
	require.NoError(t, err)
	row := crypto.InboundChainEvent{Payload: payload, TxHash: event.TxHash, Confirmations: 20}
	got, err := expectedInboxTransfer(row)
	require.NoError(t, err)
	event.Direction = crypto.TransferDirectionIncoming
	event.Confirmations = 20
	require.Equal(t, event, got)

	row.Payload = nil
	_, err = expectedInboxTransfer(row)
	require.Error(t, err)
}

type confirmationPaymentRepo struct {
	crypto_payment.Repository
	payment *crypto_payment.CryptoPayment
}

func (r confirmationPaymentRepo) ClaimForConfirmation(context.Context, []crypto_payment.PaymentStatus, string, int, time.Duration) ([]*crypto_payment.CryptoPayment, error) {
	return []*crypto_payment.CryptoPayment{r.payment}, nil
}

func (r confirmationPaymentRepo) ReleaseConfirmationClaim(context.Context, id.ID, string) error {
	return nil
}

type confirmationReceiptDriver struct {
	controllerNetworkDriver
	receipt crypto.ChainReceipt
}

func (d confirmationReceiptDriver) Finality() crypto.FinalityReader { return d }
func (d confirmationReceiptDriver) Receipt(context.Context, string) (crypto.ChainReceipt, error) {
	return d.receipt, nil
}
func (d confirmationReceiptDriver) FinalizedBlock(context.Context) (int64, string, error) {
	return 0, "", nil
}
func (d confirmationReceiptDriver) CanonicalBlock(context.Context, int64) (string, error) {
	return "replacement", nil
}

type captureExpectedTransfer func(context.Context, crypto.BlockchainEvent) (bool, error)

func (f captureExpectedTransfer) RouteExpectedTransfer(ctx context.Context, event crypto.BlockchainEvent) (bool, error) {
	return f(ctx, event)
}

type inlineEvidenceTestTx struct{ tx.Manager }

func (inlineEvidenceTestTx) RunInTransaction(ctx context.Context, run func(context.Context) error) error {
	return run(ctx)
}

func TestPollConfirmationsWithoutVerifierEmitsFamilySchema(t *testing.T) {
	tests := []struct {
		name        string
		giveFamily  crypto.ChainFamily
		giveReceipt crypto.ReceiptStatus
		wantType    crypto.EventType
		wantSchema  int
		wantBlock   string
	}{
		{"EVM confirmed", crypto.ChainFamilyEVM, crypto.ReceiptSucceeded, crypto.EventTypeConfirmation, crypto.TransferEvidenceSchemaV1, "original"},
		{"EVM orphaned", crypto.ChainFamilyEVM, crypto.ReceiptPending, crypto.EventTypeReorg, crypto.TransferEvidenceSchemaV1, "replacement"},
		{"TRON confirmed", crypto.ChainFamilyTRON, crypto.ReceiptSucceeded, crypto.EventTypeConfirmation, crypto.TRONTransferEvidenceSchema, "original"},
		{"TRON orphaned", crypto.ChainFamilyTRON, crypto.ReceiptPending, crypto.EventTypeReorg, crypto.TRONTransferEvidenceSchema, "replacement"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			network := crypto.NetworkRef{ID: id.New(), NativeTokenID: id.New(), Code: "TEST", NetworkIdentifier: "test",
				Family: tt.giveFamily, RequiredConfirmations: 12, FinalityMode: crypto.FinalityByConfirmations}
			driver := confirmationReceiptDriver{
				controllerNetworkDriver: controllerNetworkDriver{network: network, capabilities: crypto.ChainFamilyCapabilities{
					Family: tt.giveFamily, WalletProvisioning: crypto.WalletProvisioningUnsupported,
					RequiredRPCRoles: []string{"test"}, ExternalResourceMode: crypto.ExternalResourceNone,
					SequenceModel: crypto.SequenceNone, CheckpointTimeUnit: crypto.CheckpointUnixMillis, TokenAccountModel: crypto.TokenAccountSameAddress,
				}},
				receipt: crypto.ChainReceipt{Status: tt.giveReceipt, BlockHeight: 100, BlockHash: "original", Canonicality: crypto.CanonicalityCanonical},
			}
			registry := crypto.NewChainDriverRegistry()
			require.NoError(t, registry.Register(driver))
			payment := &crypto_payment.CryptoPayment{NetworkID: network.ID, TxHash: "tx", EventKind: string(crypto.EventKindNativeValue), BlockNumber: 100, BlockHash: "original"}
			var events []crypto.BlockchainEvent
			processor := &CryptoProcessor{
				log: logger.Default(), paymentRepo: confirmationPaymentRepo{payment: payment}, drivers: registry,
				eventProcessor: crypto.NewEventProcessor(crypto.EventProcessorConfig{
					TxManager: inlineEvidenceTestTx{},
					ExpectedTransfers: captureExpectedTransfer(func(_ context.Context, event crypto.BlockchainEvent) (bool, error) {
						events = append(events, event)
						return true, nil
					}),
				}),
			}
			require.NoError(t, processor.pollConfirmations(t.Context()))
			require.Len(t, events, 1)
			event := events[0]
			require.Equal(t, tt.wantSchema, event.DecoderVersion)
			require.Equal(t, tt.wantType, event.EventType)
			require.Equal(t, tt.wantBlock, event.BlockHash)
			require.NoError(t, event.ValidateEvidenceForm())
		})
	}
}
