package appointment_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/appointment"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/resource_booking"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/scheduling"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func hours(h float64) types.Quantity {
	return types.NewQuantityFromInt64Scaled(int64(h * float64(types.QuantityScale)))
}

func TestNorm(t *testing.T) {
	tests := []struct {
		name string
		give []appointment.NormLine
		want time.Duration
	}{
		{name: "nothing", give: nil, want: 0},
		{name: "one work", give: []appointment.NormLine{{TimeNorm: hours(1.5), Quantity: hours(1)}}, want: 90 * time.Minute},
		{name: "operations multiply", give: []appointment.NormLine{{TimeNorm: hours(0.4), Quantity: hours(2)}}, want: 48 * time.Minute},
		{name: "fixed price adds nothing", give: []appointment.NormLine{{TimeNorm: 0, Quantity: hours(3)}, {TimeNorm: hours(1), Quantity: hours(1)}}, want: time.Hour},
		{name: "rounded up to the minute", give: []appointment.NormLine{{TimeNorm: hours(0.0101), Quantity: hours(1)}}, want: time.Minute},
		{name: "negative ignored", give: []appointment.NormLine{{TimeNorm: hours(-1), Quantity: hours(1)}}, want: 0},
		{name: "huge capped", give: []appointment.NormLine{{TimeNorm: hours(900000), Quantity: hours(900000)}}, want: 366 * 24 * time.Hour},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, appointment.Norm(tt.give))
		})
	}
}

func TestFittedAndDiffers(t *testing.T) {
	tests := []struct {
		give, booked time.Duration
		want         time.Duration
		differs      bool
	}{
		{give: 0, booked: time.Hour, want: 0, differs: false},
		{give: 48 * time.Minute, booked: time.Hour, want: time.Hour, differs: false},
		{give: 90 * time.Minute, booked: time.Hour, want: 90 * time.Minute, differs: true},
		{give: 61 * time.Minute, booked: 75 * time.Minute, want: 75 * time.Minute, differs: false},
		{give: 30 * time.Minute, booked: 2 * time.Hour, want: 30 * time.Minute, differs: true},
	}
	for _, tt := range tests {
		require.Equal(t, tt.want, appointment.Fitted(tt.give))
		require.Equal(t, tt.differs, appointment.Differs(tt.give, tt.booked))
	}
}

func TestLoad(t *testing.T) {
	day := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	at := func(h, m int) time.Time { return day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute) }
	working := []scheduling.Window{{StartsAt: at(14, 0), EndsAt: at(18, 0)}, {StartsAt: at(9, 0), EndsAt: at(13, 0)}}
	tests := []struct {
		name     string
		capacity int
		give     []appointment.Slot
		want     time.Duration
	}{
		{name: "free", capacity: 1, want: 0},
		{name: "inside", capacity: 1, give: []appointment.Slot{{StartsAt: at(10, 0), EndsAt: at(12, 0), Units: 1}}, want: 2 * time.Hour},
		{name: "lunch does not count", capacity: 1, give: []appointment.Slot{{StartsAt: at(12, 0), EndsAt: at(15, 0), Units: 1}}, want: 2 * time.Hour},
		{name: "half of a double bay", capacity: 2, give: []appointment.Slot{{StartsAt: at(9, 0), EndsAt: at(13, 0), Units: 1}}, want: 2 * time.Hour},
		{name: "never above working time", capacity: 1, give: []appointment.Slot{{StartsAt: at(0, 0), EndsAt: at(23, 0), Units: 3}}, want: 8 * time.Hour},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			work, busy := appointment.Load(working, tt.capacity, tt.give)
			require.Equal(t, 8*time.Hour, work)
			require.Equal(t, tt.want, busy)
		})
	}
}

func TestVisitCheck(t *testing.T) {
	car, order := id.New(), id.New()
	tests := []struct {
		name  string
		give  appointment.Visit
		order *id.ID
		field string
	}{
		{name: "phone and model", give: appointment.Visit{Phone: "+7 900 000-00-00", Model: "Kia Rio"}},
		{name: "no phone", give: appointment.Visit{Phone: "нет", Model: "Kia Rio"}, field: "phone"},
		{name: "no model", give: appointment.Visit{Phone: "8900"}, field: "model"},
		{name: "a car is enough", give: appointment.Visit{VehicleID: &car}},
		{name: "a work order is enough", give: appointment.Visit{ClientName: "Иван"}, order: &order},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.give.Check(tt.order)
			if tt.field == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, "Укажите")
		})
	}
	require.True(t, appointment.Visit{}.Empty())
	require.True(t, appointment.Active(resource_booking.StatusConfirmed))
	require.False(t, appointment.Active(resource_booking.StatusNoShow))
}
