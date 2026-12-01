// Package main is the independent alerter of D_audit (P001 S4, I9). It reads
// the Vault audit log, counts signed withdrawals itself without trusting the
// policy server, raises P1 for policy and control calls and for silence of
// the audit stream or the policy server, and P2 when a tenant's outflow
// crosses its thresholds. It runs in the owner's audit account; neither the
// application nor the policy server can write there.
package main

import (
	"encoding/json/v2"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// Severity of an alert. P1 goes to both channels immediately; P2 is the
// volume signal that must not be drowned in routine P1s.
type Severity string

const (
	P1 Severity = "P1"
	P2 Severity = "P2"
)

type Alert struct {
	Severity Severity  `json:"severity"`
	Tenant   string    `json:"tenant,omitempty"`
	Message  string    `json:"message"`
	At       time.Time `json:"at"`
}

// Thresholds are the P2 limits of one tenant in US cents. The effective
// limit is max(base, 1.2 × p95 of the history), below the plugin windows.
type Thresholds struct {
	HourUSDCents int64 `json:"hour_usd_cents"`
	DayUSDCents  int64 `json:"day_usd_cents"`
}

// Maintenance is a window announced in advance in the policy server: an
// unpause inside it is P2, not P1.
type Maintenance struct {
	Tenant string    `json:"tenant"`
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
}

type Config struct {
	DefaultThresholds Thresholds            `json:"default_thresholds"`
	Tenants           map[string]Thresholds `json:"tenants"`
	Maintenance       []Maintenance         `json:"maintenance"`
	SilenceLimit      time.Duration         `json:"-"`
}

// outflowPurposes are the signatures the alerter counts: money that leaves
// the company, not internal sweeps or fee funding.
var outflowPurposes = []string{"withdrawal", "treasury_withdrawal", "treasury_receipt_refund"}

var tenantPath = regexp.MustCompile(`^(tron|evm)/tenants/([0-9a-f-]{36})/(.+)$`)

type Alerter struct {
	mu       sync.Mutex
	config   Config
	seen     map[string]bool
	outflow  map[string][]bucket // tenant → minute buckets of US cents
	history  map[string]*history
	alerted  map[string]time.Time
	lastLine time.Time
	lastPS   time.Time
	notify   func(Alert)
}

type bucket struct {
	At    int64
	Cents int64
}

// history keeps completed hourly and daily sums for the p95 thresholds.
type history struct {
	Hours []int64
	Days  []int64
}

func NewAlerter(config Config, notify func(Alert), now time.Time) *Alerter {
	if config.SilenceLimit == 0 {
		config.SilenceLimit = 3 * time.Minute
	}
	return &Alerter{config: config, seen: map[string]bool{}, outflow: map[string][]bucket{}, history: map[string]*history{},
		alerted: map[string]time.Time{}, lastLine: now, lastPS: now, notify: notify}
}

type auditEntry struct {
	Type    string    `json:"type"`
	Time    time.Time `json:"time"`
	Request struct {
		Path      string `json:"path"`
		Operation string `json:"operation"`
	} `json:"request"`
	Response struct {
		Data map[string]any `json:"data"`
	} `json:"response"`
}

// Line processes one Vault audit log line.
func (a *Alerter) Line(raw []byte, now time.Time) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.lastLine = now
	var entry auditEntry
	if err := json.Unmarshal(raw, &entry, json.RejectUnknownMembers(false)); err != nil {
		return fmt.Errorf("decode audit line: %w", err)
	}
	match := tenantPath.FindStringSubmatch(entry.Request.Path)
	if match == nil {
		return nil
	}
	tenant, path := match[2], match[3]
	switch {
	case entry.Type == "request" && path == "config/policy-bundle" && entry.Request.Operation == "update":
		a.raise(P1, tenant, "policy bundle uploaded on "+match[1]+"; it takes effect in 72 hours of plugin uptime", now)
	case entry.Type == "request" && path == "control/switch-ps-standby":
		a.raise(P1, tenant, "switch to standby policy-server keys on "+match[1], now)
	case entry.Type == "request" && path == "control/reconcile-and-unpause":
		severity := P1
		if a.inMaintenance(tenant, now) {
			severity = P2
		}
		a.raise(severity, tenant, "reconcile-and-unpause on "+match[1], now)
	case entry.Type == "request" && strings.HasPrefix(path, "control/") && path != "control/pause":
		a.raise(P1, tenant, strings.TrimPrefix(path, "control/")+" on "+match[1], now)
	case entry.Type == "request" && path == "control/pause":
		a.raise(P2, tenant, "signing paused on "+match[1], now)
	case entry.Type == "response" && path == "tx/sign" && entry.Response.Data != nil:
		a.signature(tenant, entry.Response.Data, now)
	}
	return nil
}

// signature counts one signed outflow, deduplicated by (intent_digest,
// basis_id) exactly as the plugins consume intents and AML source lines:
// two lines of one AML v2 intent are two outflows, a retry is none.
func (a *Alerter) signature(tenant string, data map[string]any, now time.Time) {
	purpose, _ := data["purpose"].(string)
	if !slices.Contains(outflowPurposes, purpose) {
		return
	}
	if reused, _ := data["reused"].(bool); reused {
		return
	}
	if generation, ok := data["generation"].(float64); ok && generation > 1 {
		return
	}
	intent, _ := data["intent_digest"].(string)
	basis, _ := data["basis_id"].(string)
	key := tenant + "|" + intent + "|" + basis
	if a.seen[key] {
		return
	}
	a.seen[key] = true
	cents, _ := data["usd_cents"].(float64)
	minute := now.Unix() - now.Unix()%60
	buckets := a.outflow[tenant]
	if n := len(buckets); n > 0 && buckets[n-1].At == minute {
		buckets[n-1].Cents += int64(cents)
	} else {
		buckets = append(buckets, bucket{At: minute, Cents: int64(cents)})
	}
	a.outflow[tenant] = buckets
	a.checkOutflow(tenant, now)
}

func (a *Alerter) checkOutflow(tenant string, now time.Time) {
	var hour, day int64
	kept := a.outflow[tenant][:0]
	for _, b := range a.outflow[tenant] {
		if b.At <= now.Add(-24*time.Hour).Unix() {
			continue
		}
		kept = append(kept, b)
		day += b.Cents
		if b.At > now.Add(-time.Hour).Unix() {
			hour += b.Cents
		}
	}
	a.outflow[tenant] = kept
	limits := a.thresholds(tenant)
	if hour > limits.HourUSDCents {
		a.raiseOnce(P2, tenant, "hour", fmt.Sprintf("withdrawals %.2f USD in the last hour exceed %.2f", float64(hour)/100, float64(limits.HourUSDCents)/100), now, time.Hour)
	}
	if day > limits.DayUSDCents {
		a.raiseOnce(P2, tenant, "day", fmt.Sprintf("withdrawals %.2f USD in 24 hours exceed %.2f", float64(day)/100, float64(limits.DayUSDCents)/100), now, 24*time.Hour)
	}
}

// thresholds returns max(base, 1.2 × p95) for the tenant.
func (a *Alerter) thresholds(tenant string) Thresholds {
	base, ok := a.config.Tenants[tenant]
	if !ok {
		base = a.config.DefaultThresholds
	}
	if h := a.history[tenant]; h != nil {
		base.HourUSDCents = max(base.HourUSDCents, p95(h.Hours)*6/5)
		base.DayUSDCents = max(base.DayUSDCents, p95(h.Days)*6/5)
	}
	return base
}

func p95(values []int64) int64 {
	if len(values) == 0 {
		return 0
	}
	sorted := slices.Clone(values)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return sorted[(len(sorted)*95+99)/100-1]
}

// RecordHistory adds a completed hour or day of a tenant to the p95 history
// (720 hours, 30 days).
func (a *Alerter) RecordHistory(tenant string, hourCents, dayCents *int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	h := a.history[tenant]
	if h == nil {
		h = &history{}
		a.history[tenant] = h
	}
	if hourCents != nil {
		h.Hours = append(h.Hours, *hourCents)
		if len(h.Hours) > 720 {
			h.Hours = h.Hours[len(h.Hours)-720:]
		}
	}
	if dayCents != nil {
		h.Days = append(h.Days, *dayCents)
		if len(h.Days) > 30 {
			h.Days = h.Days[len(h.Days)-30:]
		}
	}
}

// Heartbeat marks a sign of life from the policy server's journal.
func (a *Alerter) Heartbeat(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.lastPS = now
}

// Watchdog raises P1 when the audit stream or the policy server has been
// silent longer than the limit. Call it every few seconds.
func (a *Alerter) Watchdog(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if now.Sub(a.lastLine) > a.config.SilenceLimit {
		a.raiseOnce(P1, "", "audit-silence", fmt.Sprintf("no Vault audit records for %s", now.Sub(a.lastLine).Truncate(time.Second)), now, a.config.SilenceLimit)
	}
	if now.Sub(a.lastPS) > a.config.SilenceLimit {
		a.raiseOnce(P1, "", "ps-silence", fmt.Sprintf("no policy-server journal for %s", now.Sub(a.lastPS).Truncate(time.Second)), now, a.config.SilenceLimit)
	}
}

func (a *Alerter) inMaintenance(tenant string, now time.Time) bool {
	for _, window := range a.config.Maintenance {
		if window.Tenant == tenant && !now.Before(window.From) && now.Before(window.To) {
			return true
		}
	}
	return false
}

func (a *Alerter) raise(severity Severity, tenant, message string, now time.Time) {
	a.notify(Alert{Severity: severity, Tenant: tenant, Message: message, At: now})
}

// raiseOnce repeats an ongoing condition at most once per period.
func (a *Alerter) raiseOnce(severity Severity, tenant, kind, message string, now time.Time, period time.Duration) {
	key := tenant + "|" + kind
	if last, ok := a.alerted[key]; ok && now.Sub(last) < period {
		return
	}
	a.alerted[key] = now
	a.raise(severity, tenant, message, now)
}
