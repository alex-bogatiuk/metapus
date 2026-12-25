//go:build integration

package content_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/warehouse"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/eventlog"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

type historyOrder struct {
	f            *stockFixture
	router       *gin.Engine
	path, object string
	body, saved  map[string]any
}

func newHistoryOrder(t *testing.T) *historyOrder {
	t.Helper()
	f := newStockFixture(t)
	o := &historyOrder{f: f, router: f.historyRouter(t, postgres.NewEventLogRepo())}
	o.path = "/history/" + customer_order.Definition.Route
	o.body = f.documentBody(customer_order.Definition, "ИСТ-9")
	o.saved = callDocument(t, o.router, f.ctx, http.MethodPost, o.path, o.body, 201)
	o.object = o.path + "/" + o.saved["id"].(string)
	return o
}

// save changes the order as its form does.
func (o *historyOrder) save(t *testing.T, change func(body map[string]any, goods []map[string]any) []map[string]any) {
	t.Helper()
	o.body["version"], o.body["organizationId"] = o.saved["version"], o.saved["organizationId"]
	o.body["goods"] = change(o.body, savedGoods(o.saved))
	o.saved = callDocument(t, o.router, o.f.ctx, http.MethodPut, o.object, o.body, 200)
}

// shownRecord writes a record the way a person reads it, one change a row.
func shownRecord(raw any) []string {
	record := raw.(map[string]any)
	rows := []string{record["title"].(string)}
	value := func(raw any) string {
		if raw == nil {
			return "-"
		}
		v := raw.(map[string]any)
		text := v["text"].(string)
		if places, ok := v["decimalPlaces"]; ok {
			text += fmt.Sprintf("e-%v", places)
		}
		return text
	}
	changes := func(prefix string, list any) {
		for _, raw := range list.([]any) {
			c := raw.(map[string]any)
			rows = append(rows, fmt.Sprintf("%s%s: %s → %s", prefix, c["label"], value(c["old"]), value(c["new"])))
		}
	}
	changes("", record["fields"])
	for _, raw := range record["parts"].([]any) {
		part := raw.(map[string]any)
		for _, raw := range part["lines"].([]any) {
			line := raw.(map[string]any)
			prefix := fmt.Sprintf("%s %s %s ", part["label"], line["kind"], line["title"])
			if line["kind"] == "changed" {
				changes(prefix, line["changes"])
				continue
			}
			side := map[any]string{"added": "new", "removed": "old"}[line["kind"]]
			var shown []string
			for _, raw := range line["changes"].([]any) {
				c := raw.(map[string]any)
				shown = append(shown, fmt.Sprintf("%s %s", c["label"], value(c[side])))
			}
			rows = append(rows, prefix+strings.Join(shown, ", "))
		}
	}
	changes("= ", record["totals"])
	return rows
}

func (o *historyOrder) items(t *testing.T, page map[string]any) [][]string {
	t.Helper()
	shown := [][]string{}
	for _, item := range page["items"].([]any) {
		shown = append(shown, shownRecord(item))
	}
	return shown
}

// The history names fields, objects and events for a person and keeps the
// amounts in the currency they were in, on whatever page they are.
func TestObjectHistory(t *testing.T) {
	o := newHistoryOrder(t)
	f := o.f
	yen := id.New()
	f.exec(t, `INSERT INTO cat_currencies (id, code, name, iso_code, symbol, decimal_places) VALUES ($1, 'JPY', 'Иена', 'JPY', '¥', 0)`, yen)
	f.exec(t, `INSERT INTO auth_users (id, email, password_hash, first_name, last_name) VALUES ($1, 'kotova@example.com', 'x', 'Мария', 'Котова')`, appctx.GetUser(f.ctx).UserID)

	o.save(t, func(body map[string]any, goods []map[string]any) []map[string]any {
		body["description"] = "срочно"
		goods[0]["quantity"], goods[0]["amount"] = 2, "240"
		return append(goods, map[string]any{"itemId": f.pads, "quantity": 1, "price": "50", "amount": "50"})
	})
	o.save(t, func(_ map[string]any, goods []map[string]any) []map[string]any { return goods })
	o.save(t, func(body map[string]any, goods []map[string]any) []map[string]any {
		body["currencyId"], body["description"] = yen, ""
		return goods[:1]
	})
	callDocument(t, o.router, f.ctx, http.MethodPost, o.object+"/deletion-mark", map[string]any{"marked": true}, 200)
	callDocument(t, o.router, f.ctx, http.MethodPost, o.object+"/deletion-mark", map[string]any{"marked": false}, 200)

	page := callDocument(t, o.router, f.ctx, http.MethodGet, o.object+"/history", nil, 200)
	require.NotContains(t, page, "nextCursor")
	require.Equal(t, "Мария Котова", page["items"].([]any)[0].(map[string]any)["author"])
	want := [][]string{
		{"Пометка удаления снята"},
		{"Помечен на удаление"},
		{
			"Изменён", "Комментарий: срочно → не заполнено", "Валюта: Рубль → Иена",
			"Товары removed Колодки Количество 1, Цена 50e-2, Сумма 50e-2, Всего 50e-2",
			"= Сумма: 290e-2 → 240e-0",
		},
		{
			"Изменён", "Комментарий: не заполнено → срочно",
			"Товары changed Масло 5W-30 Количество: 1 → 2", "Товары changed Масло 5W-30 Сумма: 120e-2 → 240e-2", "Товары changed Масло 5W-30 Всего: 120e-2 → 240e-2",
			"Товары added Колодки Количество 1, Цена 50e-2, Сумма 50e-2, Всего 50e-2",
			"= Сумма: 120e-2 → 290e-2",
		},
		{"Создан"},
	}
	require.Equal(t, want, o.items(t, page))

	// One record a page: the same history, with the same currencies.
	var paged [][]string
	next := o.object + "/history?limit=1"
	for range want {
		page = callDocument(t, o.router, f.ctx, http.MethodGet, next, nil, 200)
		paged = append(paged, o.items(t, page)...)
		next = fmt.Sprintf("%s/history?limit=1&cursor=%v", o.object, page["nextCursor"])
	}
	require.NotContains(t, page, "nextCursor")
	require.Equal(t, want, paged)

	for _, query := range []string{"limit=0", "limit=201", "limit=x", "cursor=чужой"} {
		callDocument(t, o.router, f.ctx, http.MethodGet, o.object+"/history?"+query, nil, 400)
	}
	callDocument(t, o.router, f.ctx, http.MethodGet, o.path+"/"+id.New().String()+"/history", nil, 404)
}

func TestObjectHistoryOfACatalog(t *testing.T) {
	f := newStockFixture(t)
	router := f.historyRouter(t, postgres.NewEventLogRepo())
	path := "/history/" + warehouse.Definition.Route
	uid := callDocument(t, router, f.ctx, http.MethodPost, path, map[string]any{"code": "WH-2", "name": "Склад 2"}, 201)["id"].(string)
	callDocument(t, router, f.ctx, http.MethodPut, path+"/"+uid, map[string]any{"version": 1, "code": "WH-2", "name": "Северный"}, 200)
	page := callDocument(t, router, f.ctx, http.MethodGet, path+"/"+uid+"/history", nil, 200)
	o := historyOrder{f: f}
	require.Equal(t, [][]string{{"Изменён", "Наименование: Склад 2 → Северный"}, {"Создан"}}, o.items(t, page))
}

// The history shows no more than the card.
func TestObjectHistoryAccess(t *testing.T) {
	o := newHistoryOrder(t)
	f := o.f
	o.save(t, func(body map[string]any, goods []map[string]any) []map[string]any {
		body["description"] = "секрет"
		return goods
	})
	o.save(t, func(_ map[string]any, goods []map[string]any) []map[string]any {
		goods[0]["price"], goods[0]["amount"] = "130", "130"
		return append(goods, map[string]any{"itemId": f.pads, "quantity": 1, "price": "50", "amount": "50"})
	})
	user := f.documentUser(customer_order.Definition)
	read := func(t *testing.T, policy *security.FieldPolicy) (map[string]any, string) {
		t.Helper()
		ctx := withSecurityProfile(user, nil, map[string]*security.FieldPolicy{"customer_order:read": policy})
		page := callDocument(t, o.router, ctx, http.MethodGet, o.object+"/history", nil, 200)
		return page, fmt.Sprint(page)
	}

	t.Run("fields", func(t *testing.T) {
		page, text := read(t, &security.FieldPolicy{
			AllowedFields: []string{"*", "-description", "-total_amount"},
			TableParts:    map[string][]string{"goods": {"*", "-price", "-amount", "-total"}},
		})
		// The record that changed only the comment is not there at all.
		require.Equal(t, [][]string{{"Изменён", "Товары added Колодки Количество 1"}, {"Создан"}}, o.items(t, page))
		for _, closed := range []string{"секрет", "Комментарий", "Цена", "Сумма", "Всего", "130"} {
			require.NotContains(t, text, closed)
		}

		page, _ = read(t, &security.FieldPolicy{AllowedFields: []string{"*", "-description"}, TableParts: map[string][]string{"goods": {"line_id"}}})
		require.Equal(t, [][]string{{"Изменён", "= Сумма: 120e-2 → 180e-2"}, {"Создан"}}, o.items(t, page))

		// Amounts without their currency are not shown in a guessed one.
		page, _ = read(t, &security.FieldPolicy{AllowedFields: []string{"*", "-currency_id", "-description"}, TableParts: map[string][]string{"goods": {"line_id"}}})
		require.Equal(t, [][]string{{"Изменён", "= Сумма: Недоступно → Недоступно"}, {"Создан"}}, o.items(t, page))

		// A field the metadata no longer has goes by its column, and only to a
		// person without a policy.
		uid := id.MustParse(o.saved["id"].(string))
		require.NoError(t, postgres.NewEventLogRepo().Write(f.ctx, eventlog.Event{
			Category: eventlog.CategoryData, Severity: eventlog.SeverityInfo, EventType: eventlog.EventDocumentUpdate, EntityType: "customer_order", EntityID: &uid,
			Changes: map[string]any{"fields": map[string]any{"old_field": map[string]any{"old": 1, "new": true}}},
		}))
		_, text = read(t, &security.FieldPolicy{AllowedFields: []string{"*"}})
		require.NotContains(t, text, "old_field")
		page = callDocument(t, o.router, user, http.MethodGet, o.object+"/history", nil, 200)
		require.Contains(t, o.items(t, page), []string{"Изменён", "old_field: 1 → Да"})
	})

	t.Run("rls", func(t *testing.T) {
		foreign := map[string][]string{"organization": {f.addOrganization(t, "ORG-B").String()}}
		scoped := withSecurityProfile(user, foreign, nil)
		card := callDocument(t, o.router, scoped, http.MethodGet, o.object, nil, 403)
		history := callDocument(t, o.router, scoped, http.MethodGet, o.object+"/history", nil, 403)
		require.Equal(t, card["error"], history["error"])
		require.NotContains(t, fmt.Sprint(history), "items")
		stranger := f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: []string{"catalog:item:read"}})
		callDocument(t, o.router, stranger, http.MethodGet, o.object+"/history", nil, 403)
	})

	t.Run("reference", func(t *testing.T) {
		clerk := f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: []string{"document:customer_order:read", "catalog:currency:read"}})
		page := callDocument(t, o.router, clerk, http.MethodGet, o.object+"/history", nil, 200)
		text := fmt.Sprint(o.items(t, page))
		require.Contains(t, text, "Товары added Недоступно Количество 1")
		require.NotContains(t, fmt.Sprint(page), "Колодки")
		require.NotContains(t, fmt.Sprint(page), f.pads.String())
	})
}
