package service_analytics_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	sa "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/service_analytics"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func TestClassifyLostClientExactBoundariesAndThresholdChange(t *testing.T) {
	t.Parallel()
	msk, err := time.LoadLocation("Europe/Moscow")
	require.NoError(t, err)

	asOf := types.NewDate(2026, 6, 1)
	day := func(daysAgo int) *time.Time {
		d := asOf.AddDays(-daysAgo)
		v := d.Start(msk).Add(12 * time.Hour)
		return &v
	}

	tests := []struct {
		name      string
		lastVisit *time.Time
		threshold int
		wantHas   bool
		wantDays  int
		wantLost  bool
	}{
		{name: "89 days ago at 90 threshold -> active", lastVisit: day(89), threshold: 90, wantHas: true, wantDays: 89, wantLost: false},
		{name: "90 days ago at 90 threshold -> lost (inclusive)", lastVisit: day(90), threshold: 90, wantHas: true, wantDays: 90, wantLost: true},
		{name: "91 days ago at 90 threshold -> lost", lastVisit: day(91), threshold: 90, wantHas: true, wantDays: 91, wantLost: true},
		{name: "91 days ago at 120 threshold -> active", lastVisit: day(91), threshold: 120, wantHas: true, wantDays: 91, wantLost: false},
		{name: "120 days ago at 120 threshold -> lost", lastVisit: day(120), threshold: 120, wantHas: true, wantDays: 120, wantLost: true},
		{name: "no visits -> excluded", lastVisit: nil, threshold: 90, wantHas: false, wantDays: 0, wantLost: false},
		{name: "visit after cutoff -> excluded", lastVisit: day(-2), threshold: 90, wantHas: false, wantDays: 0, wantLost: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := sa.ClassifyLostClient(tt.lastVisit, asOf, tt.threshold, msk)
			require.Equal(t, tt.wantHas, got.HasVisit)
			require.Equal(t, tt.wantDays, got.DaysAbsent)
			require.Equal(t, tt.wantLost, got.IsLost)
		})
	}
}

func TestConversionRatioPct(t *testing.T) {
	t.Parallel()
	// Control example §7: 10 -> 6 (60%), 4 (40%), 3 (30%), 2 (20%) + zero denominator -> nil.
	require.Nil(t, sa.ConversionRatioPct(0, 0))
	for _, tc := range []struct {
		num  int
		want float64
	}{
		{6, 60.0},
		{4, 40.0},
		{3, 30.0},
		{2, 20.0},
	} {
		got := sa.ConversionRatioPct(tc.num, 10)
		require.NotNil(t, got)
		require.InDelta(t, tc.want, *got, 0.001)
	}
}

func TestComputeStateDurationsControlExampleAndEdgeCases(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC)
	at := func(h, m int) time.Time { return base.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute) }

	// Control example §7: A at 09:00 -> B at 10:00 -> A at 11:30 -> Closed at 12:00.
	transitions := []sa.StateTransition{
		{StateKey: "A", StateLabel: "Диагностика", ChangedAt: at(9, 0)},
		{StateKey: "B", StateLabel: "Ожидание запчастей", ChangedAt: at(10, 0)},
		{StateKey: "A", StateLabel: "Диагностика (переименовано)", ChangedAt: at(11, 30)},
		{StateKey: "CLOSED", StateLabel: "Закрыт", ChangedAt: at(12, 0), Closed: true},
	}

	// Full history: A = 90 min (2 visits, latest renamed label), B = 90 min (1 visit), CLOSED stops clock.
	full := sa.ComputeStateDurations(transitions, nil, nil, at(18, 0))
	require.Len(t, full, 2)
	require.Equal(t, "A", full[0].StateKey)
	require.Equal(t, "Диагностика (переименовано)", full[0].StateLabel)
	require.Equal(t, 90*time.Minute, full[0].Duration)
	require.Equal(t, 2, full[0].Visits)
	require.False(t, full[0].Ongoing)
	require.Equal(t, "B", full[1].StateKey)
	require.Equal(t, 90*time.Minute, full[1].Duration)
	require.Equal(t, 1, full[1].Visits)

	// Period 10:30–12:00: B = 60 min, A = 30 min.
	from := at(10, 30)
	to := at(12, 0)
	clipped := sa.ComputeStateDurations(transitions, &from, &to, at(18, 0))
	require.Len(t, clipped, 2)
	byKey := map[string]sa.StateDuration{}
	for _, d := range clipped {
		byKey[d.StateKey] = d
	}
	require.Equal(t, 30*time.Minute, byKey["A"].Duration)
	require.Equal(t, 60*time.Minute, byKey["B"].Duration)

	// Open interval uses cutOff.
	openOnly := []sa.StateTransition{
		{StateKey: "A", StateLabel: "В работе", ChangedAt: at(9, 0)},
	}
	openDur := sa.ComputeStateDurations(openOnly, nil, nil, at(10, 15))
	require.Len(t, openDur, 1)
	require.Equal(t, 75*time.Minute, openDur[0].Duration)
	require.True(t, openDur[0].Ongoing)

	// Equal timestamps yield 0 duration, no negative values.
	equalTS := []sa.StateTransition{
		{StateKey: "A", StateLabel: "A", ChangedAt: at(9, 0)},
		{StateKey: "B", StateLabel: "B", ChangedAt: at(9, 0)},
		{StateKey: "CLOSED", StateLabel: "Закрыт", ChangedAt: at(9, 30), Closed: true},
	}
	eqDur := sa.ComputeStateDurations(equalTS, nil, nil, at(12, 0))
	eqMap := map[string]sa.StateDuration{}
	for _, d := range eqDur {
		eqMap[d.StateKey] = d
	}
	require.Equal(t, time.Duration(0), eqMap["A"].Duration)
	require.Equal(t, 30*time.Minute, eqMap["B"].Duration)
}

func TestSettingsFieldLabelsNotTruncated(t *testing.T) {
	fields := sa.Settings.Fields()
	require.Len(t, fields, 2)
	for _, f := range fields {
		require.Equal(t, strings.Count(f.Label, "("), strings.Count(f.Label, ")"),
			"settings field %s label %q must not be truncated by commas in meta tag", f.Name, f.Label)
	}
	require.Equal(t, "Глубина истории для повторных визитов (дн.; 0 — вся история)", fields[1].Label)
}
