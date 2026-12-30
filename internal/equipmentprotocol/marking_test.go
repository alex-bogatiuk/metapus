package equipmentprotocol_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
)

func TestD01MarkingCheck(t *testing.T) {
	c := claim(t, "status")
	c.Operation = p.MarkingCheck
	m := p.MarkingRequest{Checkout: id.New(), Revision: "rev-1", Code: "5Xy\x1d93bCde", QuantityScaled: 45000, Unit: "112"}
	c.Payload, _ = json.Marshal(m)
	fp, err := c.ComputeFingerprint()
	require.NoError(t, err)
	c.Fingerprint = fp
	stored, err := c.Marking()
	require.NoError(t, err)
	require.Equal(t, m, stored)
	m.QuantityScaled++
	c.Payload, _ = json.Marshal(m)
	next, err := c.ComputeFingerprint()
	require.NoError(t, err)
	require.NotEqual(t, fp, next)
	c.Payload, _ = json.Marshal(stored)
	e := p.MarkingEvidence{PhysicalID: "EMU", CheckedAt: time.Now().UTC(), Reference: "check-1", Decision: "deny", Source: "emulator.local"}
	r := p.Result{Attempt: c.Attempt, Outcome: p.Succeeded, Code: p.MarkingChecked}
	for _, tt := range []struct {
		decision string
		valid    bool
	}{{"allow", true}, {"deny", true}, {"", false}, {"unknown", false}} {
		e.Decision = tt.decision
		r.Result, _ = json.Marshal(e)
		raw, _ := json.Marshal(r)
		_, err := p.DecodeResult(raw, c, p.Prior{PhysicalID: e.PhysicalID})
		require.Equal(t, tt.valid, err == nil)
		_, err = p.DecodeResult(raw, c, p.Prior{PhysicalID: "OTHER"})
		require.Error(t, err)
	}
}

func TestD01NoDecisionOnTimeoutOrExpiredResult(t *testing.T) {
	now := time.Now().UTC()
	evidence := p.MarkingEvidence{PhysicalID: "EMU", CheckedAt: now, Source: "emulator.online", Reference: "check-1", Decision: "allow"}
	require.True(t, evidence.Fresh(now, now))
	require.False(t, evidence.Fresh(now, now.Add(time.Minute+time.Nanosecond)))
	require.False(t, evidence.Fresh(now.Add(time.Second), now.Add(time.Second)))
	require.False(t, evidence.Fresh(now.Add(-time.Hour), now.Add(-time.Second)))
	c := claim(t, "status")
	c.Operation = p.MarkingCheck
	r := p.Result{Attempt: c.Attempt, Outcome: p.Failed, Code: p.Timeout}
	raw, err := json.Marshal(r)
	require.NoError(t, err)
	result, err := p.DecodeResult(raw, c, p.Prior{PhysicalID: "EMU"})
	require.NoError(t, err)
	require.Empty(t, result.Result)
	r.Outcome = p.Succeeded
	r.Code = p.MarkingChecked
	raw, _ = json.Marshal(r)
	_, err = p.DecodeResult(raw, c, p.Prior{PhysicalID: "EMU"})
	require.Error(t, err)
}
