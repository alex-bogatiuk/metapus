//go:build integration

package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

var importRegionDefinition = entity.Definition{Kind: entity.CatalogKind, Key: "import_region", Name: "ImportRegion", Route: "import-regions", Table: "cat_import_regions",
	Hierarchy: entity.CatalogMeta{Hierarchical: true, HierarchyType: entity.HierarchyItemsOnly}}

// importRegion is a catalog whose every item may hold others (items_only).
type importRegion struct{ entity.Catalog }

func (importRegion) EntityDefinition() entity.Definition { return importRegionDefinition }

// serveHierarchy generates the tables of the import catalogs and of an
// items_only catalog and serves them.
func serveHierarchy(t *testing.T) (*testsupport.SecurityTenant, func(method, path, body string) (int, map[string]any)) {
	t.Helper()
	tenant, reg, models := declareHierarchy(t)
	return tenant, serveDeclared(t, tenant, reg, models)
}

// declareHierarchy generates and registers the import catalogs and an
// items_only catalog without serving them.
func declareHierarchy(t *testing.T) (*testsupport.SecurityTenant, *v1.FactoryRegistry, []declaredModel) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	tenant := testsupport.NewSecurityTenants(t)[0]
	ctx := context.Background()
	db, err := sql.Open("pgx", tenant.Pool.Config().ConnConfig.ConnString())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	root := t.TempDir()
	for _, args := range [][]string{{"--name", "import_unit"}, {"--name", "import_item", "--hierarchical"}, {"--name", "import_region", "--hierarchical"}} {
		require.NoError(t, run(args, root, io.Discard))
		provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS(filepath.Join(root, "db", "extensions", args[1])), goose.WithTableName(migration.ExtensionsVersionTable), goose.WithAllowOutofOrder(true))
		require.NoError(t, err)
		_, err = provider.Up(ctx)
		require.NoError(t, err)
	}
	_, err = tenant.Pool.Exec(ctx, `ALTER TABLE cat_import_items ADD COLUMN article TEXT NOT NULL DEFAULT '',
		ADD COLUMN unit_id UUID REFERENCES cat_import_units(id), ADD COLUMN weight INT NOT NULL DEFAULT 0`)
	require.NoError(t, err)
	reg := v1.NewFactoryRegistry()
	reg.RegisterCatalog(v1.Catalog[importUnit](metadata.Presentation{Singular: "Единица", Plural: "Единицы"}))
	reg.RegisterCatalog(v1.Catalog[importItem](metadata.Presentation{Singular: "Номенклатура", Plural: "Номенклатура"}))
	reg.RegisterCatalog(v1.Catalog[importRegion](metadata.Presentation{Singular: "Регион", Plural: "Регионы"}))
	return tenant, reg, []declaredModel{{importUnit{}, importUnitDefinition}, {importItem{}, importItemDefinition}, {importRegion{}, importRegionDefinition}}
}

// TestCatalogFolderFlagHTTP: over HTTP a stored group stays a group (an
// omitted isFolder is refused, not taken as an item), an item stays an item,
// and an item's parent comes with its name.
func TestCatalogFolderFlagHTTP(t *testing.T) {
	tenant, call := serveHierarchy(t)
	ctx := context.Background()
	status, unit := call("POST", "/catalog/import-units", `{"code":"PCS","name":"шт"}`)
	require.Equal(t, 201, status, unit)
	unitID := unit["id"].(string)
	status, group := call("POST", "/catalog/import-items", `{"code":"G-1","name":"Масла","isFolder":true,"unitId":"`+unitID+`"}`)
	require.Equal(t, 201, status, group)
	groupID := group["id"].(string)
	status, item := call("POST", "/catalog/import-items", `{"code":"IT-1","name":"Масло 5W-30","parentId":"`+groupID+`","unitId":"`+unitID+`"}`)
	require.Equal(t, 201, status, item)
	itemID := item["id"].(string)

	status, read := call("GET", "/catalog/import-items/"+itemID, "")
	require.Equal(t, 200, status, read)
	require.Equal(t, "Масла", read["parent"].(map[string]any)["name"], "an item's parent comes with its name")
	status, list := call("GET", "/catalog/import-items?limit=10", "")
	require.Equal(t, 200, status, list)
	listed := map[string]any{}
	for _, row := range list["items"].([]any) {
		listed[row.(map[string]any)["code"].(string)] = row.(map[string]any)["parent"]
	}
	require.Equal(t, "Масла", listed["IT-1"].(map[string]any)["name"])
	require.Nil(t, listed["G-1"], "a root has no parent")

	put := func(path, body string) (int, map[string]any) {
		_, stored := call("GET", path, "")
		return call("PUT", path, fmt.Sprintf(body, stored["version"]))
	}
	status, refused := put("/catalog/import-items/"+groupID, `{"code":"G-1","name":"Масла","unitId":"`+unitID+`","version":%v}`)
	require.Equal(t, 400, status, refused)
	require.Equal(t, "isFolder", refused["details"].(map[string]any)["field"])
	var folder bool
	require.NoError(t, tenant.Pool.QueryRow(ctx, "SELECT is_folder FROM cat_import_items WHERE id=$1", groupID).Scan(&folder))
	require.True(t, folder, "an omitted isFolder leaves the group a group")
	// An empty group (the case that used to turn into an item) is refused too.
	status, empty := call("POST", "/catalog/import-items", `{"code":"G-E","name":"Пустая","isFolder":true,"unitId":"`+unitID+`"}`)
	require.Equal(t, 201, status, empty)
	emptyID := empty["id"].(string)
	status, refused = put("/catalog/import-items/"+emptyID, `{"code":"G-E","name":"Пустая","unitId":"`+unitID+`","version":%v}`)
	require.Equal(t, 400, status, refused)
	require.Equal(t, "isFolder", refused["details"].(map[string]any)["field"])
	require.NoError(t, tenant.Pool.QueryRow(ctx, "SELECT is_folder FROM cat_import_items WHERE id=$1", emptyID).Scan(&folder))
	require.True(t, folder, "an empty group stays a group")
	status, renamed := put("/catalog/import-items/"+groupID, `{"code":"G-1","name":"Масла и смазки","isFolder":true,"unitId":"`+unitID+`","version":%v}`)
	require.Equal(t, 200, status, renamed)
	status, refused = put("/catalog/import-items/"+itemID, `{"code":"IT-1","name":"Масло","isFolder":true,"parentId":"`+groupID+`","unitId":"`+unitID+`","version":%v}`)
	require.Equal(t, 400, status, refused)
	require.Equal(t, "isFolder", refused["details"].(map[string]any)["field"])
}

// TestCatalogImportHierarchy: a file names a parent as its catalog's
// hierarchy allows (a group of a catalog of groups, any item of items_only),
// and loading by code keeps a stored group a group.
func TestCatalogImportHierarchy(t *testing.T) {
	_, call := serveHierarchy(t)
	file := func(text string) string { return base64.StdEncoding.EncodeToString([]byte(text)) }
	body := func(v any) string {
		data, err := json.Marshal(v)
		require.NoError(t, err)
		return string(data)
	}
	status, unit := call("POST", "/catalog/import-units", `{"code":"PCS","name":"шт"}`)
	require.Equal(t, 201, status, unit)
	status, group := call("POST", "/catalog/import-items", `{"code":"G-1","name":"Масла","isFolder":true,"unitId":"`+unit["id"].(string)+`"}`)
	require.Equal(t, 201, status, group)

	suggest := func(path, content string) map[string]any {
		status, preview := call("POST", path+"/import/preview", body(map[string]any{"fileName": "rows.csv", "content": content}))
		require.Equal(t, 200, status, preview)
		suggested := map[string]any{}
		for _, c := range preview["columns"].([]any) {
			column := c.(map[string]any)
			suggested[column["header"].(string)] = column["field"]
		}
		return suggested
	}
	require.Equal(t, "parentId", suggest("/catalog/import-items", file("Код;Наименование;Группа\nX;Y;\n"))["Группа"])
	regions := file("Код;Наименование;Родитель\nR-1;Сибирь;\nR-2;Новосибирская область;Сибирь\n")
	require.Equal(t, "parentId", suggest("/catalog/import-regions", regions)["Родитель"], "items_only names the column «Родитель»")

	status, first := call("POST", "/catalog/import-regions/import", body(map[string]any{"fileName": "rows.csv", "content": file("Код;Наименование\nR-1;Сибирь\n"),
		"mapping": map[string]string{"Код": "code", "Наименование": "name"}}))
	require.Equal(t, 200, status, first)
	require.Equal(t, true, first["applied"], first)
	status, nested := call("POST", "/catalog/import-regions/import", body(map[string]any{"fileName": "rows.csv", "content": file("Код;Наименование;Родитель\nR-2;Новосибирская область;Сибирь\n"),
		"mapping": map[string]string{"Код": "code", "Наименование": "name", "Родитель": "parentId"}}))
	require.Equal(t, 200, status, nested)
	require.Equal(t, true, nested["applied"], "an item of items_only is a parent: %v", nested)

	mapping := map[string]string{"Код": "code", "Наименование": "name", "Это группа": "isFolder"}
	load := func(text string) map[string]any {
		status, result := call("POST", "/catalog/import-items/import", body(map[string]any{"fileName": "rows.csv", "content": file(text), "mapping": mapping, "matchByCode": true}))
		require.Equal(t, 200, status, result)
		return result
	}
	kept := load("Код;Наименование;Это группа\nG-1;Масла и смазки;да\n")
	require.Equal(t, true, kept["applied"], kept)
	require.Equal(t, float64(1), kept["updated"])
	cleared := load("Код;Наименование;Это группа\nG-1;Масла;\n")
	require.Equal(t, false, cleared["applied"], "an empty mapped cell writes «no»: a stored group cannot become an item")
	row := cleared["errors"].([]any)[0].(map[string]any)
	require.Equal(t, float64(2), row["line"])
	require.Equal(t, "Это группа", row["column"])
	require.Contains(t, row["message"], "group")

	// Without the column the stored flag is kept.
	mapping = map[string]string{"Код": "code", "Наименование": "name"}
	unmapped := load("Код;Наименование\nG-1;Масла\n")
	require.Equal(t, true, unmapped["applied"], unmapped)
	require.Equal(t, float64(1), unmapped["updated"])

	// A parent of a catalog of groups is a group: an item named there is not found.
	status, item := call("POST", "/catalog/import-items", `{"code":"IT-9","name":"Масло 0W-20","unitId":"`+unit["id"].(string)+`"}`)
	require.Equal(t, 201, status, item)
	status, intoItem := call("POST", "/catalog/import-items/import", body(map[string]any{"fileName": "rows.csv",
		"content": file("Код;Наименование;Группа;Единица\nIT-10;Новое;Масло 0W-20;PCS\n"),
		"mapping": map[string]string{"Код": "code", "Наименование": "name", "Группа": "parentId", "Единица": "unitId"}}))
	require.Equal(t, 200, status, intoItem)
	require.Equal(t, false, intoItem["applied"], intoItem)
	require.Contains(t, fmt.Sprint(intoItem["errors"]), "нет группы «Масло 0W-20»")
}

// TestCatalogImportParentAccess: a file names a group the way its reader
// sees the catalog. Groups CEL hides do not crowd out a visible one of the
// same name, and a profile that hides «Группа» cannot look groups up.
func TestCatalogImportParentAccess(t *testing.T) {
	tenant, reg, models := declareHierarchy(t)
	admin := serveDeclared(t, tenant, reg, models)
	status, unit := admin("POST", "/catalog/import-units", `{"code":"PCS","name":"шт"}`)
	require.Equal(t, 201, status, unit)
	unitID := unit["id"].(string)
	// Ids are time-ordered: the hidden groups come first in id order.
	for _, code := range []string{"H-1", "H-2", "G-VIS"} {
		status, group := admin("POST", "/catalog/import-items", `{"code":"`+code+`","name":"Масла","isFolder":true,"unitId":"`+unitID+`"}`)
		require.Equal(t, 201, status, group)
	}
	reader := appctx.UserContext{UserID: id.New().String(), Permissions: []string{
		"catalog:import_item:read", "catalog:import_item:create", "catalog:import_item:update", "catalog:import_unit:read"}}
	hideH := func(ctx context.Context) context.Context {
		return security.WithPolicyRules(ctx, []security.PolicyRule{&security_profile.PolicyRule{ID: id.New(), EntityName: "import_item",
			Actions: []string{"read"}, Expression: `doc.code.startsWith("H-")`, Effect: security_profile.EffectDeny, Priority: 100, Enabled: true}})
	}
	file := base64.StdEncoding.EncodeToString([]byte("Код;Наименование;Группа;Единица\nN-1;Новое масло;Масла;PCS\n"))
	body := `{"fileName":"rows.csv","content":"` + file + `","mapping":{"Код":"code","Наименование":"name","Группа":"parentId","Единица":"unitId"}}`

	call := serveDeclaredAs(t, tenant, reg, models, reader, hideH)
	status, result := call("POST", "/catalog/import-items/import", body)
	require.Equal(t, 200, status, result)
	require.Equal(t, true, result["applied"], "the visible group is found past the hidden ones: %v", result)
	status, list := admin("GET", "/catalog/import-items?search=N-1&limit=5", "")
	require.Equal(t, 200, status, list)
	items := list["items"].([]any)
	require.Len(t, items, 1)
	require.Equal(t, "G-VIS", items[0].(map[string]any)["parent"].(map[string]any)["code"])

	noFolder := func(ctx context.Context) context.Context {
		return security.WithFieldPolicies(ctx, map[string]*security.FieldPolicy{
			"import_item:read": {EntityName: "import_item", Action: "read", AllowedFields: []string{"*", "-is_folder"}}})
	}
	second := reader
	second.UserID = id.New().String()
	call = serveDeclaredAs(t, tenant, reg, models, second, noFolder)
	status, result = call("POST", "/catalog/import-items/import", strings.Replace(body, file, base64.StdEncoding.EncodeToString([]byte("Код;Наименование;Группа;Единица\nN-2;Другое масло;Масла;PCS\n")), 1))
	require.Equal(t, 200, status, result)
	require.Equal(t, false, result["applied"], "a hidden «Группа» does not tell groups from items: %v", result)
	require.Contains(t, fmt.Sprint(result["errors"]), "признака группы")
}
