package work_order_automotive_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	service "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/work_order_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

func TestReceptionPlaceAndMileage(t *testing.T) {
	t.Parallel()
	for _, visit := range []service.Reception{
		{Mileage: -1},
		{WorkshopID: new(id.New())},
		{ServiceBayID: new(id.New()), DepartmentID: new(id.New())},
	} {
		require.Error(t, visit.Validate(t.Context()))
	}
	require.NoError(t, (&service.Reception{}).Validate(t.Context()))
}

type visits struct{ stored id.ID }

func (v visits) CheckReception(context.Context, id.ID, *service.Reception) error { return nil }
func (v visits) StoredVisit(context.Context, id.ID) (*id.ID, int, error) {
	return &v.stored, 42000, nil
}
func (v visits) Odometer(context.Context, id.ID) (int, error) { return 10700, nil }

func TestMileageStaysWithTheCar(t *testing.T) {
	t.Parallel()
	first, other := id.New(), id.New()
	save := service.BeforeWrite(visits{first}, func(context.Context) (bool, error) { return true, nil })
	for _, tt := range []struct {
		visit service.Reception
		want  int
	}{
		{service.Reception{VehicleID: &first, Mileage: 42000}, 42000},
		{service.Reception{VehicleID: &other, Mileage: 42000}, 10700},
		{service.Reception{VehicleID: &other, Mileage: 10800}, 10800},
		{service.Reception{Mileage: 42000}, 0},
	} {
		require.NoError(t, save(t.Context(), &work_order.WorkOrder{}, &tt.visit))
		require.Equal(t, tt.want, tt.visit.Mileage)
	}
}
