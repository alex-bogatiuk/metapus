//go:build integration

package content_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInteractionsAcrossServiceOptions(t *testing.T) {
	w := openWorkshop(t)
	w.option("auto_service", false)
	w.option("work_orders", false)
	const path = "/processings/customer_events/commands/"
	body := fields{"organizationId": w.organization, "subject": "Диагностика", "channel": "phone", "source": "store", "messageId": "1"}
	register := func() string {
		return w.call(200, "POST", path+"register/run", body)["result"].(fields)["data"].(fields)["id"].(string)
	}
	key := register()
	change := func(version int, action, field string, value any) {
		w.call(200, "POST", path+"change/run", fields{"action": action, "eventId": key, "version": version, field: value})
	}
	change(1, "assign", "employeeId", w.advisor)
	change(2, "link", "customerId", w.customer)
	w.option("work_orders", true)
	w.option("auto_service", true)
	require.Equal(t, key, register())
	change(3, "done", "result", "Согласовано")
	v := w.preview("customer_events", "open", fields{"eventId": key})
	require.Equal(t, "done", v["state"])
	require.Len(t, v["history"], 4)
	w.option("auto_service", false)
	require.Equal(t, key, register())
}

// Until the direct transition exists, the manager starts the repair request
// separately, with the same customer as the call.
func TestInteractionThroughManualReception(t *testing.T) {
	w := openWorkshop(t)
	const path = "/processings/customer_events/commands/"
	call := w.call(200, "POST", path+"register/run", fields{
		"organizationId": w.organization, "channel": "phone", "phone": "9008120123", "subject": "Плановое ТО",
	})["result"].(fields)["data"].(fields)["id"]
	for i, action := range []fields{
		{"action": "assign", "employeeId": w.advisor},
		{"action": "link", "customerId": w.customer},
		{"action": "done", "result": "Клиент приедет на ТО"},
	} {
		action["eventId"], action["version"] = call, i+1
		w.call(200, "POST", path+"change/run", action)
	}
	event := w.preview("customer_events", "open", fields{"eventId": call})
	require.Equal(t, "done", event["state"])
	profile := fields{"organizationId": w.organization, "customerId": event["customerId"]}
	w.call(200, "POST", path+"contacts/run", fields{
		"organizationId": w.organization, "customerId": event["customerId"], "principal": true, "action": "edit", "phone": event["phone"],
	})
	r := w.request(201, "ЗР-ТО", fields{"phone": event["phone"], "clientName": event["customer"],
		"reasons": []fields{{"reasonCode": 1, "complaint": event["subject"]}},
		"lines": []fields{
			{"reasonCode": 1, "itemId": w.service, "quantity": 1, "price": "500000", "decision": "agreed"},
			{"reasonCode": 1, "itemId": w.brakes, "quantity": 2, "price": "300000", "decision": "deferred"},
			{"reasonCode": 1, "itemId": w.diagnostics, "quantity": 1, "price": "150000", "decision": "declined", "refusalReasonId": w.refusal()},
		}})
	order := orderOf(w.accept(200, r, fields{"customerId": event["customerId"], "vehicleId": w.car}))
	w.move(order, stateWorking)
	w.call(200, "POST", order+"/post", nil)
	w.finish(order)
	w.move(order, stateClosed)
	require.Equal(t, "Дорого", w.only(fields{"state": "declined"})["refusalReason"])
	deferred := w.only(fields{"state": "actual"})["id"]
	next := w.request(201, "ЗР-ПОВТОР", fields{"clientName": event["customer"], "lines": []fields{w.line(deferred, nil)}})
	w.change(200, requests+"/"+next["id"].(string), func(d fields) { row(d, "lines", 0)["decision"] = "agreed" })
	require.Equal(t, "agreed", w.recommended(deferred, fields{})["state"])
	contacts := w.call(200, "POST", path+"contacts/preview", profile)["data"].([]any)
	require.Len(t, contacts, 1)
	require.Empty(t, contacts[0].(fields)["smsConsent"])
	require.Equal(t, "done", w.preview("customer_events", "open", fields{"eventId": call})["state"])
}
