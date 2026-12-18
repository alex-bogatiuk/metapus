package v1

import (
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// TestAutoShapeHierarchy: the write contract follows the hierarchy mode (a
// flat catalog has neither parentId nor isFolder, items_only no isFolder),
// and a hierarchical catalog's parent is presented like any reference.
func TestAutoShapeHierarchy(t *testing.T) {
	cases := map[string]struct {
		meta    entity.CatalogMeta
		fields  []string
		refKeys []string
	}{
		"flat":             {entity.CatalogMeta{}, []string{"Code", "Name", "Attributes", "Plate", "Mileage"}, nil},
		"items only":       {entity.CatalogMeta{Hierarchical: true, HierarchyType: entity.HierarchyItemsOnly}, []string{"Code", "Name", "ParentID", "Attributes", "Plate", "Mileage"}, []string{"auto_probe"}},
		"groups and items": {entity.CatalogMeta{Hierarchical: true, HierarchyType: entity.HierarchyGroupsAndItems, FolderAsParentOnly: true}, []string{"Code", "Name", "ParentID", "IsFolder", "Attributes", "Plate", "Mileage"}, []string{"auto_probe"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			def := autoProbeDefinition
			def.Hierarchy = c.meta
			shape, err := deriveAutoShape(reflect.TypeFor[autoProbe](), def)
			require.NoError(t, err)
			require.Equal(t, c.fields, shape.writable)
			var keys []string
			for _, ref := range shape.refs {
				require.Equal(t, "ParentID", ref.field)
				keys = append(keys, ref.key)
			}
			require.Equal(t, c.refKeys, keys)
			_, parent := shape.read.FieldByName("ParentRef")
			require.Equal(t, c.meta.Hierarchical, parent, "a hierarchical catalog's response carries parent: {id, name, code}")
			// Without a registry the catalog still knows its own table.
			route := &autoRegistry{}
			want := map[string]string{}
			if c.meta.Hierarchical {
				want["auto_probe"] = "cat_auto_probes"
			}
			require.Equal(t, want, route.referenceTables(shape))
		})
	}
}

var hierarchyProbeDefinition = entity.Definition{Kind: entity.CatalogKind, Key: "hierarchy_probe", Name: "HierarchyProbe", Route: "hierarchy-probes", Table: "cat_hierarchy_probes",
	Hierarchy: entity.CatalogMeta{Hierarchical: true, HierarchyType: entity.HierarchyGroupsAndItems, FolderAsParentOnly: true}}

type hierarchyProbe struct {
	entity.Catalog
	Note string `db:"note" json:"note"`
}

func (hierarchyProbe) EntityDefinition() entity.Definition { return hierarchyProbeDefinition }

var itemsProbeDefinition = entity.Definition{Kind: entity.CatalogKind, Key: "items_probe", Name: "ItemsProbe", Route: "items-probes", Table: "cat_items_probes",
	Hierarchy: entity.CatalogMeta{Hierarchical: true, HierarchyType: entity.HierarchyItemsOnly}}

// itemsProbe is a catalog whose items hold items (items_only).
type itemsProbe struct{ entity.Catalog }

func (itemsProbe) EntityDefinition() entity.Definition { return itemsProbeDefinition }

// probeRegion is an extension's field; the hierarchy mode leaves it alone.
type probeRegion struct {
	Region string `db:"region" json:"region" meta:"label:Регион"`
}

// TestCatalogHierarchyMetadata: the form registry (/meta), navigation
// summaries (/meta/entities), the read registry of reports and the FLS
// vocabulary agree on a catalog's hierarchy.
func TestCatalogHierarchyMetadata(t *testing.T) {
	gin.SetMode(gin.TestMode)
	reg := NewFactoryRegistry()
	reg.RegisterCatalog(Catalog[autoProbe](metadata.Presentation{Singular: "Проба"}))
	reg.RegisterCatalog(Catalog[hierarchyProbe](metadata.Presentation{Singular: "Иерархия"}))
	reg.RegisterCatalog(Catalog[itemsProbe](metadata.Presentation{Singular: "Элементы"}))
	reg.RegisterExtension(Extend[autoProbe, probeRegion]("regions", "Регионы"))
	reg.RegisterExtension(Extend[hierarchyProbe, probeRegion]("regions", "Регионы"))
	reg.RegisterExtension(Extend[itemsProbe, probeRegion]("regions", "Регионы"))
	ResolvePoints(reg)
	router, meta := gin.New(), metadata.NewRegistry()
	registerCatalogRoutes(router.Group(""), RouterConfig{}, reg, meta, nil)
	registerMetaRoutes(router.Group(""), meta)
	get := func(path string, into any) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		require.Equal(t, 200, rec.Code, rec.Body.String())
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), into))
	}
	reads := BuildReadRegistry(reg)

	rule := &metadata.HierarchyRule{Type: entity.HierarchyGroupsAndItems, FolderParentOnly: true}
	itemsRule := &metadata.HierarchyRule{Type: entity.HierarchyItemsOnly}
	for name, want := range map[string]*metadata.HierarchyRule{"AutoProbe": nil, "HierarchyProbe": rule, "ItemsProbe": itemsRule} {
		groups := want != nil && want.Type == entity.HierarchyGroupsAndItems
		var wire metadata.EntityDef
		get("/meta/"+name, &wire)
		formDef, _ := meta.Get(name)
		readDef, ok := reads.Get(name)
		require.True(t, ok, name)
		for source, def := range map[string]metadata.EntityDef{"wire": wire, "form": formDef, "read": readDef} {
			require.Equal(t, want, def.Hierarchy, "%s %s", name, source)
			names := map[string]metadata.FieldDef{}
			for _, field := range def.Fields {
				names[field.Name] = field
			}
			_, parent := names["parentId"]
			_, folder := names["isFolder"]
			require.Equal(t, want != nil, parent, "%s %s parentId", name, source)
			require.Equal(t, groups, folder, "%s %s isFolder", name, source)
			region, ok := names["region"]
			require.True(t, ok, "%s %s keeps the extension's field", name, source)
			if source != "wire" { // the wire does not carry Extension
				require.NotNil(t, region.Extension, "%s %s", name, source)
			}
			if want != nil {
				require.Equal(t, "parent", names["parentId"].ReferenceType, "%s %s keeps the self-reference marker", name, source)
			}
		}
		policy, _, ok := reads.FieldPolicyVocabulary(wire.Key)
		require.True(t, ok)
		require.Equal(t, want != nil, policy["parent_id"], "%s FLS parent_id", name)
		require.Equal(t, groups, policy["is_folder"], "%s FLS is_folder", name)
		require.True(t, policy["region"], "%s FLS region", name)
	}

	// Only a hierarchical catalog serves a tree.
	trees := map[string]bool{}
	for _, route := range router.Routes() {
		if strings.HasSuffix(route.Path, "/tree") {
			trees[route.Path] = true
		}
	}
	require.Len(t, trees, 2, "%v", trees)
	for path := range trees {
		require.NotContains(t, path, "auto-probes", "a flat catalog has no tree")
	}

	var summaries []dto.EntitySummaryResponse
	get("/meta/entities", &summaries)
	found := map[string]*metadata.HierarchyRule{}
	for _, summary := range summaries {
		found[summary.Key] = summary.Hierarchy
	}
	require.Contains(t, found, "auto_probe")
	require.Nil(t, found["auto_probe"])
	require.Equal(t, rule, found["hierarchy_probe"])
	require.Equal(t, itemsRule, found["items_probe"])
}

// hierarchyDTOProbe is a catalog of the given hierarchy whose DTOs are C, U
// and R: the registration must refuse hierarchy fields it does not have.
type hierarchyDTOProbe[C, U, R any] struct {
	CatalogRegistrationFor[hierarchyDTOModel, C, U, R]
	meta entity.CatalogMeta
}

func (hierarchyDTOProbe[C, U, R]) Build(CatalogDeps) CatalogRouteHandler { return nil }
func (p hierarchyDTOProbe[C, U, R]) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.CatalogKind, Key: "dto_probe", Name: "DTOProbe", Route: "dto-probes", Table: "cat_dto_probes", Hierarchy: p.meta}
}

type hierarchyDTOModel struct{ entity.Catalog }

func (hierarchyDTOModel) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.CatalogKind, Key: "dto_probe", Name: "DTOProbe", Route: "dto-probes", Table: "cat_dto_probes"}
}

type (
	plainDTO struct {
		Name string `json:"name"`
	}
	parentDTO struct {
		Name     string `json:"name"`
		ParentID *id.ID `json:"parentId"`
	}
	folderDTO struct {
		Name     string `json:"name"`
		ParentID *id.ID `json:"parentId"`
		IsFolder bool   `json:"isFolder"`
	}
)

// TestCatalogContractsMatchTheHierarchy: a DTO may not publish parentId of a
// flat catalog or isFolder of one without groups.
func TestCatalogContractsMatchTheHierarchy(t *testing.T) {
	flat := entity.CatalogMeta{}
	items := entity.CatalogMeta{Hierarchical: true, HierarchyType: entity.HierarchyItemsOnly}
	groups := entity.CatalogMeta{Hierarchical: true, HierarchyType: entity.HierarchyGroupsAndItems}
	for _, tt := range []struct {
		name string
		give CatalogRegistration
		want string // the panic names it; empty: registered
	}{
		{"flat_read_parent", hierarchyDTOProbe[plainDTO, plainDTO, parentDTO]{meta: flat}, "GET /catalog/dto-probes/:id DTO declares parentId"},
		{"flat_create_parent", hierarchyDTOProbe[parentDTO, plainDTO, plainDTO]{meta: flat}, "POST /catalog/dto-probes DTO declares parentId"},
		{"items_update_folder", hierarchyDTOProbe[parentDTO, folderDTO, parentDTO]{meta: items}, "PUT /catalog/dto-probes/:id DTO declares isFolder"},
		{"flat_plain", hierarchyDTOProbe[plainDTO, plainDTO, plainDTO]{meta: flat}, ""},
		{"items_parent", hierarchyDTOProbe[parentDTO, parentDTO, parentDTO]{meta: items}, ""},
		{"groups_folder", hierarchyDTOProbe[folderDTO, folderDTO, folderDTO]{meta: groups}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reg := NewFactoryRegistry()
			reg.RegisterCatalog(tt.give)
			if tt.want == "" {
				require.NotPanics(t, func() { ResolvePoints(reg) })
				return
			}
			defer func() {
				message, _ := recover().(string)
				require.Contains(t, message, `catalog "dto_probe": `+tt.want)
			}()
			ResolvePoints(reg)
		})
	}
}
