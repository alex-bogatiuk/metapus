package v1

import (
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts/spec"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type ownershipDeclaration struct {
	entity.Definition
	model any
}

func (d ownershipDeclaration) EntityStruct() any                   { return d.model }
func (ownershipDeclaration) Build(CatalogDeps) CatalogRouteHandler { return nil }
func (d ownershipDeclaration) HTTPContracts() spec.Bundle {
	return spec.Entity[RequiredOwner, RequiredOwner, entity.Owned](d.Definition, metadata.DocumentCapabilities{})
}

type RequiredOwner struct {
	OwnerID id.ID `json:"ownerId" binding:"required"`
}

type optionalOwner struct {
	OwnerID id.ID `json:"ownerId"`
}

type stringOwner struct {
	OwnerID string `json:"ownerId" binding:"required"`
}

type ownershipModel struct {
	entity.Catalog
	entity.Owned
}

func testCatalogDeclaration(key, name, owner string, model any) ownershipDeclaration {
	return ownershipDeclaration{
		Definition: entity.Definition{Key: key, Name: name, Route: key, Table: "cat_" + key, Kind: entity.CatalogKind, Owner: owner},
		model:      model,
	}
}

func TestSubordinateDeclarationRejectsMisuse(t *testing.T) {
	first := testCatalogDeclaration("first", "First", "root", ownershipModel{})
	second := testCatalogDeclaration("second", "Second", "first", ownershipModel{})
	root := testCatalogDeclaration("root", "Root", "", entity.Catalog{})
	makeOwner := func(d ownershipDeclaration, owner string) ownershipDeclaration { d.Owner = owner; return d }
	makeModel := func(d ownershipDeclaration, model any) ownershipDeclaration { d.model = model; return d }
	document := autoProbeDocumentDefinition
	folder := first
	folder.Hierarchy = entity.CatalogMeta{Hierarchical: true, HierarchyType: entity.HierarchyGroupsAndItems}
	protectedRoot := root
	protectedRoot.RLSDimensions = map[string]string{"scope": "id"}
	protectedFirst := first
	protectedFirst.RLSDimensions = protectedRoot.RLSDimensions

	tests := []struct {
		name        string
		base, addOn []ownershipDeclaration
		want        string
	}{
		{name: "owned_without_owner", base: []ownershipDeclaration{makeOwner(first, "")}, want: `catalog "first" owner "": entity.Owned`},
		{name: "owner_without_owned", base: []ownershipDeclaration{makeModel(first, entity.Catalog{})}, want: `catalog "first" owner "root": entity.Owned`},
		{name: "unregistered_owner", base: []ownershipDeclaration{first}, want: `catalog "first" owner "root": owner must be a registered catalog`},
		{name: "document_owner", base: []ownershipDeclaration{makeOwner(first, document.Key)}, want: `catalog "first" owner "auto_waybill": owner must be a registered catalog`},
		{name: "higher_layer", base: []ownershipDeclaration{first}, addOn: []ownershipDeclaration{root}, want: `catalog "first" owner "root": owner is in a higher layer`},
		{name: "self_cycle", base: []ownershipDeclaration{makeOwner(first, "first")}, want: "first → first"},
		{name: "two_type_cycle", base: []ownershipDeclaration{makeOwner(first, "second"), second}, want: "first → second → first"},
		{name: "hierarchical_subordinate", base: []ownershipDeclaration{root, folder}, want: `catalog "first" owner "root": a subordinate catalog must be flat`},
		{name: "owner_rls_model", base: []ownershipDeclaration{protectedRoot, first}, want: `catalog "root" owner "": RLS dimensions require RLSDimensionable`},
		{name: "subordinate_rls_model", base: []ownershipDeclaration{root, protectedFirst}, want: `catalog "first" owner "root": RLS dimensions require RLSDimensionable`},
		{name: "three_levels_and_add_on", base: []ownershipDeclaration{first, root}, addOn: []ownershipDeclaration{second}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg := NewFactoryRegistry()
			reg.RegisterDocument(Document[autoWaybill](metadata.Presentation{}))
			for i, layer := range [][]ownershipDeclaration{tt.base, tt.addOn} {
				kinds := []LayerKind{LayerBase, LayerAddOn}
				RegisterInLayer(reg, RegistrationLayer{Kind: kinds[i]}, func(reg *FactoryRegistry) {
					for _, catalog := range layer {
						reg.RegisterCatalog(catalog)
					}
				})
			}
			if tt.want == "" {
				require.NotPanics(t, func() { ResolvePoints(reg) })
			} else {
				func() {
					defer func() {
						message, _ := recover().(string)
						require.Contains(t, message, tt.want)
					}()
					ResolvePoints(reg)
				}()
			}
		})
	}
	for _, tt := range []struct {
		name string
		give CatalogRegistration
		want string
	}{
		{"missing_create", explicitOwnershipDeclaration[struct{}, RequiredOwner, entity.Owned]{}, "create DTO must declare ownerId"},
		{"missing_update", explicitOwnershipDeclaration[RequiredOwner, struct{}, entity.Owned]{}, "update DTO must declare ownerId"},
		{"missing_read", explicitOwnershipDeclaration[RequiredOwner, RequiredOwner, struct{}]{}, "read DTO must declare ownerId"},
		{"optional_create", explicitOwnershipDeclaration[optionalOwner, RequiredOwner, entity.Owned]{}, "create DTO must require ownerId"},
		{"optional_update", explicitOwnershipDeclaration[RequiredOwner, optionalOwner, entity.Owned]{}, "update DTO must require ownerId"},
		{"optional_embedded_update", explicitOwnershipDeclaration[RequiredOwner, struct{ *RequiredOwner }, entity.Owned]{}, "update DTO must require ownerId"},
		{"wrong_type_create", explicitOwnershipDeclaration[stringOwner, RequiredOwner, entity.Owned]{}, "create DTO must declare ownerId as id.ID"},
		{"wrong_type_update", explicitOwnershipDeclaration[RequiredOwner, stringOwner, entity.Owned]{}, "update DTO must declare ownerId as id.ID"},
		{"wrong_type_read", explicitOwnershipDeclaration[RequiredOwner, RequiredOwner, stringOwner]{}, "read DTO must declare ownerId as id.ID"},
	} {
		t.Run("explicit_"+tt.name, func(t *testing.T) {
			reg := NewFactoryRegistry()
			reg.RegisterCatalog(Catalog[autoProbe](metadata.Presentation{}))
			reg.RegisterCatalog(tt.give)
			require.PanicsWithValue(t, `catalog "subordinate": `+tt.want, func() { ResolvePoints(reg) })
		})
	}
}

type explicitOwnershipDeclaration[C, U, R any] struct {
	CatalogRegistrationFor[metadataSubordinate, C, U, R]
}

func (explicitOwnershipDeclaration[C, U, R]) Build(CatalogDeps) CatalogRouteHandler { return nil }

type metadataSubordinate struct {
	entity.Catalog
	entity.Owned
}

func (metadataSubordinate) EntityDefinition() entity.Definition {
	return entity.Definition{Key: "subordinate", Name: "Subordinate", Route: "subordinates", Table: "cat_subordinates", Kind: entity.CatalogKind, Owner: "auto_probe"}
}

func TestSubordinateMetadata(t *testing.T) {
	gin.SetMode(gin.TestMode)
	reg := NewFactoryRegistry()
	reg.RegisterCatalog(Catalog[autoProbe](metadata.Presentation{Singular: "Марка"}))
	reg.RegisterCatalog(Catalog[metadataSubordinate](metadata.Presentation{Plural: "Модели"}))
	ResolvePoints(reg)
	bundle := reg.HTTPContracts()
	output, err := contracts.Generate(bundle.Contracts)
	require.NoError(t, err)
	for _, name := range []string{"CreateSubordinateRequest", "UpdateSubordinateRequest", "SubordinateResponse"} {
		_, contract, ok := strings.Cut(string(output), "export type "+name+" = {")
		require.True(t, ok, name)
		contract, _, _ = strings.Cut(contract, "}")
		require.Contains(t, contract, `"ownerId": string`, name)
	}

	as := func(user appctx.UserContext, policies map[string]*security.FieldPolicy) gin.HandlerFunc {
		return func(c *gin.Context) {
			c.Request = c.Request.WithContext(security.WithFieldPolicies(appctx.WithUser(c.Request.Context(), &user), policies))
		}
	}
	router, meta := gin.New(), BuildReadRegistry(reg)
	router.Use(as(appctx.UserContext{IsAdmin: true}, nil))
	registerCatalogRoutes(router.Group(""), RouterConfig{}, reg, meta, nil)
	registerMetaRoutes(router.Group(""), meta)
	get := func(path string) []byte {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		require.Equal(t, 200, rec.Code, rec.Body.String())
		return rec.Body.Bytes()
	}
	var summaries []dto.EntitySummaryResponse
	require.NoError(t, json.Unmarshal(get("/meta/entities"), &summaries))
	var owner string
	for _, summary := range summaries {
		if summary.Key == "subordinate" {
			owner = summary.Owner
		}
	}
	require.Equal(t, "auto_probe", owner)
	var wire metadata.EntityDef
	require.NoError(t, json.Unmarshal(get("/meta/Subordinate"), &wire))
	for _, def := range []metadata.EntityDef{wire, mustReadMetadata(t, meta), mustReadMetadata(t, BuildReadRegistry(reg))} {
		require.Equal(t, "auto_probe", def.Owner)
		fields := make(map[string]metadata.FieldDef)
		for _, field := range def.Fields {
			fields[field.Name] = field
		}
		owner := fields["ownerId"]
		require.Equal(t, "auto_probe", owner.ReferenceType)
		require.Equal(t, "Марка", owner.Label)
		require.True(t, owner.Required)
		require.Equal(t, metadata.TypeReference, owner.Type)
		if def.TableName != "" {
			require.Equal(t, "owner_id", owner.DBColumn)
		}
	}
	var filters []metadata.FilterFieldMeta
	require.NoError(t, json.Unmarshal(get("/meta/Subordinate/filters"), &filters))
	index := slices.IndexFunc(filters, func(field metadata.FilterFieldMeta) bool { return field.Key == "ownerId" })
	require.NotEqual(t, -1, index)
	fixture, err := os.ReadFile("../../../../frontend/tests/fixtures/subordinate-owner-filter.json")
	require.NoError(t, err)
	var expected metadata.FilterFieldMeta
	require.NoError(t, json.Unmarshal(fixture, &expected))
	require.Equal(t, expected, filters[index])

	// The panel offers what the list accepts: no field the profile hides, and
	// no fields of an object the reader may not read.
	offered := func(user appctx.UserContext, policies map[string]*security.FieldPolicy) map[string]metadata.FilterFieldMeta {
		restricted := gin.New()
		restricted.Use(as(user, policies))
		restricted.GET("/meta/:name/filters", handlers.NewMetadataHandler(meta).GetEntityFilters)
		rec := httptest.NewRecorder()
		restricted.ServeHTTP(rec, httptest.NewRequest("GET", "/meta/Subordinate/filters", nil))
		var fields []metadata.FilterFieldMeta
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &fields))
		result := map[string]metadata.FilterFieldMeta{}
		for _, field := range fields {
			result[field.Key] = field
			for _, inner := range field.RefFields {
				result[field.Key+"."+inner.Key] = inner
			}
		}
		return result
	}
	reader := appctx.UserContext{Permissions: []string{"catalog:subordinate:read", "catalog:auto_probe:read"}}
	all := offered(reader, nil)
	require.Contains(t, all, "ownerId.name")
	require.Contains(t, all, "name")
	stranger := offered(appctx.UserContext{Permissions: reader.Permissions[:1]}, nil)
	require.Contains(t, stranger, "ownerId")
	require.NotContains(t, stranger, "ownerId.name")
	partial := offered(reader, map[string]*security.FieldPolicy{
		"auto_probe:read": {AllowedFields: []string{"*", "-name"}}, "subordinate:read": {AllowedFields: []string{"*", "-code"}},
	})
	require.Contains(t, partial, "ownerId.code")
	require.NotContains(t, partial, "ownerId.name")
	require.NotContains(t, partial, "code")
	require.NotContains(t, offered(reader, map[string]*security.FieldPolicy{
		"subordinate:read": {AllowedFields: []string{"*", "-owner_id"}},
	}), "ownerId")
}

func mustReadMetadata(t *testing.T, reg *metadata.Registry) metadata.EntityDef {
	t.Helper()
	def, ok := reg.Get("Subordinate")
	require.True(t, ok)
	return def
}

func TestBranchTypesShareOneOrder(t *testing.T) {
	// "aa" sorts before its owner "b": a cascade from "a" and one from "b"
	// must still take the "aa" and "b" pre-locks in the same order.
	children := map[string][]string{"a": {"z", "b"}, "b": {"aa"}}
	fromA := branchTypes(children, "a")
	fromB := branchTypes(children, "b")
	require.Equal(t, []string{"a", "aa", "b", "z"}, fromA)
	require.Equal(t, []string{"aa", "b"}, fromB)
	for i := range fromB {
		for j := i + 1; j < len(fromB); j++ {
			require.Less(t, slices.Index(fromA, fromB[i]), slices.Index(fromA, fromB[j]))
		}
	}
}
