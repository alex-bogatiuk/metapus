//go:build integration

package content_test

import (
	"fmt"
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
	_woPath     = "/document/work-order"
	_rrPath     = "/document/repair-request"
	_rrAccept   = "/processings/repair_reception/commands/accept/run"
	_subPlan    = "/processings/work_substitute/commands/plan/preview"
	_subApply   = "/processings/work_substitute/commands/apply/run"
	_wiPath     = "/document/workshop-issues"
	_wrPath     = "/document/workshop-returns"
	_soPath     = "/document/supplier-order"
	_grPath     = "/document/goods-receipt"
	_woDraft    = "01960000-0000-7000-8000-000000000101"
	_woWorking  = "01960000-0000-7000-8000-000000000102"
	_woComplete = "01960000-0000-7000-8000-000000000103"
	_woClosed   = "01960000-0000-7000-8000-000000000104"
)

func TestWorkOrderPartsAndSubstitution(t *testing.T) {
	f := newPriceListFixture(t)
	w := workshop{t: t, db: f.db, organization: id.New(), customer: id.New(), car: id.New(), currency: f.currency}
	wh := id.New()
	priceTypeID := id.New()
	brandMann := id.New()
	makeID, modelID := id.New(), id.New()
	workItem1, workItem2 := id.New(), id.New()
	itemOrig, itemSub, itemExcluded := id.New(), id.New(), id.New()
	employeeID := id.New()
	var coInProgress string

	f.exec("INSERT INTO auth_users(id,email,password_hash,is_admin,first_name,last_name) VALUES ($1,'admin@woparts.test','fixture',true,'Админ','СТО')", id.New())
	f.exec("INSERT INTO cat_organizations(id,code,name,is_default) VALUES ($1,'STO','Автосервис',TRUE)", w.organization)
	f.exec("INSERT INTO cat_warehouses(id,code,name) VALUES ($1,'WH1','Склад СТО')", wh)
	f.exec("INSERT INTO cat_counterparties(id,code,name) VALUES ($1,'CL1','Петров П.П.')", w.customer)
	f.exec("INSERT INTO cat_price_types(id,code,name,currency_id,is_main) VALUES ($1,'RET','Розница',$2,TRUE)", priceTypeID, f.currency)
	f.exec("INSERT INTO cat_part_brands(id,code,name,spelling) VALUES ($1,'MANN','MANN-FILTER','MANNFILTER')", brandMann)
	f.exec("INSERT INTO cat_part_brand_synonyms(id,code,name,spelling,owner_id) VALUES ($1,'M1','Mann','MANN',$2)", id.New(), brandMann)
	f.exec("INSERT INTO cat_vehicle_makes(id,code,name) VALUES ($1,'VW','Volkswagen')", makeID)
	f.exec("INSERT INTO cat_vehicle_models(id,code,name,owner_id) VALUES ($1,'GOLF','Golf',$2)", modelID, makeID)
	f.exec("INSERT INTO cat_vehicles(id,code,name,vin,make_id,model_id) VALUES ($1,'CAR1','VW Golf','WVWZZZ1JZXW000999',$2,$3)", w.car, makeID, modelID)
	f.exec("INSERT INTO cat_employees(id,code,name) VALUES ($1,'EMP1','Мастер Иванов')", employeeID)

	f.exec("INSERT INTO cat_items(id,code,name,kind,unit) VALUES ($1,'W1','Замена фильтра двигателя','work','шт.')", workItem1)
	f.exec("INSERT INTO cat_items(id,code,name,kind,unit) VALUES ($1,'W2','Замена фильтра АКПП','work','шт.')", workItem2)
	f.exec("INSERT INTO reg_item_prices(period,recorder_id,recorder_type,price_type_id,item_id,currency_id,price) VALUES ('2026-01-01',$1,'PriceSetting',$2,$3,$4,20000)", id.New(), priceTypeID, workItem1, f.currency)
	f.exec("INSERT INTO reg_item_prices(period,recorder_id,recorder_type,price_type_id,item_id,currency_id,price) VALUES ('2026-01-01',$1,'PriceSetting',$2,$3,$4,25000)", id.New(), priceTypeID, workItem2, f.currency)

	f.exec("INSERT INTO cat_items(id,code,name,kind,unit,article) VALUES ($1,'P1','Фильтр OC90','goods','шт.','OC-90')", itemOrig)
	f.exec("INSERT INTO cat_items__automotive(id,brand_id,normalized_article) VALUES ($1,$2,'OC90')", itemOrig, f.bosch)
	f.exec("INSERT INTO cat_items(id,code,name,kind,unit,article) VALUES ($1,'P2','Фильтр W712/75','goods','шт.','W712/75')", itemSub)
	f.exec("INSERT INTO cat_items__automotive(id,brand_id,normalized_article) VALUES ($1,$2,'W71275')", itemSub, brandMann)
	f.exec("INSERT INTO cat_items(id,code,name,kind,unit,article) VALUES ($1,'P3','Фильтр неподходящий X99','goods','шт.','X-99')", itemExcluded)
	f.exec("INSERT INTO cat_items__automotive(id,brand_id,normalized_article) VALUES ($1,$2,'X99')", itemExcluded, brandMann)

	f.exec("INSERT INTO reg_part_crosses VALUES ($1,'OC90',$2,'W71275','Завод','Эконом',false,10000)", f.bosch, brandMann)
	f.exec("INSERT INTO reg_part_fitments VALUES ($1,'W71275',$2,$3,true,'Подходит к Golf')", brandMann, modelID, id.Nil())
	f.exec("INSERT INTO reg_part_fitments VALUES ($1,'X99',$2,$3,false,'Несовместимая резьба')", brandMann, modelID, id.Nil())
	f.exec("INSERT INTO reg_supplier_prices(period,supplier_id,item_id,unit,currency_id,valid_until,price,without_vat) VALUES ('2026-12-01',$1,$2,'шт.',$3,'2027-12-31',12000,false)", f.supplier, itemOrig, f.currency)
	f.exec("INSERT INTO reg_supplier_prices(period,supplier_id,item_id,unit,currency_id,valid_until,price,without_vat) VALUES ('2026-12-01',$1,$2,'шт.',$3,'2027-12-31',12345,false)", f.supplier, itemSub, f.currency)
	f.completed("load", f.params(f.upload("Артикул;Бренд;Название;Цена;Остаток\nW 712/75;Mann;Фильтр W712/75;123.45;8\n"), nil))

	require.NoError(t, f.db.Pool.QueryRow(f.db.AdminContext(), `SELECT id::text FROM cat_customer_order_states WHERE status='in_progress' ORDER BY code LIMIT 1`).Scan(&coInProgress))

	w.admin = serveTradeDocuments(t, f.db)
	manager := w.as(registry.RoleManager, nil)
	purchaser := w.as(trade.RolePurchaser, nil)
	storekeeper := w.as(trade.RoleStorekeeper, nil)
	accountant := w.as(registry.RoleAccountant, nil)

	// Configure parts markup matrix: +25%, rounding step 100 => 12000 -> 15000, 12345 -> 15400.
	send(t, purchaser, 204, "POST", _rules, fields{"record": fields{
		"priceTypeId": priceTypeID, "currencyId": f.currency, "band": "Основной",
		"lowerPrice": "0", "upperPrice": "0", "markup": 25, "roundingStep": "100",
	}})

	// 1. With work_orders disabled (shop-only mode), work-order pick & substitute are refused.
	send(t, manager, 400, "POST", _subPlan, fields{"workOrderId": id.New(), "lineCode": 1, "newItemId": itemSub})
	send(t, manager, 400, "POST", _search, fields{"workOrderId": id.New(), "version": 1, "query": "OC-90"})

	// Enable work_orders + auto_service + workshop_stock.
	w.option("work_orders", true)
	w.option("auto_service", true)
	w.option("workshop_stock", true)

	// 2. Work order pricing: markup matrix applies to goods, base register price applies to works;
	//    margin floor (PART_MARGIN) enforced on posting without leaking raw cost.
	woPriceDoc := send(t, manager, 201, "POST", _woPath, fields{
		"number": "ЗН-PRICE-1", "date": "2026-12-28T09:00:00Z",
		"organizationId": w.organization, "warehouseId": wh, "customerId": w.customer,
		"currencyId": w.currency, "priceTypeId": priceTypeID, "vehicleId": w.car,
		"works": []fields{{"workCode": 1, "itemId": workItem1, "quantity": 1}},
		"goods": []fields{{"itemId": itemOrig, "quantity": 1}},
	})
	require.Equal(t, "20000", woPriceDoc["works"].([]any)[0].(fields)["price"])
	require.Equal(t, "15000", woPriceDoc["goods"].([]any)[0].(fields)["price"])
	require.Equal(t, "35000", woPriceDoc["totalAmount"])

	woLowMargin := send(t, manager, 201, "POST", _woPath, fields{
		"number": "ЗН-MARGIN-1", "date": "2026-12-28T09:00:00Z",
		"organizationId": w.organization, "warehouseId": wh, "customerId": w.customer,
		"currencyId": w.currency, "priceTypeId": priceTypeID, "vehicleId": w.car,
		"works": []fields{{"workCode": 1, "itemId": workItem1, "quantity": 1}},
		"goods": []fields{{"itemId": itemOrig, "quantity": 1, "price": "11999"}},
	})
	marginErr := send(t, manager, 422, "POST", _woPath+"/"+woLowMargin["id"].(string)+"/post", nil)
	require.Equal(t, "PART_MARGIN", marginErr["code"])
	require.NotContains(t, fmt.Sprint(marginErr), "12000")

	// 3. part_pick integrated with work_order (both goods and included materials).
	pickQuery := fields{
		"workOrderId": woPriceDoc["id"], "version": woPriceDoc["version"],
		"query": "O.C /9-0", "brand": "bo-sch",
	}
	pickRows := send(t, manager, 200, "POST", _search, pickQuery)["data"].([]any)
	require.Len(t, pickRows, 2)
	require.EqualValues(t, 1, pickRows[0].(fields)["inOrder"])
	require.Equal(t, "15000", pickRows[0].(fields)["price"])
	pickRow := pickRows[1].(fields)
	require.Equal(t, "15400", pickRow["price"])
	require.Equal(t, "fits", pickRow["fitment"].(fields)["status"])
	require.NotContains(t, pickRow, "purchase")

	choice := fields{
		"fromBrand": f.bosch, "fromArticle": "OC90", "brandId": brandMann, "article": "W71275",
		"supplierId": f.supplier, "price": "15400", "quantity": 1, "query": "O.C /9-0",
	}
	// Stale version conflict rejected (409).
	send(t, manager, 409, "POST", _transfer, fields{
		"workOrderId": woPriceDoc["id"], "version": 999, "targetPart": "goods", "cart": []fields{choice},
	})
	// Transfer to goods.
	send(t, manager, 200, "POST", _transfer, fields{
		"workOrderId": woPriceDoc["id"], "version": woPriceDoc["version"], "targetPart": "goods", "cart": []fields{choice},
	})
	woAfterGoods := send(t, manager, 200, "GET", _woPath+"/"+woPriceDoc["id"].(string), nil)
	require.Len(t, woAfterGoods["goods"].([]any), 2)
	pickedGoods := woAfterGoods["goods"].([]any)[1].(fields)
	require.Equal(t, itemSub.String(), pickedGoods["itemId"])
	require.Equal(t, "O.C /9-0", pickedGoods["requestedArticle"])
	require.Equal(t, true, pickedGoods["fitmentChecked"])
	require.Equal(t, 1, f.count("SELECT count(*) FROM doc_work_orders__part_selection WHERE document_id=$1", woPriceDoc["id"]))

	// Transfer to included materials bound to workCode=1.
	send(t, manager, 200, "POST", _transfer, fields{
		"workOrderId": woAfterGoods["id"], "version": woAfterGoods["version"],
		"targetPart": "materials", "workCode": 1, "cart": []fields{choice},
	})
	woAfterMat := send(t, manager, 200, "GET", _woPath+"/"+woPriceDoc["id"].(string), nil)
	require.Len(t, woAfterMat["materials"].([]any), 1)
	pickedMat := woAfterMat["materials"].([]any)[0].(fields)
	require.Equal(t, itemSub.String(), pickedMat["itemId"])
	require.EqualValues(t, 1, pickedMat["workCode"])
	require.Equal(t, "O.C /9-0", pickedMat["requestedArticle"])
	require.Equal(t, true, pickedMat["fitmentChecked"])

	// 4. CRITICAL ACCEPTANCE TEST:
	// Two works using the SAME part (itemOrig), supplying customer_order, supplier_order (qty 2),
	// workshop_issue for work #1 -> blocked until workshop_return -> replace work #1 only ->
	// work #2 and its supply stay 100% untouched!
	woTwo := send(t, manager, 201, "POST", _woPath, fields{
		"number": "ЗН-TWO-1", "date": "2026-12-28T10:00:00Z", "postImmediately": true,
		"organizationId": w.organization, "warehouseId": wh, "customerId": w.customer,
		"currencyId": w.currency, "priceTypeId": priceTypeID, "vehicleId": w.car,
		"stateId": _woWorking,
		"works": []fields{
			{"workCode": 1, "itemId": workItem1, "quantity": 1},
			{"workCode": 2, "itemId": workItem2, "quantity": 1},
		},
		"materials": []fields{
			{"workCode": 1, "itemId": itemOrig, "quantity": 1, "requestedArticle": "OC-90"},
			{"workCode": 2, "itemId": itemOrig, "quantity": 1, "requestedArticle": "OC-90"},
		},
	})
	woTwoID := woTwo["id"].(string)
	require.Equal(t, true, woTwo["workshopStock"])
	matLines := woTwo["materials"].([]any)
	require.Len(t, matLines, 2)
	lineCode1 := int(matLines[0].(fields)["code"].(float64))
	lineCode2 := int(matLines[1].(fields)["code"].(float64))

	// Create and post supplying customer order for both work-order lines.
	supplyCO := send(t, manager, 201, "POST", _orders, fields{
		"number": "ЗП-SUP-1", "date": "2026-12-28T10:05:00Z", "postImmediately": true,
		"organizationId": w.organization, "warehouseId": wh, "customerId": w.customer,
		"currencyId": w.currency, "stateId": coInProgress, "workOrderId": woTwoID,
		"goods": []fields{
			{"itemId": itemOrig, "quantity": 1, "workOrderLine": lineCode1},
			{"itemId": itemOrig, "quantity": 1, "workOrderLine": lineCode2},
		},
	})
	supplyCOID := supplyCO["id"].(string)

	// Place supplier order for 2 pcs (1 for work 1 + 1 for work 2).
	supOrder := send(t, purchaser, 201, "POST", _soPath, fields{
		"number": "ЗС-TWO-1", "date": "2026-12-28T10:10:00Z", "postImmediately": true,
		"organizationId": w.organization, "warehouseId": wh, "supplierId": f.supplier,
		"currencyId": w.currency,
		"goods": []fields{{"itemId": itemOrig, "quantity": 2, "price": "12000", "customerOrderId": supplyCOID}},
	})
	supOrderID := supOrder["id"].(string)
	supLineCode := int(supOrder["goods"].([]any)[0].(fields)["code"].(float64))

	// First check plan BEFORE any issue: 2 ordered, 0 received -> refuses ONLY 1 (keeps 1 for work 2!).
	planBeforeIssue := send(t, manager, 200, "POST", _subPlan, fields{
		"workOrderId": woTwoID, "lineCode": lineCode1, "newItemId": itemSub,
	})["data"].(fields)
	require.Equal(t, false, planBeforeIssue["blocked"])
	reallocBefore := planBeforeIssue["toReallocate"].(fields)
	require.EqualValues(t, 1, reallocBefore["otherLinesNeed"])
	refusalsBefore := reallocBefore["supplierRefusals"].([]any)
	require.Len(t, refusalsBefore, 1)
	require.EqualValues(t, 1, refusalsBefore[0].(fields)["refuseQty"])
	require.EqualValues(t, 1, refusalsBefore[0].(fields)["keepQty"])
	untouchedBefore := reallocBefore["untouchedSameItemLines"].([]any)
	require.Len(t, untouchedBefore, 1)
	require.EqualValues(t, lineCode2, untouchedBefore[0].(fields)["code"])

	// Receive 1 pc and issue it to Work 1 (lineCode1) in workshop.
	send(t, storekeeper, 201, "POST", _grPath, fields{
		"number": "ПН-TWO-1", "date": "2026-12-28T10:15:00Z", "postImmediately": true,
		"organizationId": w.organization, "warehouseId": wh, "supplierId": f.supplier,
		"currencyId": w.currency,
		"goods": []fields{{
			"itemId": itemOrig, "quantity": 1, "price": "12000",
			"supplierOrderId": supOrderID, "supplierOrderLine": supLineCode, "customerOrderId": supplyCOID,
		}},
	})
	wiDoc := send(t, storekeeper, 201, "POST", _wiPath, fields{
		"number": "ВЦ-TWO-1", "date": "2026-12-28T10:20:00Z", "postImmediately": true,
		"organizationId": w.organization, "warehouseId": wh, "workOrderId": woTwoID, "recipientId": employeeID,
		"goods": []fields{{"itemId": itemOrig, "quantity": 1, "workOrderLine": lineCode1}},
	})
	require.Equal(t, true, wiDoc["posted"])

	// Now plan for Work 1 MUST be blocked and report returnQuantity=1 + workshop_issue doc.
	planBlocked := send(t, manager, 200, "POST", _subPlan, fields{
		"workOrderId": woTwoID, "lineCode": lineCode1, "newItemId": itemSub,
	})["data"].(fields)
	require.Equal(t, true, planBlocked["blocked"])
	toReturn := planBlocked["toReturn"].(fields)
	require.Equal(t, true, toReturn["required"])
	require.EqualValues(t, 1, toReturn["returnQuantity"])
	require.Len(t, toReturn["issues"].([]any), 1)
	require.Equal(t, "ВЦ-TWO-1", toReturn["issues"].([]any)[0].(fields)["number"])

	// Apply while issued MUST fail 409 and preserve original documents.
	send(t, manager, 409, "POST", _subApply, fields{
		"workOrderId": woTwoID, "workOrderVersion": woTwo["version"], "lineCode": lineCode1, "newItemId": itemSub,
	})

	// Return 1 pc from Work 1 via workshop_return.
	send(t, storekeeper, 201, "POST", _wrPath, fields{
		"number": "ВЗЦ-TWO-1", "date": "2026-12-28T10:25:00Z", "postImmediately": true,
		"organizationId": w.organization, "warehouseId": wh, "workOrderId": woTwoID, "returnedById": employeeID,
		"goods": []fields{{"itemId": itemOrig, "quantity": 1, "workOrderLine": lineCode1}},
	})

	// RBAC: storekeeper/accountant may preview plan (200) but CANNOT apply (403); purchaser has no work_order:read (403).
	for _, ro := range []func(string, string, string) (int, fields){storekeeper, accountant} {
		send(t, ro, 200, "POST", _subPlan, fields{"workOrderId": woTwoID, "lineCode": lineCode1, "newItemId": itemSub})
		send(t, ro, 403, "POST", _subApply, fields{"workOrderId": woTwoID, "lineCode": lineCode1, "newItemId": itemSub})
	}
	send(t, purchaser, 403, "POST", _subPlan, fields{"workOrderId": woTwoID, "lineCode": lineCode1, "newItemId": itemSub})
	send(t, purchaser, 403, "POST", _subApply, fields{"workOrderId": woTwoID, "lineCode": lineCode1, "newItemId": itemSub})

	// Execute agreed substitution for Work 1 ONLY (with admin/manager permissions for supplier_order update).
	woTwoNow := send(t, manager, 200, "GET", _woPath+"/"+woTwoID, nil)
	applied := send(t, w.admin, 200, "POST", _subApply, fields{
		"workOrderId": woTwoID, "workOrderVersion": woTwoNow["version"],
		"lineCode": lineCode1, "newItemId": itemSub, "comment": "Замена фильтра двигателя на аналог",
	})["result"].(fields)["data"].(fields)
	newLineCode := int(applied["newLineCode"].(float64))
	require.NotEqual(t, lineCode1, newLineCode)
	require.Equal(t, "OC-90", applied["requestedArticle"])

	// Verify Work 1 replaced AND Work 2 completely unchanged!
	woAfterSub := send(t, manager, 200, "GET", _woPath+"/"+woTwoID, nil)
	afterMats := woAfterSub["materials"].([]any)
	require.Len(t, afterMats, 2)
	var foundWork1, foundWork2 fields
	for _, raw := range afterMats {
		m := raw.(fields)
		switch int(m["workCode"].(float64)) {
		case 1:
			foundWork1 = m
		case 2:
			foundWork2 = m
		}
	}
	require.NotNil(t, foundWork1)
	require.Equal(t, itemSub.String(), foundWork1["itemId"])
	require.EqualValues(t, newLineCode, foundWork1["code"])
	require.EqualValues(t, lineCode1, foundWork1["originLineCode"])
	require.Equal(t, "OC-90", foundWork1["requestedArticle"])
	require.Equal(t, true, foundWork1["fitmentChecked"])

	require.NotNil(t, foundWork2)
	require.Equal(t, itemOrig.String(), foundWork2["itemId"])
	require.EqualValues(t, lineCode2, foundWork2["code"])
	require.EqualValues(t, 1, foundWork2["quantity"])

	// Verify supplying customer_order kept Work 2's line unchanged and re-linked Work 1's line to newLineCode!
	coAfterSub := send(t, manager, 200, "GET", _orders+"/"+supplyCOID, nil)
	coGoods := coAfterSub["goods"].([]any)
	require.Len(t, coGoods, 2)
	var coLineFor1, coLineFor2 fields
	for _, raw := range coGoods {
		g := raw.(fields)
		switch int(g["workOrderLine"].(float64)) {
		case newLineCode:
			coLineFor1 = g
		case lineCode2:
			coLineFor2 = g
		}
	}
	require.NotNil(t, coLineFor1)
	require.Equal(t, itemSub.String(), coLineFor1["itemId"])
	require.Equal(t, "OC-90", coLineFor1["requestedArticle"])
	require.NotNil(t, coLineFor2)
	require.Equal(t, itemOrig.String(), coLineFor2["itemId"])
	require.EqualValues(t, 1, coLineFor2["quantity"])

	// Verify supplier_order recorded refusal & substituted status + order_line_statuses event.
	soAfterSub := send(t, purchaser, 200, "GET", _soPath+"/"+supOrderID, nil)
	soLine := soAfterSub["goods"].([]any)[0].(fields)
	require.EqualValues(t, 1, soLine["refused"])
	require.Equal(t, "substituted", soLine["supplierStatus"])
	require.Equal(t, "W71275", soLine["substituteArticle"])
	require.Equal(t, 1, f.count("SELECT count(*) FROM reg_order_line_statuses WHERE customer_order_id=$1 AND status='substituted'", supplyCOID))

	// 5. CRITICAL ACCEPTANCE TEST #2:
	// Linked repair_request re-agreement + atomic rollback on error (PART_MARGIN, AUTO_NOT_AGREED, excluded fitment) + FLS + concurrency!
	rr := send(t, manager, 201, "POST", _rrPath, fields{
		"number": "ЗР-A11-1", "date": "2026-12-28T11:00:00Z",
		"clientName": "Петров П.П.", "phone": "+79990001122", "model": "VW Golf",
		"vehicleId": w.car, "organizationId": w.organization, "warehouseId": wh,
		"currencyId": w.currency, "priceTypeId": priceTypeID,
		"reasons": []fields{{"reasonCode": 1, "complaint": "ТО двигателя", "source": "client"}},
		"lines": []fields{
			{"reasonCode": 1, "itemId": workItem1, "quantity": 1, "price": "20000", "decision": "agreed"},
			{"reasonCode": 1, "itemId": itemOrig, "quantity": 1, "price": "15000", "decision": "agreed"},
		},
	})
	rrID := rr["id"].(string)
	accepted := send(t, manager, 200, "POST", _rrAccept, fields{
		"requestId": rrID, "version": rr["version"], "customerId": w.customer, "vehicleId": w.car,
	})["result"].(fields)["data"].(fields)
	woLinkedID := accepted["orderId"].(string)
	woLinked := send(t, manager, 200, "GET", _woPath+"/"+woLinkedID, nil)
	woGoodsLineCode := int(woLinked["goods"].([]any)[0].(fields)["code"].(float64))

	// Create supplying order + supplier order for the linked work order so we verify multi-document rollback!
	coLinked := send(t, manager, 201, "POST", _orders, fields{
		"number": "ЗП-LNK-1", "date": "2026-12-28T11:05:00Z", "postImmediately": true,
		"organizationId": w.organization, "warehouseId": wh, "customerId": w.customer,
		"currencyId": w.currency, "stateId": coInProgress, "workOrderId": woLinkedID,
		"goods": []fields{{"itemId": itemOrig, "quantity": 1, "workOrderLine": woGoodsLineCode}},
	})
	coLinkedID := coLinked["id"].(string)
	soLinked := send(t, purchaser, 201, "POST", _soPath, fields{
		"number": "ЗС-LNK-1", "date": "2026-12-28T11:10:00Z", "postImmediately": true,
		"organizationId": w.organization, "warehouseId": wh, "supplierId": f.supplier,
		"currencyId": w.currency,
		"goods": []fields{{"itemId": itemOrig, "quantity": 1, "price": "12000", "customerOrderId": coLinkedID}},
	})
	soLinkedID := soLinked["id"].(string)

	// Plan reports toReagree.required=true with repairRequestNumber & priceDelta.
	linkedPlan := send(t, manager, 200, "POST", _subPlan, fields{
		"workOrderId": woLinkedID, "lineCode": woGoodsLineCode, "newItemId": itemSub,
	})["data"].(fields)
	toReagree := linkedPlan["toReagree"].(fields)
	require.Equal(t, true, toReagree["required"])
	require.Equal(t, rrID, toReagree["repairRequestId"])
	require.Equal(t, "15000", toReagree["oldPrice"])
	require.Equal(t, "15400", toReagree["newPrice"])
	require.Equal(t, "400", toReagree["priceDelta"])

	// FLS masking: hiding work_order goods.price hides price fields in plan.
	noPriceMgr := w.as(registry.RoleManager, map[string]*security.FieldPolicy{
		"work_order:read": {AllowedFields: []string{"*", "-goods.price"}},
	})
	maskedPlan := send(t, noPriceMgr, 200, "POST", _subPlan, fields{
		"workOrderId": woLinkedID, "lineCode": woGoodsLineCode, "newItemId": itemSub,
	})["data"].(fields)
	require.NotContains(t, maskedPlan["toReagree"].(fields), "newPrice")
	require.NotContains(t, maskedPlan["toReagree"].(fields), "priceDelta")

	// Snapshot versions/counts before negative tests.
	rrVerBefore := rr["version"]
	woVerBefore := woLinked["version"]
	coVerBefore := coLinked["version"]
	soVerBefore := soLinked["version"]

	// Error 1: missing clientAgreed -> 422 AUTO_NOT_AGREED.
	noAgreeErr := send(t, w.admin, 422, "POST", _subApply, fields{
		"workOrderId": woLinkedID, "workOrderVersion": woVerBefore,
		"lineCode": woGoodsLineCode, "newItemId": itemSub,
	})
	require.Equal(t, "AUTO_NOT_AGREED", noAgreeErr["code"])

	// Error 2: excluded fitment -> 400.
	send(t, w.admin, 400, "POST", _subApply, fields{
		"workOrderId": woLinkedID, "workOrderVersion": woVerBefore,
		"lineCode": woGoodsLineCode, "newItemId": itemExcluded, "clientAgreed": true,
	})

	// Error 3: PART_MARGIN below purchase cost (1000 < 12345) -> 422 PART_MARGIN.
	marginSubErr := send(t, w.admin, 422, "POST", _subApply, fields{
		"workOrderId": woLinkedID, "workOrderVersion": woVerBefore,
		"lineCode": woGoodsLineCode, "newItemId": itemSub, "price": "1000", "clientAgreed": true,
	})
	require.Equal(t, "PART_MARGIN", marginSubErr["code"])

	// Verify 100% rollback: all 4 documents keep original versions, items, links & quantities!
	rrAfterErr := send(t, manager, 200, "GET", _rrPath+"/"+rrID, nil)
	woAfterErr := send(t, manager, 200, "GET", _woPath+"/"+woLinkedID, nil)
	coAfterErr := send(t, manager, 200, "GET", _orders+"/"+coLinkedID, nil)
	soAfterErr := send(t, purchaser, 200, "GET", _soPath+"/"+soLinkedID, nil)
	require.Equal(t, rrVerBefore, rrAfterErr["version"])
	require.Len(t, rrAfterErr["lines"].([]any), 2)
	require.Equal(t, woVerBefore, woAfterErr["version"])
	require.Equal(t, itemOrig.String(), woAfterErr["goods"].([]any)[0].(fields)["itemId"])
	require.Equal(t, coVerBefore, coAfterErr["version"])
	require.Equal(t, itemOrig.String(), coAfterErr["goods"].([]any)[0].(fields)["itemId"])
	require.Equal(t, soVerBefore, soAfterErr["version"])
	require.EqualValues(t, 0, soAfterErr["goods"].([]any)[0].(fields)["refused"])

	// Concurrent apply with same version: exactly 1 succeeds (200), the other fails with conflict (409/404).
	applyPayload, err := json.Marshal(fields{
		"workOrderId": woLinkedID, "workOrderVersion": woVerBefore,
		"lineCode": woGoodsLineCode, "newItemId": itemSub, "price": "16000", "clientAgreed": true,
	})
	require.NoError(t, err)
	callers := []func(string, string, string) (int, fields){
		serveTradeDocuments(t, f.db),
		serveTradeDocuments(t, f.db),
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	codes := make([]int, 2)
	bodies := make([]fields, 2)
	for i := range callers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			codes[idx], bodies[idx] = callers[idx]("POST", _subApply, string(applyPayload))
		}(i)
	}
	close(start)
	wg.Wait()
	okCount := 0
	for i, c := range codes {
		if c == 200 {
			okCount++
			resData := bodies[i]["result"].(fields)["data"].(fields)
			require.EqualValues(t, 2, resData["estimateVersion"])
		} else {
			require.Contains(t, []int{404, 409}, c)
		}
	}
	require.Equal(t, 1, okCount)

	// Verify linked repair_request estimate version bumped, work_order passed KeepAgreed,
	// supplying customer_order re-linked, and supplier_order refused old item.
	woFinal := send(t, manager, 200, "GET", _woPath+"/"+woLinkedID, nil)
	require.Len(t, woFinal["goods"].([]any), 1)
	finalGoods := woFinal["goods"].([]any)[0].(fields)
	require.Equal(t, itemSub.String(), finalGoods["itemId"])
	require.Equal(t, "16000", finalGoods["price"])
	require.Equal(t, "36000", woFinal["totalAmount"])

	rrFinal := send(t, manager, 200, "GET", _rrPath+"/"+rrID, nil)
	require.EqualValues(t, 2, rrFinal["estimateVersion"])
	require.Len(t, rrFinal["lines"].([]any), 3)
	require.Equal(t, 2, f.count("SELECT count(*) FROM automotive_estimate_versions WHERE request_id=$1", rrID))

	soFinal := send(t, purchaser, 200, "GET", _soPath+"/"+soLinkedID, nil)
	require.EqualValues(t, 1, soFinal["goods"].([]any)[0].(fields)["refused"])
	require.Equal(t, "substituted", soFinal["goods"].([]any)[0].(fields)["supplierStatus"])

	// 6. Verify work_substitute also works when auto_service is OFF and only work_orders is ON.
	woStandalone := send(t, manager, 201, "POST", _woPath, fields{
		"number": "ЗН-NO-SVC-1", "date": "2026-12-28T12:00:00Z",
		"organizationId": w.organization, "warehouseId": wh, "customerId": w.customer,
		"currencyId": w.currency, "priceTypeId": priceTypeID,
		"works": []fields{{"workCode": 1, "itemId": workItem1, "quantity": 1}},
		"goods": []fields{{"itemId": itemOrig, "quantity": 1}},
	})
	woStandaloneID := woStandalone["id"].(string)
	woStandaloneCode := int(woStandalone["goods"].([]any)[0].(fields)["code"].(float64))
	// Note: auto_service cannot be disabled while repair_requests exist, so we verify plan & apply
	// on an unlinked work order with no vehicle and no repair_request!
	unlinkedPlan := send(t, manager, 200, "POST", _subPlan, fields{
		"workOrderId": woStandaloneID, "lineCode": woStandaloneCode, "newItemId": itemSub, "price": "15000",
	})["data"].(fields)
	require.Equal(t, false, unlinkedPlan["toReagree"].(fields)["required"])
	send(t, manager, 200, "POST", _subApply, fields{
		"workOrderId": woStandaloneID, "workOrderVersion": woStandalone["version"],
		"lineCode": woStandaloneCode, "newItemId": itemSub, "price": "15000",
	})
	woStandaloneAfter := send(t, manager, 200, "GET", _woPath+"/"+woStandaloneID, nil)
	require.Equal(t, itemSub.String(), woStandaloneAfter["goods"].([]any)[0].(fields)["itemId"])
}
