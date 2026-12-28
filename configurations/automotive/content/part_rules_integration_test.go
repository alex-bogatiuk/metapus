//go:build integration

package content_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

const (
	_crosses = "Бренд;Артикул;Бренд аналога;Артикул аналога;Тип аналога;Двусторонняя замена;Источник;Приоритет\n"
	_fits    = "Бренд;Артикул;Модель;Комплектация;Подходит;Примечание\n"
	_find    = "/processings/part_lookup/commands/find/preview"
	_edit    = "/registers/part_crosses/records/changes"
)

func TestPartRulesShop(t *testing.T) {
	f := newPriceListFixture(t)
	mann, model, diesel, petrol := id.New(), id.New(), id.New(), id.New()
	f.exec("INSERT INTO cat_part_brands(id,code,name,spelling) VALUES($1,'BR-2','Mann Filter','MANNFILTER')", mann)
	f.exec("INSERT INTO cat_part_brand_synonyms(id,code,name,spelling,owner_id) VALUES($1,'BS','MANN','MANN',$2)", id.New(), mann)
	makeID, polo := id.New(), id.New()
	f.exec("INSERT INTO cat_vehicle_makes(id,code,name) VALUES($1,'VW','Volkswagen')", makeID)
	f.exec("INSERT INTO cat_vehicle_models(id,code,name,owner_id) VALUES($1,'G','Golf',$2),($3,'P','Polo',$2)", model, makeID, polo)
	f.exec("INSERT INTO cat_vehicle_trims(id,code,name,owner_id) VALUES($1,'D','TDI',$3),($2,'P','TSI',$3)", diesel, petrol, model)
	// The candidate exists only in a supplier's price list.
	f.completed("load", f.params(f.upload("Артикул;Бренд;Название;Цена;Остаток\nW 712/75;MANN;Фильтр;500;1\n"), nil))
	require.Equal(t, 1, f.count("SELECT count(*) FROM reg_supplier_offers WHERE article='W71275' AND brand_id=$1", mann))
	f.processing = "load_part_rules"
	file := map[string]any{"file": f.upload(_crosses + "Bosch;O-C.90;Mann;W712/75;Эконом;Нет;Прайс;8\nBOSCH;oc 90;MANN-FILTER;W71275;Прямой дубликат;нет;Завод;1\nBosch;OC90;Bosch;XX;Оригинал;Да;Завод;2\n")}
	f.completed("check", file)
	require.Zero(t, f.count("SELECT count(*) FROM reg_part_crosses"))
	for range 2 {
		job := f.run("load", file)
		require.Equal(t, "completed", job.Status, job.ErrorMessage)
		require.EqualValues(t, 3, job.Progress.Applied)
		require.Equal(t, 3, f.count("SELECT count(*) FROM reg_part_crosses"))
	}
	f.completed("load", map[string]any{"file": f.upload(_fits + "Mann;W-71275;Golf;TDI;Да;Передняя ось\nMann;W71275;Golf;TSI;Нет;Другая резьба\nBosch;OC90;G;;Да;Все версии\n")})
	require.Zero(t, f.count("SELECT count(*) FROM cat_items__automotive WHERE brand_id=$1", mann))
	var manager appctx.UserContext
	manager.UserID = id.New().String()
	require.NoError(t, f.db.Pool.QueryRow(t.Context(), "SELECT array_agg(p.code) FROM auth_roles r JOIN auth_role_permissions rp ON rp.role_id=r.id JOIN auth_permissions p ON p.id=rp.permission_id WHERE r.code=$1", registry.RoleManager).Scan(&manager.Permissions))
	desk := serveTradeDocumentsAs(t, f.db, f.db.Context(manager))
	buyer := serveTradeDocumentsAs(t, f.db, f.db.Context(f.author))
	lookup := func(brand, article, extra string) []any {
		t.Helper()
		status, body := desk("POST", _find, fmt.Sprintf(`{"brand":%q,"article":%q%s}`, brand, article, extra))
		require.Equal(t, 200, status, body)
		return body["data"].([]any)
	}
	vehicle := func(trim id.ID) string { return fmt.Sprintf(`,"modelId":%q,"trimId":%q`, model, trim) }
	check := func() {
		rows := lookup("Bo-sch", "o.c /9-0", vehicle(diesel))
		require.Len(t, rows, 3)
		require.Equal(t, "fits", rows[0].(map[string]any)["fitment"].(map[string]any)["status"])
		first := rows[1].(map[string]any)
		require.Equal(t, "Завод", first["source"])
		require.Equal(t, "W71275", first["article"])
		require.Equal(t, "Прямой дубликат", first["kind"])
		require.Equal(t, "Передняя ось", first["fitment"].(map[string]any)["note"])
		require.Equal(t, "check", rows[2].(map[string]any)["fitment"].(map[string]any)["status"])
		require.Equal(t, "excluded", lookup("Bosch", "OC90", vehicle(petrol))[1].(map[string]any)["fitment"].(map[string]any)["status"])
		require.Equal(t, "check", lookup("Bosch", "OC90", "")[1].(map[string]any)["fitment"].(map[string]any)["status"])
		require.Len(t, lookup("Mann", "W71275", ""), 1)
		require.True(t, lookup("Bosch", "XX", "")[1].(map[string]any)["reverse"].(bool))
	}
	check()
	admin := serveTradeDocuments(t, f.db)
	for _, key := range []string{"work_orders", "auto_service"} {
		status, body := admin("PUT", "/options/"+key, `{"enabled":true}`)
		require.Equal(t, 200, status, body)
	}
	check()
	// Rules are shop data. Switching the service back off keeps both directions and fitments.
	for _, state := range []string{"false", "true"} {
		status, body := admin("PUT", "/options/auto_service", `{"enabled":`+state+`}`)
		require.Equal(t, 200, status, body)
		check()
	}
	const fitPath = "/registers/part_fitments/records/changes"
	fit := func(m id.ID) string {
		return fmt.Sprintf(`{"record":{"brandId":%q,"article":"X-X","modelId":%q,"trimId":%q,"fits":true,"note":"Проверено"}}`, f.bosch, m, diesel)
	}
	badStatus, badBody := buyer("POST", fitPath, fit(polo))
	require.Equal(t, 400, badStatus, badBody)
	createdStatus, createdBody := buyer("POST", fitPath, fit(model))
	require.Equal(t, 204, createdStatus, createdBody)
	require.Equal(t, "fits", lookup("Bosch", "XX", vehicle(diesel))[0].(map[string]any)["fitment"].(map[string]any)["status"])
	require.Equal(t, "check", lookup("Bosch", "XX", vehicle(petrol))[0].(map[string]any)["fitment"].(map[string]any)["status"])
	reverse := fmt.Sprintf(`{"record":{"brandId":%q,"article":"w 712.75","targetBrandId":%q,"targetArticle":"OC/90","kind":"Эконом","bilateral":false,"priority":5,"source":"Каталог"}}`, mann, f.bosch)
	status, body := desk("POST", _edit, reverse)
	require.Equal(t, 403, status, body)
	status, body = buyer("POST", _edit, reverse)
	require.Equal(t, 204, status, body)
	require.Len(t, lookup("MANN", "W71275", ""), 2)
	status, body = buyer("POST", _edit, reverse)
	require.Equal(t, 422, status, body)
	// A stale original must not remove the current rule.
	stale := fmt.Sprintf(`{"original":{"brandId":%q,"article":"W71275","targetBrandId":%q,"targetArticle":"OC90","kind":"Эконом","bilateral":false,"priority":6,"source":"Каталог"}}`, mann, f.bosch)
	status, body = buyer("POST", _edit, stale)
	require.Equal(t, 409, status, body)
	require.Len(t, lookup("Mann", "W71275", ""), 2)
	status, body = desk("POST", _find, fmt.Sprintf(`{"brand":"Bosch","article":"XX","trimId":%q}`, diesel))
	require.Equal(t, 400, status, body)
	restricted := sdktest.WithFieldPolicies(f.db.Context(manager), map[string]*security.FieldPolicy{"part_crosses:read": {AllowedFields: []string{"*", "-source"}}})
	status, body = serveTradeDocumentsAs(t, f.db, restricted)("POST", _find, `{"brand":"Mann","article":"W71275"}`)
	require.Equal(t, 403, status, body)
	f.callAs(manager, "POST", "commands/load/run", file, 403, nil)
	limited := f.author
	limited.Permissions = slices.DeleteFunc(slices.Clone(limited.Permissions), func(p string) bool { return p == "processing:load_part_rules:load" })
	f.callAs(limited, "POST", "commands/load/run", file, 403, nil)
	limited.Permissions = slices.DeleteFunc(slices.Clone(f.author.Permissions), func(p string) bool { return p == "register:part_crosses:update" })
	f.callAs(limited, "POST", "commands/load/run", file, 403, nil)
}

func TestPartRulesBadFileRollsBack(t *testing.T) {
	f := newPriceListFixture(t)
	f.processing = "load_part_rules"
	good := "Bosch;A;Bosch;B;Оригинал;Нет;Завод;1\n"
	for _, tt := range []struct{ give string }{
		{_crosses + good + "Bosch;a-;Bosch;b.;Эконом;Да;Завод;2\n"},
		{_crosses + good + "Bosch;A;Bosch;a-;Эконом;Да;Другой;2\n"},
		{_crosses + good + "Bosch;A;Нет;B;Эконом;Да;Другой;2\n"},
		{_crosses + good + "Bosch;A;Bosch;B;Эконом;;Другой;2\n"},
		{_crosses + good + "Bosch;A;Bosch;B;Эконом;Нет;Другой;-1\n"},
		{_fits + "Bosch;A;Нет;TDI;Да;Проверка\n"},
	} {
		p := map[string]any{"file": f.upload(tt.give)}
		for _, cmd := range []string{"check", "load"} {
			job := f.run(cmd, p)
			require.Equal(t, "failed", job.Status)
			require.Contains(t, job.ErrorMessage, "Исправьте ошибки")
			var problems []struct {
				Line    int    `json:"line"`
				Message string `json:"message"`
			}
			f.call("GET", "commands/"+cmd+"/jobs/"+job.ID+"/errors", nil, 200, &problems)
			require.Len(t, problems, 1)
			require.Equal(t, strings.Count(tt.give, "\n"), problems[0].Line)
			require.NotEmpty(t, problems[0].Message)
			require.Zero(t, f.count("SELECT count(*) FROM reg_part_crosses"))
		}
	}
}

func TestPartRulesFiles(t *testing.T) {
	f := newPriceListFixture(t)
	f.processing = "load_part_rules"
	book := excelize.NewFile()
	defer func() { require.NoError(t, book.Close()) }()
	header := strings.Split(strings.TrimSpace(_crosses), ";")
	line := []string{"Bosch", "00123", "Bosch", "00-99", "Эконом", "Нет", "Каталог", "3"}
	require.NoError(t, book.SetSheetRow("Sheet1", "A1", &header))
	require.NoError(t, book.SetSheetRow("Sheet1", "A2", &line))
	data, err := book.WriteToBuffer()
	require.NoError(t, err)
	txt := strings.Join(header, "\t") + "\n" + strings.Join(line, "\t")
	for _, tt := range []struct{ name, give string }{
		{"кроссы.xlsx", data.String()}, {"кроссы.txt", txt},
	} {
		params := map[string]any{"file": f.uploadFile(tt.name, tt.give)}
		f.completed("check", params)
		f.completed("load", params)
		require.Equal(t, 1, f.count("SELECT count(*) FROM reg_part_crosses WHERE article='00123' AND target_article='0099'"))
	}
	for _, tt := range []struct{ give, want string }{
		{"Артикул;Бренд\n01;Bosch\n", "заголовки"},
		{_crosses, "Нет строк"},
		{_crosses + strings.Repeat("X\n", 200001), "200 000"},
	} {
		job := f.run("load", map[string]any{"file": f.upload(tt.give)})
		require.Equal(t, "failed", job.Status)
		require.Contains(t, job.ErrorMessage, tt.want)
		require.Equal(t, 1, f.count("SELECT count(*) FROM reg_part_crosses"))
	}
}

func TestPartRulesBatchAndIndexes(t *testing.T) {
	f := newPriceListFixture(t)
	f.processing = "load_part_rules"
	var file strings.Builder
	file.WriteString(_crosses)
	for i := range 12000 {
		fmt.Fprintf(&file, "Bosch;A%d;Bosch;B%d;Эконом;%d;Завод;10\n", i, i, i%2)
	}
	job := f.run("load", map[string]any{"file": f.upload(file.String())})
	require.Equal(t, "completed", job.Status, job.ErrorMessage)
	require.EqualValues(t, 12000, job.Progress.Applied)
	f.exec("ANALYZE reg_part_crosses")
	var plan string
	require.NoError(t, f.db.Pool.QueryRow(t.Context(), `EXPLAIN (FORMAT JSON) SELECT * FROM reg_part_crosses
 WHERE (brand_id=$1 AND article='A77') OR (bilateral AND target_brand_id=$1 AND target_article='A77')`, f.bosch).Scan(&plan))
	require.Contains(t, plan, "reg_part_crosses_pkey")
	require.Contains(t, plan, "idx_part_crosses_reverse")
	f.completed("load", map[string]any{"file": f.upload(_crosses + "Bosch;A77;Bosch;B77;Прямой дубликат;нет;Завод;1\n")})
	require.Equal(t, 12000, f.count("SELECT count(*) FROM reg_part_crosses"))
	require.Equal(t, 1, f.count("SELECT count(*) FROM reg_part_crosses WHERE article='A77' AND NOT bilateral AND kind='Прямой дубликат'"))
}
