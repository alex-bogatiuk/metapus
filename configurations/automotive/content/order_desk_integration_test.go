//go:build integration

package content_test

import (
	"fmt"
	"maps"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

const (
	_deskBoard      = "/processings/order_desk/commands/board/preview"
	_deskHistory    = "/processings/order_desk/commands/history/preview"
	_deskUpdateLine = "/processings/order_desk/commands/update_line/run"
	_deskRefuse     = "/processings/order_desk/commands/refuse/run"
	_deskReorder    = "/processings/order_desk/commands/reorder/run"
	_deskSubstitute = "/processings/order_desk/commands/substitute/run"
	_deskPickIssue  = "/processings/order_desk/commands/pick_issue/preview"
	_deskCreateIss  = "/processings/order_desk/commands/create_issue/run"
	_deskLabels     = "/processings/order_desk/commands/labels/preview"
	_deskNotify     = "/processings/order_desk/commands/notify_ready/run"
)

func TestOrderDeskEndToEnd(t *testing.T) {
	f := newPriceListFixture(t)
	w := workshop{t: t, db: f.db, organization: id.New(), customer: id.New(), car: id.New(), currency: f.currency}
	wh := id.New()
	sup2 := id.New()
	brandMann := id.New()
	makeID, modelID := id.New(), id.New()
	itemOrig, itemSub, itemExcluded := id.New(), id.New(), id.New()
	var inProgressState string

	f.exec("INSERT INTO auth_users(id,email,password_hash,is_admin,first_name,last_name) VALUES ($1,'admin@orderdesk.test','fixture',true,'Админ','Магазина')", id.New())
	f.exec("INSERT INTO cat_organizations(id,code,name,is_default) VALUES ($1,'SHOP','Автомагазин',TRUE)", w.organization)
	f.exec("INSERT INTO cat_warehouses(id,code,name) VALUES ($1,'MAIN','Основной склад')", wh)
	f.exec("INSERT INTO cat_counterparties(id,code,name) VALUES ($1,'CUST','Иванов И.И.')", w.customer)
	f.exec("INSERT INTO cat_counterparties(id,code,name) VALUES ($1,'SUP2','Поставщик 2')", sup2)
	f.exec("INSERT INTO cat_part_brands(id,code,name,spelling) VALUES ($1,'MANN','MANN-FILTER','MANNFILTER')", brandMann)
	f.exec("INSERT INTO cat_vehicle_makes(id,code,name) VALUES ($1,'VW','Volkswagen')", makeID)
	f.exec("INSERT INTO cat_vehicle_models(id,code,name,owner_id) VALUES ($1,'GOLF','Golf',$2)", modelID, makeID)
	f.exec("INSERT INTO cat_vehicles(id,code,name,vin,make_id,model_id) VALUES ($1,'CAR1','VW Golf','WVWZZZ1JZXW000777',$2,$3)", w.car, makeID, modelID)
	f.exec("INSERT INTO cat_items(id,code,name,kind,unit,article) VALUES ($1,'I1','Фильтр масляный OC90','goods','шт.','OC-90')", itemOrig)
	f.exec("INSERT INTO cat_items__automotive(id,brand_id,normalized_article) VALUES ($1,$2,'OC90')", itemOrig, f.bosch)
	f.exec("INSERT INTO cat_items(id,code,name,kind,unit,article) VALUES ($1,'I2','Фильтр масляный W712/75','goods','шт.','W712/75')", itemSub)
	f.exec("INSERT INTO cat_items__automotive(id,brand_id,normalized_article) VALUES ($1,$2,'W71275')", itemSub, brandMann)
	f.exec("INSERT INTO cat_items(id,code,name,kind,unit,article) VALUES ($1,'I3','Фильтр неподходящий X99','goods','шт.','X-99')", itemExcluded)
	f.exec("INSERT INTO cat_items__automotive(id,brand_id,normalized_article) VALUES ($1,$2,'X99')", itemExcluded, brandMann)
	f.exec("INSERT INTO cat_item_barcodes(id,owner_id,code,name,scan_key,format) VALUES ($1,$2,'BC1','4600000712751','4600000712751','ean13')", id.New(), itemSub)
	f.exec("INSERT INTO reg_part_fitments VALUES ($1,'W71275',$2,$3,true,'Подходит к Golf')", brandMann, modelID, id.Nil())
	f.exec("INSERT INTO reg_part_fitments VALUES ($1,'X99',$2,$3,false,'Другая резьба')", brandMann, modelID, id.Nil())
	// Seed supplier price for margin protection test on substitute item (cost = 100.00 RUB = 10000).
	f.exec("INSERT INTO reg_supplier_prices(period,supplier_id,item_id,unit,currency_id,valid_until,price,without_vat) VALUES ('2026-12-01',$1,$2,'шт.',$3,'2027-12-31',10000,false)", sup2, itemSub, f.currency)
	require.NoError(t, f.db.Pool.QueryRow(f.db.AdminContext(), `SELECT id::text FROM cat_customer_order_states WHERE status='in_progress' ORDER BY code LIMIT 1`).Scan(&inProgressState))

	w.admin = serveTradeDocuments(t, f.db)
	// Shop mode: work_orders and auto_service remain disabled.
	w.option("storage_bins", true)

	manager := w.as(registry.RoleManager, nil)
	purchaser := w.as(trade.RolePurchaser, nil)
	storekeeper := w.as(trade.RoleStorekeeper, nil)
	accountant := w.as(registry.RoleAccountant, nil)

	// 1. Storage bin zones & barcode extension via HTTP API.
	binPickup := send(t, storekeeper, 201, "POST", "/catalog/storage-bins", fields{
		"ownerId": wh, "code": "P-01", "name": "Полка выдачи 1", "zone": "pickup", "rack": "A", "row": "1", "shelf": "2", "barcode": " bin-p01 ",
	})["id"].(string)
	binStorage := send(t, storekeeper, 201, "POST", "/catalog/storage-bins", fields{
		"ownerId": wh, "code": "S-01", "name": "Стеллаж хранения 1", "zone": "storage", "rack": "B", "row": "2", "shelf": "1", "barcode": "BIN-S01",
	})["id"].(string)
	binDefect := send(t, storekeeper, 201, "POST", "/catalog/storage-bins", fields{
		"ownerId": wh, "code": "D-01", "name": "Зона брака", "zone": "defect",
	})["id"].(string)
	send(t, storekeeper, 400, "POST", "/catalog/storage-bins", fields{
		"ownerId": wh, "code": "BAD", "name": "Плохая зона", "zone": "invalid_zone",
	})
	binRow := send(t, storekeeper, 200, "GET", "/catalog/storage-bins/"+binPickup, nil)
	require.Equal(t, "pickup", binRow["zone"])
	require.Equal(t, "BIN-P01", binRow["barcode"])
	// Search by bin barcode works.
	foundBins := send(t, storekeeper, 200, "GET", "/catalog/storage-bins?search=bin-p01", nil)["items"].([]any)
	require.Len(t, foundBins, 1)

	// 2. Create and post a shop customer order (3 pcs of OC-90, no stock yet).
	co := send(t, manager, 201, "POST", _orders, fields{
		"number": "ЗП-A10-1", "postImmediately": true,
		"date": "2026-12-28T09:00:00Z", "organizationId": w.organization, "warehouseId": wh,
		"customerId": w.customer, "currencyId": w.currency, "stateId": inProgressState, "vehicleId": w.car,
		"goods": []fields{{"itemId": itemOrig, "quantity": 3, "price": "15000", "requestedArticle": "OC-90"}},
	})
	coID := co["id"].(string)
	coLineCode := int(co["goods"].([]any)[0].(fields)["code"].(float64))

	// Board shows needs_order and lacking=3.
	board := send(t, purchaser, 200, "POST", _deskBoard, fields{"customerOrderId": coID})["data"].(fields)
	require.Equal(t, true, board["binsEnabled"])
	rows := board["rows"].([]any)
	require.Len(t, rows, 1)
	r0 := rows[0].(fields)
	require.Equal(t, "needs_order", r0["readiness"])
	require.EqualValues(t, 3, r0["lacking"])

	// 3. Purchaser places supplier order via order_desk/reorder (posted immediately).
	reordered := send(t, purchaser, 200, "POST", _deskReorder, fields{
		"customerOrderId": coID, "orderLine": coLineCode, "supplierId": f.supplier,
		"quantity": 3, "externalNumber": "SUP-EXT-100", "expectedDate": "2026-12-30", "post": true,
	})["result"].(fields)["data"].(fields)
	so1ID := reordered["supplierOrderId"].(string)
	require.Equal(t, true, reordered["posted"])

	board = send(t, purchaser, 200, "POST", _deskBoard, fields{"customerOrderId": coID})["data"].(fields)
	r0 = board["rows"].([]any)[0].(fields)
	require.Equal(t, "in_supply", r0["readiness"])
	require.EqualValues(t, 3, r0["placed"])
	require.EqualValues(t, 0, r0["lacking"])
	alloc := r0["allocations"].([]any)[0].(fields)
	require.Equal(t, "SUP-EXT-100", alloc["externalNumber"])
	require.Equal(t, "2026-12-30", alloc["expectedDate"])
	so1LineCode := int(alloc["supplierLineCode"].(float64))
	so1Ver := int(alloc["version"].(float64))

	// 4. Update external status & delay date (and verify version conflict 409).
	send(t, purchaser, 409, "POST", _deskUpdateLine, fields{
		"supplierOrderId": so1ID, "supplierOrderVersion": so1Ver + 5, "supplierLineCode": so1LineCode,
		"supplierStatus": "delayed", "expectedDate": "2027-01-05",
	})
	send(t, purchaser, 200, "POST", _deskUpdateLine, fields{
		"supplierOrderId": so1ID, "supplierOrderVersion": so1Ver, "supplierLineCode": so1LineCode,
		"orderLine": coLineCode, "supplierStatus": "delayed", "externalNumber": "SUP-EXT-100A", "expectedDate": "2027-01-05", "comment": "Задержка на таможне",
	})

	// 5. Supplier refusal: empty reason rejected (400), valid refusal releases demand immediately.
	so1Ver++
	send(t, purchaser, 400, "POST", _deskRefuse, fields{
		"supplierOrderId": so1ID, "supplierOrderVersion": so1Ver, "supplierLineCode": so1LineCode, "quantity": 2, "refusalReason": "   ",
	})
	// Storekeeper cannot refuse or reorder (403).
	send(t, storekeeper, 403, "POST", _deskRefuse, fields{
		"supplierOrderId": so1ID, "supplierOrderVersion": so1Ver, "supplierLineCode": so1LineCode, "quantity": 2, "refusalReason": "Нет",
	})
	send(t, purchaser, 200, "POST", _deskRefuse, fields{
		"supplierOrderId": so1ID, "supplierOrderVersion": so1Ver, "supplierLineCode": so1LineCode,
		"orderLine": coLineCode, "quantity": 2, "refusalReason": "Снято с производства",
	})

	board = send(t, purchaser, 200, "POST", _deskBoard, fields{"customerOrderId": coID})["data"].(fields)
	r0 = board["rows"].([]any)[0].(fields)
	require.Equal(t, "partial_supply", r0["readiness"])
	require.EqualValues(t, 1, r0["placed"])
	require.EqualValues(t, 2, r0["lacking"])

	// 6. Concurrent reorder race: two purchasers try to reorder the same 2 lacking -> exactly one succeeds.
	racePayload, err := json.Marshal(fields{
		"customerOrderId": coID, "orderLine": coLineCode, "supplierId": sup2, "quantity": 2, "post": true,
	})
	require.NoError(t, err)
	buyers := []func(string, string, string) (int, fields){purchaser, w.as(trade.RolePurchaser, nil)}
	var wg sync.WaitGroup
	start := make(chan struct{})
	codes, bodies := make([]int, 2), make([]fields, 2)
	for i, b := range buyers {
		wg.Go(func() { <-start; codes[i], bodies[i] = b("POST", _deskReorder, string(racePayload)) })
	}
	close(start)
	wg.Wait()
	succeeded := 0
	for i, c := range codes {
		if c == 200 {
			succeeded++
		} else {
			require.True(t, c == 409 || c == 422 || c == 400, "unexpected race status %d: %v", c, bodies[i])
		}
	}
	require.Equal(t, 1, succeeded, "exactly one concurrent reorder must succeed: %v", codes)

	// 7. Article substitution preserving original requested article & fitment/margin checks.
	// Purchaser cannot substitute customer order (403).
	send(t, purchaser, 403, "POST", _deskSubstitute, fields{
		"customerOrderId": coID, "orderLine": coLineCode, "newItemId": itemSub, "quantity": 2,
	})
	// Excluded fitment rejected (400).
	send(t, manager, 400, "POST", _deskSubstitute, fields{
		"customerOrderId": coID, "orderLine": coLineCode, "newItemId": itemExcluded, "quantity": 2, "fitmentChecked": true,
	})
	var winnerSO string
	for i, c := range codes {
		if c == 200 {
			winnerSO = bodies[i]["result"].(fields)["data"].(fields)["supplierOrderId"].(string)
		}
	}
	so2Doc := send(t, purchaser, 200, "GET", "/document/supplier-order/"+winnerSO, nil)
	so2LineCode := int(so2Doc["goods"].([]any)[0].(fields)["code"].(float64))
	so2Ver := int(so2Doc["version"].(float64))

	// Price below purchase cost (9000 < 10000) must fail margin check and roll back both customer & supplier order!
	send(t, manager, 422, "POST", _deskSubstitute, fields{
		"customerOrderId": coID, "orderLine": coLineCode,
		"supplierOrderId": winnerSO, "supplierOrderVersion": so2Ver, "supplierLineCode": so2LineCode,
		"newItemId": itemSub, "quantity": 2, "price": "9000", "comment": "Слишком дёшево",
	})
	require.Equal(t, so2Ver, int(send(t, purchaser, 200, "GET", "/document/supplier-order/"+winnerSO, nil)["version"].(float64)))

	// Valid partial substitution (2 of 3 pcs replaced OC-90 -> W712/75 at 16000): splits line, preserves requestedArticle="OC-90" and originLineCode!
	subRes := send(t, manager, 200, "POST", _deskSubstitute, fields{
		"customerOrderId": coID, "orderLine": coLineCode,
		"supplierOrderId": winnerSO, "supplierOrderVersion": so2Ver, "supplierLineCode": so2LineCode,
		"newItemId": itemSub, "quantity": 2, "price": "16000", "comment": "Согласована замена с клиентом",
	})["result"].(fields)["data"].(fields)
	subLineCode := int(subRes["lineCode"].(float64))
	require.Equal(t, "OC-90", subRes["requestedArticle"])
	require.Equal(t, coLineCode, int(subRes["originLineCode"].(float64)))

	// Line history of the new line walks back through originLineCode and contains all prior events + substitution.
	hist := send(t, accountant, 200, "POST", _deskHistory, fields{"customerOrderId": coID, "orderLine": subLineCode})["data"].(fields)["entries"].([]any)
	var kinds []string
	for _, e := range hist {
		kinds = append(kinds, e.(fields)["status"].(string))
	}
	require.Contains(t, kinds, "substituted")
	require.Contains(t, kinds, "refused")
	require.Contains(t, kinds, "delayed")
	require.Contains(t, kinds, "ordered")

	// 8. Reorder the 2 substituted W712/75 units and receive them into bins (1 in pickup, 1 in storage) plus 10 in defect bin!
	so3ID := send(t, purchaser, 200, "POST", _deskReorder, fields{
		"customerOrderId": coID, "orderLine": subLineCode, "supplierId": sup2, "quantity": 2, "post": true,
	})["result"].(fields)["data"].(fields)["supplierOrderId"].(string)
	// Put 10 free units of W712/75 in defect bin (must be excluded by issue bin picker!).
	send(t, storekeeper, 201, "POST", "/document/goods-receipt", fields{
		"number": "ПН-DEFECT", "postImmediately": true,
		"date": "2026-12-28T10:00:00Z", "organizationId": w.organization, "warehouseId": wh,
		"supplierId": sup2, "currencyId": w.currency,
		"goods": []fields{{"itemId": itemSub, "quantity": 10, "price": "10000", "binId": binDefect}},
	})
	// Receive 1 pc of OC-90 from supplier 1 (so1) into pickup bin -> order becomes partially ready!
	send(t, storekeeper, 201, "POST", "/document/goods-receipt", fields{
		"number": "ПН-SUP1", "postImmediately": true,
		"date": "2026-12-28T10:30:00Z", "organizationId": w.organization, "warehouseId": wh,
		"supplierId": f.supplier, "currencyId": w.currency,
		"goods": []fields{{"itemId": itemOrig, "quantity": 1, "price": "10000", "supplierOrderId": so1ID, "customerOrderId": coID, "binId": binPickup}},
	})
	partialBoard := send(t, manager, 200, "POST", _deskBoard, fields{"customerOrderId": coID})["data"].(fields)
	require.Equal(t, "partial", partialBoard["rows"].([]any)[0].(fields)["orderReadiness"])
	// Receive 1 pc of W712/75 into pickup bin + 1 pc into storage bin from supplier 2 (so3) -> order becomes fully ready!
	rec := send(t, storekeeper, 201, "POST", "/document/goods-receipt", fields{
		"number": "ПН-ORDER", "postImmediately": true,
		"date": "2026-12-28T11:00:00Z", "organizationId": w.organization, "warehouseId": wh,
		"supplierId": sup2, "currencyId": w.currency,
		"goods": []fields{
			{"itemId": itemSub, "quantity": 1, "price": "10000", "supplierOrderId": so3ID, "customerOrderId": coID, "binId": binPickup},
			{"itemId": itemSub, "quantity": 1, "price": "10000", "supplierOrderId": so3ID, "customerOrderId": coID, "binId": binStorage},
		},
	})
	recID := rec["id"].(string)

	// Readiness recalculated AUTOMATICALLY without any manual flag!
	board = send(t, manager, 200, "POST", _deskBoard, fields{"customerOrderId": coID})["data"].(fields)
	rows = board["rows"].([]any)
	require.Len(t, rows, 2)
	for _, raw := range rows {
		row := raw.(fields)
		require.Equal(t, "ready", row["readiness"])
		require.Equal(t, "ready", row["orderReadiness"])
	}
	// Automatic readiness notification and outbox event were created on goods_receipt posting!
	require.GreaterOrEqual(t, f.count("SELECT count(*) FROM sys_notifications WHERE attributes->>'customerOrderId'=$1", coID), 1)
	require.GreaterOrEqual(t, f.count("SELECT count(*) FROM sys_outbox WHERE aggregate_id=$1 AND event_type='automotive.customer_order.ready'", coID), 1)

	// Unpost goods_receipt -> W712/75 readiness drops back to in_supply and order becomes partial AUTOMATICALLY!
	send(t, storekeeper, 200, "POST", "/document/goods-receipt/"+recID+"/unpost", nil)
	board = send(t, manager, 200, "POST", _deskBoard, fields{"customerOrderId": coID})["data"].(fields)
	for _, raw := range board["rows"].([]any) {
		row := raw.(fields)
		require.Equal(t, "partial", row["orderReadiness"])
		if int(row["lineCode"].(float64)) == subLineCode {
			require.Equal(t, "in_supply", row["readiness"])
		}
	}
	// Repost goods_receipt -> readiness returns to ready automatically!
	send(t, storekeeper, 200, "POST", "/document/goods-receipt/"+recID+"/post", nil)
	board = send(t, manager, 200, "POST", _deskBoard, fields{"customerOrderId": coID})["data"].(fields)
	for _, raw := range board["rows"].([]any) {
		require.Equal(t, "ready", raw.(fields)["readiness"])
	}

	// 9. Order labels (both by customerOrderId and by receiptId) contain article, original request, barcode, bin & zone.
	labelRes := send(t, storekeeper, 200, "POST", _deskLabels, fields{"customerOrderId": coID, "orderLine": subLineCode})
	pageHTML := labelRes["page"].(string)
	require.Contains(t, pageHTML, "W712/75")
	require.Contains(t, pageHTML, "OC-90")
	require.Contains(t, pageHTML, "4600000712751")
	require.Contains(t, pageHTML, "Полка выдачи 1")
	require.Contains(t, pageHTML, "Выдача заказов")

	recLabelRes := send(t, storekeeper, 200, "POST", _deskLabels, fields{"receiptId": recID})
	require.Contains(t, recLabelRes["page"].(string), "Полка выдачи 1")

	// FLS check: hidden VIN / requestedArticle / price must not leak in board or labels.
	restricted := w.as(registry.RoleManager, map[string]*security.FieldPolicy{
		"customer_order:read": {AllowedFields: []string{"*", "-vin", "-goods.price", "-goods.requested_article"}},
	})
	rBoard := send(t, restricted, 200, "POST", _deskBoard, fields{"customerOrderId": coID})["data"].(fields)["rows"].([]any)
	for _, raw := range rBoard {
		row := raw.(fields)
		require.NotContains(t, row, "price")
		require.NotContains(t, row, "requestedArticle")
		require.NotContains(t, fmt.Sprint(row["vehicleDisplay"]), "WVWZZZ1JZXW000777")
	}
	rLabels := send(t, restricted, 200, "POST", _deskLabels, fields{"customerOrderId": coID, "orderLine": subLineCode})["page"].(string)
	require.NotContains(t, rLabels, "WVWZZZ1JZXW000777")
	require.NotContains(t, rLabels, "запрос: OC-90")

	// 10. Issue picking by storage zone priority (pickup -> storage; defect excluded!) via both based-on and order_desk!
	basisIssue := send(t, storekeeper, 200, "GET", "/document/goods-issue/based-on/customer_order/"+coID, nil)
	basisGoods := basisIssue["goods"].([]any)
	// 1 pc OC-90 (pickup) + 2 pcs W712/75 split into 1 pc pickup + 1 pc storage = 3 lines; defect bin is never picked!
	require.Len(t, basisGoods, 3)
	var pickedBins []string
	for _, gl := range basisGoods {
		pickedBins = append(pickedBins, gl.(fields)["binId"].(string))
	}
	require.NotContains(t, pickedBins, binDefect)
	require.Contains(t, pickedBins, binPickup)
	require.Contains(t, pickedBins, binStorage)

	// Create goods_issue from order_desk and post it -> board rows become shipped!
	pickPlan := send(t, storekeeper, 200, "POST", _deskPickIssue, fields{"customerOrderId": coID, "onlyReady": true})["data"].(fields)
	require.Len(t, pickPlan["lines"].([]any), 3)
	createdIssue := send(t, storekeeper, 200, "POST", _deskCreateIss, fields{"customerOrderId": coID, "onlyReady": true})["result"].(fields)["data"].(fields)
	giID := createdIssue["goodsIssueId"].(string)
	send(t, storekeeper, 200, "POST", "/document/goods-issue/"+giID+"/post", nil)

	board = send(t, manager, 200, "POST", _deskBoard, fields{"customerOrderId": coID})["data"].(fields)
	for _, raw := range board["rows"].([]any) {
		require.Equal(t, "shipped", raw.(fields)["readiness"])
		require.Equal(t, "shipped", raw.(fields)["orderReadiness"])
	}

	// Manual notify_ready after everything is shipped returns validation error (nothing ready).
	send(t, manager, 400, "POST", _deskNotify, fields{"customerOrderId": coID})
	// Accountant cannot mutate any command (403).
	send(t, accountant, 403, "POST", _deskNotify, fields{"customerOrderId": coID})
	send(t, accountant, 403, "POST", _deskCreateIss, fields{"customerOrderId": coID})

	// Verify standalone shop mode with storage_bins disabled works cleanly without bins.
	orderNoBins := maps.Clone(fields{
		"number": "ЗП-A10-2", "postImmediately": true,
		"date": "2026-12-28T12:00:00Z", "organizationId": w.organization, "warehouseId": wh,
		"customerId": w.customer, "currencyId": w.currency, "stateId": inProgressState,
		"goods": []fields{{"itemId": itemOrig, "quantity": 1, "price": "15000"}},
	})
	// Empty defect bin via bin_transfer to outside bins so storage_bins can be toggled off.
	send(t, storekeeper, 201, "POST", "/document/bin-transfers", fields{
		"number": "ПЯ-1", "postImmediately": true,
		"date": "2026-12-28T11:30:00Z", "organizationId": w.organization, "warehouseId": wh,
		"goods": []fields{{"itemId": itemSub, "quantity": 10, "fromBinId": binDefect}},
	})
	w.option("storage_bins", false)
	co2ID := send(t, manager, 201, "POST", _orders, orderNoBins)["id"].(string)
	bNoBins := send(t, manager, 200, "POST", _deskBoard, fields{"customerOrderId": co2ID})["data"].(fields)
	require.Equal(t, false, bNoBins["binsEnabled"])
	// Re-enabling storage_bins preserves previously saved zone & barcode!
	w.option("storage_bins", true)
	binAfter := send(t, storekeeper, 200, "GET", "/catalog/storage-bins/"+binPickup, nil)
	require.Equal(t, "pickup", binAfter["zone"])
	require.Equal(t, "BIN-P01", binAfter["barcode"])

	// A posted customer order still in status 'open' has no register movements yet
	// and must not appear as "shipped" when includeClosed is enabled.
	var openState string
	require.NoError(t, f.db.Pool.QueryRow(f.db.AdminContext(), `SELECT id::text FROM cat_customer_order_states WHERE status='open' ORDER BY code LIMIT 1`).Scan(&openState))
	openOrderID := send(t, manager, 201, "POST", _orders, fields{
		"number": "ЗП-OPEN-1", "postImmediately": true,
		"date": "2026-12-28T13:00:00Z", "organizationId": w.organization, "warehouseId": wh,
		"customerId": w.customer, "currencyId": w.currency, "stateId": openState,
		"goods": []fields{{"itemId": itemOrig, "quantity": 1, "price": "15000"}},
	})["id"].(string)
	closedBoard := send(t, manager, 200, "POST", _deskBoard, fields{"includeClosed": true})["data"].(fields)
	for _, raw := range closedBoard["rows"].([]any) {
		require.NotEqual(t, openOrderID, raw.(fields)["customerOrderId"], "open order must not appear as shipped on order_desk")
	}
}
