package metadata

import (
	"reflect"
	"strings"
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

func TestInspect_NoCopyFromMetaTag(t *testing.T) {
	type line struct {
		OrderLine int `json:"orderLine" meta:"copy:false"`
		Quantity  int `json:"quantity" meta:"label:Quantity"`
	}
	type sample struct {
		State string `json:"state" meta:"copy:false"`
		Note  string `json:"note" meta:"label:Note"`
		Lines []line `json:"lines" meta:"label:Lines"`
	}

	def := Inspect(sample{}, "Sample", TypeDocument)

	var got []string
	for _, f := range append(def.Fields, def.TableParts[0].Columns...) {
		if f.NoCopy {
			got = append(got, f.Name)
		}
	}
	require.Equal(t, []string{"state", "orderLine"}, got)
}

// The tag on a table part keeps all its rows out of a copy.
func TestInspect_NoCopyOfATablePart(t *testing.T) {
	type line struct {
		Quantity int `json:"quantity"`
	}
	type sample struct {
		Goods      []line `json:"goods"`
		Allocation []line `json:"allocation" meta:"copy:false"`
	}
	def := Inspect(sample{}, "Sample", TypeDocument)
	require.False(t, def.TableParts[0].NoCopy)
	require.True(t, def.TableParts[1].NoCopy)
}

func TestInspect_NoTotalFromMetaTag(t *testing.T) {
	type line struct {
		Code     int `json:"code" meta:"label:Code,total:false"`
		Quantity int `json:"quantity" meta:"label:Quantity"`
	}
	type sample struct {
		Batch int    `json:"batch" meta:"label:Batch,total:false"`
		Count int    `json:"count" meta:"label:Count"`
		Lines []line `json:"lines" meta:"label:Lines"`
	}

	def := Inspect(sample{}, "Sample", TypeDocument)

	noTotal := map[string]bool{}
	for _, f := range append(def.Fields, def.TableParts[0].Columns...) {
		noTotal[f.Name] = f.NoTotal
	}
	if !noTotal["batch"] || !noTotal["code"] {
		t.Fatalf("total:false must mark header fields and columns, got %v", noTotal)
	}
	if noTotal["count"] || noTotal["quantity"] {
		t.Fatalf("a number adds up unless the tag says otherwise, got %v", noTotal)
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
		LineID id.ID  `db:"line_id" json:"lineId" meta:"type:id"`
		ItemID *id.ID `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item"`
	}
	part := InspectTablePart("visitReasons", "doc_orders__shop__visit_reasons", "Причины обращения", reflect.TypeFor[line]())
	def := EntityDef{TableParts: []TablePartDef{part}}
	require.Contains(t, def.ToFilterMeta(nil), FilterFieldMeta{
		Key: "visitReasons.itemId", FieldType: "reference", Label: "Номенклатура", Group: "Причины обращения",
	})
}

type taggedIDs struct {
	MerchantID     id.ID  `db:"merchant_id" json:"merchantId" meta:"label:Мерчант,ref:merchant"`
	VerificationID *id.ID `db:"verification_id" json:"verificationId" meta:"label:Проверка,type:id"`
	HiddenID       id.ID  `db:"hidden_id" json:"-"`
}

func TestInspectTellsReferencesFromTechnicalIdentifiers(t *testing.T) {
	def := Inspect(taggedIDs{}, "Tagged", TypeDocument)
	if len(def.Fields) != 2 {
		t.Fatalf("fields = %+v", def.Fields)
	}
	if f := def.Fields[0]; f.Type != TypeReference || f.ReferenceType != "merchant" {
		t.Fatalf("reference = %+v", f)
	}
	if f := def.Fields[1]; f.Type != TypeID || f.ReferenceType != "" {
		t.Fatalf("identifier = %+v", f)
	}
	if filters := def.ToFilterMeta(nil); len(filters) != 1 || filters[0].Key != "merchantId" {
		t.Fatalf("a technical identifier is offered as a filter: %+v", filters)
	}
}

func TestInspect_IgnoredJSONSliceIsNotATablePart(t *testing.T) {
	type internalRow struct {
		ItemID id.ID `json:"itemId"`
	}
	type sample struct {
		Name     string        `json:"name" meta:"label:Name"`
		Internal []internalRow `db:"internal_rows" json:"-"`
	}

	def := Inspect(sample{}, "Sample", TypeDocument)
	require.Empty(t, def.TableParts)
	require.Len(t, def.Fields, 1)
	require.Equal(t, "name", def.Fields[0].Name)
}

func TestInspectRefusesAnIDFieldThatDoesNotSayWhatItIs(t *testing.T) {
	type line struct {
		ItemID id.ID `db:"item_id" json:"itemId"`
	}
	for name, model := range map[string]any{
		"Order.CustomerID": struct {
			CustomerID *id.ID `json:"customerId" meta:"label:Покупатель"`
		}{},
		"Order.goods.ItemID": struct {
			Goods []line `json:"goods"`
		}{},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if message, _ := recover().(string); !strings.HasPrefix(message, name+": an id.ID field needs") {
					t.Fatalf("panic = %q", message)
				}
			}()
			Inspect(model, "Order", TypeDocument)
		})
	}
}

func TestInspectSkipsIgnoredStructSlices(t *testing.T) {
	type hiddenRow struct {
		ItemID id.ID `json:"itemId"`
	}
	type sample struct {
		Title  string      `json:"title" meta:"label:Title"`
		Hidden []hiddenRow `db:"hidden" json:"-"`
	}
	def := Inspect(sample{}, "Sample", TypeDocument)
	require.Empty(t, def.TableParts)
}
