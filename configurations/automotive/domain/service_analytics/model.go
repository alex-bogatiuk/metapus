// Package service_analytics holds pure domain settings and calculation rules
// for automotive service analytics: conversion funnel, repeat clients,
// lost clients, refusal reasons and time-in-states durations.
package service_analytics

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/settings"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const (
	// DefaultLostClientDays is the default inactivity threshold (inclusive) after
	// which a client with at least one factual visit is classified as lost.
	DefaultLostClientDays = 90
	// MinLostClientDays / MaxLostClientDays bound the configurable threshold.
	MinLostClientDays = 1
	MaxLostClientDays = 3650
)

// AnalyticsSettings configures automotive service analytics thresholds per tenant.
type AnalyticsSettings struct {
	LostClientDays          int `json:"lostClientDays" meta:"label:Период потери клиента (дн.)" binding:"required"`
	RepeatVisitLookbackDays int `json:"repeatVisitLookbackDays" meta:"label:Глубина истории для повторных визитов (дн.; 0 — вся история)"`
}

// Validate checks bounds for tenant analytics settings.
func (s AnalyticsSettings) Validate(_ context.Context) error {
	if err := ValidateLostDays(s.LostClientDays); err != nil {
		return err
	}
	if s.RepeatVisitLookbackDays < 0 || s.RepeatVisitLookbackDays > MaxLostClientDays {
		return apperror.NewValidation("Глубина истории повторных визитов — от 0 до 3650 дней").WithDetail("field", "repeatVisitLookbackDays")
	}
	return nil
}

// Settings is the tenant configuration group registered in sys_configuration_settings.
var Settings = settings.NewGroup(settings.GroupDefinition{
	Key:         "service_analytics",
	Label:       "Аналитика автосервиса",
	Description: "Порог определения потерянных клиентов и глубина анализа повторных визитов.",
}, AnalyticsSettings{
	LostClientDays:          DefaultLostClientDays,
	RepeatVisitLookbackDays: 0,
})

// ValidateLostDays validates a lost-client threshold in days.
func ValidateLostDays(days int) error {
	if days < MinLostClientDays || days > MaxLostClientDays {
		return apperror.NewValidation("Период потери клиента должен быть целым числом от 1 до 3650 дней").WithDetail("field", "lost_days")
	}
	return nil
}

// ParseLostDays parses an optional string/numeric filter override, falling back
// to defaultDays when empty.
func ParseLostDays(raw any, defaultDays int) (int, error) {
	if raw == nil {
		if err := ValidateLostDays(defaultDays); err != nil {
			return DefaultLostClientDays, nil
		}
		return defaultDays, nil
	}
	switch v := raw.(type) {
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return defaultDays, ValidateLostDays(defaultDays)
		}
		n, err := strconv.Atoi(trimmed)
		if err != nil {
			return 0, apperror.NewValidation("Период потери клиента должен быть целым числом от 1 до 3650 дней").WithDetail("field", "lost_days")
		}
		return n, ValidateLostDays(n)
	case int:
		return v, ValidateLostDays(v)
	case int64:
		return int(v), ValidateLostDays(int(v))
	case float64:
		if float64(int(v)) != v {
			return 0, apperror.NewValidation("Период потери клиента должен быть целым числом").WithDetail("field", "lost_days")
		}
		return int(v), ValidateLostDays(int(v))
	default:
		return 0, apperror.NewValidation("Некорректный формат периода потери клиента").WithDetail("field", "lost_days")
	}
}

// --- Lost client classification (exact inclusive boundary: daysAbsent >= threshold) ---

// LostClientOutcome describes whether a client is classified as lost on asOfDate.
type LostClientOutcome struct {
	HasVisit   bool
	DaysAbsent int
	IsLost     bool
}

// ClassifyLostClient computes whole calendar days elapsed in loc between
// lastVisit (<= asOfDate) and asOfDate.
// Boundary rule:
//   - Clients with no factual visits on or before asOfDate are excluded (HasVisit = false, IsLost = false).
//   - Visits strictly after asOfDate are ignored by the caller before passing lastVisit.
//   - Exact threshold boundary is INCLUSIVE: daysAbsent >= thresholdDays => IsLost = true
//     (e.g. for threshold=90: 89 -> active, 90 -> lost, 91 -> lost).
func ClassifyLostClient(lastVisit *time.Time, asOfDate types.Date, thresholdDays int, loc *time.Location) LostClientOutcome {
	if lastVisit == nil || lastVisit.IsZero() {
		return LostClientOutcome{}
	}
	if loc == nil {
		loc = time.UTC
	}
	visitDay := types.DateOf(*lastVisit, loc)
	if visitDay.After(asOfDate) {
		return LostClientOutcome{}
	}
	t1 := visitDay.Start(time.UTC)
	t2 := asOfDate.Start(time.UTC)
	days := int(t2.Sub(t1) / (24 * time.Hour))
	if days < 0 {
		days = 0
	}
	return LostClientOutcome{
		HasVisit:   true,
		DaysAbsent: days,
		IsLost:     days >= thresholdDays,
	}
}

// --- Conversion funnel ratios (safe zero denominator) ---

// ConversionRatioPct computes percentage (0..100, rounded to 1 decimal place via
// tenths, or exact float64) returning nil when denominator <= 0 ("нет данных").
func ConversionRatioPct(numerator, denominator int) *float64 {
	if denominator <= 0 {
		return nil
	}
	// Use exact half-up rounding to 0.1%.
	exact := (float64(numerator) * 100.0) / float64(denominator)
	v := float64(int64(exact*10.0+0.5)) / 10.0
	return &v
}

// --- Time-in-states duration computation (clipped to [periodFrom, periodTo), re-entry aware) ---

// StateTransition is one chronological transition of a document into a state.
type StateTransition struct {
	StateKey   string
	StateLabel string
	ChangedAt  time.Time
	Closed     bool
}

// StateDuration aggregates total dwell time and entries for one state key.
type StateDuration struct {
	StateKey   string
	StateLabel string
	Duration   time.Duration
	Visits     int
	Ongoing    bool
}

// StateInterval is one clipped dwell interval produced by ComputeStateIntervals.
type StateInterval struct {
	StateKey   string
	StateLabel string
	EnteredAt  time.Time
	LeftAt     time.Time
	Duration   time.Duration
	Ongoing    bool
}

// ComputeStateIntervals turns a document's factual transitions into clipped
// intervals within [periodFrom, periodTo) (using cutOff as the end of an open
// final non-closed state).
//
// Rules:
//   - Transitions are expected in chronological order; a defensive copy is sorted
//     stably by ChangedAt ASC preserving original order for equal timestamps.
//   - Terminal (Closed=true) final transitions do NOT accumulate ongoing time.
//   - Non-closed final transitions run until cutOff (or periodTo if earlier).
//   - Equal consecutive timestamps yield a 0-duration interval without negative time.
//   - Re-entering a state (e.g. A -> B -> A -> Closed) produces separate intervals
//     that aggregate cleanly in ComputeStateDurations.
func ComputeStateIntervals(transitions []StateTransition, periodFrom, periodTo *time.Time, cutOff time.Time) []StateInterval {
	if len(transitions) == 0 {
		return nil
	}
	ordered := make([]StateTransition, len(transitions))
	copy(ordered, transitions)
	slices.SortStableFunc(ordered, func(a, b StateTransition) int {
		if a.ChangedAt.Before(b.ChangedAt) {
			return -1
		}
		if a.ChangedAt.After(b.ChangedAt) {
			return 1
		}
		return 0
	})

	effectiveEnd := cutOff
	if periodTo != nil && (effectiveEnd.IsZero() || periodTo.Before(effectiveEnd)) {
		effectiveEnd = *periodTo
	}

	intervals := make([]StateInterval, 0, len(ordered))
	for i, tr := range ordered {
		isLast := i == len(ordered)-1
		if isLast && tr.Closed {
			// Terminal state stops the clock.
			continue
		}
		start := tr.ChangedAt
		var end time.Time
		ongoing := false
		if !isLast {
			end = ordered[i+1].ChangedAt
		} else {
			if effectiveEnd.IsZero() || !effectiveEnd.After(start) {
				continue
			}
			end = effectiveEnd
			ongoing = true
		}
		if end.Before(start) {
			end = start
		}

		// Clip [start, end) against [periodFrom, periodTo).
		clipStart := start
		clipEnd := end
		if periodFrom != nil && clipStart.Before(*periodFrom) {
			clipStart = *periodFrom
		}
		if periodTo != nil && clipEnd.After(*periodTo) {
			clipEnd = *periodTo
		}
		if !clipEnd.After(clipStart) {
			// Keep zero-duration interval only if exact instant falls inside period and was not clipped away.
			if clipStart.Equal(clipEnd) && start.Equal(end) &&
				(periodFrom == nil || !start.Before(*periodFrom)) &&
				(periodTo == nil || start.Before(*periodTo)) {
				intervals = append(intervals, StateInterval{
					StateKey:   tr.StateKey,
					StateLabel: tr.StateLabel,
					EnteredAt:  clipStart,
					LeftAt:     clipEnd,
					Duration:   0,
					Ongoing:    false,
				})
			}
			continue
		}
		intervals = append(intervals, StateInterval{
			StateKey:   tr.StateKey,
			StateLabel: tr.StateLabel,
			EnteredAt:  clipStart,
			LeftAt:     clipEnd,
			Duration:   clipEnd.Sub(clipStart),
			Ongoing:    ongoing && (periodTo == nil || !periodTo.Before(end)),
		})
	}
	return intervals
}

// ComputeStateDurations aggregates clipped intervals by StateKey (preserving
// first-seen order, updating StateLabel to the latest known name on rename).
func ComputeStateDurations(transitions []StateTransition, periodFrom, periodTo *time.Time, cutOff time.Time) []StateDuration {
	intervals := ComputeStateIntervals(transitions, periodFrom, periodTo, cutOff)
	if len(intervals) == 0 {
		return nil
	}
	index := make(map[string]int, len(intervals))
	out := make([]StateDuration, 0, len(intervals))
	for _, iv := range intervals {
		pos, ok := index[iv.StateKey]
		if !ok {
			pos = len(out)
			index[iv.StateKey] = pos
			out = append(out, StateDuration{
				StateKey:   iv.StateKey,
				StateLabel: iv.StateLabel,
			})
		}
		out[pos].StateLabel = iv.StateLabel
		out[pos].Duration += iv.Duration
		out[pos].Visits++
		out[pos].Ongoing = out[pos].Ongoing || iv.Ongoing
	}
	return out
}
