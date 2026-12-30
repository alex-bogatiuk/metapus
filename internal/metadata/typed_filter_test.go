package metadata

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
)

func TestProcessingFieldsHaveNoGenericListFilters(t *testing.T) {
	reg := NewRegistry()
	name := FieldDef{Name: "name", DBColumn: "name", Type: TypeString}
	reg.Register(EntityDef{Key: "contact", Name: "Contact", Type: TypeCatalog, RoutePrefix: "contacts", Fields: []FieldDef{name}})
	def := EntityDef{Type: TypeProcessing, Fields: []FieldDef{
		name, {Name: "contactId", DBColumn: "contact_id", Type: TypeReference, ReferenceType: "contact"},
	}}
	require.Empty(t, def.ToFilterMeta(reg))
	require.Empty(t, def.ReferenceFilterMeta(reg, "contactId"))
}

func TestTypedRefFilterMeta(t *testing.T) {
	reg := NewRegistry()
	pair := FieldDef{Name: "target", DBColumn: "target", Type: TypeTypedRef, AllowedRefTypes: []string{"A", "B"}}
	reg.Register(EntityDef{Name: "A", Key: "a", Type: TypeCatalog, Presentation: Presentation{Singular: "Alpha"}, RoutePrefix: "as", Fields: []FieldDef{pair}})
	reg.Register(EntityDef{Name: "B", Type: TypeDocument, Presentation: Presentation{Singular: "Beta"}, RoutePrefix: "bs"})
	def := EntityDef{Fields: []FieldDef{pair, {Name: "ownerId", DBColumn: "owner_id", Type: TypeReference, ReferenceType: "a"}}, TableParts: []TablePartDef{{Name: "lines", Columns: []FieldDef{pair}}}}
	fields := def.ToFilterMeta(reg)
	require.Len(t, fields, 3)
	require.Equal(t, "A", fields[1].RefEntityName)
	require.Equal(t, "/catalog/as", fields[1].RefEndpoint)
	require.Empty(t, fields[1].RefFields)
	for j, key := range map[int]string{0: "target", 2: "lines.target"} {
		m := fields[j]
		require.Equal(t, key, m.Key)
		require.Equal(t, "typed_ref", m.FieldType)
		require.Empty(t, m.RefFields)
		require.Equal(t, []entity.RefOption{{Name: "A", Label: "Alpha", Route: "as", Category: "catalog"}, {Name: "B", Label: "Beta", Route: "bs", Category: "document"}}, m.AllowedRefTypes)
	}
}

// Every reference leads to the fields of its object, whichever way the
// metadata names it.
func TestReferenceFilterMeta(t *testing.T) {
	name := FieldDef{Name: "name", DBColumn: "name", Label: "Наименование", Type: TypeString}
	reg := NewRegistry()
	reg.Register(EntityDef{Name: "Partner", Key: "partner", Type: TypeCatalog, RoutePrefix: "partners", Fields: []FieldDef{
		{Name: "id", Type: TypeID}, name, {Name: "secret", DBColumn: "secret", Type: TypeString, WriteOnly: true},
		{Name: "kind", DBColumn: "kind", Type: TypeEnum, EnumValues: []EnumValue{{Value: "own", Label: "Свой"}}},
		{Name: "parentId", DBColumn: "parent_id", Type: TypeReference, ReferenceType: "parent"},
		{Name: "added", Type: TypeString, Extension: &ExtensionColumn{Table: "cat_partners__x", Column: "added"}},
		{Name: "basis", DBColumn: "basis", Type: TypeTypedRef, AllowedRefTypes: []string{"Order"}}, {Name: "extra", DBColumn: "extra", Type: TypeJSON}, {Name: "derived", Type: TypeString},
	}})
	reg.RegisterReferenceMapping("supplier", "Partner")
	reg.Register(EntityDef{Name: "Order", Key: "order", Type: TypeDocument, RoutePrefix: "orders", Fields: []FieldDef{{Name: "number", DBColumn: "number", Type: TypeString}}})
	reg.Register(EntityDef{Name: "Hidden", Key: "hidden", Type: TypeDocument, RoutePrefix: "hidden", Capabilities: &DocumentCapabilities{}, Fields: []FieldDef{{Name: "number", DBColumn: "number", Type: TypeString}}})
	partner := []string{"name", "kind", "parentId", "added"}

	fields := []FieldDef{
		{Name: "partnerId", DBColumn: "partner_id", Type: TypeReference, ReferenceType: "partner"},
		{Name: "supplierId", DBColumn: "supplier_id", Type: TypeReference, ReferenceType: "supplier"},
		{Name: "ownerId", DBColumn: "owner_id", Type: TypeReference, ReferenceType: "partner"},
		{Name: "addedId", Type: TypeReference, ReferenceType: "partner", Extension: &ExtensionColumn{Table: "x", Column: "added_id"}},
		{Name: "orderId", DBColumn: "order_id", Type: TypeReference, ReferenceType: "order"},
		{Name: "hiddenId", DBColumn: "hidden_id", Type: TypeReference, ReferenceType: "hidden"},
		{Name: "userId", DBColumn: "user_id", Type: TypeReference, ReferenceType: "user"},
	}
	for _, d := range []EntityDef{
		{Name: "C", Type: TypeCatalog, Owner: "partner", Fields: fields},
		{Name: "R", Type: TypeRegister, Fields: fields},
		{Name: "D", Type: TypeDocument, TableParts: []TablePartDef{{Name: "goods", Label: "Товары", Columns: slices.Clone(fields[:3])}}},
	} {
		got := map[string]FilterFieldMeta{}
		for _, f := range d.ToFilterMeta(reg) {
			got[strings.TrimPrefix(f.Key, "goods.")] = f
		}
		for _, key := range []string{"partnerId", "supplierId", "ownerId"} {
			require.Equal(t, partner, filterKeys(got[key].RefFields), "%s.%s", d.Name, key)
			require.Equal(t, "Partner", got[key].RefEntityName)
			require.Equal(t, "/catalog/partners", got[key].RefEndpoint)
		}
		inner := got["partnerId"].RefFields
		require.NotEmpty(t, inner[1].EnumValues, "a choice, not a text box")
		require.Equal(t, "/catalog/partners", inner[2].RefEndpoint, "the parent is chosen from the catalog itself")
		require.Empty(t, inner[2].RefFields, "asked for by path")
		require.True(t, inner[2].HasRefFields)
		require.False(t, inner[0].HasRefFields)
		if d.Type == TypeDocument {
			continue
		}
		require.Equal(t, partner, filterKeys(got["addedId"].RefFields))
		require.Equal(t, []string{"number"}, filterKeys(got["orderId"].RefFields))
		require.Equal(t, "/document/orders", got["orderId"].RefEndpoint)
		require.Empty(t, got["hiddenId"].RefEndpoint, "no list to choose from")
		require.Empty(t, got["userId"].RefFields)
	}
}

// A path follows three references at most, whatever it starts with.
func TestReferenceFilterMetaByPath(t *testing.T) {
	name := FieldDef{Name: "name", DBColumn: "name", Type: TypeString}
	reg := NewRegistry()
	reg.Register(EntityDef{Name: "Brand", Key: "brand", Type: TypeCatalog, Fields: []FieldDef{name, {Name: "parentId", DBColumn: "parent_id", Type: TypeReference, ReferenceType: "parent"}}})
	reg.Register(EntityDef{Name: "Item", Key: "item", Type: TypeCatalog, Fields: []FieldDef{name, {Name: "brandId", Type: TypeReference, ReferenceType: "brand", Extension: &ExtensionColumn{Table: "x", Column: "brand_id"}}}})
	order := EntityDef{Name: "Order", Key: "order", Type: TypeDocument, Fields: []FieldDef{{Name: "itemId", DBColumn: "item_id", Type: TypeReference, ReferenceType: "item"}},
		TableParts: []TablePartDef{{Name: "extraGoods", Columns: []FieldDef{{Name: "itemId", DBColumn: "item_id", Type: TypeReference, ReferenceType: "item"}}}}}
	reg.Register(order)

	for _, start := range []string{"itemId", "item_id", "extraGoods.itemId", "extra_goods.item_id"} {
		require.Equal(t, []string{"name", "brandId"}, filterKeys(order.ReferenceFilterMeta(reg, start)), start)
		second := order.ReferenceFilterMeta(reg, start+".brandId")
		require.Equal(t, []string{"name", "parentId"}, filterKeys(second), start)
		require.True(t, second[1].HasRefFields)
		third := order.ReferenceFilterMeta(reg, start+".brand_id.parentId")
		require.Equal(t, []string{"name", "parentId"}, filterKeys(third), start)
		require.False(t, third[1].HasRefFields, "the path ends here")
		require.Empty(t, order.ReferenceFilterMeta(reg, start+".brandId.parentId.parentId"))
	}
	for _, path := range []string{"", ".", "name", "itemId.name", "missing", "extraGoods", "itemId."} {
		fields := order.ReferenceFilterMeta(reg, path)
		require.NotNil(t, fields, "a list in the answer")
		require.Empty(t, fields, path)
	}
	require.Nil(t, order.ToFilterMeta(reg)[0].RefHierarchy, "a flat catalog has no groups")
	hidden := reg.VisibleFields(func(key, _, field string) bool { return key == "item" && field == "brandId" })
	require.Empty(t, order.ReferenceFilterMeta(hidden, "itemId.brandId"))
}

func filterKeys(fields []FilterFieldMeta) []string {
	keys := make([]string, len(fields))
	for i, f := range fields {
		keys[i] = f.Key
	}
	return keys
}

// A reference to a hierarchical catalog is filtered by a group of it wherever
// the reader sees the parent of its items, at the end of the longest path too.
func TestGroupFilterMeta(t *testing.T) {
	rule := &HierarchyRule{Type: entity.HierarchyGroupsAndItems, FolderParentOnly: true}
	reg := NewRegistry()
	item := FieldDef{Name: "itemId", DBColumn: "item_id", Type: TypeReference, ReferenceType: "item"}
	reg.Register(EntityDef{Name: "Item", Key: "item", Type: TypeCatalog, Hierarchy: rule, Fields: []FieldDef{
		{Name: "name", DBColumn: "name", Type: TypeString}, {Name: "parentId", DBColumn: "parent_id", Type: TypeReference, ReferenceType: "parent"}}})
	order := EntityDef{Name: "Order", Key: "order", Type: TypeDocument, Fields: []FieldDef{item}, TableParts: []TablePartDef{{Name: "goods", Columns: []FieldDef{item}}}}
	reg.Register(order)

	grouped := func(reg *Registry) map[string]*HierarchyRule {
		got := map[string]*HierarchyRule{}
		for _, f := range order.ToFilterMeta(reg) {
			got[f.Key] = f.RefHierarchy
			for _, inner := range f.RefFields {
				got[f.Key+"."+inner.Key] = inner.RefHierarchy
			}
		}
		for _, f := range order.ReferenceFilterMeta(reg, "itemId.parentId.parentId") {
			got["last."+f.Key] = f.RefHierarchy
		}
		return got
	}
	require.Equal(t, map[string]*HierarchyRule{
		"itemId": rule, "itemId.name": nil, "itemId.parentId": rule,
		"goods.itemId": rule, "goods.itemId.name": nil, "goods.itemId.parentId": rule,
		"last.name": nil, "last.parentId": rule,
	}, grouped(reg))
	hidden := reg.VisibleFields(func(key, _, field string) bool { return key == "item" && field == "parentId" })
	require.Equal(t, map[string]*HierarchyRule{"itemId": nil, "itemId.name": nil, "goods.itemId": nil, "goods.itemId.name": nil}, grouped(hidden))
}
