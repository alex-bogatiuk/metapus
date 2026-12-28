package recommendation_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/recommendation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func TestEvaluate(t *testing.T) {
	t.Parallel()
	at := func(day int) time.Time { return time.Date(2026, 12, day, 10, 0, 0, 0, time.UTC) }
	units := func(n int64) types.Quantity { return types.NewQuantityFromInt64Scaled(n * types.QuantityScale) }
	type fact = recommendation.Fact
	suggested := fact{State: recommendation.Actual, At: at(1)}
	refused := fact{State: recommendation.Declined, At: at(2)}
	tests := []struct {
		name     string
		quantity types.Quantity
		facts    []fact
		want     recommendation.State
		done     types.Quantity
	}{
		{"suggested", units(1), []fact{suggested}, recommendation.Actual, 0},
		{"no document is busy with it", units(1), nil, recommendation.Actual, 0},
		{"offered", units(1), []fact{suggested, {State: recommendation.Offered}}, recommendation.Offered, 0},
		{"consent is not completion", units(1), []fact{suggested, {State: recommendation.Agreed}}, recommendation.Agreed, 0},
		{"agreed in one request, offered in another", units(1), []fact{{State: recommendation.Offered}, {State: recommendation.Agreed}}, recommendation.Agreed, 0},
		{"done", units(2), []fact{suggested, {State: recommendation.Done, Quantity: units(2)}}, recommendation.Done, units(2)},
		{"done in two visits", units(2), []fact{{State: recommendation.Done, Quantity: units(1)}, {State: recommendation.Done, Quantity: units(1)}}, recommendation.Done, units(2)},
		{"a part is done", units(4), []fact{{State: recommendation.Done, Quantity: units(1)}}, recommendation.Actual, units(1)},
		{"the rest is offered", units(4), []fact{{State: recommendation.Done, Quantity: units(1)}, {State: recommendation.Offered}}, recommendation.Offered, units(1)},
		{"the rest is refused", units(4), []fact{{State: recommendation.Done, Quantity: units(1)}, refused}, recommendation.Declined, units(1)},
		{"a text is done by any work", 0, []fact{{State: recommendation.Done, Quantity: units(1)}}, recommendation.Done, units(1)},
		{"a text waits for all its works", 0, []fact{{State: recommendation.Done, Quantity: units(1)}, {State: recommendation.Agreed}}, recommendation.Agreed, units(1)},
		{"a reason is done as a whole", units(4), []fact{{State: recommendation.Done, Quantity: units(1), Whole: true}}, recommendation.Done, units(4)},
		{"refused", units(1), []fact{suggested, refused}, recommendation.Declined, 0},
		{"confirmed after a refusal", units(1), []fact{refused, {State: recommendation.Actual, At: at(3)}}, recommendation.Actual, 0},
		{"offered after a refusal", units(1), []fact{refused, {State: recommendation.Offered}}, recommendation.Offered, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := recommendation.Evaluate(tt.quantity, tt.facts)
			require.Equal(t, tt.want, got.State)
			require.Equal(t, tt.done, got.Done)
		})
	}
}

func TestEvaluateKeepsTheRefusal(t *testing.T) {
	t.Parallel()
	reason, request := id.New(), entity.NewTypedRef("RepairRequest", id.New())
	got := recommendation.Evaluate(0, []recommendation.Fact{{State: recommendation.Declined, At: time.Now(), Document: request, RefusalReasonID: reason, Comment: "Дорого"}})
	require.Equal(t, recommendation.Outcome{State: recommendation.Declined, Document: request, RefusalReasonID: reason, Comment: "Дорого"}, got)
}

func TestSameWork(t *testing.T) {
	t.Parallel()
	pads, oil, reason := id.New(), id.New(), id.New()
	type c = recommendation.Content
	tests := []struct {
		name string
		a, b c
		want bool
	}{
		{"item again", c{ItemID: pads}, c{ItemID: pads, Description: "Износ 80 %"}, true},
		{"two texts of one item", c{ItemID: pads, Description: "Передние"}, c{ItemID: pads, Description: "Задние"}, false},
		{"other item", c{ItemID: pads}, c{ItemID: oil}, false},
		{"item and text", c{ItemID: pads, Description: "Колодки"}, c{Description: "Колодки"}, false},
		{"text in other words", c{Description: "Заменить  ремень."}, c{Description: "заменить ремень"}, true},
		{"other text", c{Description: "Заменить ремень"}, c{Description: "Проверить ремень"}, false},
		{"reason", c{ReasonID: reason}, c{ReasonID: reason}, true},
		{"reason with a text", c{ReasonID: reason}, c{ReasonID: reason, Description: "Стук"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, tt.a.Same(tt.b))
			require.Equal(t, tt.want, tt.b.Same(tt.a))
		})
	}
}

func TestSameCar(t *testing.T) {
	t.Parallel()
	const vin = "WVWZZZ1JZXW000001"
	one, two := id.New(), id.New()
	require.True(t, recommendation.Car{VehicleID: one}.Same(recommendation.Car{VehicleID: one, VIN: vin}))
	require.True(t, recommendation.Car{VIN: vin}.Same(recommendation.Car{VehicleID: one, VIN: vin}))
	require.False(t, recommendation.Car{VehicleID: one, VIN: vin}.Same(recommendation.Car{VehicleID: two, VIN: vin}))
	require.False(t, recommendation.Car{}.Same(recommendation.Car{}))
}
