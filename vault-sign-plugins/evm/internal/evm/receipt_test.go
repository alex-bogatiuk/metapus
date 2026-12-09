package evm

import (
	"strings"
	"testing"
)

// A refund names the incoming transfer it returns, so the policy server
// could check it; nothing else may name one.
func TestRefundIntentNamesItsReceipt(t *testing.T) {
	good := &MoneyMovementReceipt{TxHash: "0xc0ffee", EventKind: "contract_log", EventIndex: 7}
	if err := validReceipt(MoneyMovementIntent{Purpose: PurposeRefund, Receipt: good}); err != nil {
		t.Fatal(err)
	}
	for name, receipt := range map[string]*MoneyMovementReceipt{
		"missing":        nil,
		"internal value": {TxHash: "0xc0ffee", EventKind: "internal_value"},
		"empty hash":     {EventKind: "native_value"},
		"negative index": {TxHash: "0xc0ffee", EventKind: "contract_log", EventIndex: -1},
	} {
		if err := validReceipt(MoneyMovementIntent{Purpose: PurposeRefund, Receipt: receipt}); err == nil || !strings.Contains(err.Error(), "incoming transfer") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := validReceipt(MoneyMovementIntent{Purpose: "withdrawal", Receipt: good}); err == nil {
		t.Fatal("a withdrawal must not name a receipt")
	}
}
