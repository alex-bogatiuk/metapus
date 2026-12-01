package main

import (
	"fmt"
	"testing"
	"time"
)

const tenant = "00000000-0000-0000-0000-000000000001"

func collect() (*[]Alert, func(Alert)) {
	alerts := &[]Alert{}
	return alerts, func(a Alert) { *alerts = append(*alerts, a) }
}

func signLine(purpose, intent, basis string, cents int, reused bool, generation int) []byte {
	return fmt.Appendf(nil, `{"type":"response","time":"2026-12-01T12:00:00Z","request":{"path":"tron/tenants/%s/tx/sign","operation":"update"},"response":{"data":{"purpose":%q,"intent_digest":%q,"basis_id":%q,"usd_cents":%d,"reused":%t,"generation":%d,"tx_id":"hmac-sha256:x"}}}`,
		tenant, purpose, intent, basis, cents, reused, generation)
}

// Attack: an AML v2 withdrawal with a dust line and a main line. Both lines
// are separate outflows; deduplicating by intent alone would miss the second.
func TestAMLLinesOfOneIntentAreCountedSeparately(t *testing.T) {
	alerts, notify := collect()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	a := NewAlerter(Config{DefaultThresholds: Thresholds{HourUSDCents: 250_000, DayUSDCents: 1_500_000}}, notify, now)
	mustLine(t, a, signLine("withdrawal", "intent-1", "line-dust", 1, false, 1), now)
	mustLine(t, a, signLine("withdrawal", "intent-1", "line-main", 260_000, false, 1), now)
	if len(*alerts) != 1 || (*alerts)[0].Severity != P2 {
		t.Fatalf("expected one P2 for the hour, got %+v", *alerts)
	}
}

func TestRetriesReplacementsAndInternalTransfersAreNotCounted(t *testing.T) {
	alerts, notify := collect()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	a := NewAlerter(Config{DefaultThresholds: Thresholds{HourUSDCents: 100_000, DayUSDCents: 1_000_000}}, notify, now)
	mustLine(t, a, signLine("withdrawal", "intent-1", "basis-1", 90_000, false, 1), now)
	mustLine(t, a, signLine("withdrawal", "intent-1", "basis-1", 90_000, false, 1), now) // same pair
	mustLine(t, a, signLine("withdrawal", "intent-1", "basis-1", 90_000, true, 1), now)  // idempotent reply
	mustLine(t, a, signLine("withdrawal", "intent-2", "basis-2", 90_000, false, 2), now) // replacement
	mustLine(t, a, signLine("sweep", "", "sweep-1", 900_000, false, 1), now)
	if len(*alerts) != 0 {
		t.Fatalf("unexpected alerts %+v", *alerts)
	}
}

func TestPolicyAndControlCallsAreP1UnlessPlannedUnpause(t *testing.T) {
	alerts, notify := collect()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	a := NewAlerter(Config{Maintenance: []Maintenance{{Tenant: tenant, From: now.Add(-time.Hour), To: now.Add(time.Hour)}}}, notify, now)
	request := func(path string) []byte {
		return fmt.Appendf(nil, `{"type":"request","request":{"path":"evm/tenants/%s/%s","operation":"update"}}`, tenant, path)
	}
	mustLine(t, a, request("config/policy-bundle"), now)
	mustLine(t, a, request("control/switch-ps-standby"), now)
	mustLine(t, a, request("control/override"), now)
	mustLine(t, a, request("control/reconcile-and-unpause"), now)
	want := []Severity{P1, P1, P1, P2}
	if len(*alerts) != len(want) {
		t.Fatalf("got %+v", *alerts)
	}
	for i, severity := range want {
		if (*alerts)[i].Severity != severity {
			t.Fatalf("alert %d: got %s, want %s", i, (*alerts)[i].Severity, severity)
		}
	}
	mustLine(t, a, request("control/reconcile-and-unpause"), now.Add(2*time.Hour))
	if last := (*alerts)[len(*alerts)-1]; last.Severity != P1 {
		t.Fatalf("an unannounced unpause must be P1, got %s", last.Severity)
	}
}

func TestSilenceOfAuditOrPolicyServerIsP1(t *testing.T) {
	alerts, notify := collect()
	start := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	a := NewAlerter(Config{}, notify, start)
	a.Watchdog(start.Add(2 * time.Minute))
	if len(*alerts) != 0 {
		t.Fatal("no alert within three minutes")
	}
	a.Heartbeat(start.Add(3 * time.Minute))
	a.Watchdog(start.Add(3*time.Minute + time.Second))
	if len(*alerts) != 1 || (*alerts)[0].Severity != P1 || (*alerts)[0].Message[:8] != "no Vault" {
		t.Fatalf("expected audit silence P1, got %+v", *alerts)
	}
	a.Watchdog(start.Add(6*time.Minute + 2*time.Second))
	if len(*alerts) != 3 {
		t.Fatalf("expected audit and PS silence, got %+v", *alerts)
	}
}

func TestThresholdsFollowP95History(t *testing.T) {
	_, notify := collect()
	a := NewAlerter(Config{DefaultThresholds: Thresholds{HourUSDCents: 250_000, DayUSDCents: 1_500_000}}, notify, time.Now())
	for i := range 100 {
		hour := int64(300_000 + i)
		a.RecordHistory(tenant, &hour, nil)
	}
	if got := a.thresholds(tenant).HourUSDCents; got < 360_000 {
		t.Fatalf("1.2 × p95 should raise the hourly threshold, got %d", got)
	}
}

func mustLine(t *testing.T, a *Alerter, line []byte, now time.Time) {
	t.Helper()
	if err := a.Line(line, now); err != nil {
		t.Fatal(err)
	}
}
