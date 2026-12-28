//go:build integration

package content_test

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

const (
	_ean      = "4006381333931"
	_barcodes = "/all/catalog/item-barcodes"
	_packages = "/all/catalog/item-packages"
	_items    = "/all/catalog/items"
)

// codesRouter serves the documents, every catalog under /all and the processings.
func (f *stockFixture) codesRouter(t *testing.T) *gin.Engine {
	t.Helper()
	router := f.settlementRouter(t)
	deps, _ := f.documentDeps(t)
	sdktest.EntityRoutes(router.Group("/all"), f.reg, sdktest.BuildReadRegistry(f.reg), deps.PolicyEngine)
	sdktest.RegisterProcessingRoutes(router.Group(""), f.reg, nil, nil)
	return router
}

type codes struct {
	*stockFixture
	router *gin.Engine
}

func newCodes(t *testing.T) *codes {
	t.Helper()
	f := newStockFixture(t)
	return &codes{stockFixture: f, router: f.codesRouter(t)}
}

func (f *codes) create(t *testing.T, path string, body map[string]any) id.ID {
	t.Helper()
	body["code"] = "T-" + id.Compact(id.New())
	return id.MustParse(callDocument(t, f.router, f.ctx, http.MethodPost, path, body, http.StatusCreated)["id"].(string))
}

func (f *codes) pack(t *testing.T, item id.ID, name string, ratio any) id.ID {
	t.Helper()
	return f.create(t, _packages, map[string]any{"ownerId": item, "name": name, "ratio": ratio})
}

func (f *codes) barcode(t *testing.T, item id.ID, code string, pack *id.ID) id.ID {
	t.Helper()
	return f.create(t, _barcodes, map[string]any{"ownerId": item, "name": code, "packageId": pack})
}

// scan returns "item quantity note" of every match.
func (f *codes) scan(t *testing.T, ctx context.Context, code string) []string {
	t.Helper()
	out := callDocument(t, f.router, ctx, http.MethodGet, _items+"/scan?code="+url.QueryEscape(code), nil, http.StatusOK)
	found := []string{}
	for _, match := range out["items"].([]any) {
		m := match.(map[string]any)
		quantity, err := sdktest.MarshalResponse(m["quantity"])
		require.NoError(t, err)
		found = append(found, strings.TrimSpace(m["name"].(string)+" "+string(quantity)+" "+m["note"].(string)))
	}
	return found
}

func TestScanFindsAnItemByAnyOfItsCodes(t *testing.T) {
	f := newCodes(t)
	box := f.pack(t, f.oil, "Коробка", 12)
	own := f.barcode(t, f.oil, _ean, nil)
	f.barcode(t, f.oil, "ab-1", nil)
	f.barcode(t, f.oil, "036000291452", nil)
	f.barcode(t, f.oil, "10614141000415", &box)

	for _, code := range []string{_ean, " 4006381 333931", "AB-1", "0036000291452", "IT-1", "it-1", "152648"} {
		require.Equal(t, []string{"Масло 5W-30 1"}, f.scan(t, f.ctx, code), code)
	}
	require.Equal(t, []string{"Масло 5W-30 12 Коробка"}, f.scan(t, f.ctx, "10614141000415"))
	for _, code := range []string{"4006381333932", "AB", "шт", "%", "'"} {
		require.Empty(t, f.scan(t, f.ctx, code), code)
	}
	callDocument(t, f.router, f.ctx, http.MethodGet, _items+"/scan?code=%20", nil, http.StatusBadRequest)
	callDocument(t, f.router, f.ctx, http.MethodGet, _items+"/scan?code="+strings.Repeat("1", 201), nil, http.StatusBadRequest)

	// The list and the pickers find it by the whole code too.
	list := callDocument(t, f.router, f.ctx, http.MethodGet, _items+"?search="+_ean, nil, http.StatusOK)
	require.Len(t, list["items"], 1)
	list = callDocument(t, f.router, f.ctx, http.MethodGet, _items+"?search="+_ean[:8], nil, http.StatusOK)
	require.Empty(t, list["items"], "a part of a code is not a code")

	// One code on two items is a choice.
	f.barcode(t, f.pads, _ean, nil)
	require.Equal(t, []string{"Колодки 1", "Масло 5W-30 1"}, f.scan(t, f.ctx, _ean))

	// Neither a marked barcode, nor one of a marked item or package counts.
	f.exec(t, `UPDATE cat_item_barcodes SET deletion_mark = TRUE WHERE id = $1`, own)
	require.Equal(t, []string{"Колодки 1"}, f.scan(t, f.ctx, _ean))
	f.exec(t, `UPDATE cat_items SET deletion_mark = TRUE WHERE id = $1`, f.pads)
	require.Empty(t, f.scan(t, f.ctx, _ean))
	f.exec(t, `UPDATE cat_item_packages SET deletion_mark = TRUE WHERE id = $1`, box)
	require.Empty(t, f.scan(t, f.ctx, "10614141000415"))
}

func TestScanShowsOnlyWhatTheReaderMaySee(t *testing.T) {
	f := newCodes(t)
	box := f.pack(t, f.oil, "Коробка", 12)
	f.barcode(t, f.oil, _ean, nil)
	f.barcode(t, f.oil, "10614141000415", &box)
	reader := func(permissions ...string) context.Context {
		return f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: permissions})
	}
	const items, barcodes, packages = "catalog:item:read", "catalog:item_barcode:read", "catalog:item_package:read"
	callDocument(t, f.router, reader(barcodes), http.MethodGet, _items+"/scan?code="+_ean, nil, http.StatusForbidden)
	require.Empty(t, f.scan(t, reader(items), _ean), "barcodes are closed")
	require.Equal(t, []string{"Масло 5W-30 1"}, f.scan(t, reader(items), "IT-1"), "the item's own code is not")
	require.Equal(t, []string{"Масло 5W-30 1"}, f.scan(t, reader(items, barcodes), _ean))
	require.Empty(t, f.scan(t, reader(items, barcodes), "10614141000415"), "a box is not one piece")
	all := reader(items, barcodes, packages)
	require.Equal(t, []string{"Масло 5W-30 12 Коробка"}, f.scan(t, all, "10614141000415"))

	hide := func(entity, field string) context.Context {
		return withSecurityProfile(all, nil, map[string]*security.FieldPolicy{entity + ":read": {AllowedFields: []string{"*", "-" + field}}})
	}
	require.Empty(t, f.scan(t, hide("item_barcode", "name"), _ean))
	require.Empty(t, f.scan(t, hide("item_package", "ratio"), "10614141000415"))
	require.Empty(t, f.scan(t, hide("item", "article"), "152648"))
	list := callDocument(t, f.router, reader(items), http.MethodGet, _items+"?search="+_ean, nil, http.StatusOK)
	require.Empty(t, list["items"], "the search does not reveal closed barcodes")

	for role, status := range map[string]int{
		registry.RoleManager: http.StatusCreated, content.RoleStorekeeper: http.StatusCreated,
		registry.RoleAccountant: http.StatusForbidden, registry.RoleUser: http.StatusForbidden,
	} {
		user := f.roleUser(t, role)
		require.Equal(t, []string{"Масло 5W-30 12 Коробка"}, f.scan(t, user, "10614141000415"), role)
		callDocument(t, f.router, user, http.MethodPost, _barcodes, map[string]any{"ownerId": f.oil, "name": "R-" + role, "code": "R-" + role}, status)
	}
}

func TestBarcodesAreCheckedAsTheyAreStored(t *testing.T) {
	f := newCodes(t)
	box, crate := f.pack(t, f.oil, "Коробка", 12), f.pack(t, f.pads, "Ящик", 4)
	read := func(key id.ID) map[string]any {
		return callDocument(t, f.router, f.ctx, http.MethodGet, _barcodes+"/"+key.String(), nil, http.StatusOK)
	}
	good := read(f.barcode(t, f.oil, " 4006381 333931", &box))
	require.Equal(t, _ean, good["name"])
	require.Equal(t, "ean13", good["format"])
	// A wrong check digit is shown, not refused: goods do carry such codes.
	require.Equal(t, "wrong_check", read(f.barcode(t, f.oil, "4006381333932", nil))["format"])

	body := func(item id.ID, code string, pack *id.ID) map[string]any {
		return map[string]any{"code": "T-" + id.Compact(id.New()), "ownerId": item, "name": code, "packageId": pack}
	}
	callDocument(t, f.router, f.ctx, http.MethodPost, _barcodes, body(f.oil, "04006381333931", nil), http.StatusConflict)
	require.Contains(t, callDocument(t, f.router, f.ctx, http.MethodPost, _barcodes, body(f.oil, "X-1", &crate), 400)["message"], "упаковку этой же номенклатуры")
	require.Contains(t, callDocument(t, f.router, f.ctx, http.MethodPost, _barcodes, body(f.oil, "\u200b", nil), 400)["message"], "Введите штрихкод")
	folder := id.New()
	f.exec(t, `INSERT INTO cat_items (id, code, name, is_folder) VALUES ($1, 'IT-G', 'Масла', TRUE)`, folder)
	callDocument(t, f.router, f.ctx, http.MethodPost, _barcodes, body(folder, "X-2", nil), http.StatusBadRequest)
	callDocument(t, f.router, f.ctx, http.MethodPost, _packages, map[string]any{"code": "Z", "name": "Пустая", "ownerId": f.oil, "ratio": 0}, http.StatusBadRequest)

	// Of writers of one code at once exactly one succeeds.
	var group sync.WaitGroup
	statuses := make([]int, 8)
	for i := range statuses {
		raw, err := sdktest.MarshalResponse(body(f.oil, "race-1", nil))
		require.NoError(t, err)
		group.Go(func() {
			req := httptest.NewRequestWithContext(f.ctx, http.MethodPost, _barcodes, strings.NewReader(string(raw)))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			f.router.ServeHTTP(rec, req)
			statuses[i] = rec.Code
		})
	}
	group.Wait()
	created := 0
	for _, status := range statuses {
		if status == http.StatusCreated {
			created++
			continue
		}
		require.Equal(t, http.StatusConflict, status)
	}
	require.Equal(t, 1, created)

	// A package stays at its item.
	pack := callDocument(t, f.router, f.ctx, http.MethodGet, _packages+"/"+box.String(), nil, http.StatusOK)
	pack["ownerId"] = f.pads
	update := map[string]any{"code": pack["code"], "name": pack["name"], "ownerId": f.pads, "ratio": 12, "version": pack["version"]}
	require.Contains(t, callDocument(t, f.router, f.ctx, http.MethodPut, _packages+"/"+box.String(), update, 400)["message"], "нельзя перенести")
}

// On a big catalog a scan reads indexes, not the tables.
func TestScanIsServedByIndexes(t *testing.T) {
	f := newCodes(t)
	f.exec(t, `INSERT INTO cat_items (id, code, name, article) SELECT gen_random_uuid(), 'B-' || n, 'Товар ' || n, 'ART-' || n FROM generate_series(1, 50000) n`)
	f.exec(t, `INSERT INTO cat_item_barcodes (id, code, name, owner_id, scan_key, format)
		SELECT gen_random_uuid(), code, code, id, 'K' || code, 'other' FROM cat_items WHERE code LIKE 'B-%'`)
	f.exec(t, `ANALYZE cat_items`)
	f.exec(t, `ANALYZE cat_item_barcodes`)
	for query, table := range map[string]string{
		`SELECT id FROM cat_item_barcodes WHERE scan_key = 'KB-777' AND NOT deletion_mark`:                                                   "cat_item_barcodes",
		`SELECT id FROM cat_items WHERE code = ANY(ARRAY['b-777','B-777']) AND code != '' AND NOT deletion_mark AND NOT is_folder`:           "cat_items",
		`SELECT id FROM cat_items WHERE article = ANY(ARRAY['art-777','ART-777']) AND article != '' AND NOT deletion_mark AND NOT is_folder`: "cat_items",
	} {
		rows, err := f.db.Pool.Query(f.ctx, "EXPLAIN "+query)
		require.NoError(t, err)
		var plan strings.Builder
		for rows.Next() {
			var line string
			require.NoError(t, rows.Scan(&line))
			plan.WriteString(line + "\n")
		}
		require.NoError(t, rows.Err())
		require.NotContains(t, plan.String(), "Seq Scan on "+table, query)
	}
	require.Equal(t, []string{"Товар 777 1"}, f.scan(t, f.ctx, "kb-777"))
	require.Equal(t, []string{"Товар 777 1"}, f.scan(t, f.ctx, "art-777"))
}

func TestPackagesInDocumentsKeepTheirRatio(t *testing.T) {
	f := newCodes(t)
	box := f.pack(t, f.oil, "Коробка", 12)
	receipts, orders := documentPath(goods_receipt.Definition), documentPath(supplier_order.Definition)
	line := func(fields map[string]any) map[string]any {
		body := f.documentBody(goods_receipt.Definition, "PK-"+id.Compact(id.New()))
		body["organizationId"] = f.organization
		goods := map[string]any{"itemId": f.oil, "packageId": box, "price": "100"}
		for name, value := range fields {
			goods[name] = value
		}
		body["goods"] = []map[string]any{goods}
		return body
	}
	first := func(doc map[string]any) map[string]any { return doc["goods"].([]any)[0].(map[string]any) }
	requireLine := func(doc map[string]any, packages, ratio, quantity float64, amount string) {
		t.Helper()
		got := first(doc)
		require.EqualValues(t, []any{packages, ratio, quantity, amount}, []any{got["packages"], got["packageRatio"], got["quantity"], got["amount"]})
	}
	for _, path := range []string{receipts, orders} {
		requireLine(callDocument(t, f.router, f.ctx, http.MethodPost, path, line(map[string]any{"packages": 2}), 201), 2, 12, 24, "2400")
		requireLine(callDocument(t, f.router, f.ctx, http.MethodPost, path, line(map[string]any{"quantity": 18}), 201), 1.5, 12, 18, "1800")
		callDocument(t, f.router, f.ctx, http.MethodPost, path, line(map[string]any{"packages": 2, "quantity": 20}), http.StatusUnprocessableEntity)
	}
	body := line(map[string]any{"packages": 3})
	body["postImmediately"] = true
	callDocument(t, f.router, f.ctx, http.MethodPost, receipts, body, 201)
	require.Equal(t, pieces(36), f.stock(t, f.oil), "the stock is in the item's unit")

	delete(body, "postImmediately")
	body["number"] = "PK-EDIT"
	doc := callDocument(t, f.router, f.ctx, http.MethodPost, receipts, body, 201)

	// The box shrinks: what was entered with the old one stays.
	f.exec(t, `UPDATE cat_item_packages SET ratio = 100000 WHERE id = $1`, box)
	path := receipts + "/" + doc["id"].(string)
	stored := callDocument(t, f.router, f.ctx, http.MethodGet, path, nil, 200)
	requireLine(stored, 3, 12, 36, "3600")
	body["version"], body["goods"] = stored["version"], []map[string]any{{
		"lineId": first(stored)["lineId"], "itemId": f.oil, "packageId": box, "packages": 4, "quantity": 48, "price": "100", "amount": "4800",
	}}
	requireLine(callDocument(t, f.router, f.ctx, http.MethodPut, path, body, 200), 4, 12, 48, "4800")
	requireLine(callDocument(t, f.router, f.ctx, http.MethodPost, receipts, line(map[string]any{"packages": 4}), 201), 4, 10, 40, "4000")
	callDocument(t, f.router, f.ctx, http.MethodPost, receipts, line(map[string]any{"packages": 1, "itemId": f.pads}), 400)
}

func TestCodesAreImportedAndNotCopiedWithTheItem(t *testing.T) {
	f := newCodes(t)
	f.pack(t, f.oil, "Коробка", 12)
	book := excelize.NewFile()
	defer func() { require.NoError(t, book.Close()) }()
	for i, row := range [][]any{{"Код", "Номенклатура", "Штрихкод"}, {"BC-1", "IT-1", "0012345"}, {"BC-2", "IT-2", _ean}} {
		cell, err := excelize.CoordinatesToCellName(1, i+1)
		require.NoError(t, err)
		require.NoError(t, book.SetSheetRow("Sheet1", cell, &row))
	}
	buf, err := book.WriteToBuffer()
	require.NoError(t, err)
	out := callDocument(t, f.router, f.ctx, http.MethodPost, _barcodes+"/import", map[string]any{
		"fileName": "Коды.xlsx", "content": base64.StdEncoding.EncodeToString(buf.Bytes()),
		"mapping": map[string]string{"Код": "code", "Номенклатура": "ownerId", "Штрихкод": "name"},
	}, http.StatusOK)
	require.Equal(t, true, out["applied"], out)
	require.Equal(t, []string{"Масло 5W-30 1"}, f.scan(t, f.ctx, "0012345"), "the zeros of a text cell stay")
	require.Empty(t, f.scan(t, f.ctx, "12345"))
	require.Equal(t, []string{"Колодки 1"}, f.scan(t, f.ctx, _ean))

	// A copied item is a new one, with no codes of its source.
	twin := f.create(t, _items, map[string]any{"name": "Масло, копия", "unit": "шт."})
	var held int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT count(*) FROM cat_item_barcodes WHERE owner_id = $1`, twin).Scan(&held))
	require.Zero(t, held)
}

func TestItemGroupsAreChangedInBulk(t *testing.T) {
	f := newCodes(t)
	price := f.create(t, "/all/catalog/price-groups", map[string]any{"name": "Масла"})
	analogs := f.create(t, "/all/catalog/analog-groups", map[string]any{"name": "5W-30"})
	for field, value := range map[string]id.ID{"priceGroupId": price, "analogGroupId": analogs} {
		out := callDocument(t, f.router, f.ctx, http.MethodPost, "/processings/change_catalog/commands/run/preview", map[string]any{
			"catalog": "item", "items": []map[string]any{{"id": f.oil}, {"id": f.pads}}, "fields": []map[string]any{{"field": field, "value": value}},
		}, http.StatusOK)
		require.Equal(t, "Будет изменено объектов: 2 из 2", out["message"], field)
	}
}

// Labels are for what was accepted: a partial delivery gets its own part, and
// several deliveries of one order add up.
func TestLabelsAreFilledFromWhatWasAccepted(t *testing.T) {
	f := newCodes(t)
	fill := func(ctx context.Context, status int, receipts ...any) map[string]any {
		t.Helper()
		lines := make([]map[string]any, len(receipts))
		for i, receipt := range receipts {
			lines[i] = map[string]any{"receiptId": receipt}
		}
		return callDocument(t, f.router, ctx, http.MethodPost, "/processings/print_labels/commands/fill/preview",
			map[string]any{"template": "price_tag", "receipts": lines, "items": []any{}}, status)
	}
	labels := func(out map[string]any) map[string]float64 {
		got := map[string]float64{}
		for _, line := range out["data"].(map[string]any)["items"].([]any) {
			l := line.(map[string]any)
			got[l["item"].(map[string]any)["name"].(string)] = l["quantity"].(float64)
		}
		return got
	}

	order := f.documentBody(supplier_order.Definition, "ЗП-1")
	delete(order, "customerId")
	order["supplierId"], order["organizationId"], order["postImmediately"] = f.supplier, f.organization, true
	order["goods"] = []map[string]any{{"itemId": f.oil, "quantity": 10, "price": "100"}, {"itemId": f.pads, "quantity": 5, "price": "100"}}
	ordered := callDocument(t, f.router, f.ctx, http.MethodPost, documentPath(supplier_order.Definition), order, 201)["id"]
	accept := func(number string, posted bool, goods ...map[string]any) any {
		t.Helper()
		body := f.documentBody(goods_receipt.Definition, number)
		for _, line := range goods {
			line["price"], line["supplierOrderId"] = "100", ordered
		}
		body["organizationId"], body["goods"], body["postImmediately"] = f.organization, goods, posted
		return callDocument(t, f.router, f.ctx, http.MethodPost, documentPath(goods_receipt.Definition), body, 201)["id"]
	}
	first := accept("ПН-1", true, map[string]any{"itemId": f.oil, "quantity": 3})
	second := accept("ПН-2", true, map[string]any{"itemId": f.oil, "quantity": 2.5}, map[string]any{"itemId": f.pads, "quantity": 1}, map[string]any{"itemId": f.pads, "quantity": 1})
	draft := accept("ПН-3", false, map[string]any{"itemId": f.oil, "quantity": 4})

	require.Equal(t, map[string]float64{"Масло 5W-30": 3}, labels(fill(f.ctx, 200, first)))
	out := fill(f.ctx, 200, first, second, first)
	require.Equal(t, map[string]float64{"Масло 5W-30": 6, "Колодки": 2}, labels(out), "a receipt chosen twice counts once, a part of a unit takes a label")
	require.Equal(t, "Товаров: 2, этикеток: 8.", out["message"])
	require.Contains(t, fill(f.ctx, 400, first, draft)["message"], "ПН-3 не проведена")
	require.Contains(t, fill(f.ctx, 400)["message"], "Выберите приходную накладную")
	require.Contains(t, fill(f.ctx, 400, id.New())["message"], "нет доступа")

	fill(f.roleUser(t, content.RoleStorekeeper), 200, first)
	reader := f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: []string{"processing:print_labels:run", "catalog:item:read"}})
	fill(reader, http.StatusForbidden, first)
	f.exec(t, `UPDATE cat_items SET deletion_mark = TRUE WHERE id = $1`, f.pads)
	out = fill(f.ctx, 200, second)
	require.Equal(t, map[string]float64{"Масло 5W-30": 3}, labels(out))
	require.Contains(t, out["message"], "Пропущено удалённых и недоступных товаров: 1")
}
