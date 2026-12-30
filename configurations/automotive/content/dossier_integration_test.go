//go:build integration

package content_test

import (
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

func TestEventToRequestFullLifecycle(t *testing.T) {
	w := openWorkshop(t)
	const eventsPath = "/processings/customer_events/commands/"
	const dossierPath = "/processings/client_dossier/commands/"

	// 1. Register an incoming phone call without a customer card.
	callID := w.call(200, "POST", eventsPath+"register/run", fields{
		"organizationId": w.organization,
		"channel":        "phone",
		"caller":         "Сергей",
		"phone":          "9008120123",
		"subject":        "Плановое ТО и скрип тормозов",
	})["result"].(fields)["data"].(fields)["id"].(string)

	// Assign advisor and link to customer.
	w.call(200, "POST", eventsPath+"change/run", fields{"eventId": callID, "version": 1, "action": "assign", "employeeId": w.advisor})
	w.call(200, "POST", eventsPath+"change/run", fields{"eventId": callID, "version": 2, "action": "link", "customerId": w.customer})

	// Record communication profile WITHOUT SMS consent.
	w.call(200, "POST", eventsPath+"contacts/run", fields{
		"organizationId": w.organization,
		"customerId":     w.customer,
		"principal":      true,
		"action":         "edit",
		"phone":          "+7 (900) 812-01-23",
	})

	// 2. Check transition status: can create request and sees customer's vehicle.
	st := w.preview(content.ClientDossier, "event_status", fields{"eventId": callID})
	require.Equal(t, true, st["canCreate"])
	require.Equal(t, false, st["alreadyLinked"])
	require.Len(t, st["vehicles"].([]any), 1)

	// 3. Concurrent transition: two managers try to create a request at once.
	// Exactly one succeeds; the other receives 409 Conflict.
	reqBody := fields{
		"eventId":   callID,
		"vehicleId": w.car,
		"model":     "Golf",
		"complaint": "Плановое ТО и скрип тормозов",
	}
	var wg sync.WaitGroup
	statuses := make([]int, 2)
	bodies := make([]fields, 2)
	for i := range 2 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			statuses[idx], bodies[idx] = w.postRaw(dossierPath+"create_request/run", reqBody)
		}(i)
	}
	wg.Wait()
	okIdx := -1
	conflictIdx := -1
	for i, s := range statuses {
		if s == 200 {
			okIdx = i
		} else if s == 409 {
			conflictIdx = i
		}
	}
	require.NotEqual(t, -1, okIdx, "one concurrent create_request must succeed: %v %v", statuses, bodies)
	require.NotEqual(t, -1, conflictIdx, "second concurrent create_request must get 409: %v %v", statuses, bodies)

	createdData := bodies[okIdx]["result"].(fields)["data"].(fields)
	reqID := createdData["id"].(string)
	reqNum := createdData["number"].(string)
	require.NotEmpty(t, reqID)
	require.NotEmpty(t, reqNum)

	// Transition status now reflects the linked repair request.
	st = w.preview(content.ClientDossier, "event_status", fields{"eventId": callID})
	require.Equal(t, false, st["canCreate"])
	require.Equal(t, true, st["alreadyLinked"])
	require.Equal(t, reqID, st["repairRequestId"])
	require.Equal(t, reqNum, st["repairRequest"])

	// 4. Add estimate lines (agreed, deferred, declined with refusal reason) to the created request.
	refusalID := w.refusal()
	w.change(200, requests+"/"+reqID, func(d fields) {
		d["lines"] = []fields{
			{"reasonCode": 1, "itemId": w.service, "quantity": 1, "price": "500000", "decision": "agreed"},
			{"reasonCode": 1, "itemId": w.brakes, "quantity": 2, "price": "300000", "decision": "deferred"},
			{"reasonCode": 1, "itemId": w.diagnostics, "quantity": 1, "price": "150000", "decision": "declined", "refusalReasonId": refusalID},
		}
	})
	reqDoc := w.call(200, "GET", requests+"/"+reqID, nil)

	// 5. Accept into work order, execute, and close the visit.
	order := orderOf(w.accept(200, reqDoc, fields{"customerId": w.customer, "vehicleId": w.car}))
	w.move(order, stateWorking)
	w.call(200, "POST", order+"/post", nil)
	w.finish(order)
	w.move(order, stateClosed)

	// 6. Verify declined operation remains declined, deferred becomes actual recommendation and is agreed on repeat visit.
	require.Equal(t, "Дорого", w.only(fields{"state": "declined"})["refusalReason"])
	deferred := w.only(fields{"state": "actual"})["id"]
	nextReq := w.request(201, "ЗР-ПОВТОР", fields{"clientName": "Сергей", "lines": []fields{w.line(deferred, nil)}})
	w.change(200, requests+"/"+nextReq["id"].(string), func(d fields) { row(d, "lines", 0)["decision"] = "agreed" })
	require.Equal(t, "agreed", w.recommended(deferred, fields{})["state"])

	// 7. Verify client without SMS consent still has no SMS permission.
	contacts := w.call(200, "POST", eventsPath+"contacts/preview", fields{"organizationId": w.organization, "customerId": w.customer})["data"].([]any)
	require.Len(t, contacts, 1)
	require.Empty(t, contacts[0].(fields)["smsConsent"])

	// 8. Verify cancelled and refused interactions CANNOT be converted to repair requests.
	cancelledID := w.call(200, "POST", eventsPath+"register/run", fields{
		"organizationId": w.organization, "channel": "phone", "phone": "9001112233", "subject": "Ошибочный звонок",
	})["result"].(fields)["data"].(fields)["id"].(string)
	w.call(200, "POST", eventsPath+"change/run", fields{"eventId": cancelledID, "version": 1, "action": "cancelled", "result": "Ошиблись номером"})
	w.call(400, "POST", dossierPath+"create_request/run", fields{"eventId": cancelledID, "clientName": "Тест", "phone": "9001112233", "model": "Golf"})

	refusedEventID := w.call(200, "POST", eventsPath+"register/run", fields{
		"organizationId": w.organization, "channel": "phone", "phone": "9004445566", "subject": "Запрос цены",
	})["result"].(fields)["data"].(fields)["id"].(string)
	w.call(200, "POST", eventsPath+"change/run", fields{"eventId": refusedEventID, "version": 1, "action": "assign", "employeeId": w.advisor})
	w.call(200, "POST", eventsPath+"change/run", fields{"eventId": refusedEventID, "version": 2, "action": "refused", "refusal": "Высокая цена"})
	w.call(400, "POST", dossierPath+"create_request/run", fields{"eventId": refusedEventID, "clientName": "Тест", "phone": "9004445566", "model": "Golf"})
}

func TestDossierOwnershipTransferPrivacy(t *testing.T) {
	w := openWorkshop(t)
	ctx := w.db.AdminContext()
	const eventsPath = "/processings/customer_events/commands/"
	const dossierPath = "/processings/client_dossier/commands/"

	// Setup Owner A with distinct identifying contacts and a second owner Owner B.
	ownerA := w.customer
	ownerB := id.New()
	_, err := w.db.Pool.Exec(ctx, `UPDATE cat_counterparties SET name='Иванов Секрет', full_name='Иванов Иван Секретный', phone='+7 (900) 111-22-33', email='ivanov.secret@example.com' WHERE id=$1`, ownerA)
	require.NoError(t, err)
	_, err = w.db.Pool.Exec(ctx, `INSERT INTO cat_counterparties (id,code,name,full_name,phone,email) VALUES ($1,'CU-B','Петров Новый','Петров Пётр Новый','+7 (900) 999-88-77','petrov@example.com')`, ownerB)
	require.NoError(t, err)
	_, err = w.db.Pool.Exec(ctx, `UPDATE cat_vehicles SET name='VW Golf VII', vin='WVWZZZ1JZXW000777', plate='А777АА77', mileage=45000 WHERE id=$1`, w.car)
	require.NoError(t, err)

	// Capture initial vehicle history entry for Owner A via catalog update.
	catalogs := serveItems(t, w.db)
	putCar := func(edit func(fields)) {
		t.Helper()
		st, doc := catalogs("GET", "/catalog/vehicles/"+w.car.String(), "")
		require.Equal(t, 200, st, doc)
		payload := fields{
			"code": doc["code"], "name": doc["name"], "vin": doc["vin"], "plate": doc["plate"],
			"proprietorId": doc["proprietorId"], "mileage": doc["mileage"], "version": doc["version"],
			"nextServiceMileage": doc["nextServiceMileage"], "nextServiceNote": doc["nextServiceNote"],
		}
		if v, ok := doc["warrantyUntil"]; ok && v != nil {
			payload["warrantyUntil"] = v
		}
		if v, ok := doc["nextServiceDate"]; ok && v != nil {
			payload["nextServiceDate"] = v
		}
		edit(payload)
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		st, updated := catalogs("PUT", "/catalog/vehicles/"+w.car.String(), string(raw))
		require.Equal(t, 200, st, updated)
	}
	putCar(func(d fields) { d["mileage"] = 45000 })

	// 1. Under Owner A: create interaction, contacts, trustee, vehicle docs (PTS + OSAGO + STS), equipment, next ТО.
	callID := w.call(200, "POST", eventsPath+"register/run", fields{
		"organizationId": w.organization, "channel": "phone", "caller": "Иванов Секрет", "phone": "9001112233", "subject": "Замена масла и фильтров",
	})["result"].(fields)["data"].(fields)["id"].(string)
	w.call(200, "POST", eventsPath+"change/run", fields{"eventId": callID, "version": 1, "action": "assign", "employeeId": w.advisor})
	w.call(200, "POST", eventsPath+"change/run", fields{"eventId": callID, "version": 2, "action": "link", "customerId": ownerA})
	w.call(200, "POST", eventsPath+"contacts/run", fields{
		"organizationId": w.organization, "customerId": ownerA, "principal": true, "action": "edit", "phone": "+7 (900) 111-22-33", "email": "ivanov.secret@example.com",
	})

	// Trustee of Owner A (must NOT be disclosed to Owner B).
	w.call(200, "POST", dossierPath+"save_trustee/run", fields{
		"customerId": ownerA, "vehicleId": w.car, "fullName": "Водитель Иванова Тайный", "phone": "+7 900 555-66-77",
		"relation": "Водитель", "authorityDoc": "Доверенность № 999-ИВ", "validFrom": "2026-01-01", "validUntil": "2027-01-01",
	})

	// Vehicle documents: PTS (vehicle-level -> stays visible), OSAGO & STS (owner-scoped -> hidden from Owner B).
	w.call(200, "POST", dossierPath+"save_vehicle_document/run", fields{
		"vehicleId": w.car, "docKind": "pts", "number": "77 УЕ 777777", "issuer": "Таможня",
	})
	w.call(200, "POST", dossierPath+"save_vehicle_document/run", fields{
		"vehicleId": w.car, "docKind": "osago", "number": "ОСАГО-СЕКРЕТ-111", "issuer": "Страховая А",
	})
	w.call(200, "POST", dossierPath+"save_vehicle_document/run", fields{
		"vehicleId": w.car, "docKind": "sts", "number": "СТС-СЕКРЕТ-222", "issuer": "ГИБДД",
	})

	// Installed equipment (stays with vehicle across ownership change).
	w.call(200, "POST", dossierPath+"save_equipment/run", fields{
		"vehicleId": w.car, "name": "Webasto Thermo Top", "category": "Подогрев", "serialNumber": "WB-999",
		"installedAt": "2026-02-01", "warrantyUntil": "2028-02-01",
	})

	// Next ТО & warranty (stays with vehicle).
	stCar, carDoc := catalogs("GET", "/catalog/vehicles/"+w.car.String(), "")
	require.Equal(t, 200, stCar, carDoc)
	w.call(200, "POST", dossierPath+"set_next_service/run", fields{
		"vehicleId": w.car, "version": carDoc["version"],
		"warrantyUntil": "2028-01-15", "nextServiceDate": "2027-03-01", "nextServiceMileage": 60000, "nextServiceNote": "ТО-60: масло и свечи",
	})

	// Repair request from interaction + closed Work Order (creates real debt in customer_settlements for Owner A + recommendation on Car X).
	reqID := w.call(200, "POST", dossierPath+"create_request/run", fields{
		"eventId": callID, "vehicleId": w.car, "model": "VW Golf VII",
	})["result"].(fields)["data"].(fields)["id"].(string)
	w.change(200, requests+"/"+reqID, func(d fields) {
		d["lines"] = []fields{
			{"reasonCode": 1, "itemId": w.service, "quantity": 1, "price": "500000", "decision": "agreed"},
			{"reasonCode": 1, "itemId": w.brakes, "quantity": 1, "price": "150000", "decision": "deferred"},
		}
	})
	reqDoc := w.call(200, "GET", requests+"/"+reqID, nil)
	orderPath := orderOf(w.accept(200, reqDoc, fields{"customerId": ownerA, "vehicleId": w.car}))
	w.move(orderPath, stateWorking)
	w.call(200, "POST", orderPath+"/post", nil)
	w.finish(orderPath)
	w.move(orderPath, stateClosed)

	// 2. Verify Owner A sees their own full dossier (debt, contacts, trustees, OSAGO, work order with totals).
	dossierA := w.preview(content.ClientDossier, "customer", fields{"customerId": ownerA})
	require.Len(t, dossierA["vehicles"].([]any), 1)
	require.Len(t, dossierA["trustees"].([]any), 1)
	require.Len(t, dossierA["vehicleDocuments"].([]any), 3) // PTS + OSAGO + STS
	require.Len(t, dossierA["equipment"].([]any), 1)
	require.Len(t, dossierA["settlements"].([]any), 1)
	require.Equal(t, "500000", dossierA["settlements"].([]any)[0].(fields)["amount"])
	require.Len(t, dossierA["workHistory"].([]any), 1)
	visitA := dossierA["workHistory"].([]any)[0].(fields)
	require.Equal(t, false, visitA["previousOwner"])
	require.Equal(t, "500000", visitA["totalAmount"])

	// 3. TRANSFER OWNERSHIP of Car X from Owner A to Owner B!
	putCar(func(d fields) {
		d["proprietorId"] = ownerB.String()
		d["plate"] = "В888ВВ77"
		d["mileage"] = 52000
	})

	// 4. Open Owner B's Client Dossier and Car X's Vehicle Dossier.
	dossierB := w.preview(content.ClientDossier, "customer", fields{"customerId": ownerB})
	vehDossier := w.preview(content.ClientDossier, "vehicle", fields{"vehicleId": w.car})

	// Car X belongs to Owner B now, with Next ТО and warranty preserved.
	carsB := dossierB["vehicles"].([]any)
	require.Len(t, carsB, 1)
	carB := carsB[0].(fields)
	require.Equal(t, w.car.String(), carB["id"])
	require.EqualValues(t, 60000, carB["nextServiceMileage"])
	require.Equal(t, "ТО-60: масло и свечи", carB["nextServiceNote"])
	require.Equal(t, "2027-03-01", carB["nextServiceDate"])
	require.Equal(t, "2028-01-15", carB["warrantyUntil"])

	// Repair history IS PRESERVED on the car in BOTH Owner B's dossier and Vehicle dossier,
	// while ALL previous owner contacts & financials are stripped!
	for label, vh := range map[string][]any{
		"customerB": dossierB["workHistory"].([]any),
		"vehicle":   vehDossier["workHistory"].([]any),
	} {
		require.Len(t, vh, 1, label)
		visit := vh[0].(fields)
		require.Equal(t, true, visit["previousOwner"], label)
		require.Nil(t, visit["orderId"], label)
		require.Empty(t, visit["number"], label)
		require.Nil(t, visit["customerId"], label)
		require.Empty(t, visit["customer"], label)
		require.Empty(t, visit["payer"], label)
		require.Empty(t, visit["contract"], label)
		require.Empty(t, visit["totalAmount"], label)
		require.Empty(t, visit["currency"], label)
		require.EqualValues(t, 45000, visit["mileage"], label)
		works := visit["works"].([]any)
		require.Len(t, works, 1, label)
		wLine := works[0].(fields)
		require.NotEmpty(t, wLine["itemName"], label)
		require.Empty(t, wLine["price"], label)
		require.Empty(t, wLine["total"], label)
	}

	// Equipment (Webasto) & Recommendation stay on Car X!
	require.Len(t, dossierB["equipment"].([]any), 1)
	require.Equal(t, "Webasto Thermo Top", dossierB["equipment"].([]any)[0].(fields)["name"])
	require.Len(t, vehDossier["equipment"].([]any), 1)
	require.Len(t, dossierB["recommendations"].([]any), 1)
	require.Len(t, vehDossier["recommendations"].([]any), 1)

	// Vehicle documents: ONLY PTS (vehicle-level) is visible; Owner A's OSAGO and STS are HIDDEN!
	docsB := dossierB["vehicleDocuments"].([]any)
	require.Len(t, docsB, 1)
	require.Equal(t, "pts", docsB[0].(fields)["kind"])
	require.Equal(t, "77 УЕ 777777", docsB[0].(fields)["number"])
	require.Len(t, vehDossier["documents"].([]any), 1)

	// Owner B has ZERO of Owner A's trustees, contacts, interactions, documents, or settlements!
	require.Empty(t, dossierB["trustees"].([]any))
	require.Empty(t, vehDossier["trustees"].([]any))
	require.Empty(t, dossierB["contacts"].([]any))
	require.Empty(t, dossierB["interactions"].([]any))
	require.Empty(t, dossierB["documents"].([]any))
	require.Empty(t, dossierB["settlements"].([]any))

	// Vehicle history timeline masks Owner A's name & ID while preserving mileage and plate milestones.
	hist := vehDossier["history"].([]any)
	require.GreaterOrEqual(t, len(hist), 2)
	sawMaskedPrev := false
	sawOwnerB := false
	for _, h := range hist {
		row := h.(fields)
		if row["previousOwner"] == true {
			sawMaskedPrev = true
			require.Nil(t, row["proprietorId"])
			require.Empty(t, row["proprietor"])
		} else if row["proprietorId"] == ownerB.String() {
			sawOwnerB = true
			require.Equal(t, "Петров Новый", row["proprietor"])
		}
	}
	require.True(t, sawMaskedPrev)
	require.True(t, sawOwnerB)

	// Hard leakage sweep across entire serialized JSON of Owner B's dossier and Vehicle dossier.
	for label, payload := range map[string]any{"dossierB": dossierB, "vehDossier": vehDossier} {
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		s := string(raw)
		for _, forbidden := range []string{
			ownerA.String(), "Иванов", "9001112233", "111-22-33", "ivanov.secret@example.com",
			"Водитель Иванова", "555-66-77", "999-ИВ",
			"ОСАГО-СЕКРЕТ-111", "СТС-СЕКРЕТ-222", "500000",
		} {
			require.NotContains(t, s, forbidden, "%s leaked previous owner data %q", label, forbidden)
		}
	}

	// Owner A STILL sees their own historical settlements and documents, but Car X is no longer in their current vehicles.
	dossierAAfter := w.preview(content.ClientDossier, "customer", fields{"customerId": ownerA})
	require.Empty(t, dossierAAfter["vehicles"].([]any))
	require.Len(t, dossierAAfter["settlements"].([]any), 1)
	require.Equal(t, "500000", dossierAAfter["settlements"].([]any)[0].(fields)["amount"])
	require.NotEmpty(t, dossierAAfter["documents"].([]any))
	require.Len(t, dossierAAfter["trustees"].([]any), 1)
}

func TestDossierSearchOptionsRolesAndConcurrency(t *testing.T) {
	w := openWorkshop(t)
	ctx := w.db.AdminContext()
	const dossierPath = "/processings/client_dossier/commands/"
	const eventsPath = "/processings/customer_events/commands/"

	_, err := w.db.Pool.Exec(ctx, `UPDATE cat_counterparties SET name='Сидоров Поиск', phone='+7 (916) 777-88-99' WHERE id=$1`, w.customer)
	require.NoError(t, err)
	_, err = w.db.Pool.Exec(ctx, `UPDATE cat_vehicles SET name='Skoda Octavia', vin='TMBZZZ1Z8A2000555', plate='К555КК77' WHERE id=$1`, w.car)
	require.NoError(t, err)

	// 1. Bidirectional search: plate -> finds both vehicle and its owner; phone -> finds both owner and vehicle.
	byPlate := w.preview(content.ClientDossier, "search", fields{"query": "к555 кк-77"})
	require.Len(t, byPlate["vehicles"].([]any), 1)
	require.Len(t, byPlate["customers"].([]any), 1)
	require.Equal(t, w.customer.String(), byPlate["customers"].([]any)[0].(fields)["id"])
	require.Contains(t, byPlate["customers"].([]any)[0].(fields)["matchedCar"], "Skoda Octavia")

	byVIN := w.preview(content.ClientDossier, "search", fields{"query": "000555"})
	require.Len(t, byVIN["vehicles"].([]any), 1)
	require.Len(t, byVIN["customers"].([]any), 1)

	byPhone := w.preview(content.ClientDossier, "search", fields{"query": "916 777 88"})
	require.Len(t, byPhone["customers"].([]any), 1)
	require.Len(t, byPhone["vehicles"].([]any), 1)

	// 2. Optimistic concurrency (409) on trustee, document, equipment, next service.
	trusteeID := w.call(200, "POST", dossierPath+"save_trustee/run", fields{
		"customerId": w.customer, "fullName": "Доверенный Один",
	})["result"].(fields)["data"].(fields)["id"].(string)
	w.call(200, "POST", dossierPath+"save_trustee/run", fields{
		"customerId": w.customer, "recordId": trusteeID, "version": 1, "fullName": "Доверенный Один (обновлён)",
	})
	w.call(409, "POST", dossierPath+"save_trustee/run", fields{
		"customerId": w.customer, "recordId": trusteeID, "version": 1, "fullName": "Конфликт",
	})

	docID := w.call(200, "POST", dossierPath+"save_vehicle_document/run", fields{
		"vehicleId": w.car, "docKind": "pts", "number": "ПТС-1",
	})["result"].(fields)["data"].(fields)["id"].(string)
	w.call(409, "POST", dossierPath+"save_vehicle_document/run", fields{
		"vehicleId": w.car, "recordId": docID, "version": 99, "docKind": "pts", "number": "ПТС-2",
	})

	eqID := w.call(200, "POST", dossierPath+"save_equipment/run", fields{
		"vehicleId": w.car, "name": "StarLine",
	})["result"].(fields)["data"].(fields)["id"].(string)
	w.call(409, "POST", dossierPath+"save_equipment/run", fields{
		"vehicleId": w.car, "recordId": eqID, "version": 99, "name": "StarLine 2",
	})

	// 3. Roles check: Accountant (read-only, no interactions/contacts, 403 on mutations); Mechanic (403 on dossier).
	callID := w.call(200, "POST", eventsPath+"register/run", fields{
		"organizationId": w.organization, "channel": "phone", "phone": "9167778899", "subject": "Запрос ТО",
	})["result"].(fields)["data"].(fields)["id"].(string)
	w.call(200, "POST", eventsPath+"change/run", fields{"eventId": callID, "version": 1, "action": "link", "customerId": w.customer})

	accountant := w.as(registry.RoleAccountant, nil)
	status, accDossier := accountant("POST", dossierPath+"customer/preview", fmt.Sprintf(`{"customerId":%q}`, w.customer))
	require.Equal(t, 200, status, accDossier)
	accData := accDossier["data"].(fields)
	require.Len(t, accData["vehicles"].([]any), 1)
	require.Empty(t, accData["interactions"].([]any), "accountant must not see interactions")
	require.Empty(t, accData["contacts"].([]any), "accountant must not see interaction contacts")

	status, _ = accountant("POST", dossierPath+"save_trustee/run", fmt.Sprintf(`{"customerId":%q,"fullName":"Бух"}`, w.customer))
	require.Equal(t, 403, status)
	status, _ = accountant("POST", dossierPath+"create_request/run", fmt.Sprintf(`{"eventId":%q,"model":"Golf"}`, callID))
	require.Equal(t, 403, status)

	mechanic := w.as(content.RoleMechanic, nil)
	status, _ = mechanic("POST", dossierPath+"customer/preview", fmt.Sprintf(`{"customerId":%q}`, w.customer))
	require.Equal(t, 403, status)

	// 4. FLS test: manager whose profile hides vehicle.vin and counterparty.phone cannot discover records via VIN or phone.
	flsManager := w.as(registry.RoleManager, map[string]*security.FieldPolicy{
		"vehicle:read":      {AllowedFields: []string{"*", "-vin"}},
		"counterparty:read": {AllowedFields: []string{"*", "-phone"}},
	})
	status, flsVIN := flsManager("POST", dossierPath+"search/preview", `{"query":"000555"}`)
	require.Equal(t, 200, status, flsVIN)
	require.Empty(t, flsVIN["data"].(fields)["vehicles"].([]any))
	status, flsPhone := flsManager("POST", dossierPath+"search/preview", `{"query":"91677788"}`)
	require.Equal(t, 200, status, flsPhone)
	require.Empty(t, flsPhone["data"].(fields)["customers"].([]any))
	require.Empty(t, flsPhone["data"].(fields)["vehicles"].([]any))

	// 5. Options test: parts shop without STO (auto_service=false, work_orders=false):
	// dossier STILL works for vehicles, trustees, docs, equipment, next ТО; create_request returns 422 OPTION_DISABLED.
	w.option("auto_service", false)
	w.option("work_orders", false)
	shopDossier := w.preview(content.ClientDossier, "customer", fields{"customerId": w.customer})
	require.Equal(t, false, shopDossier["serviceEnabled"])
	require.Len(t, shopDossier["vehicles"].([]any), 1)
	require.Len(t, shopDossier["trustees"].([]any), 1)
	require.Len(t, shopDossier["equipment"].([]any), 1)
	w.call(422, "POST", dossierPath+"create_request/run", fields{"eventId": callID, "vehicleId": w.car, "model": "Skoda Octavia"})

	// Re-enable options: create_request works again seamlessly.
	w.option("work_orders", true)
	w.option("auto_service", true)
	created := w.call(200, "POST", dossierPath+"create_request/run", fields{"eventId": callID, "vehicleId": w.car, "model": "Skoda Octavia"})
	require.NotEmpty(t, created["result"].(fields)["data"].(fields)["id"])
}

func (w *workshop) postRaw(path string, body fields) (int, fields) {
	raw, err := json.Marshal(body)
	if err != nil {
		return 0, fields{"error": err.Error()}
	}
	return w.desk("POST", path, string(raw))
}
