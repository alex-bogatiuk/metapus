//go:build integration

package content_test

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/vat_rate"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/warehouse"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/eventlog"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

type historyRecord struct {
	Type, Severity   string
	Author           string
	Details, Changes map[string]any
}

func (f *stockFixture) history(t *testing.T, object any) []historyRecord {
	t.Helper()
	rows, err := f.db.Pool.Query(f.ctx, `SELECT event_type, severity, user_id::text, details, changes FROM sys_event_log
		WHERE entity_id = $1 ORDER BY created_at, id`, object)
	require.NoError(t, err)
	defer rows.Close()
	var records []historyRecord
	for rows.Next() {
		var r historyRecord
		require.NoError(t, rows.Scan(&r.Type, &r.Severity, &r.Author, &r.Details, &r.Changes))
		records = append(records, r)
	}
	require.NoError(t, rows.Err())
	return records
}

func (f *stockFixture) last(t *testing.T, object any) historyRecord {
	t.Helper()
	records := f.history(t, object)
	require.NotEmpty(t, records)
	return records[len(records)-1]
}

// historyRouter serves the trade documents with the event log on.
func (f *stockFixture) historyRouter(t *testing.T, events eventlog.Writer) *gin.Engine {
	t.Helper()
	router := f.settlementRouter(t)
	deps, _ := f.documentDeps(t)
	deps.EventWriter = events
	for _, document := range f.reg.Documents() {
		sdktest.RegisterDocumentRoutes(router.Group("/history/"+document.RoutePrefix()), document.Build(deps),
			document.Permission(), document.(v1.DocumentCapabilitiesProvider).DocumentCapabilities())
	}
	for _, catalog := range f.reg.Catalogs() {
		sdktest.RegisterCatalogRoutes(router.Group("/history/"+catalog.RoutePrefix()), catalog.Build(v1.CatalogDeps{
			BaseHandler: deps.BaseHandler, Numerator: deps.Numerator, PolicyEngine: deps.PolicyEngine, EventWriter: events,
		}), catalog.Permission())
	}
	return router
}

// savedGoods are the lines of an answer as a form sends them back.
func savedGoods(order map[string]any) []map[string]any {
	var goods []map[string]any
	for _, saved := range order["goods"].([]any) {
		line := map[string]any{}
		for _, key := range []string{"lineId", "itemId", "quantity", "reserve", "price", "amount", "vatRateId"} {
			if value, ok := saved.(map[string]any)[key]; ok {
				line[key] = value
			}
		}
		goods = append(goods, line)
	}
	return goods
}

func change(old, new any) map[string]any { return map[string]any{"old": old, "new": new} }

// Every write of a document leaves one record, with the values of an update.
func TestDocumentHistory(t *testing.T) {
	f := newStockFixture(t)
	router := f.historyRouter(t, postgres.NewEventLogRepo())
	path := "/history/" + customer_order.Definition.Route
	body := f.documentBody(customer_order.Definition, "ИСТ-1")
	order := callDocument(t, router, f.ctx, http.MethodPost, path, body, 201)
	uid := order["id"].(string)
	object := path + "/" + uid
	records := f.history(t, uid)
	require.Len(t, records, 1)
	require.Equal(t, historyRecord{Type: "document.create", Severity: "info", Author: appctx.GetUser(f.ctx).UserID,
		Details: map[string]any{"operation": "document.create", "version": float64(1)}}, records[0])

	// A line is matched by its id: one changes, one is added.
	line := order["goods"].([]any)[0].(map[string]any)
	body["version"], body["organizationId"], body["description"] = order["version"], f.organization, "срочно"
	body["goods"] = []map[string]any{
		{"lineId": line["lineId"], "itemId": f.oil, "quantity": 3, "price": "120", "amount": "360"},
		{"itemId": f.pads, "quantity": 1, "price": "50", "amount": "50"},
	}
	order = callDocument(t, router, f.ctx, http.MethodPut, object, body, 200)
	update := f.last(t, uid)
	require.Equal(t, "document.update", update.Type)
	require.Equal(t, appctx.GetUser(f.ctx).UserID, update.Author)
	require.Equal(t, order["version"], update.Details["version"])
	require.NotContains(t, update.Details, "posting")
	require.Contains(t, update.Details["fields"], "description")
	require.Contains(t, update.Details["fields"], "goods")
	require.Equal(t, change(nil, "срочно"), update.Changes["fields"].(map[string]any)["description"])
	goods := update.Changes["parts"].(map[string]any)["goods"].(map[string]any)
	require.NotContains(t, goods, "removed")
	require.Len(t, goods["changed"], 1)
	changed := goods["changed"].([]any)[0].(map[string]any)
	require.Equal(t, line["lineId"], changed["lineId"])
	require.Equal(t, map[string]any{"item_id": f.oil.String()}, changed["key"])
	require.Equal(t, change(float64(1), float64(3)), changed["fields"].(map[string]any)["quantity"])
	require.NotContains(t, changed["fields"], "price")
	require.Len(t, goods["added"], 1)
	require.Equal(t, f.pads.String(), goods["added"].([]any)[0].(map[string]any)["values"].(map[string]any)["item_id"])

	// A write that lost to another one leaves nothing.
	count := len(f.history(t, uid))
	body["version"], body["description"] = 1, "поздно"
	callDocument(t, router, f.ctx, http.MethodPut, object, body, 409)
	require.Len(t, f.history(t, uid), count)

	// Saving without a change is recorded without values.
	resave := func(suffix, description string) {
		t.Helper()
		body["version"], body["goods"], body["description"] = order["version"], savedGoods(order), description
		body["organizationId"] = order["organizationId"]
		order = callDocument(t, router, f.ctx, http.MethodPut, object+suffix, body, 200)
	}
	resave("", "срочно")
	same := f.last(t, uid)
	require.Equal(t, "document.update", same.Type)
	require.Nil(t, same.Changes, same.Changes)
	require.NotContains(t, same.Details, "fields")

	order = callDocument(t, router, f.ctx, http.MethodPost, object+"/post", nil, 200)
	require.Equal(t, "document.post", f.last(t, uid).Type)
	resave("/repost", "очень срочно")
	reposted := f.last(t, uid)
	require.Equal(t, "document.update", reposted.Type)
	require.Equal(t, "reposted", reposted.Details["posting"])
	require.Equal(t, map[string]any{"fields": map[string]any{"description": change("срочно", "очень срочно")}}, reposted.Changes)

	callDocument(t, router, f.ctx, http.MethodPost, object+"/unpost", nil, 200)
	require.Equal(t, "document.unpost", f.last(t, uid).Type)
	count = len(f.history(t, uid))
	callDocument(t, router, f.ctx, http.MethodPost, object+"/post", nil, 200)
	callDocument(t, router, f.ctx, http.MethodPost, object+"/deletion-mark", map[string]any{"marked": true}, 200)
	marked := f.last(t, uid)
	require.Equal(t, "document.set_deletion_mark", marked.Type)
	require.Equal(t, "unposted", marked.Details["posting"])
	callDocument(t, router, f.ctx, http.MethodPost, object+"/deletion-mark", map[string]any{"marked": false}, 200)
	require.Equal(t, "document.clear_deletion_mark", f.last(t, uid).Type)
	require.Len(t, f.history(t, uid), count+3)

	body = f.documentBody(customer_order.Definition, "ИСТ-2")
	body["postImmediately"] = true
	order = callDocument(t, router, f.ctx, http.MethodPost, path, body, 201)
	records = f.history(t, order["id"])
	require.Len(t, records, 1)
	require.Equal(t, "document.create", records[0].Type)
	require.Equal(t, "posted", records[0].Details["posting"])
}

type refusingLog struct {
	eventlog.Writer
	refuse bool
}

func (w *refusingLog) Write(ctx context.Context, event eventlog.Event) error {
	if w.refuse {
		return apperror.NewInternal(context.DeadlineExceeded)
	}
	return w.Writer.Write(ctx, event)
}

func TestCatalogHistory(t *testing.T) {
	f := newStockFixture(t)
	events := &refusingLog{Writer: postgres.NewEventLogRepo()}
	router := f.historyRouter(t, events)
	path := "/history/" + warehouse.Definition.Route
	created := callDocument(t, router, f.ctx, http.MethodPost, path, map[string]any{"code": "WH-2", "name": "Склад 2"}, 201)
	uid := created["id"].(string)
	callDocument(t, router, f.ctx, http.MethodPut, path+"/"+uid, map[string]any{"version": 1, "code": "WH-2", "name": "Северный"}, 200)
	update := f.last(t, uid)
	require.Equal(t, "catalog.update", update.Type)
	require.Equal(t, appctx.GetUser(f.ctx).UserID, update.Author)
	require.Equal(t, map[string]any{"fields": map[string]any{"name": change("Склад 2", "Северный")}}, update.Changes)

	events.refuse = true
	callDocument(t, router, f.ctx, http.MethodPut, path+"/"+uid, map[string]any{"version": 2, "code": "WH-2", "name": "Потеряно"}, 500)
	var name string
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT name FROM cat_warehouses WHERE id = $1`, uid).Scan(&name))
	require.Equal(t, "Северный", name)
	require.Len(t, f.history(t, uid), 2)
}

// A write whose record cannot be made does not happen.
func TestDocumentHistoryIsWrittenWithTheDocument(t *testing.T) {
	f := newStockFixture(t)
	events := &refusingLog{Writer: postgres.NewEventLogRepo()}
	router := f.historyRouter(t, events)
	path := "/history/" + customer_order.Definition.Route
	body := f.documentBody(customer_order.Definition, "ИСТ-1")
	order := callDocument(t, router, f.ctx, http.MethodPost, path, body, 201)
	uid := order["id"].(string)

	events.refuse = true
	body["version"], body["organizationId"], body["description"] = order["version"], f.organization, "потеряно"
	callDocument(t, router, f.ctx, http.MethodPut, path+"/"+uid, body, 500)
	callDocument(t, router, f.ctx, http.MethodPost, path+"/"+uid+"/post", nil, 500)
	var version int
	var description string
	var posted bool
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT version, description, posted FROM doc_customer_orders WHERE id = $1`, uid).Scan(&version, &description, &posted))
	require.Equal(t, []any{1, "", false}, []any{version, description, posted})
	require.Len(t, f.history(t, uid), 1)

	callDocument(t, router, f.ctx, http.MethodPost, path, f.documentBody(customer_order.Definition, "ИСТ-2"), 500)
	var orders int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT count(*) FROM doc_customer_orders`).Scan(&orders))
	require.Equal(t, 1, orders)
}

func TestMainFlagHistory(t *testing.T) {
	f := newStockFixture(t)
	router := f.historyRouter(t, postgres.NewEventLogRepo())
	cleared := map[string]any{"fields": map[string]any{"is_main": change(true, false)}}
	expect := func(t *testing.T, table string, object any) {
		t.Helper()
		record := f.last(t, object)
		require.Equal(t, "catalog.update", record.Type)
		require.Equal(t, cleared, record.Changes)
		require.Equal(t, []any{"is_main"}, record.Details["fields"])
		var version int
		var main bool
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT version, is_main FROM "+table+" WHERE id = $1", object).Scan(&version, &main))
		require.False(t, main)
		require.EqualValues(t, version, record.Details["version"])
	}
	prices := "/history/" + price_type.Definition.Route
	create := func(name string) string {
		return callDocument(t, router, f.ctx, http.MethodPost, prices,
			map[string]any{"code": "T-" + id.Compact(id.New()), "name": name, "currencyId": f.currency, "isMain": true}, 201)["id"].(string)
	}
	first := create("Розничная")
	second := create("Оптовая")
	expect(t, price_type.Definition.Table, first)
	require.Len(t, f.history(t, first), 2)
	require.Len(t, f.history(t, second), 1)

	callDocument(t, router, f.ctx, http.MethodPost, "/history/"+vat_rate.Definition.Route,
		map[string]any{"code": "VAT25", "name": "25%", "percent": 25, "isMain": true}, 201)
	expect(t, vat_rate.Definition.Table, vat_rate.Standard)
}

// A document of 500 changed lines is saved with its history in about the time
// it takes without.
func TestHistoryOfALargeDocument(t *testing.T) {
	f := newStockFixture(t)
	path := "/history/" + customer_order.Definition.Route
	save := func(events eventlog.Writer) (string, time.Duration) {
		router := f.historyRouter(t, events)
		body := f.documentBody(customer_order.Definition, "Б-"+id.Compact(id.New()))
		lines := make([]map[string]any, 600)
		for i := range lines {
			lines[i] = map[string]any{"itemId": f.oil, "quantity": 1, "price": "120", "amount": "120"}
		}
		body["goods"] = lines
		order := callDocument(t, router, f.ctx, http.MethodPost, path, body, 201)
		started := time.Duration(0)
		for i := range 5 {
			goods := savedGoods(order)
			for _, line := range goods {
				line["quantity"], line["amount"] = i+2, strconv.Itoa(120*(i+2))
			}
			body["version"], body["goods"], body["organizationId"] = order["version"], goods, order["organizationId"]
			at := time.Now()
			order = callDocument(t, router, f.ctx, http.MethodPut, path+"/"+order["id"].(string), body, 200)
			started += time.Since(at)
		}
		return order["id"].(string), started / 5
	}
	_, without := save(nil)
	uid, with := save(postgres.NewEventLogRepo())
	t.Logf("600 lines: %v without history, %v with it", without, with)
	goods := f.last(t, uid).Changes["parts"].(map[string]any)["goods"].(map[string]any)
	require.Len(t, goods["changed"], 500)
	require.EqualValues(t, 100, goods["omitted"])
}
