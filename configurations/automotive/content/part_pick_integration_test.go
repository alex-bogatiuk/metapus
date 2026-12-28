//go:build integration

package content_test

import (
	"fmt"
	"maps"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security_profile"
)

const (
	_search   = "/processings/part_pick/commands/offers/preview"
	_transfer = "/processings/part_pick/commands/transfer/run"
	_rules    = "/registers/part_markups/records/changes"
	_orders   = "/document/customer-order"
)

func TestPartDesk(t *testing.T) {
	f := newPriceListFixture(t)
	w := workshop{t: t, db: f.db, organization: id.New(), customer: id.New(), car: id.New(), currency: f.currency}
	wh, kind, brand, makeID, model := id.New(), id.New(), id.New(), id.New(), id.New()
	f.exec("INSERT INTO cat_organizations(id,code,name,is_default) VALUES ($1,'SHOP','Магазин',TRUE)", w.organization)
	f.exec("INSERT INTO cat_warehouses(id,code,name) VALUES ($1,'P','Прилавок')", wh)
	f.exec("INSERT INTO cat_counterparties(id,code,name) VALUES ($1,'C','Смирнов')", w.customer)
	f.exec("INSERT INTO cat_price_types(id,code,name,currency_id,is_main) VALUES ($1,'R','Розница',$2,TRUE)", kind, f.currency)
	f.exec("INSERT INTO cat_part_brands(id,code,name,spelling) VALUES ($1,'M','Mann Filter','MANNFILTER')", brand)
	f.exec("INSERT INTO cat_part_brand_synonyms(id,code,name,spelling,owner_id) VALUES ($1,'M','Mann','MANN',$2)", id.New(), brand)
	f.exec("INSERT INTO cat_vehicle_makes(id,code,name) VALUES ($1,'VW','Volkswagen')", makeID)
	f.exec("INSERT INTO cat_vehicle_models(id,code,name,owner_id) VALUES ($1,'G','Golf',$2)", model, makeID)
	f.exec("INSERT INTO cat_vehicles(id,code,name,vin,make_id,model_id) VALUES ($1,'V','Golf','WVWZZZ1JZXW000001',$2,$3)", w.car, makeID, model)
	f.exec("INSERT INTO reg_part_fitments VALUES ($1,'W71275',$2,$3,true,'Передняя ось')", brand, model, id.Nil())
	f.exec("INSERT INTO reg_part_crosses VALUES ($1,'OC90',$2,'W71275','Завод','Эконом',false,10000)", f.bosch, brand)
	f.completed("load", f.params(f.upload("Артикул;Бренд;Название;Цена;Остаток\nW 712/75;Mann;Фильтр;123.45;8\nW-71275;Bosch;Масло;140;6\n"), nil))
	w.admin = serveTradeDocuments(t, f.db)
	w.desk = w.as(registry.RoleManager, nil)
	buyer := w.as(trade.RolePurchaser, nil)
	band := fields{"priceTypeId": kind, "currencyId": f.currency, "band": "Основной", "lowerPrice": "0", "upperPrice": "0", "markup": 25, "roundingStep": "100"}
	send(t, buyer, 204, "POST", _rules, fields{"record": band})
	other := maps.Clone(band)
	other["band"] = "Конфликт"
	send(t, buyer, 400, "POST", _rules, fields{"record": other})
	query := fields{"date": "2026-12-27T09:00:00Z", "organizationId": w.organization, "warehouseId": wh, "customerId": w.customer, "currencyId": w.currency, "query": "O.C /9-0", "brand": "bo-sch", "vehicleId": w.car}
	rows := w.call(200, "POST", _search, query)["data"].([]any)
	require.Len(t, rows, 1)
	first := rows[0].(fields)
	require.Equal(t, "15400", first["price"])
	require.Equal(t, "fits", first["fitment"].(fields)["status"])
	require.NotContains(t, first, "purchase")
	require.NotContains(t, fmt.Sprint(first), "12345")
	require.Equal(t, "12345", send(t, w.admin, 200, "POST", _search, query)["data"].([]any)[0].(fields)["purchase"])
	require.Zero(t, f.count("SELECT count(*) FROM cat_items"))
	blocked := w.as(registry.RoleManager, map[string]*security.FieldPolicy{"customer_order:read": {AllowedFields: []string{"*", "-goods.price"}}})
	require.NotContains(t, send(t, blocked, 200, "POST", _search, query)["data"].([]any)[0].(fields), "price")
	choice := fields{"fromBrand": f.bosch, "fromArticle": "OC90", "brandId": brand, "article": "W71275", "supplierId": f.supplier, "price": "15400", "quantity": 2, "query": "O.C /9-0"}
	cart := maps.Clone(query)
	bad := maps.Clone(choice)
	bad["quantity"] = 10
	cart["cart"] = []fields{choice, bad}
	w.call(409, "POST", _transfer, cart)
	require.Zero(t, f.count("SELECT count(*) FROM cat_items"))
	cart["cart"] = []fields{choice}
	payload, err := json.Marshal(cart)
	require.NoError(t, err)
	sellers := []func(string, string, string) (int, fields){w.desk, w.as(registry.RoleManager, nil)}
	var wg sync.WaitGroup
	start := make(chan struct{})
	status, body := make([]int, 2), make([]fields, 2)
	for i, seller := range sellers {
		wg.Go(func() { <-start; status[i], body[i] = seller("POST", _transfer, string(payload)) })
	}
	close(start)
	wg.Wait()
	for i, code := range status {
		require.Equal(t, 200, code, body[i])
	}
	require.Equal(t, 1, f.count("SELECT count(*) FROM cat_items__automotive WHERE brand_id=$1 AND normalized_article='W71275'", brand))
	order := body[0]["result"].(fields)["data"].(fields)["id"].(string)
	doc := w.call(200, "GET", _orders+"/"+order, nil)
	require.Equal(t, "WVWZZZ1JZXW000001", doc["vin"])
	row := doc["goods"].([]any)[0].(fields)
	require.Equal(t, "O.C /9-0", row["requestedArticle"])
	require.Equal(t, true, row["fitmentChecked"])
	require.Equal(t, "30800", doc["totalAmount"])
	cart["orderId"] = order
	cart["version"] = doc["version"]
	w.call(200, "POST", _transfer, cart)
	w.call(409, "POST", _transfer, cart)
	require.Len(t, w.call(200, "GET", _orders+"/"+order, nil)["goods"], 2)
	deskVariants(t, &w, f, query, choice, row["itemId"], model)
	mixedSale(t, &w, f, wh, query, choice, row["itemId"])
	deskDerivedPrice(t, &w, f, query, kind, row["itemId"])
	for _, key := range []string{"work_orders", "auto_service"} {
		w.option(key, true)
	}
	require.Len(t, w.call(200, "POST", _search, query)["data"], 1)
}

func mixedSale(t *testing.T, w *workshop, f *priceListFixture, wh id.ID, query, choice fields, item any) {
	t.Helper()
	w.option("storage_bins", true)
	bin := id.New()
	f.exec("INSERT INTO cat_storage_bins(id,owner_id,code,name) VALUES($1,$2,'A','Полка')", bin, wh)
	base := fields{"date": "2026-12-27T09:00:00Z", "organizationId": w.organization, "warehouseId": wh, "currencyId": w.currency}
	buy := maps.Clone(base)
	buy["supplierId"] = f.supplier
	sell := maps.Clone(base)
	sell["customerId"] = w.customer
	buy["number"] = "ПН1"
	buy["postImmediately"] = true
	buy["goods"] = []fields{{"itemId": item, "quantity": 1, "price": "11900", "binId": bin}}
	w.call(201, "POST", "/document/goods-receipt", buy)
	f.exec(`INSERT INTO reg_supplier_prices(period,supplier_id,item_id,unit,currency_id,valid_until,price,without_vat)
 VALUES('2026-11-25',$1,$2,'шт.',$3,'2027-12-31',12000,false)`, f.supplier, item, w.currency)
	before := w.call(200, "POST", _search, query)["data"].([]any)
	require.Len(t, before, 2)
	stock := before[0].(fields)
	require.Equal(t, "15000", stock["price"])
	require.NotContains(t, stock, "purchase")
	require.Equal(t, "12000", send(t, w.admin, 200, "POST", _search, query)["data"].([]any)[0].(fields)["purchase"])
	require.EqualValues(t, 1, stock["locations"].([]any)[0].(fields)["free"])
	require.Equal(t, "Полка", stock["locations"].([]any)[0].(fields)["bins"].([]any)[0].(fields)["name"])
	for field, hidden := range map[string]string{"stock": "quantity", "warehouse": "name", "storage_bin": "name"} {
		blocked := w.as(registry.RoleManager, map[string]*security.FieldPolicy{field + ":read": {AllowedFields: []string{"*", "-" + hidden}}})
		data := send(t, blocked, 200, "POST", _search, query)["data"].([]any)[0].(fields)
		if field == "storage_bin" {
			require.Empty(t, data["locations"].([]any)[0].(fields)["bins"])
		} else {
			require.Empty(t, data["locations"])
		}
	}
	sell["number"] = "AUTO"
	sell["goods"] = []fields{{"itemId": item, "quantity": 1}}
	require.Equal(t, "15000", w.call(201, "POST", _orders, sell)["totalAmount"])
	for _, path := range []string{_orders, "/document/goods-issue"} {
		for i, line := range []fields{
			{"itemId": item, "quantity": 1, "price": "11999", "amount": "20000"},
			{"itemId": item, "quantity": 1, "price": "15000", "amount": "11999"},
		} {
			if path != _orders {
				line["binId"] = bin
			}
			sell["number"] = fmt.Sprintf("LOW%d", i)
			sell["goods"] = []fields{line}
			draft := w.call(201, "POST", path, sell)
			failure := w.call(422, "POST", path+"/"+draft["id"].(string)+"/post", nil)
			require.Equal(t, "PART_MARGIN", failure["code"])
			require.NotContains(t, fmt.Sprint(failure), "12000")
		}
	}
	sale := maps.Clone(query)
	own := maps.Clone(choice)
	delete(own, "supplierId")
	own["quantity"] = 1
	own["price"] = "15000"
	sale["cart"] = []fields{own, choice}
	order := w.call(200, "POST", _transfer, sale)["result"].(fields)["data"].(fields)["id"].(string)
	path := _orders + "/" + order
	d := w.call(200, "GET", path, nil)
	w.call(200, "PUT", path, fields{"organizationId": w.organization, "priceTypeId": d["priceTypeId"], "vatMode": d["vatMode"], "date": d["date"], "number": d["number"], "customerId": w.customer, "warehouseId": wh, "currencyId": w.currency, "stateId": "01960000-0000-7000-8000-000000000003", "version": d["version"]})
	posted := w.call(200, "POST", path+"/post", nil)
	require.Equal(t, "45800", posted["totalAmount"])
	code := posted["goods"].([]any)[0].(fields)["code"]
	sell["number"] = "РН1"
	sell["postImmediately"] = true
	sell["customerOrderId"] = order
	sell["goods"] = []fields{{"itemId": item, "quantity": 1, "price": "15000", "reserve": 1, "binId": bin, "orderLine": code}}
	issue := w.call(201, "POST", "/document/goods-issue", sell)
	require.Equal(t, "15000", issue["totalAmount"])
	buy["number"] = "ЗП1"
	buy["goods"] = []fields{{"itemId": item, "quantity": 2, "price": "12345", "customerOrderId": order}}
	supplier := send(t, w.as(trade.RolePurchaser, nil), 201, "POST", "/document/supplier-order", buy)
	buy["number"] = "ПН2"
	buy["goods"] = []fields{{"itemId": item, "quantity": 2, "price": "12345", "binId": bin, "supplierOrderId": supplier["id"], "customerOrderId": order}}
	w.call(201, "POST", "/document/goods-receipt", buy)
	after := w.call(200, "POST", _search, query)["data"].([]any)[0].(fields)
	require.Len(t, after["history"], 1)
	blocked := w.as(registry.RoleManager, map[string]*security.FieldPolicy{"goods_issue:read": {AllowedFields: []string{"*", "-goods.quantity"}}})
	require.Empty(t, send(t, blocked, 200, "POST", _search, query)["data"].([]any)[0].(fields)["history"])
	loc := after["locations"].([]any)[0].(fields)
	require.EqualValues(t, 2, loc["quantity"])
	require.EqualValues(t, 0, loc["free"])
	sell["number"] = "РН2"
	sell["goods"] = []fields{{"itemId": item, "quantity": 2, "price": "15400", "reserve": 2, "binId": bin, "orderLine": posted["goods"].([]any)[1].(fields)["code"]}}
	line := sell["goods"].([]fields)[0]
	line["price"] = "12100"
	require.Equal(t, "PART_MARGIN", w.call(422, "POST", "/document/goods-issue", sell)["code"])
	line["price"] = "15400"
	delivery := w.call(201, "POST", "/document/goods-issue", sell)
	require.Equal(t, "30800", delivery["totalAmount"])
	issuePath := "/document/goods-issue/" + delivery["id"].(string)
	w.call(200, "POST", issuePath+"/unpost", nil)
	w.call(200, "POST", issuePath+"/post", nil)
	require.Equal(t, 0, f.count("SELECT count(*) FROM reg_stock_balances WHERE item_id=$1 AND quantity<>0", item))
}

func deskVariants(t *testing.T, w *workshop, f *priceListFixture, q, choice fields, item any, model id.ID) {
	t.Helper()
	var permissions []string
	require.NoError(t, w.db.Pool.QueryRow(w.db.AdminContext(), `SELECT array_agg(p.code) FROM auth_roles r JOIN auth_role_permissions rp ON rp.role_id=r.id
 JOIN auth_permissions p ON p.id=rp.permission_id WHERE r.code=$1`, registry.RoleManager).Scan(&permissions))
	manager := w.db.Context(appctx.UserContext{UserID: id.New().String(), Roles: []string{registry.RoleManager}, Permissions: permissions})
	scope := sdktest.BuildSecurityContext(&security_profile.SecurityProfile{EntityDimensions: map[string]map[string][]string{"customer_order": {"organization": {id.New().String()}}}}, false)
	stranger := serveTradeDocumentsAs(t, w.db, security.WithDataScope(manager, scope.DataScope))
	send(t, stranger, 403, "POST", _search, q)
	for source, field := range map[string]string{"supplier_offers": "stock", "part_crosses": "source", "part_fitments": "fits", "customer_order": "goods.quantity"} {
		denied := w.as(registry.RoleManager, map[string]*security.FieldPolicy{source + ":read": {AllowedFields: []string{"*", "-" + field}}})
		send(t, denied, 403, "POST", _search, q)
	}
	p := maps.Clone(q)
	delete(p, "vehicleId")
	buyer := w.as(trade.RolePurchaser, nil)
	require.Equal(t, "12345", send(t, buyer, 200, "POST", _search, p)["data"].([]any)[0].(fields)["purchase"])
	for _, key := range []string{"supplier_prices", "supplier_offers"} {
		blocked := w.as(trade.RolePurchaser, map[string]*security.FieldPolicy{key + ":read": {AllowedFields: []string{"*", "-price"}}})
		require.NotContains(t, send(t, blocked, 200, "POST", _search, p)["data"].([]any)[0].(fields), "purchase")
	}
	f.exec("INSERT INTO cat_item_barcodes(id,owner_id,code,name,scan_key,format) VALUES ($1,$2,'BC','KB-777','KB-777','other')", id.New(), item)
	p = maps.Clone(q)
	p["brand"] = "M-a N n"
	for _, text := range []string{"w 712.75", "ФИЛЬтр", "kb-777", ""} {
		p["query"] = text
		require.Len(t, w.call(200, "POST", _search, p)["data"], 2, text)
	}
	p["brand"] = ""
	p["query"] = "W-71275"
	require.Len(t, w.call(200, "POST", _search, p)["data"], 3)
	p["brand"] = "Bosch"
	f.exec("UPDATE reg_supplier_offers SET currency_id=$1 WHERE brand_id=$2", f.foreign, f.bosch)
	require.NotContains(t, w.call(200, "POST", _search, p)["data"].([]any)[0].(fields), "price")
	deskRate(t, w, f, maps.Clone(p))
	f.exec("UPDATE reg_supplier_offers SET currency_id=$1 WHERE brand_id=$2", w.currency, f.bosch)
	other := maps.Clone(choice)
	other["query"], other["fromArticle"], other["brandId"], other["price"] = "W-71275", "W71275", f.bosch, "17500"
	p["cart"] = []fields{other}
	w.call(400, "POST", _transfer, p)
	other["checked"] = true
	send(t, buyer, 403, "POST", _transfer, p)
	retry := serveTradeDocumentsAs(t, f.db, f.db.AdminContext(), id.New().String())
	first := send(t, retry, 200, "POST", _transfer, p)
	require.Equal(t, first, send(t, retry, 200, "POST", _transfer, p))
	require.Equal(t, 2, f.count("SELECT count(*) FROM cat_items__automotive WHERE normalized_article='W71275'"))
	f.exec("INSERT INTO reg_part_fitments VALUES ($1,'W71275',$2,$3,false,'Исключение')", f.bosch, model, id.Nil())
	w.call(400, "POST", _transfer, p)
}

func deskRate(t *testing.T, w *workshop, f *priceListFixture, p fields) {
	t.Helper()
	at := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	source := id.New()
	f.exec("INSERT INTO cat_rate_sources(id,code,name,source_type) VALUES($1,'R','Курсы','coingecko')", source)
	f.exec("UPDATE sys_settings SET exchange_rates=jsonb_build_object('sourceId',$1::uuid)", source)
	usd := id.New()
	f.exec("INSERT INTO cat_currencies(id,code,name,iso_code,symbol,decimal_places) VALUES ($1,'USD','Доллар','USD','$',2)", usd)
	for currency, rate := range map[id.ID]int{f.foreign: 200, w.currency: 100} {
		f.exec("INSERT INTO reg_rate_source_mappings(currency_id,base_currency_id,rate_source_id,external_id) VALUES($1,$2,$3,$4)", currency, usd, source, currency.String())
		f.exec(`INSERT INTO reg_exchange_rates(currency_id,base_currency_id,rate_source_id,rate,multiplier,provider_updated_at,received_at,version,mapping_version,feed_attempt_id)
 VALUES($1,$2,$3,$6,100,$4,$4,1,1,$5)`, currency, usd, source, at, id.New(), rate)
	}
	p["date"] = at
	rows := w.call(200, "POST", _search, p)["data"].([]any)
	require.Equal(t, "35000", rows[0].(fields)["price"])
	f.exec("UPDATE cat_organizations SET vat_payer=TRUE WHERE id=$1", w.organization)
	p["vatMode"] = "on_top"
	row := send(t, w.admin, 200, "POST", _search, p)["data"].([]any)[0].(fields)
	require.Equal(t, "28689", row["price"])
	require.Equal(t, "22951", row["purchase"])
	f.exec("UPDATE cat_organizations SET vat_payer=FALSE WHERE id=$1", w.organization)
}

// A derived type keeps its base formula until a matching band replaces it.
// Selling prices must never depend on the buyer's right to see purchase costs.
func deskDerivedPrice(t *testing.T, w *workshop, f *priceListFixture, q fields, base id.ID, item any) {
	t.Helper()
	kind := id.New()
	f.exec(`INSERT INTO cat_price_types(id,code,name,currency_id,base_price_type_id,markup,rounding_step)
 VALUES($1,'D','Витрина',$2,$3,100000,100)`, kind, w.currency, base)
	f.exec(`INSERT INTO reg_item_prices(period,recorder_id,recorder_type,price_type_id,item_id,price,currency_id)
 VALUES('2026-12-01',$1,'price_setting',$2,$3,20000,$4)`, id.New(), base, item, w.currency)
	p := maps.Clone(q)
	p["priceTypeId"] = kind
	p["brand"] = "Mann"
	p["query"] = "W 712/75"
	const own = "/processings/part_pick/commands/find/preview"
	read := func() fields {
		data := w.call(200, "POST", own, p)["data"].([]any)
		require.Len(t, data, 1)
		row := data[0].(fields)
		require.NotContains(t, row, "purchase")
		require.NotContains(t, row, "supplierId")
		return row
	}
	require.Equal(t, "22000", read()["price"])
	band := fields{"priceTypeId": kind, "currencyId": w.currency, "band": "Основной", "lowerPrice": "12000", "upperPrice": "0", "markup": 25, "roundingStep": "100"}
	w.call(403, "POST", _rules, fields{"record": band})
	send(t, w.as(trade.RolePurchaser, nil), 204, "POST", _rules, fields{"record": band})
	require.Equal(t, "15000", read()["price"])
	p["date"] = "2026-12-02T09:00:00Z"
	require.Equal(t, "15000", read()["price"])
}
