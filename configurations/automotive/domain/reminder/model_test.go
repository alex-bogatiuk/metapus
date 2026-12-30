package reminder_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/reminder"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func mustLoc(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	require.NoError(t, err)
	return loc
}

func TestRuleNormalizeAndValidate(t *testing.T) {
	t.Parallel()
	orgID := id.New()
	emailAcc := id.New()
	empID := id.New()

	tests := []struct {
		name    string
		give    reminder.Rule
		wantErr string
	}{
		{
			name: "valid visit email rule",
			give: reminder.Rule{
				OrganizationID: orgID, Kind: reminder.KindVisit, Name: "Визит за 24 ч",
				Enabled: true, TimeZone: "Europe/Moscow", LeadHours: 24,
				Channel: reminder.ChannelEmail, DeliveryMode: reminder.DeliveryClientEmail, EmailAccountID: &emailAcc,
				MaxAttempts: 1, ResponsibleMode: reminder.ResponsibleDocumentAdvisor,
			},
		},
		{
			name: "rejects SMS client_email delivery (I03 boundary)",
			give: reminder.Rule{
				OrganizationID: orgID, Kind: reminder.KindVisit, Name: "SMS",
				Enabled: true, Channel: reminder.ChannelSMS, DeliveryMode: reminder.DeliveryClientEmail, EmailAccountID: &emailAcc,
				MaxAttempts: 1,
			},
			wantErr: "только по каналу Email",
		},
		{
			name: "rejects Local timezone",
			give: reminder.Rule{
				OrganizationID: orgID, Kind: reminder.KindVisit, Name: "Local TZ",
				Enabled: true, TimeZone: "Local", Channel: reminder.ChannelInternal, DeliveryMode: reminder.DeliveryInternalTask,
			},
			wantErr: "часовой пояс IANA",
		},
		{
			name: "rejects fixed employee without employeeId",
			give: reminder.Rule{
				OrganizationID: orgID, Kind: reminder.KindNextService, Name: "ТО",
				Enabled: true, Channel: reminder.ChannelPhone, DeliveryMode: reminder.DeliveryInternalTask,
				ResponsibleMode: reminder.ResponsibleFixedEmployee,
			},
			wantErr: "ответственного сотрудника",
		},
		{
			name: "accepts fixed employee internal task for phone",
			give: reminder.Rule{
				OrganizationID: orgID, Kind: reminder.KindNextService, Name: "ТО звонок",
				Enabled: true, Channel: reminder.ChannelPhone, DeliveryMode: reminder.DeliveryInternalTask,
				LeadDays: 14, LeadMileageKm: 500, TriggerMode: reminder.TriggerEither,
				ResponsibleMode: reminder.ResponsibleFixedEmployee, ResponsibleEmployeeID: &empID,
				MaxAttempts: 2, RepeatEveryDays: 5,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := tt.give
			err := r.NormalizeAndValidate(context.Background())
			if tt.wantErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.NotEmpty(t, r.SubjectTemplate)
			require.NotEmpty(t, r.BodyTemplate)
		})
	}
}

func TestEvaluateVisitRescheduleAndStatuses(t *testing.T) {
	t.Parallel()
	msk := mustLoc(t, "Europe/Moscow")
	orgID := id.New()
	emailAcc := id.New()
	rule := reminder.Rule{
		ID: id.New(), OrganizationID: orgID, Kind: reminder.KindVisit, Name: "Визит за 24 ч",
		Enabled: true, TimeZone: "Europe/Moscow", LeadHours: 24,
		Channel: reminder.ChannelEmail, DeliveryMode: reminder.DeliveryClientEmail, EmailAccountID: &emailAcc,
		MaxAttempts: 1,
	}

	// Control example §7: Visit on Apr 15 10:00 MSK -> reminder Apr 14 10:00 MSK.
	// Rescheduled to Apr 16 14:00 MSK -> new reminder Apr 15 14:00 MSK with new CycleKey.
	now := time.Date(2026, 4, 13, 12, 0, 0, 0, msk)
	bookingID := id.New()

	first := reminder.EvaluateVisit(rule, reminder.VisitBasis{
		BookingID: bookingID, Version: 1, Posted: true, Status: "confirmed",
		VisitStart: time.Date(2026, 4, 15, 10, 0, 0, 0, msk), OrganizationID: orgID,
	}, now, msk, nil)
	require.True(t, first.ShouldSchedule)
	require.Equal(t, time.Date(2026, 4, 14, 10, 0, 0, 0, msk).UTC(), first.ScheduledFor)

	moved := reminder.EvaluateVisit(rule, reminder.VisitBasis{
		BookingID: bookingID, Version: 2, Posted: true, Status: "confirmed",
		VisitStart: time.Date(2026, 4, 16, 14, 0, 0, 0, msk), OrganizationID: orgID,
	}, now, msk, nil)
	require.True(t, moved.ShouldSchedule)
	require.Equal(t, time.Date(2026, 4, 15, 14, 0, 0, 0, msk).UTC(), moved.ScheduledFor)
	require.NotEqual(t, first.CycleKey, moved.CycleKey)

	// Cancelled / no_show / in_progress / completed / past must NOT schedule.
	for _, st := range []struct {
		status   string
		wantCode string
	}{
		{"cancelled", "appointment_cancelled"},
		{"no_show", "appointment_no_show"},
		{"in_progress", "appointment_received"},
		{"completed", "appointment_completed"},
		{"draft", "appointment_not_confirmed"},
	} {
		dec := reminder.EvaluateVisit(rule, reminder.VisitBasis{
			BookingID: bookingID, Version: 3, Posted: true, Status: st.status,
			VisitStart: time.Date(2026, 4, 16, 14, 0, 0, 0, msk), OrganizationID: orgID,
		}, now, msk, nil)
		require.False(t, dec.ShouldSchedule, "status=%s", st.status)
		require.Equal(t, st.wantCode, dec.SkipCode)
	}

	// Re-enablement guard: visit whose reminder time fell before option re-enablement is skipped.
	reEnabled := time.Date(2026, 4, 14, 15, 0, 0, 0, msk).UTC()
	stale := reminder.EvaluateVisit(rule, reminder.VisitBasis{
		BookingID: bookingID, Version: 1, Posted: true, Status: "confirmed",
		VisitStart: time.Date(2026, 4, 15, 10, 0, 0, 0, msk), OrganizationID: orgID,
	}, reEnabled.Add(time.Minute), msk, &reEnabled)
	require.False(t, stale.ShouldSchedule)
	require.Equal(t, "stale_after_reenable", stale.SkipCode)
}

func TestEvaluateNextServiceDateMileageBothAndUnknown(t *testing.T) {
	t.Parallel()
	msk := mustLoc(t, "Europe/Moscow")
	orgID := id.New()
	rule := reminder.Rule{
		ID: id.New(), OrganizationID: orgID, Kind: reminder.KindNextService, Name: "ТО",
		Enabled: true, TimeZone: "Europe/Moscow", LeadDays: 14, LeadMileageKm: 500,
		TriggerMode: reminder.TriggerEither, SendHour: 10,
		Channel: reminder.ChannelEmail, DeliveryMode: reminder.DeliveryInternalTask,
	}

	now := time.Date(2026, 5, 1, 11, 0, 0, 0, msk)
	d10 := types.NewDate(2026, 5, 10) // 9 days ahead <= 14 lead days -> due!
	d30 := types.NewDate(2026, 6, 30) // 60 days ahead -> future
	km59600 := 59600
	km50000 := 50000

	// 1. Date only.
	decDate := reminder.EvaluateNextService(rule, reminder.NextServiceBasis{
		VehicleID: id.New(), NextServiceDate: &d10,
	}, now, msk, nil)
	require.True(t, decDate.ShouldSchedule)
	require.Equal(t, "date", decDate.TriggerReason)

	// 2. Mileage only with KNOWN mileage reaching threshold (59600 + 500 >= 60000).
	decMileage := reminder.EvaluateNextService(rule, reminder.NextServiceBasis{
		VehicleID: id.New(), NextServiceMileage: 60000, ActualMileageKm: &km59600,
	}, now, msk, nil)
	require.True(t, decMileage.ShouldSchedule)
	require.Equal(t, "mileage", decMileage.TriggerReason)

	// 3. Mileage only with UNKNOWN mileage (nil) -> MUST NOT treat as 0 or fire!
	decUnknown := reminder.EvaluateNextService(rule, reminder.NextServiceBasis{
		VehicleID: id.New(), NextServiceMileage: 60000, ActualMileageKm: nil,
	}, now, msk, nil)
	require.False(t, decUnknown.ShouldSchedule)
	require.Equal(t, "mileage_unknown", decUnknown.SkipCode)

	// 4. Both conditions met simultaneously -> ONE decision with trigger_reason = date_and_mileage.
	decBoth := reminder.EvaluateNextService(rule, reminder.NextServiceBasis{
		VehicleID: id.New(), NextServiceDate: &d10, NextServiceMileage: 60000, ActualMileageKm: &km59600,
	}, now, msk, nil)
	require.True(t, decBoth.ShouldSchedule)
	require.Equal(t, "date_and_mileage", decBoth.TriggerReason)

	// 5. Completed ТО cycle stops old target; setting new target starts new cycle.
	decDone := reminder.EvaluateNextService(rule, reminder.NextServiceBasis{
		VehicleID: id.New(), NextServiceDate: &d10, NextServiceMileage: 60000, ActualMileageKm: &km59600,
		CompletedCycles: 1, LastCompletedDate: &d10, LastCompletedTarget: 60000,
	}, now, msk, nil)
	require.False(t, decDone.ShouldSchedule)
	require.Equal(t, "service_completed", decDone.SkipCode)

	decNext := reminder.EvaluateNextService(rule, reminder.NextServiceBasis{
		VehicleID: id.New(), NextServiceDate: &d30, NextServiceMileage: 75000, ActualMileageKm: &km50000,
		CompletedCycles: 1, LastCompletedDate: &d10, LastCompletedTarget: 60000,
	}, now, msk, nil)
	require.True(t, decNext.ShouldSchedule)
	require.Equal(t, "date", decNext.TriggerReason)
	require.NotEqual(t, decBoth.CycleKey, decNext.CycleKey)

	// 6. Quantity km normalization: reg_vehicle_history stores km * QuantityScale.
	km, ok := reminder.NormalizeQuantityKm(types.NewQuantityFromInt64Scaled(59600 * types.QuantityScale))
	require.True(t, ok)
	require.Equal(t, 59600, km)
	_, okZero := reminder.NormalizeQuantityKm(0)
	require.False(t, okZero)
}

func TestEvaluateDeferredWorkStatesAndRemainder(t *testing.T) {
	t.Parallel()
	msk := mustLoc(t, "Europe/Moscow")
	rule := reminder.Rule{
		ID: id.New(), OrganizationID: id.New(), Kind: reminder.KindDeferredWork, Name: "Отложенные",
		Enabled: true, TimeZone: "Europe/Moscow", DeferIntervalDays: 30, UrgentIntervalDays: 7, SendHour: 10,
		Channel: reminder.ChannelEmail, DeliveryMode: reminder.DeliveryInternalTask,
	}
	now := time.Date(2026, 5, 20, 12, 0, 0, 0, msk)
	since := types.NewDate(2026, 4, 15)
	recID := id.New()

	// Partial completion: qty=2, done=1 -> still actual with remaining=1!
	partial := reminder.DeferredWorkBasis{
		RecommendationID: recID, State: "actual",
		Quantity:     types.NewQuantityFromInt64Scaled(2 * types.QuantityScale),
		DoneQuantity: types.NewQuantityFromInt64Scaled(1 * types.QuantityScale),
		Since:        since,
	}
	require.Equal(t, types.NewQuantityFromInt64Scaled(1*types.QuantityScale), partial.RemainingQuantity())
	decPartial := reminder.EvaluateDeferredWork(rule, partial, now, msk, nil)
	require.True(t, decPartial.ShouldSchedule)
	require.Equal(t, "deferred", decPartial.TriggerReason)

	// Non-actual states must NEVER schedule.
	for _, st := range []string{"offered", "agreed", "done", "declined", "withdrawn"} {
		b := partial
		b.State = st
		dec := reminder.EvaluateDeferredWork(rule, b, now, msk, nil)
		require.False(t, dec.ShouldSchedule, "state=%s", st)
	}

	// Explicit remindOn date overrides interval.
	remindOn := types.NewDate(2026, 6, 1)
	bRemind := partial
	bRemind.RemindOn = &remindOn
	decRemind := reminder.EvaluateDeferredWork(rule, bRemind, now, msk, nil)
	require.True(t, decRemind.ShouldSchedule)
	require.Equal(t, "remind_date", decRemind.TriggerReason)
	require.Equal(t, time.Date(2026, 6, 1, 10, 0, 0, 0, msk).UTC(), decRemind.ScheduledFor)
}
