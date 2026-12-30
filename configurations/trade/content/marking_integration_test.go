//go:build integration

package content_test

import (
	"encoding/base64"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bin_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/marking"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/edo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security_profile"
)

func TestD01Tires(t *testing.T) {
	f := newS02Fixture(t)
	product := f.call(t, http.MethodPost, "/all/catalog/items", fields{"code": "D01", "name": "Шина зимняя", "unit": "шт.", "markingGroup": "tire", "gtin": "04601234567893", "markingCapacity": 1, "okeiCode": "796"}, 201)["id"]
	code := "0104601234567893215AbC123456789\x1d91abcd\x1d92" + strings.Repeat("X", 44)
	other := strings.Replace(code, "AbC", "AbD", 1)
	f.postDoc(t, goods_receipt.Definition, day(time.February, 2), fields{"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency}, fields{"itemId": product, "quantity": 2, "price": "1500", "markingCodes": code + " " + other})
	trace := func(want string) {
		result := f.previewProcessing(t, f.roleCtx(t, content.RoleStorekeeper), content.MarkingTrace, "trace", fields{"code": code}, 200)
		steps := result["data"].(fields)["steps"].([]any)
		require.Equal(t, want, steps[len(steps)-1].(fields)["available"])
	}
	trace("1.0000")
	clerk := f.roleCtx(t, content.RoleStorekeeper)
	scope := sdktest.BuildSecurityContext(&security_profile.SecurityProfile{
		EntityDimensions: map[string]map[string][]string{
			"stock": {"organization": {f.org2.String()}},
		},
	}, false)
	f.previewProcessing(t, security.WithDataScope(clerk, scope.DataScope), content.MarkingTrace, "trace", fields{"code": code}, 403)
	hidden := sdktest.WithFieldPolicies(clerk, map[string]*security.FieldPolicy{
		"goods_receipt:read": {AllowedFields: []string{"*"}, TableParts: map[string][]string{"goods": {"*", "-marking_codes"}}},
	})
	f.previewProcessing(t, hidden, content.MarkingTrace, "trace", fields{"code": code}, 403)

	header := fields{"customerId": f.customer, "currencyId": f.currency, "warehouseId": f.warehouse}
	line := fields{"itemId": product, "quantity": 1, "price": "2000", "markingCodes": code}
	invoice := f.postDoc(t, goods_issue.Definition, day(time.February, 3), header, line)
	trace("0.0000")
	header["postImmediately"] = true
	header["date"] = day(time.February, 4).Format(time.RFC3339)
	header["number"] = "RN-" + id.Compact(id.New())[16:]
	header["goods"] = []fields{line}
	f.refused(t, http.MethodPost, documentPath(goods_issue.Definition), header, 422, marking.CodeInvalid)
	ret := f.postDoc(t, sales_return.Definition, day(time.February, 5), fields{"goodsIssueId": invoice["id"], "warehouseId": f.warehouse}, fields{"sourceLine": 1, "itemId": product, "quantity": 1, "markingCodes": code})
	trace("1.0000")
	path := documentPath(sales_return.Definition) + "/" + ret["id"].(string)
	f.call(t, http.MethodPost, path+"/unpost", nil, 200)
	trace("0.0000")
	f.call(t, http.MethodPost, path+"/post", nil, 200)
	trace("1.0000")
	f.previewProcessing(t, f.roleCtx(t, content.RoleCashier), content.MarkingTrace, "trace", fields{"code": code}, 403)
}

func TestD01TwoTenantUPD(t *testing.T) {
	f := newClosingFixture(t)
	const gtin = "04601234567893"
	const cis = "0104601234567893215AbC123456789"
	const code = cis + "\x1d93abcd"
	product := id.New()
	f.exec(t, `INSERT INTO cat_items(id,code,name,kind,unit,okei_code,marking_group,gtin,marking_capacity) VALUES($1,'D01','Масло','goods','л','112','oil',$2,200000)`, product, gtin)
	r := f.documentBody(goods_receipt.Definition, "D01-IN")
	r["organizationId"], r["postImmediately"] = f.organization, true
	r["goods"] = []fields{{"itemId": product, "quantity": 20, "price": "50000", "markingCodes": code}}
	callDocument(t, f.router, f.ctx, http.MethodPost, documentPath(goods_receipt.Definition), r, 201)
	g := f.documentBody(goods_issue.Definition, "D01-OUT")
	g["organizationId"], g["customerId"], g["vatMode"], g["postImmediately"] = f.organization, f.customer, "included", true
	g["goods"] = []fields{{"itemId": product, "quantity": 20, "price": "122000", "vatRateId": f.vat22, "markingCodes": code}}
	gi := callDocument(t, f.router, f.manager, http.MethodPost, documentPath(goods_issue.Definition), g, 201)
	inv := f.cmd(t, f.accountant, "issue/run", fields{"basisType": "GoodsIssue", "basisId": gi["id"]}, 200)["result"].(fields)["data"].(fields)["id"]
	xml := f.cmd(t, f.accountant, "download_xml/preview", fields{"docKind": "tax_invoice", "documentId": inv, "revisionNo": 0}, 200)["data"].(fields)["xmlBase64"].(string)
	raw, err := base64.StdEncoding.DecodeString(xml)
	require.NoError(t, err)
	require.NoError(t, edo.ValidateXML(t.Context(), "5.03", raw, true))
	require.Contains(t, string(raw), cis)
	require.NotContains(t, string(raw), "93abcd")
	f.checkEDOLostReply(t, inv.(string))
	buyer := newS02Fixture(t)
	buyer.exec(t, `UPDATE cat_organizations SET inn='7801234568' WHERE id=$1`, buyer.organization)
	buyer.exec(t, `UPDATE cat_counterparties SET inn='7701234567' WHERE id=$1`, buyer.supplier)
	item := buyer.call(t, http.MethodPost, "/all/catalog/items", fields{"code": "D01", "name": "Масло", "unit": "л", "markingGroup": "oil", "gtin": gtin, "markingCapacity": 20, "okeiCode": "112"}, 201)["id"]
	receipt := buyer.postDoc(t, goods_receipt.Definition, day(time.February, 2), fields{"supplierId": buyer.supplier, "warehouseId": buyer.warehouse, "currencyId": buyer.currency}, fields{"itemId": item, "quantity": 20, "price": "122000", "markingCodes": code})
	actor := buyer.roleCtx(t, content.RoleStorekeeper)
	params := fields{"receiptId": receipt["id"], "xml": xml}
	other := strings.Replace(string(raw), cis, strings.Replace(cis, "AbC", "AbD", 1), 1)
	buyer.runProcessing(t, actor, content.MarkingTrace, "match_delivery", fields{"receiptId": receipt["id"], "xml": base64.StdEncoding.EncodeToString([]byte(other))}, 422)
	buyer.runProcessing(t, buyer.roleCtx(t, content.RoleCashier), content.MarkingTrace, "match_delivery", params, 403)
	for range 2 {
		buyer.runProcessing(t, actor, content.MarkingTrace, "match_delivery", params, 200)
	}
	for _, field := range []struct{ entity, field string }{{"warehouse", "name"}, {"counterparty", "inn"}, {"organization", "inn"}} {
		hidden := sdktest.WithFieldPolicies(actor, map[string]*security.FieldPolicy{
			field.entity + ":read": {AllowedFields: []string{"*", "-" + field.field}},
		})
		buyer.runProcessing(t, hidden, content.MarkingTrace, "match_delivery", params, 403)
	}
	var count int
	require.NoError(t, buyer.db.Pool.QueryRow(buyer.ctx, `SELECT count(*) FROM sys_marking_deliveries`).Scan(&count))
	require.Equal(t, 1, count)
	buyer.refused(t, http.MethodPost, documentPath(goods_receipt.Definition)+"/"+receipt["id"].(string)+"/unpost", nil, 422, marking.CodeInvalid)
}

func TestD01CashierCannotBypass(t *testing.T) {
	f := newRetailFixture(t)
	const code = "0104601234567893215AbC123456789\x1d93abcd"
	product := id.New()
	f.exec(t, `INSERT INTO cat_items(id,code,name,kind,unit,okei_code,marking_group,gtin,marking_capacity) VALUES($1,'D01','Масло','goods','л','112','oil','04601234567893',200000)`, product)
	r := f.documentBody(goods_receipt.Definition, "D01-POS")
	r["postImmediately"] = true
	r["goods"] = []fields{{"itemId": product, "quantity": 20, "price": "50000", "markingCodes": code}}
	f.call(t, http.MethodPost, documentPath(goods_receipt.Definition), r, 201)
	ctx := f.roleUser(t, content.RoleCashier)
	shift := f.posRun(t, ctx, "open_shift", fields{"posRegisterId": f.posRegister, "cashierId": f.cashierEmp}, 200)
	for _, scan := range []string{"", code} {
		f.posRun(t, ctx, "checkout", fields{"shiftId": shift["id"], "operation": "sale", "customerId": f.customer,
			"goods":    []fields{{"itemId": product, "quantity": 20, "price": "100", "markingCodes": scan}},
			"payments": []fields{{"method": "cash", "amount": "2000"}}}, 422)
	}
	require.Equal(t, int64(200000), f.stockBalance(t, product))
	require.Zero(t, f.posFundsBalance(t))
}

func TestD01Analytics(t *testing.T) {
	for _, tc := range []struct {
		name         string
		variant, lot bool
	}{{"plain", false, false}, {"variant", true, false}, {"lot", false, true}, {"both", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newS02Fixture(t)
			f.enable(t)
			item := fields{"code": "D01", "name": "Масло", "unit": "л", "markingGroup": "oil", "gtin": "04601234567893", "okeiCode": "112", "markingCapacity": 20}
			if tc.variant {
				f.setOption(t, "item_characteristics", true)
				item["useCharacteristics"] = true
			}
			if tc.lot {
				f.setOption(t, "item_series", true)
				item["useSeries"] = true
			}
			product := id.MustParse(f.call(t, http.MethodPost, "/all/catalog/items", item, 201)["id"].(string))
			line := fields{"itemId": product}
			var variant *id.ID
			if tc.variant {
				ch := f.createChar(t, product, "V", "5W-30")
				variant = &ch
				line["characteristicId"] = ch
			}
			if tc.lot {
				line["seriesId"] = f.createSeries(t, product, variant, "L", "Партия", "", "")
			}
			const first = "0104601234567893215AbC123456789\x1d93abcd"
			const second = "0104601234567893215BbC123456789\x1d93abcd"
			in := maps.Clone(line)
			in["quantity"], in["binId"], in["price"], in["markingCodes"] = 40, f.a, "100", first+" "+second
			rec := f.postDoc(t, goods_receipt.Definition, day(time.February, 2), fields{"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency}, in)
			move := maps.Clone(line)
			move["quantity"], move["fromBinId"], move["toBinId"], move["markingCodes"] = 20, f.a, f.b, first
			var disabled func()
			if tc.lot || tc.variant {
				key := "item_series"
				if !tc.lot {
					key = "item_characteristics"
				}
				pending := f.start(t, http.MethodPut, "/options/"+key, fields{"enabled": false})
				disabled = func() { got := <-pending; require.Equal(t, 422, got.status, got.body) }
			}
			f.postDoc(t, bin_transfer.Definition, day(time.February, 3), fields{"warehouseId": f.warehouse}, move)
			if disabled != nil {
				disabled()
			}
			f.binsMatchStock(t, "after transfer")
			trace := f.previewProcessing(t, f.roleCtx(t, content.RoleStorekeeper), content.MarkingTrace, "trace", fields{"code": first}, 200)
			steps := trace["data"].(fields)["steps"].([]any)
			require.Len(t, steps, 2)
			require.NotEqual(t, steps[0].(fields)["bin"], steps[1].(fields)["bin"])
			require.Equal(t, "20.0000", steps[1].(fields)["available"])
			// The aggregate balance in A is sufficient, but the wrong container is there.
			out := maps.Clone(line)
			out["quantity"], out["binId"], out["price"], out["markingCodes"] = 20, f.a, "200", first
			header := fields{"customerId": f.customer, "currencyId": f.currency, "warehouseId": f.warehouse}
			bad := maps.Clone(header)
			bad["date"], bad["postImmediately"], bad["goods"] = day(time.February, 4).Format(time.RFC3339), true, []fields{out}
			f.refused(t, http.MethodPost, documentPath(goods_issue.Definition), bad, 422, marking.CodeInvalid)
			out["binId"] = f.b
			rest := maps.Clone(out)
			rest["binId"], rest["markingCodes"] = f.a, second
			f.postDoc(t, goods_issue.Definition, day(time.February, 5), header, out, rest)
			if tc.lot {
				f.setOption(t, "item_series", false)
			}
			if tc.variant {
				f.setOption(t, "item_characteristics", false)
			}
			path := documentPath(goods_receipt.Definition) + "/" + rec["id"].(string)
			old := f.call(t, http.MethodGet, path, nil, 200)["goods"].([]any)[0].(fields)
			require.Equal(t, first+" "+second, old["markingCodes"])
			require.NotContains(t, old, "seriesId")
			require.NotContains(t, old, "characteristicId")
			if tc.variant {
				f.setOption(t, "item_characteristics", true)
			}
			if tc.lot {
				f.setOption(t, "item_series", true)
			}
			old = f.call(t, http.MethodGet, path, nil, 200)["goods"].([]any)[0].(fields)
			require.Equal(t, first+" "+second, old["markingCodes"])
			if tc.lot {
				require.Equal(t, line["seriesId"].(id.ID).String(), old["seriesId"])
			}
			// Restock the same bin and lot with two different containers.
			// The aggregate stock guard now permits reversal, but the old identities have moved.
			in["markingCodes"] = strings.Replace(first, "AbC", "CbC", 1) + " " + strings.Replace(second, "BbC", "DbC", 1)
			f.postDoc(t, goods_receipt.Definition, day(time.February, 6), fields{"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency}, in)
			f.refused(t, http.MethodPost, path+"/unpost", nil, 422, marking.CodeInvalid)
			f.binsMatchStock(t, "after rejected reversal")
		})
	}
}
