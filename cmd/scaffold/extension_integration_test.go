//go:build integration

package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/numerator"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/catalogs/counterparty"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/v1test"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
	"github.com/alex-bogatiuk/metapus/internal/platformcontent"
)

var extProbeDefinition = entity.Definition{
	Kind: entity.CatalogKind, Key: "ext_probe", Name: "ExtProbe", Route: "ext-probes", Table: "cat_ext_probes",
	Hierarchy: entity.CatalogMeta{Hierarchical: true, HierarchyType: entity.HierarchyGroupsAndItems},
}

// extProbe is a catalog of a base; extProbeShop is the add-on «shop»'s
// extension of it.
type extProbe struct {
	entity.Catalog
	Article string `db:"article" json:"article" meta:"label:Артикул"`
}

func (extProbe) EntityDefinition() entity.Definition { return extProbeDefinition }

type extProbeShop struct {
	Brand      string `db:"brand" json:"brand" meta:"label:Бренд"`
	Normalized string `db:"normalized" json:"normalized" meta:"label:Нормализованный артикул,readOnly:true"`
}

func normalizeProbe(article string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "", "/", "", ".", "").Replace(article))
}

// An add-on's extension of a declared catalog is served with the catalog:
// created, read, updated (an omitted field kept), listed and filtered by its
// fields, found by its normalized column, loaded from a file, written in the
// item's transaction (a failing extension rolls the item back) and under
// the catalog's field policies.
func TestCatalogExtensionIsServedWithTheCatalog(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tenant := extensionTenant(t)
	ctx := context.Background()
	scaffoldEntity(t, tenant, "ext_probe", "catalog", "--hierarchical")
	_, err := tenant.Pool.Exec(ctx, `ALTER TABLE cat_ext_probes ADD COLUMN article TEXT NOT NULL DEFAULT '';
		CREATE TABLE cat_ext_probes__shop (
			id UUID PRIMARY KEY REFERENCES cat_ext_probes(id) ON DELETE CASCADE,
			brand TEXT NOT NULL DEFAULT '' CHECK (brand <> 'BAD'),
			normalized TEXT NOT NULL DEFAULT '');
		CREATE INDEX ON cat_ext_probes__shop (normalized text_pattern_ops)`)
	require.NoError(t, err)

	extension := v1.Extend[extProbe, extProbeShop]("shop", "Магазин").
		OnWrite(func(_ context.Context, item *extProbe, ext *extProbeShop) error {
			if ext.Brand == "FAIL" {
				return apperror.NewValidation("бренд не принят").WithDetail("field", "brand")
			}
			ext.Normalized = normalizeProbe(item.Article)
			return nil
		}).
		Search("normalized", normalizeProbe)
	reg := v1.NewFactoryRegistry()
	reg.RegisterCatalog(v1.Catalog[extProbe](metadata.Presentation{Singular: "Деталь", Plural: "Детали"}))
	reg.RegisterExtension(extension)
	admin := appctx.UserContext{UserID: id.New().String(), IsAdmin: true, Roles: []string{"admin"}}
	call := serveExtended(t, tenant, reg, []declaredModel{{extProbe{}, extProbeDefinition}}, admin, nil)
	count := func(query string, args ...any) int {
		var n int
		require.NoError(t, tenant.Pool.QueryRow(ctx, query, args...).Scan(&n))
		return n
	}

	status, created := call("POST", "/catalog/ext-probes", `{"code":"P-1","name":"Фильтр масляный","article":"oc-90","brand":"MAHLE"}`)
	require.Equal(t, 201, status, created)
	require.Equal(t, "MAHLE", created["brand"])
	require.Equal(t, "OC90", created["normalized"], "the write hook computes the read-only field")
	probeID := created["id"].(string)
	var brand, normalized string
	require.NoError(t, tenant.Pool.QueryRow(ctx, "SELECT brand, normalized FROM cat_ext_probes__shop WHERE id=$1", probeID).Scan(&brand, &normalized))
	require.Equal(t, []string{"MAHLE", "OC90"}, []string{brand, normalized})

	status, _ = call("POST", "/catalog/ext-probes", `{"name":"Х","normalized":"X"}`)
	require.Equal(t, 400, status, "a read-only extension field is not writable")

	status, read := call("GET", "/catalog/ext-probes/"+probeID, "")
	require.Equal(t, 200, status, read)
	require.Equal(t, "MAHLE", read["brand"])

	status, updated := call("PUT", "/catalog/ext-probes/"+probeID, `{"code":"P-1","name":"Фильтр масляный","article":"OC 90/1","version":1}`)
	require.Equal(t, 200, status, updated)
	require.Equal(t, "MAHLE", updated["brand"], "an omitted extension field keeps its value")
	require.Equal(t, "OC901", updated["normalized"])
	require.Equal(t, float64(2), updated["version"])
	status, updated = call("PUT", "/catalog/ext-probes/"+probeID, `{"code":"P-1","name":"Фильтр масляный","article":"OC 90/1","brand":"KNECHT","version":2}`)
	require.Equal(t, 200, status, updated)
	require.Equal(t, "KNECHT", updated["brand"])
	require.Equal(t, float64(3), updated["version"], "an extension change is a change of the item")

	status, other := call("POST", "/catalog/ext-probes", `{"code":"P-2","name":"Колодки","article":"0 986/494","brand":"BOSCH"}`)
	require.Equal(t, 201, status, other)
	// An item stored before the add-on was installed has no extension row.
	legacyID := id.New().String()
	_, err = tenant.Pool.Exec(ctx, `INSERT INTO cat_ext_probes (id, code, name, article) VALUES ($1, 'P-0', 'Старая позиция', 'X-1')`, legacyID)
	require.NoError(t, err)
	status, legacy := call("GET", "/catalog/ext-probes/"+legacyID, "")
	require.Equal(t, 200, status, legacy)
	require.Equal(t, "", legacy["brand"], "it reads as the zero extension")

	names := func(query string) []string {
		status, list := call("GET", "/catalog/ext-probes?limit=10&orderBy=code&"+query, "")
		require.Equal(t, 200, status, list)
		var result []string
		for _, item := range list["items"].([]any) {
			row := item.(map[string]any)
			result = append(result, row["code"].(string)+":"+row["brand"].(string))
		}
		return result
	}
	filter := func(items string) string { return "filter=" + url.QueryEscape(items) }
	require.Equal(t, []string{"P-0:", "P-1:KNECHT", "P-2:BOSCH"}, names(""), "the list carries the extension")
	require.Equal(t, []string{"P-2:BOSCH"}, names(filter(`[{"field":"brand","operator":"eq","value":"BOSCH"}]`)))
	require.Equal(t, []string{"P-0:", "P-1:KNECHT"}, names(filter(`[{"field":"brand","operator":"neq","value":"BOSCH"}]`)), "an item without a row is not BOSCH")
	require.Equal(t, []string{"P-1:KNECHT"}, names(filter(`[{"field":"brand","operator":"contains","value":"kne"},{"field":"article","operator":"contains","value":"OC"}]`)))
	require.Equal(t, []string{"P-1:KNECHT"}, names("search="+url.QueryEscape("oc-90")), "the search finds the normalized article")
	require.Equal(t, []string{"P-2:BOSCH"}, names("search="+url.QueryEscape("0986.494")))
	require.Equal(t, []string{"P-2:BOSCH"}, names("search="+url.QueryEscape("колодки")), "and still the name")
	require.Empty(t, names("search="+url.QueryEscape("90/1X")))

	// A failing extension rolls the item back: its hook, its table's checks.
	items := func() int { return count("SELECT count(*) FROM cat_ext_probes") }
	before := items()
	status, _ = call("POST", "/catalog/ext-probes", `{"code":"P-9","name":"Отказ","brand":"FAIL"}`)
	require.Equal(t, 400, status)
	status, _ = call("POST", "/catalog/ext-probes", `{"code":"P-9","name":"Отказ","brand":"BAD"}`)
	require.Equal(t, 400, status, "the extension table's CHECK")
	require.Equal(t, before, items(), "the item was not stored without its extension")
	status, _ = call("PUT", "/catalog/ext-probes/"+probeID, `{"code":"P-1","name":"Переименован","article":"OC 90/1","brand":"BAD","version":3}`)
	require.Equal(t, 400, status)
	status, read = call("GET", "/catalog/ext-probes/"+probeID, "")
	require.Equal(t, 200, status, read)
	require.Equal(t, "Фильтр масляный", read["name"], "the item's own change rolled back with the extension's")
	require.Equal(t, float64(3), read["version"])

	// Loading from a file fills the extension by its label.
	file := func(text string) string { return base64.StdEncoding.EncodeToString([]byte(text)) }
	body := func(v any) string {
		data, err := json.Marshal(v)
		require.NoError(t, err)
		return string(data)
	}
	content := file("Код;Наименование;Артикул;Бренд\nP-3;Фильтр воздушный;C 30 005;MANN\nP-4;Свеча;FR7DC+;BOSCH\n")
	status, preview := call("POST", "/catalog/ext-probes/import/preview", body(map[string]any{"fileName": "parts.csv", "content": content}))
	require.Equal(t, 200, status, preview)
	suggested := map[string]any{}
	for _, c := range preview["columns"].([]any) {
		column := c.(map[string]any)
		suggested[column["header"].(string)] = column["field"]
	}
	require.Equal(t, "brand", suggested["Бренд"], "the extension's field is offered by its label")
	mapping := map[string]string{"Код": "code", "Наименование": "name", "Артикул": "article", "Бренд": "brand"}
	status, loaded := call("POST", "/catalog/ext-probes/import", body(map[string]any{"fileName": "parts.csv", "content": content, "mapping": mapping}))
	require.Equal(t, 200, status, loaded)
	require.Equal(t, true, loaded["applied"], loaded)
	require.Equal(t, 1, count("SELECT count(*) FROM cat_ext_probes p JOIN cat_ext_probes__shop s USING (id) WHERE p.code='P-3' AND s.brand='MANN' AND s.normalized='C30005'"))
	renamed := file("Код;Наименование\nP-3;Фильтр воздушный (салон)\n")
	status, loaded = call("POST", "/catalog/ext-probes/import", body(map[string]any{"fileName": "parts.csv", "content": renamed,
		"mapping": map[string]string{"Код": "code", "Наименование": "name"}, "matchByCode": true}))
	require.Equal(t, 200, status, loaded)
	require.Equal(t, float64(1), loaded["updated"], loaded)
	require.Equal(t, 1, count("SELECT count(*) FROM cat_ext_probes__shop s JOIN cat_ext_probes p USING (id) WHERE p.code='P-3' AND s.brand='MANN'"), "a file without the column keeps the extension")
	failing := file("Код;Наименование;Бренд\nP-5;Ремень;GATES\nP-6;Ролик;BAD\n")
	status, loaded = call("POST", "/catalog/ext-probes/import", body(map[string]any{"fileName": "parts.csv", "content": failing,
		"mapping": map[string]string{"Код": "code", "Наименование": "name", "Бренд": "brand"}}))
	require.Equal(t, 200, status, loaded)
	require.Equal(t, false, loaded["applied"], loaded)
	require.Zero(t, count("SELECT count(*) FROM cat_ext_probes WHERE code IN ('P-5','P-6')"), "a row whose extension fails stores nothing")

	// The catalog's field policies cover the extension's fields.
	clerk := appctx.UserContext{UserID: id.New().String(), IsAdmin: true, Roles: []string{"admin"}}
	hidden := serveExtended(t, tenant, reg, []declaredModel{{extProbe{}, extProbeDefinition}}, clerk, map[string]*security.FieldPolicy{
		"ext_probe:read":  {AllowedFields: []string{"*", "-brand"}},
		"ext_probe:write": {AllowedFields: []string{"*", "-brand"}},
	})
	status, masked := hidden("GET", "/catalog/ext-probes/"+probeID, "")
	require.Equal(t, 200, status, masked)
	require.Equal(t, "", masked["brand"], "a hidden field is not read")
	require.Equal(t, "OC901", masked["normalized"])
	status, saved := hidden("PUT", "/catalog/ext-probes/"+probeID, `{"code":"P-1","name":"Фильтр масляный","article":"OC 90/1","brand":"","version":3}`)
	require.Equal(t, 200, status, saved)
	require.Equal(t, float64(4), saved["version"])
	require.Equal(t, 1, count("SELECT count(*) FROM cat_ext_probes__shop WHERE id=$1 AND brand='KNECHT'", probeID), "the masked form keeps the hidden value")
	status, _ = hidden("PUT", "/catalog/ext-probes/"+probeID, `{"code":"P-1","name":"Фильтр масляный","article":"OC 90/1","brand":"HACK","version":4}`)
	require.Equal(t, 403, status, "a hidden field is not written")
	status, _ = hidden("GET", "/catalog/ext-probes?"+filter(`[{"field":"brand","operator":"eq","value":"KNECHT"}]`), "")
	require.Equal(t, 403, status, "a hidden field is no filter oracle")

	status, _ = call("DELETE", "/catalog/ext-probes/"+other["id"].(string), "")
	require.Equal(t, 204, status)
	require.Zero(t, count("SELECT count(*) FROM cat_ext_probes__shop WHERE id=$1", other["id"]), "the extension row goes with the item")
}

// counterpartyShop is an add-on's extension of a platform catalog.
type counterpartyShop struct {
	Role string `db:"role" json:"role" meta:"label:Роль в автобизнесе"`
}

type counterpartyPartner struct {
	PartnerCode string `db:"partner_code" json:"partnerCode" meta:"label:Код партнёра"`
}

func TestTwoExtensionsOfOnePlatformCatalog(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tenant := extensionTenant(t)
	ctx := t.Context()
	_, err := tenant.Pool.Exec(ctx, `
		CREATE TABLE cat_counterparties__shop (
			id UUID PRIMARY KEY REFERENCES cat_counterparties(id) ON DELETE CASCADE,
			role TEXT NOT NULL DEFAULT '');
		CREATE TABLE cat_counterparties__partner (
			id UUID PRIMARY KEY REFERENCES cat_counterparties(id) ON DELETE CASCADE,
			partner_code TEXT NOT NULL DEFAULT '')`)
	require.NoError(t, err)
	reg := v1.NewFactoryRegistry()
	platformcontent.Register(reg, platformcontent.Integrations{})
	reg.RegisterExtension(v1.Extend[counterparty.Counterparty, counterpartyShop]("shop", "Магазин").Search("role", nil))
	reg.RegisterExtension(v1.Extend[counterparty.Counterparty, counterpartyPartner]("partner", "Партнёр").Search("partner_code", nil))
	admin := appctx.UserContext{UserID: id.New().String(), IsAdmin: true}
	call := serveExtended(t, tenant, reg, []declaredModel{{counterparty.Counterparty{}, counterparty.Definition}}, admin, nil)

	const path = "/catalog/counterparties"
	status, created := call("POST", path, `{"code":"CP-1","name":"СТО «Поршень»","type":"customer","legalForm":"sole_trader","role":"partner_service","partnerCode":"GARAGE-42"}`)
	require.Equal(t, 201, status, created)
	status, other := call("POST", path, `{"code":"CP-2","name":"СТО «Колесо»","type":"customer","legalForm":"sole_trader","role":"retail","partnerCode":"SHOP-07"}`)
	require.Equal(t, 201, status, other)
	var role, code string
	require.NoError(t, tenant.Pool.QueryRow(ctx, `
		SELECT s.role, p.partner_code FROM cat_counterparties__shop s
		JOIN cat_counterparties__partner p USING (id) WHERE s.id = $1`, created["id"]).Scan(&role, &code))
	require.Equal(t, "partner_service", role)
	require.Equal(t, "GARAGE-42", code)

	for _, query := range []string{
		"filter=" + url.QueryEscape(`[{"field":"role","operator":"eq","value":"partner_service"}]`),
		"filter=" + url.QueryEscape(`[{"field":"partner_code","operator":"eq","value":"GARAGE-42"}]`),
		"search=partner_service",
		"search=GARAGE-42",
	} {
		status, list := call("GET", path+"?"+query, "")
		require.Equal(t, 200, status, list)
		require.Contains(t, list, "items")
		items := list["items"].([]any)
		require.Len(t, items, 1, query)
		row := items[0].(map[string]any)
		require.Equal(t, created["id"], row["id"])
		require.Equal(t, role, row["role"])
		require.Equal(t, code, row["partnerCode"])
	}
}

// extOrderPartner is a second owner's extension of the same document header.
type extOrderPartner struct {
	PartnerCode string `db:"partner_code" json:"partnerCode" meta:"label:Код партнёра"`
}

// Two owners extend one document header: the document writes both tables in
// its transaction, reads both, and is filtered and searched by either one.
func TestTwoExtensionsOfOneDocumentHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tenant := extensionTenant(t)
	ctx := t.Context()
	scaffoldEntity(t, tenant, "ext_order", "document")
	_, err := tenant.Pool.Exec(ctx, `ALTER TABLE doc_ext_orders ADD COLUMN customer TEXT NOT NULL DEFAULT '';
		CREATE TABLE doc_ext_orders__shop (
			id UUID PRIMARY KEY REFERENCES doc_ext_orders(id) ON DELETE CASCADE,
			vehicle TEXT NOT NULL DEFAULT '',
			mileage INT NOT NULL DEFAULT 0,
			key TEXT NOT NULL DEFAULT '');
		CREATE TABLE doc_ext_orders__partner (
			id UUID PRIMARY KEY REFERENCES doc_ext_orders(id) ON DELETE CASCADE,
			partner_code TEXT NOT NULL DEFAULT '')`)
	require.NoError(t, err)
	reg := v1.NewFactoryRegistry()
	reg.RegisterDocument(v1.Document[extOrder](metadata.Presentation{Singular: "Заказ", Plural: "Заказы"}))
	reg.RegisterExtension(v1.Extend[extOrder, extOrderShop]("shop", "Магазин").Search("vehicle", nil))
	reg.RegisterExtension(v1.Extend[extOrder, extOrderPartner]("partner", "Партнёр").Search("partner_code", nil))
	admin := appctx.UserContext{UserID: id.New().String(), IsAdmin: true, Roles: []string{"admin"}}
	call := serveExtended(t, tenant, reg, []declaredModel{{extOrder{}, extOrderDefinition}}, admin, nil)

	const path = "/document/ext-orders"
	status, created := call("POST", path, `{"number":"O-1","date":"2026-11-28T10:00:00Z","customer":"Иванов","vehicle":"XTA-2107","partnerCode":"GARAGE-42"}`)
	require.Equal(t, 201, status, created)
	status, other := call("POST", path, `{"number":"O-2","date":"2026-11-28T11:00:00Z","customer":"Петров","vehicle":"Z94-CB41","partnerCode":"SHOP-07"}`)
	require.Equal(t, 201, status, other)
	var vehicle, code string
	require.NoError(t, tenant.Pool.QueryRow(ctx, `
		SELECT s.vehicle, p.partner_code FROM doc_ext_orders__shop s
		JOIN doc_ext_orders__partner p USING (id) WHERE s.id = $1`, created["id"]).Scan(&vehicle, &code))
	require.Equal(t, "XTA-2107", vehicle)
	require.Equal(t, "GARAGE-42", code)

	status, read := call("GET", path+"/"+created["id"].(string), "")
	require.Equal(t, 200, status, read)
	require.Equal(t, vehicle, read["vehicle"])
	require.Equal(t, code, read["partnerCode"])

	for _, query := range []string{
		"filter=" + url.QueryEscape(`[{"field":"vehicle","operator":"eq","value":"XTA-2107"}]`),
		"filter=" + url.QueryEscape(`[{"field":"partner_code","operator":"eq","value":"GARAGE-42"}]`),
		"search=XTA-2107",
		"search=GARAGE-42",
	} {
		status, list := call("GET", path+"?"+query, "")
		require.Equal(t, 200, status, list)
		require.Contains(t, list, "items")
		items := list["items"].([]any)
		require.Len(t, items, 1, query)
		row := items[0].(map[string]any)
		require.Equal(t, created["id"], row["id"])
		require.Equal(t, vehicle, row["vehicle"])
		require.Equal(t, code, row["partnerCode"])
	}
}

// The platform's own catalogs (counterparties, with their own service and
// repository) are extended the same way.
func TestPlatformCatalogExtensionIsServedWithTheCatalog(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tenant := extensionTenant(t)
	ctx := context.Background()
	_, err := tenant.Pool.Exec(ctx, `CREATE TABLE cat_counterparties__shop (
		id UUID PRIMARY KEY REFERENCES cat_counterparties(id) ON DELETE CASCADE,
		role TEXT NOT NULL DEFAULT '')`)
	require.NoError(t, err)
	reg := v1.NewFactoryRegistry()
	platformcontent.Register(reg, platformcontent.Integrations{})
	reg.RegisterExtension(v1.Extend[counterparty.Counterparty, counterpartyShop]("shop", "Магазин"))
	admin := appctx.UserContext{UserID: id.New().String(), IsAdmin: true, Roles: []string{"admin"}}
	call := serveExtended(t, tenant, reg, []declaredModel{{counterparty.Counterparty{}, counterparty.Definition}}, admin, nil)

	status, created := call("POST", "/catalog/counterparties", `{"code":"CP-1","name":"СТО «Поршень»","type":"customer","legalForm":"sole_trader","role":"partner_service"}`)
	require.Equal(t, 201, status, created)
	require.Equal(t, "partner_service", created["role"])
	status, read := call("GET", "/catalog/counterparties/"+created["id"].(string), "")
	require.Equal(t, 200, status, read)
	require.Equal(t, "partner_service", read["role"])
	status, list := call("GET", "/catalog/counterparties?filter="+url.QueryEscape(`[{"field":"role","operator":"eq","value":"partner_service"}]`), "")
	require.Equal(t, 200, status, list)
	require.Len(t, list["items"], 1)
}

var extOrderDefinition = entity.Definition{Kind: entity.DocumentKind, Key: "ext_order", Name: "ExtOrder", Route: "ext-orders", Table: "doc_ext_orders"}

// extOrder is a document of a base; extOrderShop is the add-on «shop»'s
// extension of its header.
type extOrder struct {
	entity.Document
	Customer string `db:"customer" json:"customer" meta:"label:Покупатель"`
}

func (extOrder) EntityDefinition() entity.Definition { return extOrderDefinition }
func (*extOrder) GetDocumentType() string            { return extOrderDefinition.Name }

type extOrderShop struct {
	Vehicle string `db:"vehicle" json:"vehicle" meta:"label:VIN"`
	Mileage int    `db:"mileage" json:"mileage" meta:"label:Пробег"`
	Key     string `db:"key" json:"key" meta:"label:Ключ VIN,readOnly:true"`
}

// An add-on's extension of a declared document is its header's: created
// (alone or posted at once), read, updated (an omitted field kept), posted,
// unposted, reposted after an edit and marked deleted with the document,
// listed, filtered and searched by its fields, written in the document's
// transaction (a failing extension rolls the document back) and under the
// document's field policies.
func TestDocumentExtensionIsServedWithTheHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tenant := extensionTenant(t)
	ctx := context.Background()
	scaffoldEntity(t, tenant, "ext_order", "document")
	_, err := tenant.Pool.Exec(ctx, `ALTER TABLE doc_ext_orders ADD COLUMN customer TEXT NOT NULL DEFAULT '';
		CREATE TABLE doc_ext_orders__shop (
			id UUID PRIMARY KEY REFERENCES doc_ext_orders(id) ON DELETE CASCADE,
			vehicle TEXT NOT NULL DEFAULT '' CHECK (vehicle <> 'BAD'),
			mileage INT NOT NULL DEFAULT 0,
			key TEXT NOT NULL DEFAULT '');
		CREATE INDEX ON doc_ext_orders__shop (key text_pattern_ops)`)
	require.NoError(t, err)

	writes := 0
	extension := v1.Extend[extOrder, extOrderShop]("shop", "Магазин").
		OnWrite(func(_ context.Context, order *extOrder, ext *extOrderShop) error {
			writes++
			if ext.Vehicle == "FAIL" {
				return apperror.NewValidation("VIN не принят").WithDetail("field", "vehicle")
			}
			ext.Key = normalizeProbe(ext.Vehicle)
			return nil
		}).
		Search("key", normalizeProbe)
	reg := v1.NewFactoryRegistry()
	reg.RegisterExtension(extension)
	reg.RegisterDocument(v1.Document[extOrder](metadata.Presentation{Singular: "Заказ", Plural: "Заказы"}))
	admin := appctx.UserContext{UserID: id.New().String(), IsAdmin: true, Roles: []string{"admin"}}
	call := serveExtended(t, tenant, reg, []declaredModel{{extOrder{}, extOrderDefinition}}, admin, nil)
	count := func(query string, args ...any) int {
		var n int
		require.NoError(t, tenant.Pool.QueryRow(ctx, query, args...).Scan(&n))
		return n
	}
	stored := func(orderID string) (vehicle string, mileage int, key string) {
		require.NoError(t, tenant.Pool.QueryRow(ctx, "SELECT vehicle, mileage, key FROM doc_ext_orders__shop WHERE id=$1", orderID).Scan(&vehicle, &mileage, &key))
		return vehicle, mileage, key
	}

	status, created := call("POST", "/document/ext-orders", `{"number":"O-1","date":"2026-11-28T10:00:00Z","customer":"Иванов","vehicle":"wvw-zzz 1jz","mileage":120500}`)
	require.Equal(t, 201, status, created)
	require.Equal(t, "wvw-zzz 1jz", created["vehicle"])
	require.Equal(t, "WVWZZZ1JZ", created["key"], "the write hook computes the read-only field")
	require.Equal(t, false, created["posted"])
	orderID := created["id"].(string)
	vehicle, mileage, key := stored(orderID)
	require.Equal(t, "wvw-zzz 1jz", vehicle)
	require.Equal(t, 120500, mileage)
	require.Equal(t, "WVWZZZ1JZ", key)

	status, _ = call("POST", "/document/ext-orders", `{"number":"O-X","date":"2026-11-28T10:00:00Z","key":"X"}`)
	require.Equal(t, 400, status, "a read-only extension field is not writable")

	status, read := call("GET", "/document/ext-orders/"+orderID, "")
	require.Equal(t, 200, status, read)
	require.Equal(t, float64(120500), read["mileage"])

	status, updated := call("PUT", "/document/ext-orders/"+orderID, `{"number":"O-1","date":"2026-11-28T10:00:00Z","customer":"Иванов И.","version":1}`)
	require.Equal(t, 200, status, updated)
	require.Equal(t, "wvw-zzz 1jz", updated["vehicle"], "an omitted extension field keeps its value")
	require.Equal(t, float64(2), updated["version"])
	status, updated = call("PUT", "/document/ext-orders/"+orderID, `{"number":"O-1","date":"2026-11-28T10:00:00Z","customer":"Иванов И.","mileage":121000,"version":2}`)
	require.Equal(t, 200, status, updated)
	require.Equal(t, float64(121000), updated["mileage"])
	require.Equal(t, float64(3), updated["version"], "an extension change is a change of the document")

	// Posting and unposting write the document as read: the extension stays.
	before := writes
	status, posted := call("POST", "/document/ext-orders/"+orderID+"/post", "")
	require.Equal(t, 200, status, posted)
	require.Equal(t, true, posted["posted"])
	_, mileage, _ = stored(orderID)
	require.Equal(t, 121000, mileage)
	require.Equal(t, before, writes, "posting a saved document does not run the write hook")
	status, unposted := call("POST", "/document/ext-orders/"+orderID+"/unpost", "")
	require.Equal(t, 200, status, unposted)
	_, mileage, _ = stored(orderID)
	require.Equal(t, 121000, mileage)
	status, posted = call("POST", "/document/ext-orders/"+orderID+"/post", "")
	require.Equal(t, 200, status, posted)
	version := posted["version"].(float64)

	// A posted document changes by a repost, which writes the extension too.
	status, reposted := call("PUT", "/document/ext-orders/"+orderID+"/repost", `{"number":"O-1","date":"2026-11-28T10:00:00Z","customer":"Иванов И.","vehicle":"XTA 2107","version":`+fmt.Sprint(version)+`}`)
	require.Equal(t, 200, status, reposted)
	require.Equal(t, true, reposted["posted"])
	require.Equal(t, "XTA2107", reposted["key"])
	vehicle, mileage, key = stored(orderID)
	require.Equal(t, []any{"XTA 2107", 121000, "XTA2107"}, []any{vehicle, mileage, key})
	version = reposted["version"].(float64)

	// Saved and posted at once: the extension is written with the header.
	status, atOnce := call("POST", "/document/ext-orders", `{"number":"O-2","date":"2026-11-28T11:00:00Z","customer":"Петров","vehicle":"Z94-CB41","postImmediately":true}`)
	require.Equal(t, 201, status, atOnce)
	require.Equal(t, true, atOnce["posted"])
	require.Equal(t, "Z94CB41", atOnce["key"])
	secondID := atOnce["id"].(string)
	vehicle, _, _ = stored(secondID)
	require.Equal(t, "Z94-CB41", vehicle)

	// A document stored before the add-on was installed has no extension row.
	legacyID := id.New().String()
	_, err = tenant.Pool.Exec(ctx, `INSERT INTO doc_ext_orders (id, number, date, customer) VALUES ($1, 'O-0', '2026-11-27', 'Старый')`, legacyID)
	require.NoError(t, err)
	status, legacy := call("GET", "/document/ext-orders/"+legacyID, "")
	require.Equal(t, 200, status, legacy)
	require.Equal(t, "", legacy["vehicle"], "it reads as the zero extension")

	numbers := func(query string) []string {
		status, list := call("GET", "/document/ext-orders?limit=10&orderBy=number&"+query, "")
		require.Equal(t, 200, status, list)
		var result []string
		for _, item := range list["items"].([]any) {
			row := item.(map[string]any)
			result = append(result, row["number"].(string)+":"+row["key"].(string))
		}
		return result
	}
	filter := func(items string) string { return "filter=" + url.QueryEscape(items) }
	require.Equal(t, []string{"O-0:", "O-1:XTA2107", "O-2:Z94CB41"}, numbers(""), "the list carries the extension")
	require.Equal(t, []string{"O-1:XTA2107"}, numbers(filter(`[{"field":"mileage","operator":"gt","value":100000}]`)))
	require.Equal(t, []string{"O-0:", "O-1:XTA2107"}, numbers(filter(`[{"field":"vehicle","operator":"neq","value":"Z94-CB41"}]`)), "a document without a row is not that vehicle")
	require.Equal(t, []string{"O-2:Z94CB41"}, numbers("search="+url.QueryEscape("z94 cb")), "the search finds the normalized VIN")
	require.Equal(t, []string{"O-1:XTA2107"}, numbers("search="+url.QueryEscape("O-1")), "and still the number")

	// A failing extension rolls the document back: its hook, its table's checks.
	documents := func() int { return count("SELECT count(*) FROM doc_ext_orders") }
	total := documents()
	status, _ = call("POST", "/document/ext-orders", `{"number":"O-9","date":"2026-11-28T12:00:00Z","vehicle":"FAIL"}`)
	require.Equal(t, 400, status)
	status, _ = call("POST", "/document/ext-orders", `{"number":"O-9","date":"2026-11-28T12:00:00Z","vehicle":"BAD","postImmediately":true}`)
	require.Equal(t, 400, status, "the extension table's CHECK")
	require.Equal(t, total, documents(), "the document was not stored without its extension")
	status, _ = call("PUT", "/document/ext-orders/"+orderID+"/repost", `{"number":"O-1","date":"2026-11-28T10:00:00Z","customer":"Сидоров","vehicle":"BAD","version":`+fmt.Sprint(version)+`}`)
	require.Equal(t, 400, status)
	status, read = call("GET", "/document/ext-orders/"+orderID, "")
	require.Equal(t, 200, status, read)
	require.Equal(t, "Иванов И.", read["customer"], "the header's own change rolled back with the extension's")
	require.Equal(t, version, read["version"])

	// The document's field policies cover the extension's fields.
	clerk := appctx.UserContext{UserID: id.New().String(), IsAdmin: true, Roles: []string{"admin"}}
	hidden := serveExtended(t, tenant, reg, []declaredModel{{extOrder{}, extOrderDefinition}}, clerk, map[string]*security.FieldPolicy{
		"ext_order:read":  {AllowedFields: []string{"*", "-mileage"}},
		"ext_order:write": {AllowedFields: []string{"*", "-mileage"}},
	})
	status, masked := hidden("GET", "/document/ext-orders/"+orderID, "")
	require.Equal(t, 200, status, masked)
	require.Equal(t, float64(0), masked["mileage"], "a hidden field is not read")
	require.Equal(t, "XTA2107", masked["key"])
	status, saved := hidden("PUT", "/document/ext-orders/"+orderID+"/repost", `{"number":"O-1","date":"2026-11-28T10:00:00Z","customer":"Иванов И.","vehicle":"XTA 2107","mileage":0,"version":`+fmt.Sprint(version)+`}`)
	require.Equal(t, 200, status, saved)
	_, mileage, _ = stored(orderID)
	require.Equal(t, 121000, mileage, "the masked form keeps the hidden value")
	status, _ = hidden("PUT", "/document/ext-orders/"+orderID+"/repost", `{"number":"O-1","date":"2026-11-28T10:00:00Z","customer":"Иванов И.","mileage":5,"version":`+fmt.Sprint(saved["version"].(float64))+`}`)
	require.Equal(t, 403, status, "a hidden field is not written")
	status, _ = hidden("POST", "/document/ext-orders", `{"number":"O-8","date":"2026-11-28T12:00:00Z","mileage":5,"postImmediately":true}`)
	require.Equal(t, 403, status, "nor filled in a new document")
	status, _ = hidden("GET", "/document/ext-orders?"+filter(`[{"field":"mileage","operator":"gt","value":100000}]`), "")
	require.Equal(t, 403, status, "a hidden field is no filter oracle")

	// The deletion mark keeps the extension.
	status, _ = call("POST", "/document/ext-orders/"+secondID+"/deletion-mark", `{"marked":true}`)
	require.Equal(t, 200, status)
	vehicle, _, _ = stored(secondID)
	require.Equal(t, "Z94-CB41", vehicle)
}

var extBrandDefinition = entity.Definition{Kind: entity.CatalogKind, Key: "ext_brand", Name: "ExtBrand", Route: "ext-brands", Table: "cat_ext_brands"}

type extBrand struct{ entity.Catalog }

func (extBrand) EntityDefinition() entity.Definition { return extBrandDefinition }

type extBrandLink struct {
	BrandID *id.ID `db:"brand_id" json:"brandId" meta:"label:Бренд,ref:brand_alias"`
}

type captureExtensionMetadata struct{ registry *metadata.Registry }

func (m *captureExtensionMetadata) RegisterRoutes(ctx v1.RouteContext) { m.registry = ctx.Metadata }

func TestExtensionReferences(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tenant := extensionTenant(t)
	scaffoldEntity(t, tenant, "ext_brand", "catalog", "--migration-version=10001")
	scaffoldEntity(t, tenant, "ext_probe", "catalog", "--migration-version=10002", "--hierarchical")
	scaffoldEntity(t, tenant, "ext_order", "document", "--migration-version=10003")
	ctx := context.Background()
	_, err := tenant.Pool.Exec(ctx, `
		ALTER TABLE cat_ext_probes ADD COLUMN article TEXT NOT NULL DEFAULT '';
		ALTER TABLE doc_ext_orders ADD COLUMN customer TEXT NOT NULL DEFAULT '';
		CREATE TABLE cat_ext_probes__shop (
			id UUID PRIMARY KEY REFERENCES cat_ext_probes(id) ON DELETE CASCADE,
			brand_id UUID REFERENCES cat_ext_brands(id));
		CREATE INDEX ON cat_ext_probes__shop (brand_id) WHERE brand_id IS NOT NULL;
		CREATE TABLE doc_ext_orders__shop (
			id UUID PRIMARY KEY REFERENCES doc_ext_orders(id) ON DELETE CASCADE,
			brand_id UUID CONSTRAINT order_brand REFERENCES cat_ext_brands(id));
		CREATE INDEX ON doc_ext_orders__shop (brand_id) WHERE brand_id IS NOT NULL;
		CREATE TABLE cat_ext_brands__shop (
			id UUID PRIMARY KEY REFERENCES cat_ext_brands(id) ON DELETE CASCADE,
			brand_id UUID REFERENCES cat_ext_brands(id));
		CREATE INDEX ON cat_ext_brands__shop (brand_id) WHERE brand_id IS NOT NULL
	`)
	require.NoError(t, err)

	reg := v1.NewFactoryRegistry()
	reg.RegisterCatalog(v1.Catalog[extBrand](metadata.Presentation{Singular: "Бренд", Plural: "Бренды"}).References("brand_alias"))
	reg.RegisterCatalog(v1.Catalog[extProbe](metadata.Presentation{Singular: "Деталь", Plural: "Детали"}))
	reg.RegisterDocument(v1.Document[extOrder](metadata.Presentation{Singular: "Заказ", Plural: "Заказы"}))
	reg.RegisterExtension(v1.Extend[extProbe, extBrandLink]("shop", "Магазин"))
	reg.RegisterExtension(v1.Extend[extOrder, extBrandLink]("shop", "Магазин"))
	reg.RegisterExtension(v1.Extend[extBrand, extBrandLink]("shop", "Магазин"))
	capture := &captureExtensionMetadata{}
	v1test.NewRouter(reg, capture)
	meta := capture.registry
	admin := appctx.UserContext{UserID: id.New().String(), IsAdmin: true, Roles: []string{"admin"}}
	router := extendedRouter(t, tenant, reg, meta, nil, admin, nil)
	call := extendedJSON(t, router)
	body := func(value any) string {
		t.Helper()
		data, err := json.Marshal(value)
		require.NoError(t, err)
		return string(data)
	}
	request := func(method, path string, want int, value any) map[string]any {
		t.Helper()
		data := ""
		if value != nil {
			data = body(value)
		}
		status, result := call(method, path, data)
		require.Equal(t, want, status, result)
		return result
	}
	const catalogs, documents, brands = "/catalog/ext-probes", "/document/ext-orders", "/catalog/ext-brands"
	brand := request("POST", brands, 201, map[string]any{"code": "B-1", "name": "Bosch"})
	brandID := brand["id"].(string)
	otherBrand := request("POST", brands, 201, map[string]any{"code": "B-2", "name": "Bosch"})
	otherID := otherBrand["id"].(string)
	brandDisplay := map[string]any{"id": brandID, "name": "Bosch", "code": "B-1"}
	assertBrand := func(row map[string]any) {
		t.Helper()
		require.Equal(t, brandID, row["brandId"])
		require.Equal(t, brandDisplay, row["brand"])
	}
	const date = "2026-11-28T10:00:00Z"
	part := request("POST", catalogs, 201, map[string]any{"code": "P-1", "name": "Фильтр", "brandId": brandID})
	order := request("POST", documents, 201, map[string]any{"number": "O-1", "date": date, "customer": "Иванов", "brandId": brandID})
	partPath, orderPath := catalogs+"/"+part["id"].(string), documents+"/"+order["id"].(string)

	for _, tt := range []struct {
		path, list, field string
		record, update    map[string]any
	}{
		{partPath, catalogs, "name", part, map[string]any{"code": "P-1", "name": "Фильтр"}},
		{orderPath, documents, "customer", order, map[string]any{"number": "O-1", "date": date, "customer": "Иванов"}},
	} {
		assertBrand(request("GET", tt.path, 200, nil))
		items := request("GET", tt.list, 200, nil)["items"].([]any)
		require.Len(t, items, 1)
		assertBrand(items[0].(map[string]any))
		assertBrand(tt.record)

		tt.update["version"] = tt.record["version"]
		unchanged := request("PUT", tt.path, 200, tt.update)
		assertBrand(unchanged)
		tt.update["version"] = unchanged["version"]
		original := tt.update[tt.field]
		tt.update[tt.field] = "Не записано"
		tt.update["brandId"] = id.Nil().String()
		request("PUT", tt.path, 400, tt.update)
		tt.update["brandId"] = id.New().String()
		failure := request("PUT", tt.path, 422, tt.update)
		require.Equal(t, "INVALID_REFERENCE", failure["code"])
		require.Equal(t, map[string]any{"field": "brandId"}, failure["details"])
		afterFailure := request("GET", tt.path, 200, nil)
		require.Equal(t, original, afterFailure[tt.field])
		require.Equal(t, unchanged["version"], afterFailure["version"])
		assertBrand(afterFailure)
		tt.update[tt.field] = original

		hiddenUser := appctx.UserContext{UserID: id.New().String(), IsAdmin: true, Roles: []string{"admin"}}
		entityKey := extProbeDefinition.Key
		if tt.list == documents {
			entityKey = extOrderDefinition.Key
		}
		hidden := extendedJSON(t, extendedRouter(t, tenant, reg, meta, nil, hiddenUser, map[string]*security.FieldPolicy{
			entityKey + ":read":  {AllowedFields: []string{"*", "-brand_id"}},
			entityKey + ":write": {AllowedFields: []string{"*", "-brand_id"}},
		}))
		status, masked := hidden("GET", tt.path, "")
		require.Equal(t, 200, status, masked)
		require.NotContains(t, masked, "brandId")
		require.NotContains(t, masked, "brand")
		tt.update["brandId"] = otherID
		status, _ = hidden("PUT", tt.path, body(tt.update))
		require.Equal(t, 403, status)
		tt.update["brandId"] = nil
		status, masked = hidden("PUT", tt.path, body(tt.update))
		require.Equal(t, 200, status, masked)
		assertBrand(request("GET", tt.path, 200, nil))

		tt.update["version"] = masked["version"]
		cleared := request("PUT", tt.path, 200, tt.update)
		require.Nil(t, cleared["brandId"])
		require.NotContains(t, cleared, "brand")
		tt.update["version"] = cleared["version"]
		tt.update["brandId"] = brandID
		assertBrand(request("PUT", tt.path, 200, tt.update))
	}

	tree := request("GET", catalogs+"/tree", 200, nil)["items"].([]any)
	require.Len(t, tree, 1)
	assertBrand(tree[0].(map[string]any)["data"].(map[string]any))
	for _, path := range []string{catalogs, documents} {
		export := extendedRequest(router, "POST", path+"/export-list", `{"columns":[{"key":"brandId","label":"Бренд"}]}`)
		require.Equal(t, 200, export.Code)
		xlsx, err := excelize.OpenReader(bytes.NewReader(export.Body.Bytes()))
		require.NoError(t, err)
		rows, err := xlsx.GetRows(xlsx.GetSheetName(0))
		require.NoError(t, err)
		require.NoError(t, xlsx.Close())
		require.Len(t, rows, 4)
		require.Equal(t, [][]string{{"Бренд"}, {"Bosch"}}, rows[2:])
	}

	clerk := appctx.UserContext{UserID: id.New().String(), Permissions: []string{extProbeDefinition.Permission() + ":read"}}
	clerkCall := extendedJSON(t, extendedRouter(t, tenant, reg, meta, nil, clerk, nil))
	status, inaccessible := clerkCall("GET", partPath, "")
	require.Equal(t, 200, status, inaccessible)
	require.Equal(t, brandID, inaccessible["brandId"])
	require.NotContains(t, inaccessible, "brand")

	for _, sql := range []string{
		`INSERT INTO cat_ext_probes (id, code, name) VALUES ($1, 'P-0', 'Без строки')`,
		`INSERT INTO doc_ext_orders (id, number, date, customer) VALUES ($1, 'O-0', '2026-11-27', 'Без строки')`,
	} {
		_, err = tenant.Pool.Exec(ctx, sql, id.New())
		require.NoError(t, err)
	}
	request("POST", catalogs, 201, map[string]any{"code": "P-2", "name": "Пустая ссылка", "brandId": nil})
	request("POST", documents, 201, map[string]any{"number": "O-2", "date": date, "brandId": nil})
	for _, tt := range []struct {
		operator filter.ComparisonType
		value    any
		want     []string
	}{
		{filter.Equal, brandID, []string{"1"}},
		{filter.InList, []string{brandID, otherID}, []string{"1"}},
		{filter.NotEqual, brandID, []string{"0", "2"}},
		{filter.IsNull, nil, []string{"0", "2"}},
		{filter.IsNotNull, nil, []string{"1"}},
	} {
		query := url.QueryEscape(body([]map[string]any{{"field": "brand_id", "operator": tt.operator, "value": tt.value}}))
		for _, list := range []struct{ path, key, prefix string }{{catalogs, "code", "P-"}, {documents, "number", "O-"}} {
			items := request("GET", list.path+"?limit=20&orderBy="+list.key+"&filter="+query, 200, nil)["items"].([]any)
			got := make([]string, 0, len(items))
			for _, item := range items {
				got = append(got, strings.TrimPrefix(item.(map[string]any)[list.key].(string), list.prefix))
			}
			require.Equal(t, tt.want, got, list.path+" "+string(tt.operator))
		}
	}

	t.Run("import", func(t *testing.T) {
		content := func(rows string) string { return base64.StdEncoding.EncodeToString([]byte(rows)) }
		preview := request("POST", catalogs+"/import/preview", 200, map[string]any{
			"fileName": "parts.csv", "content": content("Код;Бренд\nP-1;B-1\n"),
		})
		require.Contains(t, preview["fields"], map[string]any{"name": "brandId", "label": "Бренд", "reference": true, "required": false})
		load := func(rows string, mapping map[string]string) map[string]any {
			return request("POST", catalogs+"/import", 200, map[string]any{
				"fileName": "parts.csv", "content": content(rows), "mapping": mapping, "matchByCode": true,
			})
		}
		request("POST", brands, 201, map[string]any{"code": "B-3", "name": "Mann"})
		mapping := map[string]string{"Код": "code", "Бренд": "brandId"}
		for _, tt := range []struct{ text, displayKey string }{{"Mann", "name"}, {"B-1", "code"}} {
			result := load("Код;Бренд\nP-1;"+tt.text+"\n", mapping)
			require.Equal(t, true, result["applied"], result)
			require.EqualValues(t, 1, result["updated"])
			require.Equal(t, tt.text, request("GET", partPath, 200, nil)["brand"].(map[string]any)[tt.displayKey])
		}
		result := load("Код;Бренд\nP-1;Нет такого\nP-2;Bosch\n", mapping)
		require.Equal(t, false, result["applied"])
		errs := result["errors"].([]any)
		require.Len(t, errs, 2)
		require.Contains(t, errs[0].(map[string]any)["message"], "не найдено")
		require.Contains(t, errs[1].(map[string]any)["message"], "неоднозначно")
		result = load("Код;Наименование\nP-1;Фильтр (новое имя)\n", map[string]string{"Код": "code", "Наименование": "name"})
		require.Equal(t, true, result["applied"], result)
		assertBrand(request("GET", partPath, 200, nil))
		result = load("Код;Бренд\nP-1;\n", mapping)
		require.Equal(t, true, result["applied"], result)
		require.Nil(t, request("GET", partPath, 200, nil)["brandId"])
		result = load("Код;Бренд\nP-1;B-1\n", mapping)
		require.Equal(t, true, result["applied"], result)
	})

	posted := request("POST", orderPath+"/post", 200, nil)
	require.Equal(t, true, posted["posted"])
	request("PUT", brands+"/"+otherID, 200, map[string]any{"code": "B-2", "name": "Bosch", "brandId": brandID, "version": otherBrand["version"]})
	readCtx := readaccess.WithService(tenant.Context(admin), postgres.NewAuthorizedReadService(meta, nil))
	related := postgres.NewRelatedDocRepo(meta)
	relatedRequest := domain.RelatedDocumentsRequest{EntityName: extOrderDefinition.Name, EntityID: id.MustParse(order["id"].(string))}
	_, err = related.FindRelatedDocuments(readCtx, relatedRequest)
	require.NoError(t, err)
	target := domain.MarkedObjectRef{EntityName: extBrandDefinition.Name, EntityID: id.MustParse(brandID)}
	refs, err := postgres.NewRefFinderRepo(meta).FindReferences(readCtx, domain.FindReferencesRequest(target))
	require.NoError(t, err)
	wantSources := map[string]string{extProbeDefinition.Name: part["id"].(string), extOrderDefinition.Name: order["id"].(string), extBrandDefinition.Name: otherID}
	require.Len(t, refs, len(wantSources))
	for _, ref := range refs {
		require.Equal(t, wantSources[ref.SourceEntityName], ref.SourceID.String())
		require.Equal(t, "brandId", ref.SourceField)
		require.Equal(t, ref.SourceEntityName == extOrderDefinition.Name, ref.Posted)
	}

	mark := func(path string) { request("POST", path+"/deletion-mark", 200, map[string]bool{"marked": true}) }
	mark(brands + "/" + brandID)
	deleter := postgres.NewMarkedObjectsRepo(meta, nil)
	result, err := deleter.DeleteMarked(readCtx, []domain.MarkedObjectRef{target})
	require.NoError(t, err)
	require.Equal(t, 1, result.Skipped)

	// Select both catalog owners so the posted document is the sole blocker.
	mark(partPath)
	mark(brands + "/" + otherID)
	selected := []domain.MarkedObjectRef{
		target,
		{EntityName: extProbeDefinition.Name, EntityID: id.MustParse(part["id"].(string))},
		{EntityName: extBrandDefinition.Name, EntityID: id.MustParse(otherID)},
	}
	plan, err := deleter.PlanDeletion(readCtx, selected)
	require.NoError(t, err)
	index := slices.IndexFunc(plan.Items, func(item domain.MarkedObject) bool { return item.EntityID == target.EntityID })
	require.GreaterOrEqual(t, index, 0)
	plannedBrand := plan.Items[index]
	require.Equal(t, domain.DeletionBlocked, plannedBrand.Status)
	require.Equal(t, domain.BlockLiveReference, plannedBrand.Reason)
	require.Len(t, plannedBrand.References, 3)
	for _, ref := range plannedBrand.References {
		require.Equal(t, "brandId", ref.SourceField)
		require.Contains(t, []string{domain.SourceKindCatalog, domain.SourceKindDocument}, ref.SourceEntityType)
	}
	require.NotNil(t, plannedBrand.BlockedBy)
	require.Equal(t, relatedRequest.EntityName, plannedBrand.BlockedBy.SourceEntityName)
	require.Equal(t, relatedRequest.EntityID, plannedBrand.BlockedBy.SourceID)
	require.Equal(t, domain.SourceKindDocument, plannedBrand.BlockedBy.SourceEntityType)
	require.True(t, plannedBrand.BlockedBy.SourcePosted)

	reposted := request("PUT", orderPath+"/repost", 200, map[string]any{"number": "O-1", "date": date, "version": posted["version"], "brandId": nil})
	require.Equal(t, true, reposted["posted"])
	require.Nil(t, reposted["brandId"])
	require.NotContains(t, reposted, "brand")
	_, err = related.FindRelatedDocuments(readCtx, relatedRequest)
	require.NoError(t, err)

	unposted := request("POST", orderPath+"/unpost", 200, nil)
	require.Equal(t, false, unposted["posted"])
	restored := request("PUT", orderPath, 200, map[string]any{"number": "O-1", "date": date, "version": unposted["version"], "brandId": brandID})
	require.Equal(t, brandID, restored["brandId"])
	mark(orderPath)
	selected = append(selected, domain.MarkedObjectRef(relatedRequest))
	result, err = deleter.DeleteMarked(readCtx, selected)
	require.NoError(t, err)
	require.Equal(t, 4, result.Deleted, result.Items)

	a := request("POST", brands, 201, map[string]any{"code": "A", "name": "A"})
	b := request("POST", brands, 201, map[string]any{"code": "B", "name": "B", "brandId": a["id"]})
	aID, bID := a["id"].(string), b["id"].(string)
	request("PUT", brands+"/"+aID, 200, map[string]any{"code": "A", "name": "A", "version": a["version"], "brandId": bID})
	mark(brands + "/" + aID)
	mark(brands + "/" + bID)
	result, err = deleter.DeleteMarked(readCtx, []domain.MarkedObjectRef{
		{EntityName: extBrandDefinition.Name, EntityID: id.MustParse(aID)},
		{EntityName: extBrandDefinition.Name, EntityID: id.MustParse(bID)},
	})
	require.NoError(t, err)
	require.Equal(t, 2, result.Deleted, result.Items)
}

// scaffoldCatalog creates the table of a catalog with the scaffold's migration.
func scaffoldCatalog(t *testing.T, tenant *testsupport.SecurityTenant, name string) {
	t.Helper()
	scaffoldEntity(t, tenant, name, "catalog")
}

// scaffoldEntity creates the table of a catalog or a document (kind) with
// the scaffold's migration.
func scaffoldEntity(t *testing.T, tenant *testsupport.SecurityTenant, name, kind string, options ...string) {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("pgx", tenant.Pool.Config().ConnConfig.ConnString())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	root := t.TempDir()
	require.NoError(t, run(append([]string{"--name", name, "--type", kind}, options...), root, io.Discard))
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS(filepath.Join(root, "db", "extensions", name)), goose.WithTableName(migration.ExtensionsVersionTable), goose.WithAllowOutofOrder(true))
	require.NoError(t, err)
	_, err = provider.Up(ctx)
	require.NoError(t, err)
}

func extensionTenant(t *testing.T) *testsupport.SecurityTenant {
	t.Helper()
	return testsupport.NewSecurityTenants(t)[0]
}

// serveExtended mounts the catalogs of models from reg on a router that reads
// as principal under policies, and returns a JSON caller.
func serveExtended(t *testing.T, tenant *testsupport.SecurityTenant, reg *v1.FactoryRegistry, models []declaredModel, principal appctx.UserContext, policies map[string]*security.FieldPolicy) func(method, path, body string) (int, map[string]any) {
	t.Helper()
	metaReg := metadata.NewRegistry()
	served := map[string]bool{}
	for _, entry := range models {
		kind := metadata.TypeCatalog
		if entry.def.Kind == entity.DocumentKind {
			kind = metadata.TypeDocument
		}
		def := metadata.Inspect(entry.model, entry.def.Name, kind)
		def.Key, def.TableName, def.ReadPermission = entry.def.Key, entry.def.Table, entry.def.Permission()+":read"
		metaReg.Register(def)
		served[entry.def.Key] = true
	}
	return extendedJSON(t, extendedRouter(t, tenant, reg, metaReg, served, principal, policies))
}

func extendedRouter(t *testing.T, tenant *testsupport.SecurityTenant, reg *v1.FactoryRegistry, metaReg *metadata.Registry, served map[string]bool, principal appctx.UserContext, policies map[string]*security.FieldPolicy) *gin.Engine {
	t.Helper()
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(engine.Stop)
	reads := postgres.NewAuthorizedReadService(metaReg, engine)
	_, err = tenant.Pool.Exec(context.Background(), `INSERT INTO auth_users(id,email,password_hash) VALUES($1,$2,'fixture')`, principal.UserID, principal.UserID+"@extended.test")
	require.NoError(t, err)
	permissions := make(map[string]struct{}, len(principal.Permissions))
	for _, permission := range principal.Permissions {
		permissions[permission] = struct{}{}
	}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		requestCtx := readaccess.WithService(tenant.Context(principal), reads)
		c.Request = c.Request.WithContext(security.WithFieldPolicies(requestCtx, policies))
		c.Set("permissions_set", permissions)
		c.Next()
	})
	router.Use(middleware.ErrorHandler())
	base := handlers.NewBaseHandler()
	for _, catalog := range reg.Catalogs() {
		if served == nil || served[catalog.EntityDefinition().Key] {
			v1.RegisterCatalogRoutes(router.Group("/catalog/"+catalog.RoutePrefix()), catalog.Build(v1.CatalogDeps{BaseHandler: base, Numerator: numerator.Noop()}), catalog.Permission())
		}
	}
	for _, document := range reg.Documents() {
		if served == nil || served[document.EntityDefinition().Key] {
			v1.RegisterDocumentRoutes(router.Group("/document/"+document.RoutePrefix()), document.Build(v1.DocumentDeps{BaseHandler: base, Numerator: numerator.Noop(), PostingEngine: posting.NewEngine(nil)}),
				document.Permission(), document.(v1.DocumentCapabilitiesProvider).DocumentCapabilities())
		}
	}
	return router
}

func extendedJSON(t *testing.T, router http.Handler) func(method, path, body string) (int, map[string]any) {
	t.Helper()
	return func(method, path, body string) (int, map[string]any) {
		t.Helper()
		rec := extendedRequest(router, method, path, body)
		var out map[string]any
		if rec.Body.Len() > 0 {
			_ = json.Unmarshal(rec.Body.Bytes(), &out)
		}
		return rec.Code, out
	}
}

func extendedRequest(router http.Handler, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	return rec
}
