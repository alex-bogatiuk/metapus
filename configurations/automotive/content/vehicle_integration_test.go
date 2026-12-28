//go:build integration

package content_test

import (
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/recommendation"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/vehicle_history"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/recommendation_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

func TestVehicleTransferAndSearch(t *testing.T) {
	db := sdktest.NewTenant(t, content.Automotive())
	ctx := db.AdminContext()
	first, currency, warehouse, oil := seedCustomerOrderRefs(t, db)
	second := id.New()
	_, err := db.Pool.Exec(ctx, `UPDATE cat_counterparties SET phone='+7 (900) 812-01-23',full_name='Иванов Семён' WHERE id=$1`, first)
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, `INSERT INTO cat_counterparties (id,code,name) VALUES ($1,'CU-2','Петров')`, second)
	require.NoError(t, err)
	call := serveItems(t, db)
	const path = "/catalog/vehicles"
	const vin = "WVWZZZ1JZXW000001"
	status, car := call("POST", path, fmt.Sprintf(`{"name":"Гольф","code":"V1","proprietorId":%q,"vin":"wvw zzz 1jz-xw000001","plate":"А 123-БВ 77","mileage":120500}`, first))
	require.Equal(t, 201, status, car)
	require.Equal(t, vin, car["vin"])
	carID := id.MustParse(car["id"].(string))
	status, other := call("POST", path, `{"name":"Бора","code":"V2","vin":"WVWZZZ1JZXA000001"}`)
	require.Equal(t, 201, status, other)
	status, dup := call("POST", path, `{"name":"Дубль","code":"V3","vin":"wvw zzz 1jz-xw000001"}`)
	require.Equal(t, 409, status, dup)
	for query, n := range map[string]int{"000001": 2, "1jz-xw000001": 1, "а123 бв-77": 1, "Иванов": 1, "Семён": 1, "900 812-01": 1, "Петров": 0} {
		for _, suffix := range []string{"", "/lookup"} {
			status, list := call("GET", path+suffix+"?search="+url.QueryEscape(query), "")
			require.Equal(t, 200, status, list)
			require.Len(t, list["items"], n, "%s %s: %v", suffix, query, list)
			if n == 1 {
				require.Equal(t, car["id"], list["items"].([]any)[0].(map[string]any)["id"])
			}
		}
	}
	restricted := serveCatalogsAs(t, sdktest.WithFieldPolicies(ctx, map[string]*security.FieldPolicy{
		"vehicle:read":      {AllowedFields: []string{"*", "-vin"}},
		"counterparty:read": {AllowedFields: []string{"*", "-phone"}},
	}))
	for _, q := range []string{"000001", "90081201"} {
		status, list := restricted("GET", path+"?search="+q, "")
		require.Equal(t, 200, status, list)
		require.Empty(t, list["items"])
	}
	docs := serveTradeDocuments(t, db)
	status, order := docs("POST", "/document/customer-order", fmt.Sprintf(`{"number":"ЗП-1","date":"2026-11-28T10:00:00Z","customerId":%q,"vehicleId":%q,"warehouseId":%q,"currencyId":%q,"stateId":%q,"goods":[{"itemId":%q,"quantity":1,"price":"1"}],"recommendations":[{"description":"Проверить ремень"}],"postImmediately":true}`, first, carID, warehouse, currency, order_state.Working, oil))
	require.Equal(t, 201, status, order)
	require.Equal(t, vin, order["vin"])
	require.EqualValues(t, 120500, order["mileage"])
	before := time.Now()
	status, changed := call("PUT", path+"/"+carID.String(), fmt.Sprintf(`{"name":"Гольф","code":"V1","proprietorId":%q,"vin":%q,"plate":"В 321 АА 50","mileage":130000,"version":1}`, second, vin))
	require.Equal(t, 200, status, changed)
	then, err := vehicle_history.At(ctx, carID, before)
	require.NoError(t, err)
	require.NotNil(t, then)
	require.Equal(t, first, then.ProprietorID)
	require.Equal(t, "А123БВ77", then.Plate)
	require.Equal(t, "120500.0000", then.Mileage.String())
	now, err := vehicle_history.At(ctx, carID, time.Now())
	require.NoError(t, err)
	require.NotNil(t, now)
	require.Equal(t, second, now.ProprietorID)
	require.Equal(t, "В321АА50", now.Plate)
	require.Equal(t, "130000.0000", now.Mileage.String())
	status, old := docs("GET", "/document/customer-order/"+order["id"].(string), "")
	require.Equal(t, 200, status, old)
	require.Equal(t, first.String(), old["customerId"])
	require.Equal(t, carID.String(), old["vehicleId"])
	require.EqualValues(t, 120500, old["mileage"])
	recommendations, err := recommendation_repo.OfCar(ctx, recommendation.Car{VehicleID: carID})
	require.NoError(t, err)
	require.Len(t, recommendations, 1)
	require.Equal(t, carID, recommendations[0].VehicleID)
	require.Equal(t, vin, recommendations[0].VIN)

	// A vehicle can be identified before its VIN is known.
	status, withoutVIN := call("POST", path, `{"name":"Прицеп","code":"V4"}`)
	require.Equal(t, 201, status, withoutVIN)
	status, order = docs("POST", "/document/customer-order", fmt.Sprintf(`{"number":"ЗП-2","date":"2026-11-28T10:00:00Z","customerId":%q,"vehicleId":%q,"warehouseId":%q,"currencyId":%q,"stateId":%q,"goods":[{"itemId":%q,"quantity":1,"price":"1"}],"recommendations":[{"description":"Проверить крепления"}],"postImmediately":true}`, second, withoutVIN["id"], warehouse, currency, order_state.Working, oil))
	require.Equal(t, 201, status, order)
	rows, err := recommendation_repo.OfCar(ctx, recommendation.Car{VehicleID: id.MustParse(withoutVIN["id"].(string))})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, withoutVIN["id"], rows[0].VehicleID.String())
	require.Empty(t, rows[0].VIN)
}

func TestVehicleModelAndTrimBelongToTheirParents(t *testing.T) {
	db := sdktest.NewTenant(t, content.Automotive())
	ctx := db.AdminContext()
	makeID, other, model, trim := id.New(), id.New(), id.New(), id.New()
	_, err := db.Pool.Exec(ctx, `INSERT INTO cat_vehicle_makes (id,code,name) VALUES ($1,'M1','Марка 1'),($2,'M2','Марка 2')`, makeID, other)
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, `INSERT INTO cat_vehicle_models (id,code,name,owner_id) VALUES ($1,'MD','Модель',$2)`, model, makeID)
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, `INSERT INTO cat_vehicle_trims (id,code,name,owner_id) VALUES ($1,'TR','Комплектация',$2)`, trim, model)
	require.NoError(t, err)
	call := serveItems(t, db)
	create := func(makeID, trimID id.ID) (int, map[string]any) {
		return call("POST", "/catalog/vehicles", fmt.Sprintf(`{"code":"VH-1","name":"Машина","makeId":%q,"modelId":%q,"trimId":%q}`, makeID, model, trimID))
	}
	status, answer := create(other, trim)
	require.Equal(t, 400, status, answer)
	status, answer = create(makeID, id.New())
	require.Equal(t, 400, status, answer)
	status, answer = create(makeID, trim)
	require.Equal(t, 201, status, answer)
	require.Equal(t, trim.String(), answer["trimId"])
}
