//go:build integration

package content_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/order_state_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
)

// A new order without a state takes the one chosen in the settings.
func TestNewOrderTakesTheStateOfTheSettings(t *testing.T) {
	f := newStockFixture(t)
	router := f.settlementRouter(t)
	path := documentPath(customer_order.Definition)
	create := func(number string, state *id.ID) map[string]any {
		body := f.documentBody(customer_order.Definition, number)
		body["organizationId"] = f.organization
		if state != nil {
			body["stateId"] = *state
		}
		return callDocument(t, router, f.ctx, http.MethodPost, path, body, 201)
	}
	require.Equal(t, order_state.New.String(), create("default", nil)["stateId"])

	f.exec(t, `INSERT INTO sys_configuration_settings (key, data, version) VALUES ('customer_orders', jsonb_build_object('newOrderStateId', $1::text), 1)`, order_state.AwaitingPayment)
	require.Equal(t, order_state.AwaitingPayment.String(), create("chosen", nil)["stateId"])
	require.Equal(t, order_state.Working.String(), create("own", new(order_state.Working))["stateId"])

	check := customer_order.CheckSettings(order_state_repo.New())
	require.NoError(t, check(f.ctx, customer_order.OrderSettings{NewOrderStateID: order_state.Working}))
	require.ErrorContains(t, check(f.ctx, customer_order.OrderSettings{NewOrderStateID: order_state.Rejected}), "не может закрывать заказ")
	require.Error(t, check(f.ctx, customer_order.OrderSettings{NewOrderStateID: id.New()}))
}

// The state new orders start in cannot be deleted, saved or by default.
func TestStateOfNewOrdersCannotBeDeleted(t *testing.T) {
	f := newStockFixture(t)
	f.exec(t, `UPDATE cat_customer_order_states SET deletion_mark = TRUE`)
	meta := v1.BuildReadRegistry(f.reg)
	ctx := readaccess.WithService(f.ctx, postgres.NewAuthorizedReadService(meta, nil))
	refs := []domain.MarkedObjectRef{
		{EntityName: order_state.Definition.Name, EntityID: order_state.New},
		{EntityName: order_state.Definition.Name, EntityID: order_state.ReadyForPickup},
	}
	result, err := postgres.NewMarkedObjectsRepo(meta, nil).WithSettings(f.reg.SettingsGroups()...).DeleteMarked(ctx, refs)
	require.NoError(t, err)
	require.Equal(t, 1, result.Skipped)
	require.Equal(t, 1, result.Deleted)
}
