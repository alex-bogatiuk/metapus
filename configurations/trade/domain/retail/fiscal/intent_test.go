package fiscal

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestIrreversibleCalls(t *testing.T) {
	i := Intent{Request: Request{Connection: Connection{Drive: "9999078900005430"}, Card: 25}, Result: Result{Payment: Ready, Fiscal: Ready}}
	require.NoError(t, i.Begin(Pay, ""))
	require.Error(t, i.Begin(Pay, ""))
	require.False(t, i.CanVoid())
	require.Error(t, i.Begin(Register, ""))
	i.Complete(Pay, Evidence{State: Held, Ref: "bank-1"})
	require.NoError(t, i.Begin(Capture, ""))
	i.Complete(Capture, Evidence{State: Unknown})
	require.NoError(t, i.Begin(CheckPayment, ""))
	i.Complete(CheckPayment, Evidence{State: Held, Ref: "bank-1"})
	require.Error(t, i.Begin(Cancel, ""))
	require.Error(t, i.Begin(Capture, ""))
	i.Complete(CheckPayment, Evidence{State: Confirmed, Ref: "bank-1"})
	require.NoError(t, i.Begin(Register, ""))
	require.Error(t, i.Begin(Register, ""))
	require.Error(t, i.Begin(Pay, ""))
	require.Error(t, i.RetryReceipt())
	i.Complete(Register, Evidence{State: Pending, Ref: "ticket"})
	require.Error(t, i.Begin(CheckReceipt, "other"))
	require.NoError(t, i.Begin(CheckReceipt, ""))
	doc := &Document{Drive: i.Drive, Number: "1", Sign: "9", Device: "01", Date: "2026-12-01T10:01:02"}
	i.Complete(CheckReceipt, Evidence{State: Confirmed, Document: doc, Ref: "other"})
	require.False(t, i.CanApply())
	i.Complete(CheckReceipt, Evidence{State: Confirmed, Document: doc, Ref: "ticket"})
	i.Complete(CheckReceipt, Evidence{State: Failed, Ref: "ticket"})
	require.True(t, i.CanApply())
	require.Error(t, i.RetryReceipt())
	i.Applied = true
	require.False(t, i.CanApply())
	for _, step := range []Step{Pay, Capture, Cancel, CheckPayment, Register, CheckReceipt} {
		require.Error(t, i.Begin(step, ""))
	}
}

func TestStopBeforeHold(t *testing.T) {
	i := Intent{Request: Request{Card: 15}, Result: Result{Payment: Pending, Fiscal: Ready, BankRef: "bank-1", CancelRequested: true}}
	require.False(t, i.CanVoid())
	i.Complete(CheckPayment, Evidence{State: Held, Ref: "bank-1"})
	require.Error(t, i.Begin(Capture, ""))
	require.NoError(t, i.Begin(Cancel, ""))
	i.Complete(Cancel, Evidence{State: Unknown})
	require.False(t, i.CanVoid())
	i.Complete(CheckPayment, Evidence{State: Cancelled, Ref: "bank-1"})
	require.True(t, i.CanVoid())
	require.Error(t, i.Begin(Register, ""))
	require.False(t, ValidRef("1000000000000000"))
	require.False(t, ValidRef("../refund"))
}
