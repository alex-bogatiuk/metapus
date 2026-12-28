//go:build integration

package content_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/qualification"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/resource_booking"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/scheduling"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	v1 "github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	pgnumerator "github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/numerator"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

const _schedOptionPath = "/options/" + qualification.Option

type schedulingFixture struct {
	*stockFixture
	router *gin.Engine
	org2   id.ID
}

func newSchedulingFixture(t *testing.T) *schedulingFixture {
	t.Helper()
	f := &schedulingFixture{stockFixture: newStockFixture(t)}
	f.org2 = id.New()
	f.exec(t, `INSERT INTO cat_organizations (id, code, name) VALUES ($1, 'ORG-2', 'Филиал 2')`, f.org2)

	gin.SetMode(gin.TestMode)
	deps, reads := f.documentDeps(t)
	deps.Numerator = pgnumerator.New()
	deps.EventWriter = postgres.NewEventLogRepo()
	for _, register := range f.reg.AccumulationRegisters() {
		register.BindNames(deps.MovementRefResolver)
	}
	f.router = gin.New()
	f.router.Use(sdktest.ErrorHandler(), func(c *gin.Context) {
		ctx, err := f.reg.FieldOptions().Bind(c.Request.Context())
		if err != nil {
			_ = c.Error(err)
			c.Abort()
			return
		}
		ctx = sdktest.WithReadService(ctx, reads)
		c.Request = c.Request.WithContext(ctx)
		permissions := appctx.GetUser(ctx).Permissions
		set := make(map[string]struct{}, len(permissions))
		for _, permission := range permissions {
			set[permission] = struct{}{}
		}
		c.Set("permissions_set", set)
		c.Next()
	}, sdktest.ErrorHandler())
	meta := sdktest.BuildReadRegistry(f.reg)
	sdktest.EntityRoutes(f.router.Group("/all"), f.reg, meta, deps.PolicyEngine)
	sdktest.RegisterProcessingRoutes(f.router.Group(""), f.reg, nil, nil)
	for _, route := range sdktest.NewRouter(f.reg).Routes() {
		path := strings.TrimPrefix(route.Path, "/api/v1")
		if strings.HasPrefix(path, "/options") || (strings.HasPrefix(path, "/registers/") && strings.Contains(path, "/records")) {
			f.router.Handle(route.Method, path, route.HandlerFunc)
		}
	}
	// Build documents last so AutoDocument.writer carries the real PostgreSQL numerator and posting engine.
	for _, document := range f.reg.Documents() {
		sdktest.RegisterDocumentRoutes(f.router.Group("/document/"+document.RoutePrefix()), document.Build(deps),
			document.Permission(), document.(v1.DocumentCapabilitiesProvider).DocumentCapabilities())
	}
	return f
}

func (f *schedulingFixture) setOption(t *testing.T, enabled bool, want int) map[string]any {
	t.Helper()
	st, out := callRaw(t, f.router, f.ctx, http.MethodPut, _schedOptionPath, map[string]any{"enabled": enabled})
	require.Equal(t, want, st, out)
	return out
}

func (f *schedulingFixture) preview(t *testing.T, ctx context.Context, body map[string]any, want int) map[string]any {
	t.Helper()
	return callDocument(t, f.router, ctx, http.MethodPost, "/processings/"+content.ResourceSchedule+"/commands/availability/preview", body, want)
}

func (f *schedulingFixture) book(t *testing.T, ctx context.Context, body map[string]any, want int) map[string]any {
	t.Helper()
	st, out := callRaw(t, f.router, ctx, http.MethodPost, "/processings/"+content.ResourceSchedule+"/commands/book/run", body)
	require.Equal(t, want, st, out)
	return out
}

func (f *schedulingFixture) reschedule(t *testing.T, ctx context.Context, body map[string]any, want int) map[string]any {
	t.Helper()
	st, out := callRaw(t, f.router, ctx, http.MethodPost, "/processings/"+content.ResourceSchedule+"/commands/reschedule/run", body)
	require.Equal(t, want, st, out)
	return out
}

func (f *schedulingFixture) addRegisterRecord(t *testing.T, ctx context.Context, key string, record map[string]any, want int) map[string]any {
	t.Helper()
	return callDocument(t, f.router, ctx, http.MethodPost, "/registers/"+key+"/records/changes", map[string]any{"record": record}, want)
}

func msk(year int, month time.Month, day, hour, minute int) string {
	loc, err := time.LoadLocation("Europe/Moscow")
	if err != nil {
		panic(err)
	}
	return time.Date(year, month, day, hour, minute, 0, 0, loc).UTC().Format(time.RFC3339)
}

type schedSetup struct {
	qualDiag   string
	qualAlign  string
	scheduleID string
	res1       string
	res2       string
	resCap2    string
}

func (f *schedulingFixture) setupStandardSchedule(t *testing.T) schedSetup {
	t.Helper()
	f.setOption(t, true, http.StatusOK)

	q1 := callDocument(t, f.router, f.ctx, http.MethodPost, "/all/catalog/qualifications", map[string]any{
		"code": "QLF-1", "name": "Диагностика", "description": "Компьютерная диагностика",
	}, http.StatusCreated)
	q2 := callDocument(t, f.router, f.ctx, http.MethodPost, "/all/catalog/qualifications", map[string]any{
		"code": "QLF-2", "name": "Сход-развал",
	}, http.StatusCreated)

	// 4-day cycle (2 working / 2 off) anchored on Monday 2026-06-01 in Europe/Moscow.
	sc := callDocument(t, f.router, f.ctx, http.MethodPost, "/all/catalog/work-schedules", map[string]any{
		"code": "SCH-1", "name": "Смена 2/2 МСК", "timeZone": "Europe/Moscow", "cycleDays": 4, "anchorDate": "2026-06-01",
	}, http.StatusCreated)
	schedID := sc["id"].(string)

	for _, dayNo := range []string{"1", "2"} {
		f.addRegisterRecord(t, f.ctx, "schedule_shifts", map[string]any{
			"scheduleId": schedID, "dayOfCycle": dayNo, "shiftNo": "1",
			"startTime": "09:00", "endTime": "18:00", "breakStart": "13:00", "breakEnd": "14:00",
		}, http.StatusNoContent)
	}

	r1 := callDocument(t, f.router, f.ctx, http.MethodPost, "/all/catalog/resources", map[string]any{
		"code": "RES-1", "name": "Мастер Иванов", "organizationId": f.organization.String(), "kind": "employee",
		"scheduleId": schedID, "capacity": 1, "active": true, "color": "blue",
	}, http.StatusCreated)
	r2 := callDocument(t, f.router, f.ctx, http.MethodPost, "/all/catalog/resources", map[string]any{
		"code": "RES-2", "name": "Подъёмник №1", "organizationId": f.organization.String(), "kind": "workplace",
		"scheduleId": schedID, "capacity": 1, "active": true, "color": "emerald",
	}, http.StatusCreated)
	rCap2 := callDocument(t, f.router, f.ctx, http.MethodPost, "/all/catalog/resources", map[string]any{
		"code": "RES-CAP2", "name": "Зона приёмки (2 слота)", "organizationId": f.organization.String(), "kind": "workplace",
		"scheduleId": schedID, "capacity": 2, "active": true, "color": "amber",
	}, http.StatusCreated)

	s := schedSetup{
		qualDiag:   q1["id"].(string),
		qualAlign:  q2["id"].(string),
		scheduleID: schedID,
		res1:       r1["id"].(string),
		res2:       r2["id"].(string),
		resCap2:    rCap2["id"].(string),
	}

	// Grant qualDiag to res1 (valid until 2026-06-02) and res2 (indefinite).
	f.addRegisterRecord(t, f.ctx, "resource_qualifications", map[string]any{
		"resourceId": s.res1, "qualificationId": s.qualDiag, "level": "4", "priority": "1", "validUntil": "2026-06-02",
	}, http.StatusNoContent)
	f.addRegisterRecord(t, f.ctx, "resource_qualifications", map[string]any{
		"resourceId": s.res2, "qualificationId": s.qualDiag, "level": "3", "priority": "2", "validUntil": "",
	}, http.StatusNoContent)
	return s
}

func TestResourceSchedulingOptionLifecycle(t *testing.T) {
	f := newSchedulingFixture(t)

	// Option is disabled by default: availability and catalog writes are rejected.
	out := f.preview(t, f.ctx, map[string]any{}, http.StatusUnprocessableEntity)
	require.Equal(t, "OPTION_DISABLED", out["code"])
	catOut := callDocument(t, f.router, f.ctx, http.MethodPost, "/all/catalog/qualifications", map[string]any{"name": "Тест"}, http.StatusUnprocessableEntity)
	require.Equal(t, "OPTION_DISABLED", catOut["code"])

	// Enable option, configure resources and create an active booking.
	s := f.setupStandardSchedule(t)
	booked := f.book(t, f.ctx, map[string]any{
		"resources": []map[string]any{{"resourceId": s.res1}},
		"startsAt":  msk(2026, 6, 1, 10, 0),
		"endsAt":    msk(2026, 6, 1, 11, 0),
		"subject":   "Диагностика двигателя",
	}, http.StatusOK)
	data := booked["result"].(map[string]any)["data"].(map[string]any)
	bookingID := data["bookingId"].(string)
	bookingNo := data["number"].(string)
	require.True(t, data["posted"].(bool))

	// Disabling option while an active booking exists must be blocked with the booking number.
	refused := f.setOption(t, false, http.StatusUnprocessableEntity)
	require.Equal(t, scheduling.CodeActiveBookings, refused["code"])
	require.Contains(t, refused["message"].(string), bookingNo)

	// Complete the booking via UpdateAndRepost -> disabling succeeds -> re-enabling preserves all data.
	doc := callDocument(t, f.router, f.ctx, http.MethodGet, "/document/resource-booking/"+bookingID, nil, http.StatusOK)
	callDocument(t, f.router, f.ctx, http.MethodPut, "/document/resource-booking/"+bookingID+"/repost", map[string]any{
		"number":         bookingNo,
		"version":        doc["version"],
		"date":           doc["date"],
		"organizationId": doc["organizationId"],
		"status":         string(resource_booking.StatusCompleted),
		"subject":        doc["subject"],
		"allocations": []map[string]any{
			{"resourceId": s.res1, "startsAt": msk(2026, 6, 1, 10, 0), "endsAt": msk(2026, 6, 1, 11, 0), "units": 1},
		},
	}, http.StatusOK)

	f.setOption(t, false, http.StatusOK)
	out = f.preview(t, f.ctx, map[string]any{}, http.StatusUnprocessableEntity)
	require.Equal(t, "OPTION_DISABLED", out["code"])

	f.setOption(t, true, http.StatusOK)
	after := callDocument(t, f.router, f.ctx, http.MethodGet, "/document/resource-booking/"+bookingID, nil, http.StatusOK)
	require.Equal(t, bookingNo, after["number"])
	require.Equal(t, string(resource_booking.StatusCompleted), after["status"])
}

func TestResourceSchedulingShiftsExceptionsQualificationsAndTimeZones(t *testing.T) {
	f := newSchedulingFixture(t)
	s := f.setupStandardSchedule(t)

	// 1. Booking during lunch break (13:00-14:00 MSK) is rejected.
	errLunch := f.book(t, f.ctx, map[string]any{
		"resources": []map[string]any{{"resourceId": s.res1}},
		"startsAt":  msk(2026, 6, 1, 13, 0),
		"endsAt":    msk(2026, 6, 1, 14, 0),
	}, http.StatusUnprocessableEntity)
	require.Equal(t, scheduling.CodeOutsideSchedule, errLunch["code"])

	// 2. Booking on cycle day 3 (2026-06-03, day off in 2/2) is rejected.
	errDayOff := f.book(t, f.ctx, map[string]any{
		"resources": []map[string]any{{"resourceId": s.res1}},
		"startsAt":  msk(2026, 6, 3, 10, 0),
		"endsAt":    msk(2026, 6, 3, 11, 0),
	}, http.StatusUnprocessableEntity)
	require.Equal(t, scheduling.CodeOutsideSchedule, errDayOff["code"])

	// 3. Schedule exception: 2026-06-02 is day_off for schedule, EXCEPT res1 has a personal working override 10:00-14:00!
	f.addRegisterRecord(t, f.ctx, "schedule_exceptions", map[string]any{
		"workDate": "2026-06-02", "scheduleId": s.scheduleID, "resourceId": id.Nil().String(),
		"kind": "day_off", "startTime": "", "endTime": "", "breakStart": "", "breakEnd": "", "reason": "Праздник",
	}, http.StatusNoContent)
	f.addRegisterRecord(t, f.ctx, "schedule_exceptions", map[string]any{
		"workDate": "2026-06-02", "scheduleId": id.Nil().String(), "resourceId": s.res1,
		"kind": "working", "startTime": "10:00", "endTime": "14:00", "breakStart": "", "breakEnd": "", "reason": "Дежурство",
	}, http.StatusNoContent)
	// Extra break on 2026-06-01 for res1: 15:00-16:00.
	f.addRegisterRecord(t, f.ctx, "schedule_exceptions", map[string]any{
		"workDate": "2026-06-01", "scheduleId": id.Nil().String(), "resourceId": s.res1,
		"kind": "extra_break", "startTime": "15:00", "endTime": "16:00", "breakStart": "", "breakEnd": "", "reason": "ТО стенда",
	}, http.StatusNoContent)

	// res2 is off on 2026-06-02 (schedule day_off), while res1 can be booked 10:00-11:00 with qualDiag (validUntil 2026-06-02).
	errRes2Off := f.book(t, f.ctx, map[string]any{
		"resources": []map[string]any{{"resourceId": s.res2}},
		"startsAt":  msk(2026, 6, 2, 10, 0),
		"endsAt":    msk(2026, 6, 2, 11, 0),
	}, http.StatusUnprocessableEntity)
	require.Equal(t, scheduling.CodeOutsideSchedule, errRes2Off["code"])

	f.book(t, f.ctx, map[string]any{
		"resources":       []map[string]any{{"resourceId": s.res1}},
		"startsAt":        msk(2026, 6, 2, 10, 0),
		"endsAt":          msk(2026, 6, 2, 11, 0),
		"qualificationId": s.qualDiag,
		"subject":         "Дежурная диагностика",
	}, http.StatusOK)

	// Extra break on 2026-06-01 blocks 15:00-16:00 for res1.
	errBreak := f.book(t, f.ctx, map[string]any{
		"resources": []map[string]any{{"resourceId": s.res1}},
		"startsAt":  msk(2026, 6, 1, 15, 0),
		"endsAt":    msk(2026, 6, 1, 16, 0),
	}, http.StatusUnprocessableEntity)
	require.Equal(t, scheduling.CodeOutsideSchedule, errBreak["code"])

	// 4. Qualification check: res1 lacks qualAlign, and qualDiag expires after 2026-06-02 (2026-06-05 is cycle day 1).
	errNoQual := f.book(t, f.ctx, map[string]any{
		"resources":       []map[string]any{{"resourceId": s.res1}},
		"startsAt":        msk(2026, 6, 1, 10, 0),
		"endsAt":          msk(2026, 6, 1, 11, 0),
		"qualificationId": s.qualAlign,
	}, http.StatusUnprocessableEntity)
	require.Equal(t, scheduling.CodeQualification, errNoQual["code"])

	errExpiredQual := f.book(t, f.ctx, map[string]any{
		"resources":       []map[string]any{{"resourceId": s.res1}},
		"startsAt":        msk(2026, 6, 5, 10, 0),
		"endsAt":          msk(2026, 6, 5, 11, 0),
		"qualificationId": s.qualDiag,
	}, http.StatusUnprocessableEntity)
	require.Equal(t, scheduling.CodeQualification, errExpiredQual["code"])

	// 5. Simultaneous multi-resource booking (res1 + res2) on 2026-06-01 10:00-12:00 MSK.
	multi := f.book(t, f.ctx, map[string]any{
		"resources":       []map[string]any{{"resourceId": s.res1}, {"resourceId": s.res2}},
		"startsAt":        msk(2026, 6, 1, 10, 0),
		"endsAt":          msk(2026, 6, 1, 12, 0),
		"qualificationId": s.qualDiag,
		"subject":         "Комплексная диагностика",
	}, http.StatusOK)
	multiData := multi["result"].(map[string]any)["data"].(map[string]any)
	require.Len(t, multiData["allocations"].([]any), 2)

	// 6. Availability preview computes commonFreeWindows for res1 + res2 (should exclude 10-12, 13-14 lunch, and 15-16 extra break).
	avail := f.preview(t, f.ctx, map[string]any{
		"from":               msk(2026, 6, 1, 0, 0),
		"to":                 msk(2026, 6, 2, 0, 0),
		"timeZone":           "Europe/Moscow",
		"resources":          []map[string]any{{"resourceId": s.res1}, {"resourceId": s.res2}},
		"minDurationMinutes": 60,
	}, http.StatusOK)["data"].(map[string]any)
	common := avail["commonFreeWindows"].([]any)
	// Expected common free windows >= 60m on 2026-06-01: [09:00-10:00], [12:00-13:00], [14:00-15:00], [16:00-18:00].
	require.Len(t, common, 4)
	require.Equal(t, msk(2026, 6, 1, 9, 0), common[0].(map[string]any)["startsAt"])
	require.Equal(t, msk(2026, 6, 1, 10, 0), common[0].(map[string]any)["endsAt"])
	require.Equal(t, msk(2026, 6, 1, 16, 0), common[3].(map[string]any)["startsAt"])
	require.Equal(t, msk(2026, 6, 1, 18, 0), common[3].(map[string]any)["endsAt"])

	// 7. Time zone DST test: Berlin schedule on 2026-03-29 (spring forward UTC+1 -> UTC+2).
	berlinSched := callDocument(t, f.router, f.ctx, http.MethodPost, "/all/catalog/work-schedules", map[string]any{
		"code": "SCH-BER", "name": "Берлин 7/7", "timeZone": "Europe/Berlin", "cycleDays": 1, "anchorDate": "2026-03-01",
	}, http.StatusCreated)["id"].(string)
	f.addRegisterRecord(t, f.ctx, "schedule_shifts", map[string]any{
		"scheduleId": berlinSched, "dayOfCycle": "1", "shiftNo": "1",
		"startTime": "09:00", "endTime": "12:00", "breakStart": "", "breakEnd": "",
	}, http.StatusNoContent)
	berlinRes := callDocument(t, f.router, f.ctx, http.MethodPost, "/all/catalog/resources", map[string]any{
		"code": "RES-BER", "name": "Пост Берлин", "organizationId": f.organization.String(), "kind": "workplace",
		"scheduleId": berlinSched, "capacity": 1, "active": true,
	}, http.StatusCreated)["id"].(string)
	// 2026-03-29 09:00-10:00 Europe/Berlin is 07:00-08:00 UTC (CEST, UTC+2).
	f.book(t, f.ctx, map[string]any{
		"resources": []map[string]any{{"resourceId": berlinRes}},
		"startsAt":  "2026-03-29T07:00:00Z",
		"endsAt":    "2026-03-29T08:00:00Z",
		"timeZone":  "Europe/Berlin",
	}, http.StatusOK)
}

// TestResourceSchedulingConcurrentBookings verifies acceptance criterion #1:
// when two parallel bookings target the same interval (single resource or
// multi-resource in opposite lock order), strictly one succeeds and the other
// fails with 409 Conflict without deadlocks.
func TestResourceSchedulingConcurrentBookings(t *testing.T) {
	f := newSchedulingFixture(t)
	s := f.setupStandardSchedule(t)

	type outcome struct {
		status int
		body   map[string]any
	}
	runParallel := func(payloads []map[string]any) []outcome {
		results := make([]outcome, len(payloads))
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i, payload := range payloads {
			wg.Add(1)
			go func(idx int, body map[string]any) {
				defer wg.Done()
				<-start
				st, out := callRaw(t, f.router, f.ctx, http.MethodPost, "/processings/"+content.ResourceSchedule+"/commands/book/run", body)
				results[idx] = outcome{status: st, body: out}
			}(i, payload)
		}
		close(start)
		wg.Wait()
		return results
	}

	// Case A: two parallel bookings for the exact same single resource & interval.
	resA := runParallel([]map[string]any{
		{"resources": []map[string]any{{"resourceId": s.res1}}, "startsAt": msk(2026, 6, 1, 10, 0), "endsAt": msk(2026, 6, 1, 11, 0), "subject": "Клиент A"},
		{"resources": []map[string]any{{"resourceId": s.res1}}, "startsAt": msk(2026, 6, 1, 10, 0), "endsAt": msk(2026, 6, 1, 11, 0), "subject": "Клиент B"},
	})
	okA, conflictA := 0, 0
	for _, r := range resA {
		switch r.status {
		case http.StatusOK:
			okA++
		case http.StatusConflict:
			conflictA++
		default:
			t.Fatalf("unexpected status %d: %v", r.status, r.body)
		}
	}
	require.Equal(t, 1, okA, "strictly one parallel booking must succeed")
	require.Equal(t, 1, conflictA, "the second parallel booking must receive 409 Conflict")

	// Case B: two parallel multi-resource bookings in opposite resource order (R1, R2) vs (R2, R1).
	resB := runParallel([]map[string]any{
		{"resources": []map[string]any{{"resourceId": s.res1}, {"resourceId": s.res2}}, "startsAt": msk(2026, 6, 1, 11, 0), "endsAt": msk(2026, 6, 1, 12, 0), "subject": "Пара 1"},
		{"resources": []map[string]any{{"resourceId": s.res2}, {"resourceId": s.res1}}, "startsAt": msk(2026, 6, 1, 11, 0), "endsAt": msk(2026, 6, 1, 12, 0), "subject": "Пара 2"},
	})
	okB, conflictB := 0, 0
	for _, r := range resB {
		switch r.status {
		case http.StatusOK:
			okB++
		case http.StatusConflict:
			conflictB++
		default:
			t.Fatalf("unexpected status %d: %v", r.status, r.body)
		}
	}
	require.Equal(t, 1, okB, "strictly one multi-resource parallel booking must succeed")
	require.Equal(t, 1, conflictB, "opposite-order multi-resource booking must get 409 without deadlock")

	// Case C: capacity = 2 -> 3 parallel requests: 2 succeed, 1 gets 409 Conflict.
	resC := runParallel([]map[string]any{
		{"resources": []map[string]any{{"resourceId": s.resCap2}}, "startsAt": msk(2026, 6, 1, 14, 0), "endsAt": msk(2026, 6, 1, 15, 0), "subject": "Слот 1"},
		{"resources": []map[string]any{{"resourceId": s.resCap2}}, "startsAt": msk(2026, 6, 1, 14, 0), "endsAt": msk(2026, 6, 1, 15, 0), "subject": "Слот 2"},
		{"resources": []map[string]any{{"resourceId": s.resCap2}}, "startsAt": msk(2026, 6, 1, 14, 0), "endsAt": msk(2026, 6, 1, 15, 0), "subject": "Слот 3"},
	})
	okC, conflictC := 0, 0
	for _, r := range resC {
		switch r.status {
		case http.StatusOK:
			okC++
		case http.StatusConflict:
			conflictC++
		default:
			t.Fatalf("unexpected status %d: %v", r.status, r.body)
		}
	}
	require.Equal(t, 2, okC)
	require.Equal(t, 1, conflictC)
}

// TestResourceSchedulingRescheduleConflictPreservesOriginal verifies acceptance
// criterion #2: a reschedule attempt that hits a conflict (or shift violation
// or stale version) rolls back atomically and keeps the original booking intact.
func TestResourceSchedulingRescheduleConflictPreservesOriginal(t *testing.T) {
	f := newSchedulingFixture(t)
	s := f.setupStandardSchedule(t)

	// Create booking B1 on [09:00, 10:00) for res1 + res2.
	b1 := f.book(t, f.ctx, map[string]any{
		"resources": []map[string]any{{"resourceId": s.res1}, {"resourceId": s.res2}},
		"startsAt":  msk(2026, 6, 1, 9, 0),
		"endsAt":    msk(2026, 6, 1, 10, 0),
		"subject":   "Бронь 1",
	}, http.StatusOK)["result"].(map[string]any)["data"].(map[string]any)
	b1ID := b1["bookingId"].(string)
	b1Version := int(b1["version"].(float64))

	// Create booking B2 on [10:00, 11:00) for res1.
	f.book(t, f.ctx, map[string]any{
		"resources": []map[string]any{{"resourceId": s.res1}},
		"startsAt":  msk(2026, 6, 1, 10, 0),
		"endsAt":    msk(2026, 6, 1, 11, 0),
		"subject":   "Бронь 2",
	}, http.StatusOK)

	// 1. Conflicting reschedule via processing command -> 409 Conflict.
	f.reschedule(t, f.ctx, map[string]any{
		"bookingId": b1ID,
		"version":   b1Version,
		"startsAt":  msk(2026, 6, 1, 10, 0),
		"endsAt":    msk(2026, 6, 1, 11, 0),
	}, http.StatusConflict)

	requireSameInstant := func(wantRFC3339 string, got any) {
		t.Helper()
		wt, err := time.Parse(time.RFC3339, wantRFC3339)
		require.NoError(t, err)
		gt, err := time.Parse(time.RFC3339, got.(string))
		require.NoError(t, err)
		require.True(t, wt.Equal(gt), "expected instant %s, got %s", wantRFC3339, got)
	}

	// Original booking B1 must be 100% preserved!
	checkIntact := func() map[string]any {
		doc := callDocument(t, f.router, f.ctx, http.MethodGet, "/document/resource-booking/"+b1ID, nil, http.StatusOK)
		require.Equal(t, float64(b1Version), doc["version"])
		require.Equal(t, true, doc["posted"])
		require.Equal(t, string(resource_booking.StatusConfirmed), doc["status"])
		requireSameInstant(msk(2026, 6, 1, 9, 0), doc["startsAt"])
		requireSameInstant(msk(2026, 6, 1, 10, 0), doc["endsAt"])
		allocs := doc["allocations"].([]any)
		require.Len(t, allocs, 2)
		requireSameInstant(msk(2026, 6, 1, 9, 0), allocs[0].(map[string]any)["startsAt"])
		requireSameInstant(msk(2026, 6, 1, 10, 0), allocs[0].(map[string]any)["endsAt"])
		return doc
	}
	origDoc := checkIntact()

	// 2. Conflicting update via direct PUT /document/resource-booking/:id/repost -> 409 Conflict, B1 intact.
	badDoc := map[string]any{
		"version":        origDoc["version"],
		"date":           origDoc["date"],
		"organizationId": origDoc["organizationId"],
		"status":         origDoc["status"],
		"subject":        origDoc["subject"],
		"allocations": []map[string]any{
			{"resourceId": s.res1, "startsAt": msk(2026, 6, 1, 10, 0), "endsAt": msk(2026, 6, 1, 11, 0), "units": 1},
			{"resourceId": s.res2, "startsAt": msk(2026, 6, 1, 10, 0), "endsAt": msk(2026, 6, 1, 11, 0), "units": 1},
		},
	}
	callDocument(t, f.router, f.ctx, http.MethodPut, "/document/resource-booking/"+b1ID+"/repost", badDoc, http.StatusConflict)
	checkIntact()

	// 3. Reschedule into lunch break -> 422, B1 intact.
	f.reschedule(t, f.ctx, map[string]any{
		"bookingId": b1ID,
		"version":   b1Version,
		"startsAt":  msk(2026, 6, 1, 13, 0),
		"endsAt":    msk(2026, 6, 1, 14, 0),
	}, http.StatusUnprocessableEntity)
	checkIntact()

	// 4. Stale version -> 409 Conflict, B1 intact.
	f.reschedule(t, f.ctx, map[string]any{
		"bookingId": b1ID,
		"version":   b1Version + 99,
		"startsAt":  msk(2026, 6, 1, 11, 0),
		"endsAt":    msk(2026, 6, 1, 12, 0),
	}, http.StatusConflict)
	checkIntact()

	// 5. Valid reschedule to free slot [11:00, 12:00) -> 200 OK; old slot [09:00, 10:00) becomes free.
	moved := f.reschedule(t, f.ctx, map[string]any{
		"bookingId": b1ID,
		"version":   b1Version,
		"startsAt":  msk(2026, 6, 1, 11, 0),
		"endsAt":    msk(2026, 6, 1, 12, 0),
	}, http.StatusOK)["result"].(map[string]any)["data"].(map[string]any)
	require.Equal(t, msk(2026, 6, 1, 11, 0), moved["startsAt"])
	require.Equal(t, msk(2026, 6, 1, 12, 0), moved["endsAt"])
	require.Greater(t, int(moved["version"].(float64)), b1Version)

	// The old [09:00, 10:00) slot is now free and can be booked!
	f.book(t, f.ctx, map[string]any{
		"resources": []map[string]any{{"resourceId": s.res1}},
		"startsAt":  msk(2026, 6, 1, 9, 0),
		"endsAt":    msk(2026, 6, 1, 10, 0),
		"subject":   "Новая бронь на освободившийся слот",
	}, http.StatusOK)

	// 6. Unposting a booking frees its slot, and reposting after someone takes it fails with 409 Conflict.
	callDocument(t, f.router, f.ctx, http.MethodPost, "/document/resource-booking/"+b1ID+"/unpost", nil, http.StatusOK)
	f.book(t, f.ctx, map[string]any{
		"resources": []map[string]any{{"resourceId": s.res1}},
		"startsAt":  msk(2026, 6, 1, 11, 0),
		"endsAt":    msk(2026, 6, 1, 12, 0),
		"subject":   "Заняли после отмены проведения",
	}, http.StatusOK)
	callDocument(t, f.router, f.ctx, http.MethodPost, "/document/resource-booking/"+b1ID+"/post", nil, http.StatusConflict)
}

func TestResourceSchedulingRBACRLSandFLS(t *testing.T) {
	f := newSchedulingFixture(t)
	s := f.setupStandardSchedule(t)

	// Create a resource in org2.
	resOrg2 := callDocument(t, f.router, f.ctx, http.MethodPost, "/all/catalog/resources", map[string]any{
		"code": "RES-ORG2", "name": "Пост Филиал 2", "organizationId": f.org2.String(), "kind": "workplace",
		"scheduleId": s.scheduleID, "capacity": 1, "active": true,
	}, http.StatusCreated)["id"].(string)

	manager := f.roleUser(t, registry.RoleManager)
	accountant := f.roleUser(t, registry.RoleAccountant)
	cashier := f.roleUser(t, content.RoleCashier)

	// Manager can book and preview.
	booked := f.book(t, manager, map[string]any{
		"resources": []map[string]any{{"resourceId": s.res1}},
		"startsAt":  msk(2026, 6, 1, 10, 0),
		"endsAt":    msk(2026, 6, 1, 11, 0),
		"subject":   "Секретная запись VIP",
	}, http.StatusOK)
	bData := booked["result"].(map[string]any)["data"].(map[string]any)
	bID := bData["bookingId"].(string)
	bVer := int(bData["version"].(float64))

	// Accountant can preview availability, but cannot book, reschedule, or edit registers.
	f.preview(t, accountant, map[string]any{
		"from": msk(2026, 6, 1, 0, 0), "to": msk(2026, 6, 2, 0, 0), "timeZone": "Europe/Moscow",
	}, http.StatusOK)
	f.book(t, accountant, map[string]any{
		"resources": []map[string]any{{"resourceId": s.res2}},
		"startsAt":  msk(2026, 6, 1, 10, 0), "endsAt": msk(2026, 6, 1, 11, 0),
	}, http.StatusForbidden)
	f.reschedule(t, accountant, map[string]any{
		"bookingId": bID, "version": bVer,
		"startsAt": msk(2026, 6, 1, 11, 0), "endsAt": msk(2026, 6, 1, 12, 0),
	}, http.StatusForbidden)
	f.addRegisterRecord(t, accountant, "schedule_shifts", map[string]any{
		"scheduleId": s.scheduleID, "dayOfCycle": "3", "shiftNo": "1",
		"startTime": "09:00", "endTime": "18:00", "breakStart": "", "breakEnd": "",
	}, http.StatusForbidden)

	// Cashier has no access to resource_schedule or resource_booking.
	f.preview(t, cashier, map[string]any{
		"from": msk(2026, 6, 1, 0, 0), "to": msk(2026, 6, 2, 0, 0),
	}, http.StatusForbidden)

	// RLS by organization: manager restricted to org1 cannot see org2's resource in availability.
	org1Only := security.WithDataScope(manager, &security.DataScope{
		Dimensions: map[string][]string{"organization": {f.organization.String()}},
	})
	availOrg1 := f.preview(t, org1Only, map[string]any{
		"from": msk(2026, 6, 1, 0, 0), "to": msk(2026, 6, 2, 0, 0), "timeZone": "Europe/Moscow",
	}, http.StatusOK)["data"].(map[string]any)
	for _, item := range availOrg1["resources"].([]any) {
		require.NotEqual(t, resOrg2, item.(map[string]any)["id"])
	}

	// FLS: hiding resource_booking.subject keeps occupied slot visible for capacity,
	// without disclosing the hidden subject.
	hiddenSubject := sdktest.WithFieldPolicies(accountant, map[string]*security.FieldPolicy{
		"resource_booking:read": {AllowedFields: []string{"*", "-subject"}},
	})
	availMasked := f.preview(t, hiddenSubject, map[string]any{
		"from": msk(2026, 6, 1, 0, 0), "to": msk(2026, 6, 2, 0, 0),
		"timeZone":  "Europe/Moscow",
		"resources": []map[string]any{{"resourceId": s.res1}},
	}, http.StatusOK)["data"].(map[string]any)
	resList := availMasked["resources"].([]any)
	require.Len(t, resList, 1)
	bookings := resList[0].(map[string]any)["bookings"].([]any)
	require.Len(t, bookings, 1)
	require.Empty(t, bookings[0].(map[string]any)["subject"], "FLS must hide subject")
}

// TestSchedulingCrossResourceMoveAndRollback verifies P02 calendar cross-resource
// allocation reassignment (lineId + targetResourceId), preservation of sibling
// allocations in multi-resource bookings, and complete rollback on conflict.
func TestSchedulingCrossResourceMoveAndRollback(t *testing.T) {
	f := newSchedulingFixture(t)
	s := f.setupStandardSchedule(t)

	// Add a third resource (Post 2) on the same schedule.
	res3 := callDocument(t, f.router, f.ctx, http.MethodPost, "/all/catalog/resources", map[string]any{
		"code": "RES-003", "name": "Пост №2", "organizationId": f.organization.String(), "kind": "workplace",
		"scheduleId": s.scheduleID, "capacity": 1, "active": true, "color": "amber",
	}, http.StatusCreated)["id"].(string)

	// Book res1 + res2 simultaneously (2 allocations in one booking).
	booked := f.book(t, f.ctx, map[string]any{
		"resources": []map[string]any{{"resourceId": s.res1}, {"resourceId": s.res2}},
		"startsAt":  msk(2026, 6, 1, 9, 0),
		"endsAt":    msk(2026, 6, 1, 10, 0),
		"subject":   "Связанная бронь",
		"note":      "Проверить сход-развал",
	}, http.StatusOK)
	bData := booked["result"].(map[string]any)["data"].(map[string]any)
	bID := bData["bookingId"].(string)
	bVer := int(bData["version"].(float64))

	// Availability returns lineId for each readable allocation.
	avail := f.preview(t, f.ctx, map[string]any{
		"from": msk(2026, 6, 1, 0, 0), "to": msk(2026, 6, 2, 0, 0), "timeZone": "Europe/Moscow",
	}, http.StatusOK)["data"].(map[string]any)
	var res2LineID string
	for _, r := range avail["resources"].([]any) {
		rm := r.(map[string]any)
		if rm["id"].(string) == s.res2 {
			slots := rm["bookings"].([]any)
			require.Len(t, slots, 1)
			res2LineID, _ = slots[0].(map[string]any)["lineId"].(string)
		}
	}
	require.NotEmpty(t, res2LineID, "availability must expose lineId for readable booking slots")

	// Move ONLY res2's allocation to res3 (10:00–11:30) — res1's sibling allocation must remain intact.
	moved := f.reschedule(t, f.ctx, map[string]any{
		"bookingId":        bID,
		"version":          bVer,
		"lineId":           res2LineID,
		"targetResourceId": res3,
		"startsAt":         msk(2026, 6, 1, 10, 0),
		"endsAt":           msk(2026, 6, 1, 11, 30),
		"timeZone":         "Europe/Moscow",
	}, http.StatusOK)
	mData := moved["result"].(map[string]any)["data"].(map[string]any)
	mVer := int(mData["version"].(float64))
	allocs := mData["allocations"].([]any)
	require.Len(t, allocs, 2, "cross-resource move of one line must keep sibling allocation")
	byRes := make(map[string]map[string]any, 2)
	for _, a := range allocs {
		am := a.(map[string]any)
		byRes[am["resourceId"].(string)] = am
	}
	require.Contains(t, byRes, s.res1, "sibling res1 allocation must remain")
	require.Contains(t, byRes, res3, "moved line must now belong to res3")
	require.Equal(t, "Проверить сход-развал", byRes[res3]["note"], "note must be preserved")

	// Occupy res2 at 11:00–12:00 with a separate booking, then attempt to move res3's line into that conflict.
	f.book(t, f.ctx, map[string]any{
		"resources": []map[string]any{{"resourceId": s.res2}},
		"startsAt":  msk(2026, 6, 1, 11, 0),
		"endsAt":    msk(2026, 6, 1, 12, 0),
		"subject":   "Блокирующая бронь",
	}, http.StatusOK)

	res3LineID := byRes[res3]["lineId"].(string)
	f.reschedule(t, f.ctx, map[string]any{
		"bookingId":        bID,
		"version":          mVer,
		"lineId":           res3LineID,
		"targetResourceId": s.res2,
		"startsAt":         msk(2026, 6, 1, 11, 0),
		"endsAt":           msk(2026, 6, 1, 12, 0),
		"timeZone":         "Europe/Moscow",
	}, http.StatusConflict)

	// Verify rollback: booking still has version mVer and res3 remains at 10:00–11:30.
	after := callDocument(t, f.router, f.ctx, http.MethodGet, "/document/resource-booking/"+bID, nil, http.StatusOK)
	require.Equal(t, float64(mVer), after["version"])
	afterAllocs := after["allocations"].([]any)
	require.Len(t, afterAllocs, 2)
	foundRes3 := false
	for _, a := range afterAllocs {
		if a.(map[string]any)["resourceId"].(string) == res3 {
			foundRes3 = true
		}
	}
	require.True(t, foundRes3, "failed cross-resource move must roll back to res3")
}

// callRaw sends a request without asserting status, for concurrent race assertions.
func callRaw(t *testing.T, router *gin.Engine, ctx context.Context, method, path string, body map[string]any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		buf.Write(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, path, &buf)
	require.NoError(t, err)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method == http.MethodPost && strings.HasSuffix(path, "/run") {
		req.Header.Set("Idempotency-Key", id.New().String())
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}
