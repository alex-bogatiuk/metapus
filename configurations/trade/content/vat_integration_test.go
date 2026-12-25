//go:build integration

package content_test

import (
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/vat_rate"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/month_closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/price_setting"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/purchases"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	v1 "github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const _vatRatesPath = "/catalog/vat-rates"

// vatRouter serves the documents, the price types and the VAT rates.
func (f *stockFixture) vatRouter(t *testing.T) *gin.Engine {
	t.Helper()
	router := f.priceTypeRouter(t)
	deps, _ := f.documentDeps(t)
	for _, catalog := range f.reg.Catalogs() {
		if catalog.EntityDefinition().Key == vat_rate.Definition.Key {
			sdktest.RegisterCatalogRoutes(router.Group(_vatRatesPath), catalog.Build(v1.CatalogDeps{
				BaseHandler: deps.BaseHandler, Numerator: deps.Numerator, PolicyEngine: deps.PolicyEngine,
			}), catalog.Permission())
		}
	}
	return router
}

// goods is the document's first line.
func goodsLine(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	lines, ok := out["goods"].([]any)
	require.True(t, ok, "%v", out)
	return lines[0].(map[string]any)
}

// The organization's «Плательщик НДС» fills the VAT of a document that says
// nothing of it. The debt is with VAT, the cost and the revenue without the
// tax the organization settles with the state.
func TestVATFollowsTheOrganization(t *testing.T) {
	f := newStockFixture(t)
	payer := f.addOrganization(t, "PAYER")
	f.exec(t, `UPDATE cat_organizations SET vat_payer = TRUE WHERE id = $1`, payer)
	router := f.vatRouter(t)
	for _, tt := range []struct {
		name                string
		org                 id.ID
		give                map[string]any
		mode, input         string
		tax, total          string
		cost, deducted, net types.MinorUnits
		debt                types.MinorUnits
	}{
		{"payer", payer, nil, "included", "deduct", "2200", "12200", 10000, 2200, 10000, 12200},
		{"payer with VAT on top", payer, map[string]any{"vatMode": "on_top"}, "on_top", "deduct", "2684", "14884", 12200, 2684, 12200, 14884},
		{"not a payer", f.organization, nil, "none", "cost", "0", "12200", 12200, 0, 12200, 12200},
		{"not a payer buys with VAT", f.organization, map[string]any{"vatMode": "included"}, "included", "cost", "2200", "12200", 12200, 0, 10000, 12200},
	} {
		t.Run(tt.name, func(t *testing.T) {
			save := func(path string, body map[string]any) map[string]any {
				body["organizationId"], body["postImmediately"] = tt.org, true
				body["goods"] = []map[string]any{{"itemId": f.oil, "quantity": 1, "price": "12200", "amount": "12200"}}
				for key, value := range tt.give {
					body[key] = value
				}
				out := callDocument(t, router, f.ctx, http.MethodPost, path, body, 201)
				require.Equal(t, tt.mode, out["vatMode"])
				line := goodsLine(t, out)
				require.Equal(t, []any{tt.tax, tt.total, tt.total}, []any{line["vatAmount"], line["total"], out["totalAmount"]})
				if tt.mode == "none" {
					require.Nil(t, line["vatRateId"])
				} else {
					require.Equal(t, vat_rate.Standard.String(), line["vatRateId"])
				}
				return out
			}
			// The server counts the total, and the tax of a sale: a client cannot
			// send its own. A purchase's tax has to be about the counted one.
			own := f.documentBody(goods_issue.Definition, "своя сумма")
			own["totalAmount"] = "1"
			callDocument(t, router, f.ctx, http.MethodPost, documentPath(goods_issue.Definition), own, 400)
			counted := f.documentBody(goods_receipt.Definition, "свой НДС")
			counted["goods"] = []map[string]any{{"itemId": f.oil, "quantity": 1, "amount": "12200", "vatAmount": "1"}}
			callDocument(t, router, f.ctx, http.MethodPost, documentPath(goods_receipt.Definition), counted, 400)

			debtKey := settlementKey(tt.org, f.supplier, id.Nil(), f.currency)
			owed, due := f.supplierDebt(t, debtKey), f.buyerDebt(t, debtKey)

			receipt := save(documentPath(goods_receipt.Definition), f.documentBody(goods_receipt.Definition, "ПН "+tt.name))
			require.Equal(t, tt.input, receipt["inputVat"])
			bought, err := purchases.Register.Movements(f.ctx, id.MustParse(receipt["id"].(string)))
			require.NoError(t, err)
			require.Len(t, bought, 1)
			require.Equal(t, []types.MinorUnits{tt.cost, tt.deducted}, []types.MinorUnits{bought[0].Amount, bought[0].VATAmount})
			require.Equal(t, tt.debt, f.supplierDebt(t, debtKey)-owed)

			issue := save(documentPath(goods_issue.Definition), f.documentBody(goods_issue.Definition, "РН "+tt.name))
			sold, err := sales.Register.Movements(f.ctx, id.MustParse(issue["id"].(string)))
			require.NoError(t, err)
			require.Len(t, sold, 1)
			require.Equal(t, tt.net, sold[0].Revenue)
			require.Equal(t, tt.debt, sold[0].Revenue+sold[0].VATAmount)
			require.Equal(t, tt.debt, f.buyerDebt(t, debtKey)-due)
		})
	}
}

// A receipt keeps the supplier's rounding of the tax: it goes to the debt and
// the purchases, stays when the receipt is saved again, and is counted anew
// for a new amount, a new mode or once it is cleared.
func TestReceiptKeepsTheSuppliersVAT(t *testing.T) {
	f := newStockFixture(t)
	f.exec(t, `UPDATE cat_organizations SET vat_payer = TRUE WHERE id = $1`, f.organization)
	router := f.vatRouter(t)
	path := documentPath(goods_receipt.Definition)
	body := f.documentBody(goods_receipt.Definition, "ПН-копейка")
	body["organizationId"], body["vatMode"] = f.organization, "on_top"
	body["goods"] = []map[string]any{{"itemId": f.oil, "quantity": 3, "price": "1002", "amount": "3006", "vatAmount": "660"}}
	out := callDocument(t, router, f.ctx, http.MethodPost, path, body, 201)
	expect := func(tax, total string) {
		t.Helper()
		line := goodsLine(t, out)
		require.Equal(t, []any{tax, total, total}, []any{line["vatAmount"], line["total"], out["totalAmount"]})
	}
	expect("660", "3666")

	own := path + "/" + out["id"].(string)
	debtKey := settlementKey(f.organization, f.supplier, id.Nil(), f.currency)
	owed := f.supplierDebt(t, debtKey)
	callDocument(t, router, f.ctx, http.MethodPost, own+"/post", nil, 200)
	require.Equal(t, types.MinorUnits(3666), f.supplierDebt(t, debtKey)-owed)
	bought, err := purchases.Register.Movements(f.ctx, id.MustParse(out["id"].(string)))
	require.NoError(t, err)
	require.Len(t, bought, 1)
	require.Equal(t, []types.MinorUnits{3006, 660}, []types.MinorUnits{bought[0].Amount, bought[0].VATAmount})
	out = callDocument(t, router, f.ctx, http.MethodPost, own+"/unpost", nil, 200)

	// The form sends the whole line back with what the user changed.
	save := func(change map[string]any, status int) map[string]any {
		line := goodsLine(t, out)
		give := map[string]any{"lineId": line["lineId"], "itemId": f.oil}
		for _, key := range []string{"quantity", "price", "amount", "vatRateId", "vatAmount"} {
			give[key] = line[key]
		}
		for key, value := range change {
			switch {
			case key == "vatMode":
				body[key] = value
			case value == nil:
				delete(give, key)
			default:
				give[key] = value
			}
		}
		body["version"], body["goods"] = out["version"], []map[string]any{give}
		return callDocument(t, router, f.ctx, http.MethodPut, own, body, status)
	}
	out = save(nil, 200)
	expect("660", "3666")
	require.Contains(t, save(map[string]any{"vatAmount": "700"}, 400)["message"], "Строка 1: НДС")
	out = save(map[string]any{"amount": "3000"}, 200)
	expect("660", "3660")
	out = save(map[string]any{"amount": "3006"}, 200)
	expect("661", "3667")
	out = save(map[string]any{"vatAmount": "660"}, 200)
	expect("660", "3666")
	out = save(map[string]any{"vatMode": "included"}, 200)
	expect("542", "3006")
	out = save(map[string]any{"vatAmount": "541"}, 200)
	expect("541", "3006")
	// The form leaves an emptied cell out of the line.
	out = save(map[string]any{"vatAmount": nil}, 200)
	expect("542", "3006")
	out = save(map[string]any{"vatAmount": "541"}, 200)
	out = save(map[string]any{"vatAmount": "0"}, 200)
	expect("542", "3006")
}

// Organizations keep their goods apart at one warehouse, and an order ships
// and reserves only its own organization's.
func TestStockIsTheOrganizations(t *testing.T) {
	f := newStockFixture(t)
	f.stockUp(t, f.organization)
	other := f.addOrganization(t, "ORG-B")
	router := f.settlementRouter(t)

	sale := f.documentBody(goods_issue.Definition, "чужой товар")
	sale["organizationId"], sale["postImmediately"] = other, true
	out := callDocument(t, router, f.ctx, http.MethodPost, documentPath(goods_issue.Definition), sale, 422)
	require.Equal(t, accumulation.CodeInsufficientBalance, out["code"])

	body := f.documentBody(customer_order.Definition, "ЗК-А")
	body["organizationId"], body["stateId"], body["postImmediately"] = f.organization, order_state.Working, true
	order := callDocument(t, router, f.ctx, http.MethodPost, documentPath(customer_order.Definition), body, 201)

	bought := f.documentBody(goods_receipt.Definition, "под чужой заказ")
	bought["organizationId"], bought["postImmediately"] = other, true
	bought["goods"] = []map[string]any{{"itemId": f.oil, "quantity": 1, "amount": "120", "customerOrderId": order["id"]}}
	out = callDocument(t, router, f.ctx, http.MethodPost, documentPath(goods_receipt.Definition), bought, 422)
	require.Equal(t, customer_order.CodeOtherOrganization, out["code"])
	bought["organizationId"] = f.organization
	callDocument(t, router, f.ctx, http.MethodPost, documentPath(goods_receipt.Definition), bought, 201)
}

// An order of a payer takes a price list without VAT with VAT on top.
func TestOrderTakesTheVATOfItsPrices(t *testing.T) {
	f := newStockFixture(t)
	f.exec(t, `UPDATE cat_organizations SET vat_payer = TRUE WHERE id = $1`, f.organization)
	f.exec(t, `UPDATE cat_items SET vat_rate_id = $2 WHERE id = $1`, f.pads, vat_rate.Reduced)
	router := f.vatRouter(t)
	wholesale := callDocument(t, router, f.ctx, http.MethodPost, _priceTypesPath,
		map[string]any{"code": "OPT", "name": "Оптовая", "currencyId": f.currency, "withoutVat": true}, 201)
	setting := f.priceSetting(id.MustParse(wholesale["id"].(string)), day(11, 1), 10000)
	require.NoError(t, f.post(setting))

	body := f.documentBody(customer_order.Definition, "ЗК-ОПТ")
	body["organizationId"], body["priceTypeId"] = f.organization, wholesale["id"]
	body["goods"] = []map[string]any{{"itemId": f.oil, "quantity": 2}, {"itemId": f.pads, "quantity": 1, "price": "5000", "amount": "5000"}}
	order := callDocument(t, router, f.ctx, http.MethodPost, documentPath(customer_order.Definition), body, 201)
	require.Equal(t, "on_top", order["vatMode"])
	line := goodsLine(t, order)
	require.Equal(t, []any{"10000", "20000", "4400", "24400"}, []any{line["price"], line["amount"], line["vatAmount"], line["total"]})
	pads := order["goods"].([]any)[1].(map[string]any)
	require.Equal(t, []any{vat_rate.Reduced.String(), "500", "5500"}, []any{pads["vatRateId"], pads["vatAmount"], pads["total"]})
	require.Equal(t, "29900", order["totalAmount"])

	body["number"], body["vatMode"] = "ЗК-РОЗН", "included"
	line = goodsLine(t, callDocument(t, router, f.ctx, http.MethodPost, documentPath(customer_order.Definition), body, 201))
	require.Equal(t, []any{"12200", "24400", "4400", "24400"}, []any{line["price"], line["amount"], line["vatAmount"], line["total"]})
}

// A line that changes its item comes without the rate and the price of the
// old one (GoodsLine, meta clearOn): it takes the new item's rate, and the
// price is counted by that rate. A rate given with the item stands.
func TestOrderLineTakesTheVATOfItsNewItem(t *testing.T) {
	f := newStockFixture(t)
	f.exec(t, `UPDATE cat_organizations SET vat_payer = TRUE WHERE id = $1`, f.organization)
	f.exec(t, `UPDATE cat_items SET vat_rate_id = $2 WHERE id = $1`, f.pads, vat_rate.Reduced)
	router := f.vatRouter(t)
	wholesale := callDocument(t, router, f.ctx, http.MethodPost, _priceTypesPath,
		map[string]any{"code": "OPT", "name": "Оптовая", "currencyId": f.currency, "withoutVat": true}, 201)
	setting := f.priceSetting(id.MustParse(wholesale["id"].(string)), day(11, 1), 10000)
	setting.Prices = append(setting.Prices, price_setting.PriceLine{LineID: id.New(), LineNo: 2, ItemID: f.pads, Price: 10000})
	require.NoError(t, f.post(setting))

	orders := documentPath(customer_order.Definition)
	body := f.documentBody(customer_order.Definition, "ЗК-НДС")
	body["organizationId"], body["priceTypeId"], body["vatMode"] = f.organization, wholesale["id"], "included"
	body["goods"] = []map[string]any{{"itemId": f.oil, "quantity": 1}}
	order := callDocument(t, router, f.ctx, http.MethodPost, orders, body, 201)
	line := goodsLine(t, order)
	require.Equal(t, []any{vat_rate.Standard.String(), "12200", "2200"}, []any{line["vatRateId"], line["price"], line["vatAmount"]})

	for _, tt := range []struct {
		name             string
		rate             any
		wantRate         id.ID
		wantPrice, wantV string
	}{
		{"the item's", nil, vat_rate.Reduced, "11000", "1000"},
		{"given with the item", vat_rate.Zero, vat_rate.Zero, "10000", "0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body["version"] = order["version"]
			body["goods"] = []map[string]any{{"lineId": line["lineId"], "itemId": f.pads, "quantity": 1, "amount": "0", "vatRateId": tt.rate}}
			order = callDocument(t, router, f.ctx, http.MethodPut, orders+"/"+order["id"].(string), body, 200)
			got := goodsLine(t, order)
			require.Equal(t, []any{line["lineId"], tt.wantRate.String(), tt.wantPrice, tt.wantV}, []any{got["lineId"], got["vatRateId"], got["price"], got["vatAmount"]})
		})
	}
}

// An invoice's line that changes its item comes without the old one's rate,
// and a receipt's without its tax: it takes the new item's. The price is the
// invoice's own and stays.
func TestInvoiceLineTakesTheVATOfItsNewItem(t *testing.T) {
	f := newStockFixture(t)
	f.exec(t, `UPDATE cat_organizations SET vat_payer = TRUE WHERE id = $1`, f.organization)
	f.exec(t, `UPDATE cat_items SET vat_rate_id = $2 WHERE id = $1`, f.pads, vat_rate.Reduced)
	router := f.vatRouter(t)
	for _, definition := range []entity.Definition{goods_receipt.Definition, goods_issue.Definition} {
		t.Run(definition.Key, func(t *testing.T) {
			path := documentPath(definition)
			body := f.documentBody(definition, "НДС-"+definition.Key)
			body["organizationId"], body["vatMode"] = f.organization, "on_top"
			body["goods"] = []map[string]any{{"itemId": f.oil, "quantity": 1, "price": "10000", "amount": "10000"}}
			out := callDocument(t, router, f.ctx, http.MethodPost, path, body, 201)
			line := goodsLine(t, out)
			require.Equal(t, []any{vat_rate.Standard.String(), "2200"}, []any{line["vatRateId"], line["vatAmount"]})

			body["version"] = out["version"]
			body["goods"] = []map[string]any{{"lineId": line["lineId"], "itemId": f.pads, "quantity": 1, "price": "10000", "amount": "10000", "vatRateId": nil}}
			got := goodsLine(t, callDocument(t, router, f.ctx, http.MethodPut, path+"/"+out["id"].(string), body, 200))
			require.Equal(t, []any{line["lineId"], vat_rate.Reduced.String(), "10000", "1000", "11000"},
				[]any{got["lineId"], got["vatRateId"], got["price"], got["vatAmount"], got["total"]})
		})
	}
}

// A rate documents are calculated by keeps its percent; the main one is one.
func TestVATRatesKeepWhatDocumentsUse(t *testing.T) {
	f := newStockFixture(t)
	router := f.vatRouter(t)
	path := _vatRatesPath + "/" + vat_rate.Standard.String()
	rate := callDocument(t, router, f.ctx, http.MethodGet, path, nil, 200)
	require.Equal(t, true, rate["isMain"])

	receipt := f.documentBody(goods_receipt.Definition, "ПН-22")
	receipt["organizationId"], receipt["vatMode"] = f.organization, "included"
	callDocument(t, router, f.ctx, http.MethodPost, documentPath(goods_receipt.Definition), receipt, 201)
	change := func(percent int, want int) map[string]any {
		return callDocument(t, router, f.ctx, http.MethodPut, path,
			map[string]any{"code": rate["code"], "name": rate["name"], "percent": percent, "isMain": true, "version": rate["version"]}, want)
	}
	require.Equal(t, vat_rate.CodeLocked, change(25, 422)["code"])

	created := callDocument(t, router, f.ctx, http.MethodPost, _vatRatesPath, map[string]any{"code": "VAT25", "name": "25%", "percent": 25, "isMain": true}, 201)
	require.Equal(t, true, created["isMain"])
	require.Equal(t, false, callDocument(t, router, f.ctx, http.MethodGet, path, nil, 200)["isMain"], "the new main rate replaces the old one")
}

// A closing keeps the cost in the tenant's accounting currency.
func TestMonthClosingTakesTheAccountingCurrency(t *testing.T) {
	f := newStockFixture(t)
	f.exec(t, `UPDATE cat_currencies SET is_base = TRUE WHERE id = $1`, f.currency)
	router := f.settlementRouter(t)
	out := callDocument(t, router, f.ctx, http.MethodPost, documentPath(month_closing.Definition), map[string]any{"number": "ЗМ-1", "date": "2026-11-30T10:00:00Z"}, 201)
	require.Equal(t, f.currency.String(), out["currencyId"])
	expectOrganization(t, out, f.organization)
}

// A line that comes with a price alone, or with an amount alone, gets the
// other before the tax is taken, in every document with prices. Changing the
// quantity without an amount counts it again; an amount given is kept.
func TestLinesGetTheirAmountsByThePrice(t *testing.T) {
	f := newStockFixture(t)
	f.exec(t, `UPDATE cat_organizations SET vat_payer = TRUE WHERE id = $1`, f.organization)
	router := f.vatRouter(t)
	for _, def := range []entity.Definition{goods_receipt.Definition, goods_issue.Definition, customer_order.Definition} {
		t.Run(def.Name, func(t *testing.T) {
			body := f.documentBody(def, "Сумма "+def.Name)
			body["organizationId"] = f.organization
			body["goods"] = []map[string]any{{"itemId": f.oil, "quantity": 10, "price": "12200"}}
			out := callDocument(t, router, f.ctx, http.MethodPost, documentPath(def), body, 201)
			line := goodsLine(t, out)
			require.Equal(t, []any{"12200", "122000", "22000", "122000"}, []any{line["price"], line["amount"], line["vatAmount"], line["total"]})

			save := func(give map[string]any) map[string]any {
				give["lineId"], give["itemId"] = line["lineId"], f.oil
				body["version"], body["goods"] = out["version"], []map[string]any{give}
				out = callDocument(t, router, f.ctx, http.MethodPut, documentPath(def)+"/"+out["id"].(string), body, 200)
				return goodsLine(t, out)
			}
			line = save(map[string]any{"quantity": 5, "price": "12200"})
			require.Equal(t, "61000", line["amount"])
			line = save(map[string]any{"quantity": 3, "amount": "100000"})
			require.Equal(t, []any{"33333", "100000"}, []any{line["price"], line["amount"]})
			line = save(map[string]any{"quantity": 3, "price": "33333", "amount": "100000"})
			require.Equal(t, []any{"33333", "100000"}, []any{line["price"], line["amount"]})
		})
	}
}
