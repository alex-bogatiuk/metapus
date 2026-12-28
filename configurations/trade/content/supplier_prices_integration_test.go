//go:build integration

package content_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/price_setting"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

const _purchaseRecords = "/registers/supplier_prices/records"

func (f *purchasing) priceRoutes() {
	for _, r := range sdktest.NewRouter(f.reg).Routes() {
		if path := strings.TrimPrefix(r.Path, "/api/v1"); strings.HasPrefix(path, "/registers/") && strings.Contains(path, "/records") {
			f.router.Handle(r.Method, path, r.HandlerFunc)
		}
	}
}

func (f *purchasing) offer(currency id.ID) fields {
	return fields{"period": "2026-11-03", "supplierId": f.supplier, "itemId": f.oil, "currencyId": currency, "unit": "шт.", "price": "12345", "validUntil": "2026-11-05"}
}

func TestPurchasePriceAccessAndDates(t *testing.T) {
	f := newPurchasing(t)
	f.priceRoutes()
	buyer := f.roleUser(t, content.RolePurchaser)
	manager := f.roleUser(t, registry.RoleManager)
	add := func(ctx context.Context, r fields, status int) {
		t.Helper()
		callDocument(t, f.router, ctx, "POST", _purchaseRecords+"/changes", fields{"record": r}, status)
	}
	for k, v := range (fields{"unit": "л", "price": "0", "validUntil": "2026-11-02"}) {
		invalid := f.offer(f.currency)
		invalid[k] = v
		add(buyer, invalid, 400)
	}
	add(manager, f.offer(f.currency), 403)
	add(buyer, f.offer(f.currency), 204)
	callDocument(t, f.router, manager, "GET", _purchaseRecords, nil, 403)
	callDocument(t, f.router, manager, "GET", _purchaseRecords+"/count", nil, 403)
	callDocument(t, f.router, buyer, "GET", _purchaseRecords, nil, 200)
	hidden := sdktest.WithFieldPolicies(buyer, map[string]*security.FieldPolicy{"supplier_prices:read": {AllowedFields: []string{"*", "-price"}}})
	add(hidden, f.offer(f.currency), 403)
	def := supplier_order.Definition
	callDocument(t, f.router, manager, "POST", documentPath(def), f.draft(day(11, 3), f.from(f.supplier), f.line(2, "refreshPrice", true)), 403)
	tests := []struct {
		name     string
		give     context.Context
		supplier id.ID
		day      int
		want     bool
	}{
		{"first", buyer, f.supplier, 3, true}, {"last", buyer, f.supplier, 5, true}, {"expired", buyer, f.supplier, 6, false}, {"early", buyer, f.supplier, 2, false}, {"other", buyer, f.second, 3, false}, {"no register", manager, f.supplier, 3, false}, {"hidden price", hidden, f.supplier, 3, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := callDocument(t, f.router, tt.give, "POST", documentPath(def), f.draft(day(11, tt.day), f.from(tt.supplier), f.line(2)), 201)
			l := goodsOf(o)[0]
			require.NotContains(t, l, "priceSnapshot")
			if tt.want {
				require.Equal(t, "12345", l["price"])
				require.Equal(t, "24690", l["amount"])
			} else {
				require.Nil(t, l["price"])
				require.Equal(t, "Нет цены", l["priceOrigin"])
			}
		})
	}
	box := id.New()
	f.exec(t, `INSERT INTO cat_item_packages(id,owner_id,code,name,ratio) VALUES($1,$2,'A','Коробка',120000)`, box, f.oil)
	o := f.ordered(t, f.line(24, "packageId", box, "packages", 2))
	require.Equal(t, "296280", goodsOf(o)[0]["amount"])
	receipt := f.draftOf(t, goods_receipt.Definition, def, o)
	require.Equal(t, "12345", goodsOf(receipt)[0]["price"])
	f.exec(t, `UPDATE reg_supplier_prices SET price=20000`)
	byAmount := f.edit(t, def, o, withLine(0, "amount", "336000"))
	require.Equal(t, "14000", goodsOf(byAmount)[0]["price"])
	require.Equal(t, "Вручную", goodsOf(byAmount)[0]["priceOrigin"])
	manual := f.edit(t, def, o, withLine(0, "price", "15000"))
	require.Equal(t, "360000", goodsOf(manual)[0]["amount"])
	again := f.edit(t, def, manual, nil)
	require.Equal(t, "Вручную", goodsOf(again)[0]["priceOrigin"])
	require.Equal(t, "15000", goodsOf(again)[0]["price"])
	refreshed := f.edit(t, def, again, withLine(0, "refreshPrice", true))
	require.Equal(t, "20000", goodsOf(refreshed)[0]["price"])
	require.Equal(t, false, goodsOf(refreshed)[0]["refreshPrice"])
}

func TestPurchasePriceFromDemandAndRestrictedReads(t *testing.T) {
	f := newPurchasing(t)
	f.priceRoutes()
	buyer := f.roleUser(t, content.RolePurchaser)
	accountant := f.roleUser(t, registry.RoleAccountant)
	change := fields{"record": f.offer(f.currency)}
	callDocument(t, f.router, buyer, "POST", _purchaseRecords+"/changes", change, 204)
	callDocument(t, f.router, accountant, "GET", _purchaseRecords, nil, 200)
	callDocument(t, f.router, accountant, "POST", _purchaseRecords+"/changes", change, 403)
	customer := f.wanted(t, f.line(3))
	path := documentPath(supplier_order.Definition)
	basis := callDocument(t, f.router, buyer, "GET", path+"/based-on/customer_order/"+customer["id"].(string), nil, 200)
	body := editable(basis, with("supplierId", f.supplier))
	body["date"], body["number"] = day(11, 3), "SP-BASIS"
	o := callDocument(t, f.router, buyer, "POST", path, withPosting(body), 201)
	require.Equal(t, "12345", goodsOf(o)[0]["price"])
	f.travels(t, o, 3)
	for _, scope := range []string{"organization", "warehouse"} {
		outside := withSecurityProfile(buyer, map[string][]string{scope: {id.New().String()}}, nil)
		callDocument(t, f.router, outside, "GET", path+"/"+o["id"].(string), nil, 403)
	}
	keeper := withSecurityProfile(f.roleUser(t, content.RoleStorekeeper), nil, map[string]*security.FieldPolicy{"supplier_order:read": {AllowedFields: []string{"*", "-total_amount"}, TableParts: map[string][]string{"goods": {"*", "-price", "-amount", "-total"}}}})
	limited := callDocument(t, f.router, keeper, "GET", path+"/"+o["id"].(string), nil, 200)
	require.NotContains(t, goodsOf(limited)[0], "price")
	require.NotContains(t, goodsOf(limited)[0], "priceSnapshot")
	// A receipt based on a single order takes only the visible source fields.
	receipt := callDocument(t, f.router, keeper, "GET", documentPath(goods_receipt.Definition)+"/based-on/supplier_order/"+o["id"].(string), nil, 200)
	require.Equal(t, "0", goodsOf(receipt)[0]["price"])
	require.Equal(t, "0", goodsOf(receipt)[0]["amount"])
	callDocument(t, f.router, keeper, "POST", documentPath(goods_receipt.Definition)+"/fill/goods", filling(f.from(f.supplier)), 403)
}

func TestPurchasePriceVATAndExpiry(t *testing.T) {
	f := newPurchasing(t)
	f.priceRoutes()
	f.exec(t, `UPDATE cat_organizations SET vat_payer=TRUE WHERE id=$1`, f.organization)
	r := f.offer(f.currency)
	r["withoutVat"], r["price"] = true, "10000"
	f.call(t, "POST", _purchaseRecords+"/changes", fields{"record": r}, 204)
	r["period"], r["validUntil"], r["price"] = "2026-11-04", "2026-11-04", "20000"
	f.call(t, "POST", _purchaseRecords+"/changes", fields{"record": r}, 204)
	def := supplier_order.Definition
	input := f.from(f.supplier)
	input["vatMode"] = "included"
	order := func(d int) fields {
		return f.call(t, "POST", documentPath(def), f.draft(day(11, d), input, f.line(2)), 201)
	}
	first := order(3)
	require.Equal(t, "12200", goodsOf(first)[0]["price"])
	require.Equal(t, "4400", goodsOf(first)[0]["vatAmount"])
	require.Equal(t, "24400", goodsOf(order(4))[0]["price"])
	require.Nil(t, goodsOf(order(5))[0]["price"], "an expired revision must not revive an older price")
	edit := editable(first, with("date", day(11, 4)))
	edit["version"] = first["version"]
	f.call(t, "PUT", pathOf(def, first), edit, 400)
	edit["date"] = day(11, 5)
	edit["goods"].([]fields)[0]["refreshPrice"] = true
	f.call(t, "PUT", pathOf(def, first), edit, 400)
	still := f.call(t, "GET", pathOf(def, first), nil, 200)
	require.Equal(t, "12200", goodsOf(still)[0]["price"])
}

func TestPurchasePriceSavedExchange(t *testing.T) {
	f := newPurchasing(t)
	f.priceRoutes()
	usd, source := id.New(), id.New()
	f.exec(t, `INSERT INTO cat_currencies(id,code,name,iso_code,symbol,decimal_places) VALUES ($1,'USD','Доллар','USD','$',2)`, usd)
	f.exec(t, `INSERT INTO cat_rate_sources(id,code,name,source_type) VALUES($1,'R','Курсы','coingecko')`, source)
	f.exec(t, `UPDATE sys_settings SET exchange_rates=jsonb_build_object('sourceId',$1::uuid)`, source)
	f.exec(t, `INSERT INTO reg_rate_source_mappings(currency_id,base_currency_id,rate_source_id,external_id) VALUES($1,$2,$3,'rub')`, f.currency, usd, source)
	f.call(t, "POST", _purchaseRecords+"/changes", fields{"record": f.offer(usd)}, 204)
	def := supplier_order.Definition
	f.refuse(t, "TRADE_PURCHASE_RATE_REQUIRED", def, day(11, 3), f.from(f.supplier), f.line(2))
	quote := func(version, rate int, at time.Time) {
		f.exec(t, `INSERT INTO reg_exchange_rates(currency_id,base_currency_id,rate_source_id,rate,multiplier,provider_updated_at,received_at,version,mapping_version,feed_attempt_id) VALUES($1,$2,$3,$4,100,$5,$5,$6,1,$7)`, f.currency, usd, source, rate, at, version, id.New())
	}
	at := day(11, 3)
	quote(1, 1, at.Add(time.Minute))
	quote(1, 1, at.Add(-15*time.Minute))
	f.refuse(t, "TRADE_PURCHASE_RATE_REQUIRED", def, at, f.from(f.supplier), f.line(2))
	quote(1, 2, at)
	o := f.call(t, http.MethodPost, documentPath(def), f.draft(at, f.from(f.supplier), f.line(2)), 201)
	require.Equal(t, "617250", goodsOf(o)[0]["price"])
	snapshot := func() supplier_order.PriceSnapshot {
		var raw []byte
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT price_snapshot FROM doc_supplier_orders__goods WHERE document_id=$1`, o["id"]).Scan(&raw))
		var s supplier_order.PriceSnapshot
		require.NoError(t, json.Unmarshal(raw, &s))
		return s
	}
	original := snapshot()
	require.Equal(t, source, original.Exchange.To.Source.ID)
	require.Equal(t, 100, original.Exchange.To.Multiplier)
	quote(2, 4, at)
	f.call(t, "POST", pathOf(def, o)+"/post", nil, 200)
	saved := f.edit(t, def, o, withLine(0, "quantity", 3))
	require.Equal(t, "617250", goodsOf(saved)[0]["price"])
	require.Equal(t, "1851750", goodsOf(saved)[0]["amount"])
	require.Equal(t, original, snapshot())
	price, err := snapshot().Price()
	require.NoError(t, err)
	require.EqualValues(t, 617250, price)
	f.call(t, "POST", pathOf(def, o)+"/unpost", nil, 200)
	f.call(t, "POST", pathOf(def, o)+"/post", nil, 200)
	require.Equal(t, original, snapshot())
	omitted := f.edit(t, def, saved, func(_ fields, lines []fields) {
		delete(lines[0], "price")
		delete(lines[0], "amount")
	})
	require.Equal(t, "617250", goodsOf(omitted)[0]["price"])
	require.Equal(t, original, snapshot())
	priceOmitted := f.edit(t, def, omitted, func(_ fields, lines []fields) { delete(lines[0], "price") })
	require.Equal(t, "617250", goodsOf(priceOmitted)[0]["price"])
	require.Equal(t, original, snapshot())
	fresh := f.edit(t, def, priceOmitted, withLine(0, "refreshPrice", true))
	require.Equal(t, "308625", goodsOf(fresh)[0]["price"])
	updated := snapshot()
	require.Equal(t, 2, updated.Exchange.To.Version)
	f.exec(t, `UPDATE cat_rate_sources SET is_active=FALSE WHERE id=$1`, source)
	f.editRefused(t, "TRADE_PURCHASE_RATE_REQUIRED", def, fresh, withLine(0, "refreshPrice", true))
	require.Equal(t, updated, snapshot(), "failed refresh rolls back the line and rate")
	kept := f.edit(t, def, fresh, nil)
	require.Equal(t, "308625", goodsOf(kept)[0]["price"])
	manual := f.edit(t, def, kept, withLine(0, "price", "10000"))
	require.Equal(t, "Вручную", goodsOf(manual)[0]["priceOrigin"])
	require.Equal(t, "30000", goodsOf(manual)[0]["amount"])
}

func TestDerivedPriceOnOrder(t *testing.T) {
	f := newStockFixture(t)
	router := f.priceTypeRouter(t)
	base := f.createPriceType(t, router, "Базовая", f.currency, false)
	body := f.priceSettingBody(base)
	body["postImmediately"] = true
	body["date"] = day(11, 1).AddDate(-1, 0, 0)
	callDocument(t, router, f.ctx, "POST", documentPath(price_setting.Definition), body, 201)
	derived := callDocument(t, router, f.ctx, "POST", _priceTypesPath, fields{"code": "PT-V", "name": "Витрина", "currencyId": f.currency, "basePriceTypeId": base, "markup": 25, "roundingStep": "100", "isMain": true}, 201)
	order := f.documentBody(customer_order.Definition, "Витрина")
	order["goods"] = []fields{{"itemId": f.oil, "quantity": 2}}
	out := callDocument(t, router, f.ctx, "POST", documentPath(customer_order.Definition), order, 201)
	require.Equal(t, "200", goodsOf(out)[0]["price"])
	sdktest.RegisterProcessingRoutes(router.Group(""), f.reg, nil, nil)
	show := fields{"template": "price_tag", "priceTypeId": derived["id"], "items": []fields{{"itemId": f.oil, "quantity": 1}}}
	tags := callDocument(t, router, f.roleUser(t, registry.RoleManager), "POST", "/processings/print_labels/commands/layout/preview", show, 200)
	require.Contains(t, tags["page"], "2,00 RUB")
	setting := f.priceSettingBody(id.MustParse(derived["id"].(string)))
	setting["number"] = "УЦ-2"
	callDocument(t, router, f.ctx, "POST", documentPath(price_setting.Definition), setting, 400)
	callDocument(t, router, f.ctx, "PUT", _priceTypesPath+"/"+base.String(), fields{"code": "PT-B", "name": "Петля", "currencyId": f.currency, "basePriceTypeId": derived["id"], "version": 1}, 400)
}
