//go:build integration

package content_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/car_recommendations"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/migration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

func TestCustomerOrderRecommendationsAreRecorded(t *testing.T) {
	cfg := content.Automotive()
	db := sdktest.NewTenant(t, cfg) // Includes schema checks for the declared information register.
	ctx := db.AdminContext()
	t.Run("migration round trip", func(t *testing.T) {
		sqlDB := stdlib.OpenDBFromPool(db.Pool)
		t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
		migrations, err := goose.NewProvider(goose.DialectPostgres, sqlDB, cfg.Migrations(),
			goose.WithTableName(migration.ConfigurationVersionTable(cfg.Name())), goose.WithDisableGlobalRegistry(true))
		require.NoError(t, err)
		assertSchema := func(want bool) {
			t.Helper()
			var exists, base, visit, workOrder, bays bool
			require.NoError(t, sqlDB.QueryRowContext(ctx, `
				SELECT to_regclass('reg_car_recommendations') IS NOT NULL,
				       to_regclass('doc_customer_orders') IS NOT NULL,
				       to_regclass('doc_work_orders__automotive') IS NOT NULL,
				       to_regclass('doc_work_orders') IS NOT NULL,
				       to_regclass('cat_service_bays') IS NOT NULL
			`).Scan(&exists, &base, &visit, &workOrder, &bays))
			require.Equal(t, want, exists)
			require.True(t, base)
			require.Equal(t, want, visit)
			require.Equal(t, want, bays)
			require.True(t, workOrder)
		}
		assertSchema(true)
		down, err := migrations.DownTo(ctx, 0)
		require.NoError(t, err)
		require.NotEmpty(t, down)
		assertSchema(false)
		up, err := migrations.Up(ctx)
		require.NoError(t, err)
		require.Len(t, up, len(down))
		assertSchema(true)
		var foreignKeys int
		require.NoError(t, sqlDB.QueryRowContext(ctx, `
			SELECT count(*) FROM pg_constraint WHERE conrelid='reg_car_recommendations'::regclass AND contype='f'
		`).Scan(&foreignKeys))
		require.Zero(t, foreignKeys)
		output, err := sdktest.Migrate(db.Pool.Config().ConnString(), configuration.MigrationOptions(cfg)...)
		require.NoError(t, err, output)
	})

	customer, currency, warehouse, item := seedCustomerOrderRefs(t, db)
	call := serveTradeDocuments(t, db)
	const orderPath = "/document/customer-order"
	const vin = "WVWZZZ1JZXW000001"
	recommendations := fmt.Sprintf(`[
		{"itemId":%q,"quantity":2},
		{"description":"Проверить ремень","quantity":0,"urgent":true},
		{"itemId":%q,"description":"Подобрать запасную деталь","quantity":0},
		{"itemId":%q,"description":"Заменить диски","quantity":1,"urgent":true}
	]`, item, item, item)
	post := func(t *testing.T, number, vin string, state id.ID) map[string]any {
		t.Helper()
		status, draft := call(http.MethodPost, orderPath, fmt.Sprintf(`{
			"number":%q,"date":"2026-11-28T10:00:00Z","customerId":%q,"warehouseId":%q,"currencyId":%q,"stateId":%q,"vin":%q,
			"goods":[{"itemId":%q,"quantity":1,"price":"1","amount":"1"}],"recommendations":%s
		}`, number, customer, warehouse, currency, state, vin, item, recommendations))
		require.Equal(t, 201, status, draft)
		require.Equal(t, false, draft["posted"])
		docID := id.MustParse(draft["id"].(string))
		rows, err := car_recommendations.Register.RecordsOf(ctx, docID)
		require.NoError(t, err)
		require.Empty(t, rows)
		status, posted := call(http.MethodPost, orderPath+"/"+docID.String()+"/post", "")
		require.Equal(t, 200, status, posted)
		require.Equal(t, true, posted["posted"])
		return posted
	}

	type expectedRecommendation struct {
		item        id.ID
		description string
		quantity    string
		urgent      bool
	}
	expected := []expectedRecommendation{
		{item, "", "2", false},
		{id.Nil(), "Проверить ремень", "0", true},
		{item, "Подобрать запасную деталь", "0", false},
		{item, "Заменить диски", "1", true},
	}
	assertRecords := func(t *testing.T, posted map[string]any, want []expectedRecommendation) {
		t.Helper()
		docID := id.MustParse(posted["id"].(string))
		rows, err := car_recommendations.Register.RecordsOf(ctx, docID)
		require.NoError(t, err)
		require.Len(t, rows, len(want))
		if len(want) == 0 {
			return
		}
		lines := posted["recommendations"].([]any)
		require.Len(t, lines, len(want))
		byLineID := make(map[string]car_recommendations.Record, len(rows))
		for _, row := range rows {
			byLineID[row.RecommendationLineID] = row
		}
		for i, entry := range want {
			lineID := lines[i].(map[string]any)["lineId"].(string)
			got, ok := byLineID[lineID]
			require.True(t, ok, lineID)
			require.Equal(t, docID, got.RecorderID)
			require.Equal(t, "CustomerOrder", got.RecorderType)
			require.Equal(t, vin, got.VIN)
			require.Equal(t, entry.item, got.ItemID)
			require.Equal(t, entry.description, got.Description)
			require.Equal(t, entry.urgent, got.Urgent)
			require.Equal(t, entry.quantity+".0000", got.Quantity.String())
		}
	}
	withoutVIN := post(t, "without VIN", "", order_state.Working)
	assertRecords(t, withoutVIN, nil)
	working := post(t, "working", vin, order_state.Working)
	assertRecords(t, working, expected)
	for _, tt := range []struct {
		name  string
		state id.ID
		want  []expectedRecommendation
	}{
		{"open", order_state.New, nil},
		{"cancelled", order_state.Rejected, nil},
		{"completed", order_state.Done, expected},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assertRecords(t, post(t, tt.name, vin, tt.state), tt.want)
		})
	}

	uid := id.MustParse(working["id"].(string))
	controlID := id.MustParse(withoutVIN["id"].(string))
	base, err := customer_orders.Register.Movements(ctx, uid)
	require.NoError(t, err)
	control, err := customer_orders.Register.Movements(ctx, controlID)
	require.NoError(t, err)
	require.Len(t, base, 1)
	require.Len(t, control, 1)
	require.Equal(t, uid, base[0].CustomerOrderID)
	require.Equal(t, controlID, control[0].CustomerOrderID)
	require.Equal(t, control[0].ItemID, base[0].ItemID)
	require.Equal(t, control[0].Period, base[0].Period)
	require.Equal(t, control[0].Quantity, base[0].Quantity)
	require.Equal(t, control[0].RecordType, base[0].RecordType)
	for _, docID := range []id.ID{uid, controlID} {
		moves, err := stock.Register.Movements(ctx, docID)
		require.NoError(t, err)
		require.Empty(t, moves)
	}

	path := orderPath + "/" + uid.String()
	status, movements := call(http.MethodGet, path+"/movements", "")
	require.Equal(t, 200, status, movements)
	var names []string
	for _, row := range movements["movements"].([]any) {
		names = append(names, row.(map[string]any)["registerName"].(string))
	}
	require.Len(t, names, 5)
	require.Contains(t, names, customer_orders.Register.RegisterName())
	require.Contains(t, names, car_recommendations.Register.RegisterName())

	lineID := working["recommendations"].([]any)[1].(map[string]any)["lineId"]
	status, reposted := call(http.MethodPut, path+"/repost", fmt.Sprintf(`{
		"version":%v,"number":"working","date":"2026-11-28T10:00:00Z","customerId":%q,"warehouseId":%q,"currencyId":%q,"organizationId":%q,"stateId":%q,"recommendations":[{"lineId":%q,"description":"Заменить ремень","quantity":3}]
	}`, working["version"], customer, warehouse, currency, working["organizationId"], order_state.Working, lineID))
	require.Equal(t, 200, status, reposted)
	assertRecords(t, reposted, []expectedRecommendation{{id.Nil(), "Заменить ремень", "3", false}})
	rows, err := customer_orders.Register.Movements(ctx, uid)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, base[0].Quantity, rows[0].Quantity)
	require.EqualValues(t, reposted["postedVersion"], rows[0].RecorderVersion)

	status, unposted := call(http.MethodPost, path+"/unpost", "")
	require.Equal(t, 200, status, unposted)
	require.Equal(t, false, unposted["posted"])
	assertRecords(t, unposted, nil)
}
