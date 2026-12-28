package resource_booking_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/resource_booking"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

func TestReschedule(t *testing.T) {
	start := time.Date(2026, 12, 29, 7, 0, 0, 0, time.UTC)
	bay, lift, other := id.New(), id.New(), id.New()
	booking := func(status resource_booking.Status) *resource_booking.ResourceBooking {
		return &resource_booking.ResourceBooking{Status: status, Allocations: []resource_booking.AllocationLine{
			{LineID: id.New(), LineNo: 1, ResourceID: bay, StartsAt: start, EndsAt: start.Add(time.Hour), Units: 1},
			{LineID: id.New(), LineNo: 2, ResourceID: lift, StartsAt: start, EndsAt: start.Add(time.Hour), Units: 1},
		}}
	}
	later, end := start.Add(2*time.Hour), start.Add(4*time.Hour)

	t.Run("every line moves", func(t *testing.T) {
		b := booking(resource_booking.StatusConfirmed)
		require.NoError(t, b.Reschedule(resource_booking.Change{StartsAt: &later, EndsAt: &end}))
		for _, a := range b.Allocations {
			require.Equal(t, later, a.StartsAt)
			require.Equal(t, end, a.EndsAt)
		}
		require.Equal(t, later, b.StartsAt)
		require.Equal(t, end, b.EndsAt)
	})
	t.Run("one line to another resource", func(t *testing.T) {
		b := booking(resource_booking.StatusConfirmed)
		line := b.Allocations[0].LineID
		require.NoError(t, b.Reschedule(resource_booking.Change{LineID: &line, TargetResourceID: &other}))
		require.Equal(t, other, b.Allocations[0].ResourceID)
		require.Equal(t, lift, b.Allocations[1].ResourceID)
		require.Equal(t, start, b.Allocations[0].StartsAt)
	})
	t.Run("target without a line is ambiguous", func(t *testing.T) {
		require.Error(t, booking(resource_booking.StatusConfirmed).Reschedule(resource_booking.Change{TargetResourceID: &other}))
	})
	t.Run("closed booking stays", func(t *testing.T) {
		for _, status := range []resource_booking.Status{resource_booking.StatusCancelled, resource_booking.StatusNoShow, resource_booking.StatusCompleted} {
			require.Error(t, booking(status).Reschedule(resource_booking.Change{StartsAt: &later, EndsAt: &end}))
		}
	})
	t.Run("interval must grow", func(t *testing.T) {
		require.Error(t, booking(resource_booking.StatusConfirmed).Reschedule(resource_booking.Change{StartsAt: &end, EndsAt: &later}))
		require.Error(t, booking(resource_booking.StatusConfirmed).Reschedule(resource_booking.Change{}))
	})
}
