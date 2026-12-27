//go:build integration

package content_test

import (
	"context"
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

func valueText(raw any) string {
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

// shownRecord writes a record the way a person reads it, one change a row.
func shownRecord(raw any) []string {
	record := raw.(map[string]any)
	rows := []string{record["title"].(string)}
	value := valueText
	changes := func(prefix string, list any) {
		for _, raw := range list.([]any) {
			c := raw.(map[string]any)
			row := fmt.Sprintf("%s%s: %s → %s", prefix, c["label"], value(c["old"]), value(c["new"]))
			if c["derived"].(bool) {
				row += " (пересчёт)"
			}
			rows = append(rows, row)
		}
	}
	changes("", record["fields"])
	for _, raw := range record["parts"].([]any) {
		part := raw.(map[string]any)
		for _, raw := range part["lines"].([]any) {
			line := raw.(map[string]any)
			prefix := fmt.Sprintf("%s %s №%v %s ", part["label"], line["kind"], line["no"], line["title"])
			if was, replaced := line["was"]; replaced {
				rows = append(rows, prefix+"вместо "+value(was))
			}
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

// version writes the lines of the order right after a record of its page.
func (o *historyOrder) version(t *testing.T, ctx context.Context, page map[string]any, record int) []string {
	t.Helper()
	recordID := page["items"].([]any)[record].(map[string]any)["id"].(string)
	version := callDocument(t, o.router, ctx, http.MethodGet, o.object+"/history/"+recordID, nil, 200)
	rows := []string{}
	for _, raw := range version["parts"].([]any) {
		part := raw.(map[string]any)
		require.Equal(t, true, part["complete"])
		for _, raw := range part["lines"].([]any) {
			line := raw.(map[string]any)
			row := fmt.Sprintf("%v №%v", line["kind"], line["no"])
			for i, raw := range line["cells"].([]any) {
				cell := raw.(map[string]any)
				row += fmt.Sprintf(" %v ", part["columns"].([]any)[i].(map[string]any)["label"])
				if was, changed := cell["was"]; changed {
					row += valueText(was) + "→"
				}
				row += valueText(cell["value"])
			}
			rows = append(rows, row)
		}
	}
	for _, raw := range version["totals"].([]any) {
		total := raw.(map[string]any)
		row := fmt.Sprintf("= %v ", total["label"])
		if was, changed := total["old"]; changed {
			row += valueText(was) + "→"
		}
		rows = append(rows, row+valueText(total["new"]))
	}
	return rows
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
			"Товары и услуги removed №2 Колодки Вид Товар, Ед. комплект, Количество 1, Цена 50e-2, Сумма 50e-2, Всего 50e-2",
			"= Сумма документа: 290e-2 → 240e-0",
		},
		{
			"Изменён", "Комментарий: не заполнено → срочно",
			"Товары и услуги changed №1 Масло 5W-30 Количество: 1 → 2", "Товары и услуги changed №1 Масло 5W-30 Сумма: 120e-2 → 240e-2 (пересчёт)", "Товары и услуги changed №1 Масло 5W-30 Всего: 120e-2 → 240e-2 (пересчёт)",
			"Товары и услуги added №2 Колодки Вид Товар, Ед. комплект, Количество 1, Цена 50e-2, Сумма 50e-2, Всего 50e-2",
			"= Сумма документа: 120e-2 → 290e-2",
		},
		{"Создан"},
	}
	require.Equal(t, want, o.items(t, page))

	// Each record opens the lines as it left them, in the currency of the time.
	oil, pads := " Номенклатура Масло 5W-30 Вид Товар Ед. шт. Количество ", " Номенклатура Колодки Вид Товар Ед. комплект Количество "
	yens := "same №1" + oil + "2 Цена 120e-0 Сумма 240e-0 Всего 240e-0"
	require.Equal(t, []string{yens, "= Сумма документа 240e-0"}, o.version(t, f.ctx, page, 0))
	require.Equal(t, []string{yens, "removed №2" + pads + "1 Цена 50e-2 Сумма 50e-2 Всего 50e-2", "= Сумма документа 290e-2→240e-0"}, o.version(t, f.ctx, page, 2))
	require.Equal(t, []string{
		"changed №1" + oil + "1→2 Цена 120e-2 Сумма 120e-2→240e-2 Всего 120e-2→240e-2",
		"added №2" + pads + "1 Цена 50e-2 Сумма 50e-2 Всего 50e-2",
		"= Сумма документа 120e-2→290e-2",
	}, o.version(t, f.ctx, page, 3))
	require.Equal(t, []string{"same №1" + oil + "1 Цена 120e-2 Сумма 120e-2 Всего 120e-2", "= Сумма документа 120e-2"}, o.version(t, f.ctx, page, 4))
	callDocument(t, o.router, f.ctx, http.MethodGet, o.object+"/history/"+id.New().String(), nil, 404)
	callDocument(t, o.router, f.ctx, http.MethodGet, o.object+"/history/x", nil, 400)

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

// A line whose item was replaced keeps its number and says what it was, and a
// document posted again is told from one posted for the first time.
func TestObjectHistoryOfAReplacedItemAndPosting(t *testing.T) {
	o := newHistoryOrder(t)
	f := o.f
	repost := func(price string, item id.ID) {
		o.body["version"], o.body["organizationId"] = o.saved["version"], o.saved["organizationId"]
		goods := savedGoods(o.saved)
		goods[0]["itemId"], goods[0]["price"], goods[0]["amount"] = item, price, price
		o.body["goods"] = goods
		o.saved = callDocument(t, o.router, f.ctx, http.MethodPut, o.object+"/repost", o.body, 200)
	}
	repost("130", f.oil)
	repost("50", f.pads)
	callDocument(t, o.router, f.ctx, http.MethodPost, o.object+"/post", nil, 200)
	callDocument(t, o.router, f.ctx, http.MethodPost, o.object+"/unpost", nil, 200)
	callDocument(t, o.router, f.ctx, http.MethodPost, o.object+"/post", nil, 200)

	page := callDocument(t, o.router, f.ctx, http.MethodGet, o.object+"/history", nil, 200)
	require.Equal(t, [][]string{
		{"Проведён"},
		{"Проведение отменено"},
		{"Перепроведён"},
		{
			"Изменён, перепроведён", "Товары и услуги changed №1 Колодки вместо Масло 5W-30",
			"Товары и услуги changed №1 Колодки Ед.: шт. → комплект",
			"Товары и услуги changed №1 Колодки Цена: 130e-2 → 50e-2", "Товары и услуги changed №1 Колодки Сумма: 130e-2 → 50e-2 (пересчёт)", "Товары и услуги changed №1 Колодки Всего: 130e-2 → 50e-2 (пересчёт)",
			"= Сумма документа: 130e-2 → 50e-2",
		},
		{
			"Изменён и проведён",
			"Товары и услуги changed №1 Масло 5W-30 Цена: 120e-2 → 130e-2", "Товары и услуги changed №1 Масло 5W-30 Сумма: 120e-2 → 130e-2 (пересчёт)", "Товары и услуги changed №1 Масло 5W-30 Всего: 120e-2 → 130e-2 (пересчёт)",
			"= Сумма документа: 120e-2 → 130e-2",
		},
		{"Создан"},
	}, o.items(t, page))
	require.Equal(t, []string{"changed №1 Номенклатура Масло 5W-30→Колодки Вид Товар Ед. шт.→комплект Количество 1 Цена 130e-2→50e-2 Сумма 130e-2→50e-2 Всего 130e-2→50e-2", "= Сумма документа 130e-2→50e-2"}, o.version(t, f.ctx, page, 3))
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
		require.Equal(t, [][]string{{"Изменён", "Товары и услуги added №2 Колодки Вид Товар, Ед. комплект, Количество 1"}, {"Создан"}}, o.items(t, page))
		for _, closed := range []string{"секрет", "Комментарий", "Цена", "Сумма", "Всего", ":130"} { // with the colon: an ID may hold the digits
			require.NotContains(t, text, closed)
		}
		hidden := withSecurityProfile(user, nil, map[string]*security.FieldPolicy{"customer_order:read": {
			AllowedFields: []string{"*", "-description", "-total_amount"},
			TableParts:    map[string][]string{"goods": {"*", "-price", "-amount", "-total"}},
		}})
		require.Equal(t, []string{"same №1 Номенклатура Масло 5W-30 Вид Товар Ед. шт. Количество 1", "added №2 Номенклатура Колодки Вид Товар Ед. комплект Количество 1"}, o.version(t, hidden, page, 0))
		// A record left out of the history has no version either.
		all := callDocument(t, o.router, f.ctx, http.MethodGet, o.object+"/history", nil, 200)["items"].([]any)
		closedRecord := o.object + "/history/" + all[1].(map[string]any)["id"].(string)
		callDocument(t, o.router, hidden, http.MethodGet, closedRecord, nil, 404)

		onlyTotal := &security.FieldPolicy{AllowedFields: []string{"*", "-description"}, TableParts: map[string][]string{"goods": {"line_id"}}}
		page, _ = read(t, onlyTotal)
		require.Equal(t, []string{"= Сумма документа 120e-2→180e-2"}, o.version(t, withSecurityProfile(user, nil, map[string]*security.FieldPolicy{"customer_order:read": onlyTotal}), page, 0))
		require.Equal(t, [][]string{{"Изменён", "= Сумма документа: 120e-2 → 180e-2"}, {"Создан"}}, o.items(t, page))

		// Amounts without their currency are not shown in a guessed one.
		page, _ = read(t, &security.FieldPolicy{AllowedFields: []string{"*", "-currency_id", "-description"}, TableParts: map[string][]string{"goods": {"line_id"}}})
		require.Equal(t, [][]string{{"Изменён", "= Сумма документа: Недоступно → Недоступно"}, {"Создан"}}, o.items(t, page))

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
		version := callDocument(t, o.router, scoped, http.MethodGet, o.object+"/history/"+id.New().String(), nil, 403)
		require.Equal(t, card["error"], version["error"])
		stranger := f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: []string{"catalog:item:read"}})
		callDocument(t, o.router, stranger, http.MethodGet, o.object+"/history", nil, 403)
	})

	t.Run("reference", func(t *testing.T) {
		clerk := f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: []string{"document:customer_order:read", "catalog:currency:read"}})
		page := callDocument(t, o.router, clerk, http.MethodGet, o.object+"/history", nil, 200)
		text := fmt.Sprint(o.items(t, page))
		require.Contains(t, text, "Товары и услуги added №2 Недоступно Вид Товар, Ед. комплект, Количество 1")
		require.NotContains(t, fmt.Sprint(page), "Колодки")
		require.NotContains(t, fmt.Sprint(page), f.pads.String())
		require.Contains(t, o.version(t, clerk, page, 1)[1], "added №2 Номенклатура Недоступно Вид Товар Ед. комплект Количество 1")
	})
}
