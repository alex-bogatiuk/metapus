//go:build integration

package sdktest

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	reportcontract "github.com/alex-bogatiuk/metapus/internal/domain/reports/contract"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// CheckFilters verifies, in a fresh tenant of cfg, that the server applies every
// filter its lists and reports offer: each field of each catalog, document,
// register and dataset, and each field behind their references. A field of the
// record itself or of the object it names is tried by the operators the panel
// has for its type, a further one, which differs only by its path, by one; a
// reference to a hierarchical catalog is also compared with a group. Every option
// is enabled: a disabled one offers nothing to check.
func CheckFilters(t *testing.T, cfg configuration.Configuration) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	assembled, err := Assemble(cfg)
	require.NoError(t, err)
	reg := Compose(assembled)
	db, meta := NewTenant(t, cfg), BuildReadRegistry(reg)
	ctx := WithReadService(db.AdminContext(), NewAuthorizedReadService(meta, nil))
	for _, declared := range reg.DeclaredOptions() {
		_, err := db.Pool.Exec(ctx, `INSERT INTO sys_functional_options (key, enabled) VALUES ($1, TRUE)`, declared.Option.Key())
		require.NoError(t, err)
	}
	router := gin.New()
	router.Use(ErrorHandler())
	EntityRoutes(router.Group(""), reg, meta, nil)
	ReportRoutes(router.Group("/reports"), reg, meta, nil)
	call := func(method, path string, body any) *httptest.ResponseRecorder {
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		request := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(raw))
		request.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, request)
		return rec
	}
	read := func(path string, into any) {
		response := call("GET", path, nil)
		require.Equal(t, http.StatusOK, response.Code, "%s: %s", path, response.Body)
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), into))
	}
	checked, grouped := map[int]int{}, 0
	// check tries the field key behind passed references of source.
	check := func(source, key, fieldType string, hierarchy *metadata.HierarchyRule, passed int, run func(filter.Item) *httptest.ResponseRecorder) {
		predicates := samplePredicates(fieldType)
		if passed > 1 {
			predicates = map[filter.ComparisonType]any{filter.IsNotNull: nil}
		}
		if hierarchy != nil {
			predicates[filter.InHierarchy], predicates[filter.NotInHierarchy] = id.New(), id.New()
			grouped++
		}
		for operator, value := range predicates {
			if response := run(filter.Item{Field: key, FieldType: fieldType, Operator: operator, Value: value}); response.Code != http.StatusOK {
				t.Errorf("%s offers a filter by %s, but %s %q is refused: %d %s", source, key, operator, value, response.Code, response.Body)
			}
			checked[passed]++
		}
	}

	for _, def := range meta.List() {
		path := "/" + string(def.Type) + "/" + def.RoutePrefix
		if def.Type == metadata.TypeRegister {
			path = "/registers/" + def.Key + "/records"
		} else if def.Capabilities != nil && !def.Capabilities.List {
			continue
		}
		list := func(item filter.Item) *httptest.ResponseRecorder {
			item.Field = entity.SnakeCase(item.Field)
			raw, err := json.Marshal([]filter.Item{item})
			require.NoError(t, err)
			return call("GET", path+"?limit=1&filter="+url.QueryEscape(string(raw)), nil)
		}
		var walk func(prefix string, fields []metadata.FilterFieldMeta, passed int)
		walk = func(prefix string, fields []metadata.FilterFieldMeta, passed int) {
			for _, field := range fields {
				key := prefix + field.Key
				check(def.Key, key, field.FieldType, field.RefHierarchy, passed, list)
				inner := field.RefFields
				if field.HasRefFields {
					read("/meta/"+def.Key+"/filters?path="+url.QueryEscape(key), &inner)
					require.NotEmpty(t, inner, "%s opens %s", def.Key, key)
				}
				walk(key+".", inner, passed+1)
			}
		}
		var fields []metadata.FilterFieldMeta
		read("/meta/"+def.Key+"/filters", &fields)
		walk("", fields, 0)
	}

	for _, dataset := range reg.Datasets() {
		report := func(item filter.Item) *httptest.ResponseRecorder {
			return call("POST", "/reports/"+dataset.Key, map[string]any{"filters": map[string]any{}, "advancedFilters": []filter.Item{item}, "limit": 1})
		}
		var walk func(nodes []reportcontract.FieldTreeNode, passed int)
		walk = func(nodes []reportcontract.FieldTreeNode, passed int) {
			for _, node := range nodes {
				if passed == 0 && node.Kind == string(schema.FieldMeasure) {
					continue // a computed total is no filter
				}
				check("report "+dataset.Key, node.Key, reportFilterType(node.Type), node.RefHierarchy, passed, report)
				walk(node.Children, passed+1)
			}
		}
		var description reportcontract.ReportMeta
		read("/reports/"+dataset.Key+"/metadata", &description)
		walk(description.AvailableFields, 0)
	}
	require.NotZero(t, checked[0])
	require.NotZero(t, grouped, "the counterparties of the platform have groups")
	t.Logf("requests by the references passed: %v; references filtered by a group: %d", checked, grouped)
}

// reportFilterType is the filter type the panel gives a field of a report.
func reportFilterType(fieldType string) string {
	switch fieldType {
	case "text":
		return "string"
	case "integer", "quantity":
		return "number"
	case "datetime":
		return "date"
	case "ref":
		return "reference"
	}
	return fieldType
}

// samplePredicates are the operators the panel offers for a field type, one of
// each kind, with a value it accepts.
func samplePredicates(fieldType string) map[filter.ComparisonType]any {
	predicates := map[filter.ComparisonType]any{filter.IsNull: nil, filter.IsNotNull: nil}
	switch fieldType {
	case "string":
		predicates[filter.Contains], predicates[filter.NotContains], predicates[filter.Equal] = "а", "а", "а"
	case "number", "money":
		predicates[filter.Equal], predicates[filter.GreaterOrEqual] = "1", "1"
	case "date":
		predicates[filter.NotEqual], predicates[filter.LessOrEqual] = "2026-12-01", "2026-12-01"
	case "boolean":
		return map[filter.ComparisonType]any{filter.Equal: true}
	case "reference":
		predicates[filter.Equal], predicates[filter.NotInList] = id.New(), []id.ID{id.New()}
	case "enum":
		predicates[filter.Equal], predicates[filter.NotInList] = "x", []string{"x"}
	}
	return predicates
}
