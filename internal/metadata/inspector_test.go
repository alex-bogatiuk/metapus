package metadata

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
)

func TestInspect_ListHiddenFromMetaTag(t *testing.T) {
	type sample struct {
		Visible string `json:"visible" meta:"label:Visible"`
		Secret  string `json:"secret" meta:"label:Secret,list:false"`
	}

	def := Inspect(sample{}, "Sample", TypeCatalog)

	hidden := map[string]bool{}
	labels := map[string]string{}
	for _, f := range def.Fields {
		hidden[f.Name] = f.ListHidden
		labels[f.Name] = f.Label
	}

	if hidden["visible"] {
		t.Fatalf("visible field should not be list-hidden")
	}
	if !hidden["secret"] {
		t.Fatalf("secret field should be list-hidden")
	}
	if labels["secret"] != "Secret" {
		t.Fatalf("list:false must keep the form label, got %q", labels["secret"])
	}
}

// Every catalog write request requires the name, so forms must mark it.
func TestInspect_CatalogNameIsRequired(t *testing.T) {
	type sample struct {
		entity.Catalog
	}

	required := map[string]bool{}
	for _, f := range Inspect(sample{}, "Sample", TypeCatalog).Fields {
		required[f.Name] = f.Required
	}

	require.True(t, required["name"])
	require.False(t, required["code"], "the code rule decides whether the code is required")
}

func TestInspect_WriteOnlyFieldWithIgnoredJSON(t *testing.T) {
	type sample struct {
		Name   string `json:"name" meta:"label:Name"`
		Secret string `json:"-" meta:"name:secret,label:Secret,writeOnly:true,list:false"`
	}

	def := Inspect(sample{}, "Sample", TypeCatalog)
	if len(def.Fields) != 2 {
		t.Fatalf("fields = %d, want 2", len(def.Fields))
	}
	secret := def.Fields[1]
	if secret.Name != "secret" || !secret.WriteOnly || !secret.ListHidden {
		t.Fatalf("write-only metadata = %+v", secret)
	}
	for _, field := range def.ToFilterMeta(nil) {
		if field.Key == "secret" {
			t.Fatal("write-only field must not be available to filters")
		}
	}
}

func TestInspect_MapAttributesAreJSON(t *testing.T) {
	type sample struct {
		Attributes map[string]any `json:"attributes" meta:"label:Attributes"`
	}
	def := Inspect(sample{}, "Sample", TypeDocument)
	if len(def.Fields) != 1 || def.Fields[0].Type != TypeJSON {
		t.Fatalf("attributes field metadata = %+v, want JSON", def.Fields)
	}
}

func TestInspect_ExplicitMetaType(t *testing.T) {
	type sample struct {
		RequestedAmount int64 `json:"requestedAmount" meta:"label:Запрошено,type:integer"`
	}
	def := Inspect(sample{}, "Sample", TypeDocument)
	if len(def.Fields) != 1 || def.Fields[0].Type != TypeInteger {
		t.Fatalf("requestedAmount field metadata = %+v, want TypeInteger", def.Fields)
	}
}

func TestInspect_ReadOnlyTagKeepsCustodyReferenceImmutableInForm(t *testing.T) {
	type sample struct {
		Owner      string `json:"owner" meta:"label:Владелец,ref:merchant,readOnly:true"`
		Assignment string `json:"assignment" meta:"ref:merchant"`
	}
	def := Inspect(sample{}, "Sample", TypeCatalog)
	if !def.Fields[0].ReadOnly || def.Fields[1].ReadOnly {
		t.Fatalf("read-only fields: %+v", def.Fields)
	}
}

func TestInspect_PaletteColorIsAColorEnum(t *testing.T) {
	type sample struct {
		Color types.PaletteColor `json:"color" meta:"label:Цвет"`
	}

	field := Inspect(sample{}, "Sample", TypeCatalog).Fields[0]
	if field.Type != TypeEnum || field.Widget != WidgetColor {
		t.Fatalf("palette colour must be an enum shown as a colour picker, got %q/%q", field.Type, field.Widget)
	}
	if len(field.EnumValues) != len(types.PaletteChoices) || field.EnumValues[0].Value != string(types.PaletteRed) || field.EnumValues[0].Label == "" {
		t.Fatalf("palette colour must offer the palette in order with names, got %+v", field.EnumValues)
	}
}

func TestToFilterMetaSkipsLineExtensionColumns(t *testing.T) {
	def := EntityDef{TableParts: []TablePartDef{{Name: "goods", Columns: []FieldDef{
		{Name: "quantity", Type: TypeInteger, DBColumn: "quantity"},
		{Name: "requestedArticle", Type: TypeString, Extension: &ExtensionColumn{
			Table: "doc_orders__goods__shop", Column: "requested_article",
		}},
	}}}}
	fields := def.ToFilterMeta(nil)
	require.Len(t, fields, 1)
	require.Equal(t, "goods.quantity", fields[0].Key)
}

func TestToFilterMetaIncludesAddedPartReference(t *testing.T) {
	type line struct {
		LineID id.ID  `db:"line_id" json:"lineId"`
		ItemID *id.ID `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item"`
	}
	part := InspectTablePart("visitReasons", "doc_orders__shop__visit_reasons", "Причины обращения", reflect.TypeFor[line]())
	def := EntityDef{TableParts: []TablePartDef{part}}
	require.Contains(t, def.ToFilterMeta(nil), FilterFieldMeta{
		Key: "visitReasons.itemId", FieldType: "reference", Label: "Номенклатура", Group: "Причины обращения",
	})
}
