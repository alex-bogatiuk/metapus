//go:build integration

package content_test

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

const (
	_appointments = "/processings/" + content.ServiceAppointments + "/commands/"
	_bookings     = "/document/resource-booking"
)

// serviceDay is a workshop with two bays and a lift on a five-day schedule
// 09:00–18:00 with lunch 13:00–14:00 in Moscow.
type serviceDay struct {
	*workshop
	msk                    *time.Location
	dept, shop, bay1, bay2 id.ID
	schedule, work         id.ID
	post1, post2, lift     string
	day, past              time.Time
	seq                    int
}

func openServiceDay(t *testing.T) *serviceDay {
	t.Helper()
	msk, err := time.LoadLocation("Europe/Moscow")
	require.NoError(t, err)
	s := &serviceDay{workshop: openWorkshop(t), msk: msk, dept: id.New(), shop: id.New(), bay1: id.New(), bay2: id.New(), schedule: id.New(), work: id.New()}
	s.exec(`INSERT INTO cat_departments(id,code,name) VALUES($1,'D','Сервис')`, s.dept)
	s.exec(`INSERT INTO cat_workshops(id,code,name,owner_id) VALUES($1,'W','Слесарный цех',$2)`, s.shop, s.dept)
	s.exec(`INSERT INTO cat_service_bays(id,code,name,owner_id) VALUES($1,'B1','Пост 1',$3),($2,'B2','Пост 2',$3)`, s.bay1, s.bay2, s.shop)
	s.exec(`INSERT INTO cat_work_schedules(id,code,name,time_zone,cycle_days,anchor_date) VALUES($1,'S','Пятидневка','Europe/Moscow',7,'2026-01-05')`, s.schedule)
	for day := 1; day <= 5; day++ {
		s.exec(`INSERT INTO reg_schedule_shifts VALUES($1,$2,'1','09:00','18:00','13:00','14:00')`, s.schedule, fmt.Sprint(day))
	}
	s.exec(`INSERT INTO cat_items(id,code,name,kind,unit,hourly,time_norm) VALUES($1,'WN','Замена амортизатора','work','оп.',TRUE,20000)`, s.work)
	// A Tuesday at least a week ahead and one at least a week ago.
	now := time.Now().In(msk)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, msk)
	s.day = today.AddDate(0, 0, 7)
	for s.day.Weekday() != time.Tuesday {
		s.day = s.day.AddDate(0, 0, 1)
	}
	s.past = today.AddDate(0, 0, -7)
	for s.past.Weekday() != time.Tuesday {
		s.past = s.past.AddDate(0, 0, -1)
	}
	return s
}

func (s *serviceDay) at(day time.Time, hour, minute int) string {
	return time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, s.msk).UTC().Format(time.RFC3339)
}

func (s *serviceDay) date(day time.Time) string { return day.Format("2006-01-02") }

func (s *serviceDay) run(user func(string, string, string) (int, map[string]any), want int, command string, params fields) fields {
	s.t.Helper()
	body := send(s.t, user, want, "POST", _appointments+command+"/run", params)
	if want != 200 {
		return body
	}
	data, _ := body["result"].(fields)["data"].(fields)
	return data
}

func (s *serviceDay) view(user func(string, string, string) (int, map[string]any), day time.Time) fields {
	s.t.Helper()
	body := send(s.t, user, 200, "POST", _appointments+"day/preview", fields{"date": s.date(day), "timeZone": "Europe/Moscow"})
	return body["data"].(fields)
}

func (s *serviceDay) resource(want int, name, kind string, place fields) fields {
	s.t.Helper()
	s.seq++
	input := fields{"code": fmt.Sprintf("RES-%d", s.seq), "name": name, "kind": kind, "organizationId": s.organization, "scheduleId": s.schedule, "capacity": 1, "active": true}
	for k, v := range place {
		input[k] = v
	}
	return s.call(want, "POST", "/catalog/resources", input)
}

func sameInstant(t *testing.T, want, got any) {
	t.Helper()
	a, err := time.Parse(time.RFC3339, fmt.Sprint(want))
	require.NoError(t, err)
	b, err := time.Parse(time.RFC3339, fmt.Sprint(got))
	require.NoError(t, err)
	require.True(t, a.Equal(b), "want %s, got %s", a.UTC().Format(time.RFC3339), b.UTC().Format(time.RFC3339))
}

func visitOf(view fields, booking any) fields {
	for _, v := range view["visits"].([]any) {
		if v.(fields)["bookingId"] == booking {
			return v.(fields)
		}
	}
	return nil
}

func resourceOf(view fields, key string) fields {
	for _, r := range view["resources"].([]any) {
		if r.(fields)["resource"].(fields)["id"] == key {
			return r.(fields)
		}
	}
	return nil
}

func TestServiceAppointments(t *testing.T) {
	s := openServiceDay(t)
	accountant := s.as(registry.RoleAccountant, nil)
	storekeeper := s.as(trade.RoleStorekeeper, nil)

	// Without the planning of resources there is no record of visits.
	disabled := send(t, s.desk, 422, "POST", _appointments+"day/preview", fields{"date": s.date(s.day)})
	require.Equal(t, "OPTION_DISABLED", disabled["code"])
	s.option("resource_scheduling", true)

	// The place of a resource: one bay resource per bay, from the department down.
	place := fields{"departmentId": s.dept, "workshopId": s.shop, "serviceBayId": s.bay1}
	s.post1 = s.resource(201, "Подъёмник поста 1", "workplace", place)["id"].(string)
	require.Equal(t, s.bay1.String(), s.call(200, "GET", "/catalog/resources/"+s.post1, nil)["serviceBayId"])
	taken := s.resource(400, "Второй ресурс поста 1", "workplace", place)
	require.Contains(t, fmt.Sprint(taken["message"]), "Пост уже назначен ресурсу")
	s.resource(400, "Пост без цеха", "workplace", fields{"departmentId": s.dept, "serviceBayId": s.bay2})
	s.post2 = s.resource(201, "Подъёмник поста 2", "workplace", fields{"departmentId": s.dept, "workshopId": s.shop, "serviceBayId": s.bay2})["id"].(string)
	s.lift = s.resource(201, "Стенд сход-развала", "equipment", fields{"departmentId": s.dept, "workshopId": s.shop})["id"].(string)

	var phoned fields
	t.Run("a visit starts with the phone and the model", func(t *testing.T) {
		slot := fields{"resources": []fields{{"resourceId": s.post1}, {"resourceId": s.lift}}, "startsAt": s.at(s.day, 10, 0), "endsAt": s.at(s.day, 11, 0), "timeZone": "Europe/Moscow"}
		with := func(extra fields) fields {
			out := fields{}
			for k, v := range slot {
				out[k] = v
			}
			for k, v := range extra {
				out[k] = v
			}
			return out
		}
		s.run(s.desk, 400, "book", with(fields{"model": "Kia Rio"}))
		s.run(s.desk, 400, "book", with(fields{"phone": "+7 900 111-22-33"}))
		s.run(s.desk, 400, "book", fields{"phone": "+7 900 111-22-33", "model": "Kia Rio", "startsAt": s.at(s.day, 10, 0), "endsAt": s.at(s.day, 11, 0)})
		s.run(accountant, 403, "book", with(fields{"phone": "+7 900 111-22-33", "model": "Kia Rio"}))
		phoned = s.run(s.desk, 200, "book", with(fields{"phone": " +7 900 111-22-33 ", "model": "Kia Rio", "clientName": "Иван", "subject": "Стук в подвеске"}))
		require.Equal(t, "confirmed", phoned["status"])
		require.NotEmpty(t, phoned["number"])
		stored := s.call(200, "GET", _bookings+"/"+phoned["bookingId"].(string), nil)
		require.Equal(t, "+7 900 111-22-33", stored["phone"])
		require.Equal(t, "Kia Rio", stored["model"])
		require.Equal(t, true, stored["posted"])
	})

	t.Run("the service is not switched off with booked visits", func(t *testing.T) {
		status, body := s.admin("PUT", "/options/auto_service", `{"enabled":false}`)
		require.Equal(t, 422, status, body)
		require.Equal(t, "AUTO_ACTIVE_APPOINTMENTS", body["code"])
	})

	t.Run("busy bay and lunch are refused", func(t *testing.T) {
		busy := s.run(s.desk, 409, "book", fields{"resources": []fields{{"resourceId": s.post1}}, "startsAt": s.at(s.day, 10, 30), "endsAt": s.at(s.day, 11, 30), "phone": "8900", "model": "Lada"})
		require.Contains(t, fmt.Sprint(busy["message"]), "Подъёмник поста 1")
		s.run(s.desk, 422, "book", fields{"resources": []fields{{"resourceId": s.post2}}, "startsAt": s.at(s.day, 13, 0), "endsAt": s.at(s.day, 14, 0), "phone": "8900", "model": "Lada"})
	})

	t.Run("two masters book one slot at once", func(t *testing.T) {
		var wg sync.WaitGroup
		codes := make([]int, 2)
		for i := range codes {
			wg.Add(1)
			go func() {
				defer wg.Done()
				payload := fmt.Sprintf(`{"resources":[{"resourceId":%q}],"startsAt":%q,"endsAt":%q,"phone":"8900%d","model":"Lada"}`, s.post2, s.at(s.day, 15, 0), s.at(s.day, 16, 0), i)
				codes[i], _ = s.desk("POST", _appointments+"book/run", payload)
			}()
		}
		wg.Wait()
		require.ElementsMatch(t, []int{200, 409}, codes)
	})

	t.Run("the day shows bays, equipment, load and visits", func(t *testing.T) {
		view := s.view(s.desk, s.day)
		post := resourceOf(view, s.post1)
		require.NotNil(t, post)
		require.Equal(t, "Пост 1", post["serviceBay"])
		require.Equal(t, "Слесарный цех", post["workshop"])
		require.EqualValues(t, 480, post["workMinutes"])
		require.EqualValues(t, 60, post["busyMinutes"])
		require.NotNil(t, resourceOf(view, s.lift))
		visit := visitOf(view, phoned["bookingId"])
		require.NotNil(t, visit)
		require.Equal(t, "+7 900 111-22-33", visit["phone"])
		require.Equal(t, "Kia Rio", visit["model"])
		require.Equal(t, "Стук в подвеске", visit["subject"])
		require.Len(t, visit["lines"], 2)
		require.EqualValues(t, 60, visit["bookedMinutes"])
		require.Empty(t, visit["normSource"])

		require.Equal(t, "+7 900 111-22-33", visitOf(s.view(accountant, s.day), phoned["bookingId"])["phone"])
		send(t, storekeeper, 403, "POST", _appointments+"day/preview", fields{"date": s.date(s.day)})
		masked := s.as(registry.RoleManager, map[string]*security.FieldPolicy{"resource_booking:read": {AllowedFields: []string{"*", "-phone"}}})
		hidden := visitOf(s.view(masked, s.day), phoned["bookingId"])
		require.Empty(t, hidden["phone"])
		require.Equal(t, "Kia Rio", hidden["model"])
	})

	var estimate, fromEstimate fields
	t.Run("works refine the norm without changing the booking", func(t *testing.T) {
		estimate = s.request(201, "ЗР-ЗАПИСЬ", fields{"phone": "+7 900 555-00-11", "lines": []fields{{"reasonCode": 1, "itemId": s.work, "quantity": 1, "price": "1000"}}})
		draft := send(t, s.desk, 200, "POST", _appointments+"prefill/preview", fields{"repairRequestId": estimate["id"]})["data"].(fields)
		require.EqualValues(t, 120, draft["normMinutes"])
		require.Equal(t, "+7 900 555-00-11", draft["phone"])
		require.Equal(t, s.car.String(), draft["vehicleId"])
		fromEstimate = s.run(s.desk, 200, "book", fields{"repairRequestId": estimate["id"], "resources": []fields{{"resourceId": s.post2}}, "startsAt": s.at(s.day, 9, 0), "endsAt": s.at(s.day, 10, 0)})
		require.Equal(t, estimate["id"], fromEstimate["repairRequestId"])
		again := s.run(s.desk, 409, "book", fields{"repairRequestId": estimate["id"], "resources": []fields{{"resourceId": s.post1}}, "startsAt": s.at(s.day, 16, 0), "endsAt": s.at(s.day, 17, 0)})
		require.Contains(t, fmt.Sprint(again["message"]), "уже есть запись")
		require.Contains(t, fmt.Sprint(send(t, s.desk, 200, "POST", _appointments+"prefill/preview", fields{"repairRequestId": estimate["id"]})["data"]), fromEstimate["number"])

		visit := visitOf(s.view(s.desk, s.day), fromEstimate["bookingId"])
		require.Equal(t, "repair_request", visit["normSource"])
		require.EqualValues(t, 120, visit["normMinutes"])
		require.Equal(t, true, visit["normDiffers"])
		require.Equal(t, "Иван", visit["clientName"])

		// The master adds a second operation: the norm grows, the booking stays.
		s.change(200, requests+"/"+estimate["id"].(string), func(r fields) {
			r["lines"].([]any)[0].(fields)["quantity"] = 1.5
		})
		booking := s.call(200, "GET", _bookings+"/"+fromEstimate["bookingId"].(string), nil)
		sameInstant(t, s.at(s.day, 10, 0), booking["endsAt"])
		visit = visitOf(s.view(s.desk, s.day), fromEstimate["bookingId"])
		require.EqualValues(t, 180, visit["normMinutes"])
		require.EqualValues(t, 60, visit["bookedMinutes"])

		s.run(s.desk, 409, "fit_norm", fields{"bookingId": fromEstimate["bookingId"], "version": 999})
		fitted := s.run(s.desk, 200, "fit_norm", fields{"bookingId": fromEstimate["bookingId"], "version": visit["version"]})
		sameInstant(t, s.at(s.day, 12, 0), fitted["endsAt"])
		require.Equal(t, false, visitOf(s.view(s.desk, s.day), fromEstimate["bookingId"])["normDiffers"])
	})

	t.Run("a visit is moved, and a refused move keeps it", func(t *testing.T) {
		visit := visitOf(s.view(s.desk, s.day), phoned["bookingId"])
		bayLine := visit["lines"].([]any)[0].(fields)
		moved := s.run(s.desk, 200, "reschedule", fields{"bookingId": phoned["bookingId"], "version": visit["version"], "lineId": bayLine["lineId"],
			"targetResourceId": s.post2, "startsAt": s.at(s.day, 16, 0), "endsAt": s.at(s.day, 17, 0)})
		sameInstant(t, s.at(s.day, 16, 0), moved["startsAt"])
		visit = visitOf(s.view(s.desk, s.day), phoned["bookingId"])
		resources := []any{}
		for _, line := range visit["lines"].([]any) {
			sameInstant(t, s.at(s.day, 16, 0), line.(fields)["startsAt"])
			resources = append(resources, line.(fields)["resourceId"])
		}
		require.ElementsMatch(t, []any{s.post2, s.lift}, resources)
		// The estimate's visit holds bay 2 from 09:00 to 12:00.
		s.run(s.desk, 409, "reschedule", fields{"bookingId": phoned["bookingId"], "version": moved["version"], "startsAt": s.at(s.day, 11, 0), "endsAt": s.at(s.day, 12, 0)})
		s.run(s.desk, 409, "reschedule", fields{"bookingId": phoned["bookingId"], "version": 1, "startsAt": s.at(s.day, 17, 0), "endsAt": s.at(s.day, 17, 30)})
		kept := s.call(200, "GET", _bookings+"/"+phoned["bookingId"].(string), nil)
		require.Equal(t, moved["version"], kept["version"])
		sameInstant(t, s.at(s.day, 16, 0), kept["startsAt"])
	})

	t.Run("cancel needs a reason and closes the visit", func(t *testing.T) {
		visit := visitOf(s.view(s.desk, s.day), phoned["bookingId"])
		s.run(s.desk, 400, "cancel", fields{"bookingId": phoned["bookingId"], "version": visit["version"]})
		cancelled := s.run(s.desk, 200, "cancel", fields{"bookingId": phoned["bookingId"], "version": visit["version"], "reason": "Клиент передумал"})
		require.Equal(t, "cancelled", cancelled["status"])
		visit = visitOf(s.view(s.desk, s.day), phoned["bookingId"])
		require.Equal(t, "Клиент передумал", visit["cancelReason"])
		s.run(s.desk, 409, "reschedule", fields{"bookingId": phoned["bookingId"], "version": visit["version"], "startsAt": s.at(s.day, 17, 0), "endsAt": s.at(s.day, 17, 30)})
		// The bay is free again.
		post := resourceOf(s.view(s.desk, s.day), s.post2)
		require.EqualValues(t, 240, post["busyMinutes"]) // 09:00–12:00 and 15:00–16:00
	})

	t.Run("no-show only after the start", func(t *testing.T) {
		future := s.run(s.desk, 200, "book", fields{"resources": []fields{{"resourceId": s.post1}}, "startsAt": s.at(s.day, 14, 0), "endsAt": s.at(s.day, 15, 0), "phone": "8901", "model": "Lada"})
		s.run(s.desk, 400, "no_show", fields{"bookingId": future["bookingId"], "version": future["version"]})
		gone := s.run(s.desk, 200, "book", fields{"resources": []fields{{"resourceId": s.post1}}, "startsAt": s.at(s.past, 9, 0), "endsAt": s.at(s.past, 10, 0), "phone": "8902", "model": "Lada"})
		noShow := s.run(s.desk, 200, "no_show", fields{"bookingId": gone["bookingId"], "version": gone["version"]})
		require.Equal(t, "no_show", noShow["status"])
		s.run(s.desk, 409, "receive", fields{"bookingId": gone["bookingId"], "version": noShow["version"], "customerId": s.customer})
	})

	t.Run("reception opens the work order with the car and the bay", func(t *testing.T) {
		visit := s.run(s.desk, 200, "book", fields{"resources": []fields{{"resourceId": s.post1}, {"resourceId": s.lift}}, "startsAt": s.at(s.day, 16, 0), "endsAt": s.at(s.day, 17, 0), "vehicleId": s.car, "advisorId": s.advisor, "subject": "ТО"})
		stored := s.call(200, "GET", _bookings+"/"+visit["bookingId"].(string), nil)
		require.Equal(t, "Golf", stored["model"])
		s.run(s.desk, 400, "receive", fields{"bookingId": visit["bookingId"], "version": visit["version"]})
		received := s.run(s.desk, 200, "receive", fields{"bookingId": visit["bookingId"], "version": visit["version"], "customerId": s.customer})
		require.Equal(t, "in_progress", received["status"])
		order := s.call(200, "GET", workOrders+"/"+received["workOrderId"].(string), nil)
		require.Equal(t, s.car.String(), order["vehicleId"])
		require.Equal(t, s.bay1.String(), order["serviceBayId"])
		require.Equal(t, s.shop.String(), order["workshopId"])
		require.Equal(t, s.dept.String(), order["departmentId"])
		require.Equal(t, s.advisor.String(), order["advisorId"])
		require.Equal(t, s.customer.String(), order["customerId"])
		repeated := s.run(s.desk, 200, "receive", fields{"bookingId": visit["bookingId"], "version": received["version"]})
		require.Equal(t, received["workOrderId"], repeated["workOrderId"])
		require.Equal(t, received["workOrderId"], visitOf(s.view(s.desk, s.day), visit["bookingId"])["workOrderId"])

		// A visit booked from the work order is that order's only open visit.
		send(t, s.desk, 409, "POST", _appointments+"book/run", fields{"workOrderId": received["workOrderId"], "resources": []fields{{"resourceId": s.post2}}, "startsAt": s.at(s.day, 17, 0), "endsAt": s.at(s.day, 18, 0)})
	})

	t.Run("reception by the estimate goes through its work order", func(t *testing.T) {
		visit := visitOf(s.view(s.desk, s.day), fromEstimate["bookingId"])
		// Unagreed estimate cannot be received yet.
		s.run(s.desk, 400, "receive", fields{"bookingId": fromEstimate["bookingId"], "version": visit["version"], "customerId": s.customer, "vehicleId": s.car})
		// Agree the estimate line, then receive through the visit.
		s.change(200, requests+"/"+estimate["id"].(string), func(r fields) {
			r["lines"].([]any)[0].(fields)["decision"] = "agreed"
		})
		received := s.run(s.desk, 200, "receive", fields{"bookingId": fromEstimate["bookingId"], "version": visit["version"], "customerId": s.customer, "vehicleId": s.car})
		require.NotEmpty(t, received["workOrderId"])
		status := s.preview("repair_reception", "status", fields{"requestId": estimate["id"]})
		require.Equal(t, received["workOrderId"], status["orderId"])
	})

	t.Run("an estimate is opened from a visit booked without one", func(t *testing.T) {
		visit := s.run(s.desk, 200, "book", fields{"resources": []fields{{"resourceId": s.post2}}, "startsAt": s.at(s.day, 12, 0), "endsAt": s.at(s.day, 13, 0), "phone": "+7 900 777-00-00", "model": "Skoda Octavia", "clientName": "Пётр", "subject": "Не заводится"})
		opened := s.run(s.desk, 200, "estimate", fields{"bookingId": visit["bookingId"], "version": visit["version"]})
		require.NotEmpty(t, opened["repairRequestId"])
		r := s.call(200, "GET", requests+"/"+opened["repairRequestId"].(string), nil)
		require.Equal(t, "Пётр", r["clientName"])
		require.Equal(t, "+7 900 777-00-00", r["phone"])
		require.Equal(t, "Skoda Octavia", r["model"])
		require.Equal(t, "Не заводится", r["reasons"].([]any)[0].(fields)["complaint"])
		require.Equal(t, s.shop.String(), r["workshopId"])
		again := s.run(s.desk, 200, "estimate", fields{"bookingId": visit["bookingId"], "version": opened["version"]})
		require.Equal(t, opened["repairRequestId"], again["repairRequestId"])
		// The estimate of an open visit is not marked for deletion.
		send(t, s.desk, 409, "POST", requests+"/"+opened["repairRequestId"].(string)+"/deletion-mark", fields{"marked": true})
	})

	t.Run("a booking of the base stays a booking", func(t *testing.T) {
		plain := send(t, s.desk, 200, "POST", "/processings/"+trade.ResourceSchedule+"/commands/book/run", fields{"resources": []fields{{"resourceId": s.lift}}, "startsAt": s.at(s.day, 9, 0), "endsAt": s.at(s.day, 10, 0), "subject": "Калибровка стенда"})
		booking := plain["result"].(fields)["data"].(fields)["bookingId"]
		visit := visitOf(s.view(s.desk, s.day), booking)
		require.Equal(t, "Калибровка стенда", visit["subject"])
		require.Empty(t, visit["phone"])
	})

	t.Run("booking from a work order tracks its norm without changing the booking", func(t *testing.T) {
		order := s.call(201, "POST", workOrders, fields{
			"number": "ЗН-ЗАПИСЬ-1", "date": "2026-12-28T09:00:00Z",
			"organizationId": s.organization, "customerId": s.customer, "currencyId": s.currency,
			"vehicleId": s.car, "advisorId": s.advisor,
			"departmentId": s.dept, "workshopId": s.shop, "serviceBayId": s.bay1,
			"works": []fields{{"workCode": 1, "itemId": s.work, "quantity": 1, "price": "1000"}},
		})
		draft := send(t, s.desk, 200, "POST", _appointments+"prefill/preview", fields{"workOrderId": order["id"]})["data"].(fields)
		require.EqualValues(t, 120, draft["normMinutes"])
		require.Equal(t, s.car.String(), draft["vehicleId"])
		require.Equal(t, "+79008120123", draft["phone"])
		nextDay := s.day.AddDate(0, 0, 1)
		booked := s.run(s.desk, 200, "book", fields{
			"workOrderId": order["id"],
			"resources":   []fields{{"resourceId": s.post1}},
			"startsAt":    s.at(nextDay, 9, 0),
			"endsAt":      s.at(nextDay, 10, 0),
		})
		require.Equal(t, order["id"], booked["workOrderId"])

		// Adding more work updates the norm on the day view without silently altering the booking.
		s.change(200, workOrders+"/"+order["id"].(string), func(o fields) {
			o["works"].([]any)[0].(fields)["quantity"] = 2
		})
		visit := visitOf(s.view(s.desk, nextDay), booked["bookingId"])
		require.Equal(t, "work_order", visit["normSource"])
		require.EqualValues(t, 240, visit["normMinutes"])
		require.EqualValues(t, 60, visit["bookedMinutes"])
		require.Equal(t, true, visit["normDiffers"])
		sameInstant(t, s.at(nextDay, 10, 0), visit["endsAt"])

		fitted := s.run(s.desk, 200, "fit_norm", fields{"bookingId": booked["bookingId"], "version": visit["version"]})
		sameInstant(t, s.at(nextDay, 13, 0), fitted["endsAt"])
		require.Equal(t, false, visitOf(s.view(s.desk, nextDay), booked["bookingId"])["normDiffers"])
	})

	t.Run("unbooked express work orders appear in day view and load monitor card", func(t *testing.T) {
		var inProgressState string
		require.NoError(t, s.db.Pool.QueryRow(s.db.AdminContext(), `SELECT id::text FROM cat_work_order_states WHERE status='in_progress' ORDER BY code LIMIT 1`).Scan(&inProgressState))
		expressOrder := s.call(201, "POST", workOrders, fields{
			"number": "ЗН-ЭКСПРЕСС-1", "date": s.at(s.day, 10, 30),
			"organizationId": s.organization, "customerId": s.customer, "currencyId": s.currency,
			"stateId": inProgressState,
			"vehicleId": s.car, "advisorId": s.advisor,
			"departmentId": s.dept, "workshopId": s.shop, "serviceBayId": s.bay1,
			"works": []fields{{"workCode": 1, "itemId": s.work, "quantity": 1, "price": "1000"}},
		})
		expressID := expressOrder["id"].(string)
		s.call(200, "POST", workOrders+"/"+expressID+"/post", nil)

		view := s.view(s.desk, s.day)
		rawExpress, ok := view["expressOrders"].([]any)
		require.True(t, ok, "day view must include expressOrders")
		var found fields
		for _, item := range rawExpress {
			row := item.(fields)
			if row["workOrderId"] == expressID {
				found = row
			}
		}
		require.NotNil(t, found, "unbooked in_progress work order must appear in expressOrders")
		require.Equal(t, "ЗН-ЭКСПРЕСС-1", found["number"])
		require.EqualValues(t, 120, found["normMinutes"])
		require.Equal(t, s.shop.String(), found["workshopId"])

		// Monitor command loads card directly by workOrderId without bookingId.
		card := send(t, s.desk, 200, "POST", _appointments+"monitor/preview", fields{
			"workOrderId": expressID,
			"version":     found["version"],
		})["data"].(fields)
		require.Equal(t, "in_progress", card["status"])
		require.NotNil(t, card["works"])

		// Filtering by another department hides the express order.
		otherView := send(t, s.desk, 200, "POST", _appointments+"day/preview", fields{
			"date":         s.day.Format(time.DateOnly),
			"timeZone":     "Europe/Moscow",
			"departmentId": id.New().String(),
		})["data"].(fields)
		require.Empty(t, otherView["expressOrders"])
	})

	t.Run("option disables once all visits and orders are closed and preserves history on re-enable", func(t *testing.T) {
		for _, day := range []time.Time{s.day, s.day.AddDate(0, 0, 1)} {
			for _, raw := range s.view(s.desk, day)["visits"].([]any) {
				v := raw.(fields)
				st := fmt.Sprint(v["status"])
				hasServiceData := (v["phone"] != nil && v["phone"] != "") || v["vehicleId"] != nil || v["repairRequestId"] != nil || v["advisorId"] != nil
				if (st == "confirmed" || st == "in_progress") && hasServiceData {
					s.run(s.desk, 200, "cancel", fields{"bookingId": v["bookingId"], "version": v["version"], "reason": "Завершение смены"})
				}
			}
		}
		s.exec(`UPDATE doc_work_orders SET status='cancelled' WHERE status NOT IN ('closed','cancelled')`)
		s.option("auto_service", false)
		s.option("auto_service", true)
		view := s.view(s.desk, s.day)
		require.NotNil(t, visitOf(view, phoned["bookingId"]))
	})
}
