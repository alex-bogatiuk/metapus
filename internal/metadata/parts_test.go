package metadata

import (
	"testing"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
)

type partsHeader struct {
	Lines []struct {
		WalletID string `db:"wallet_id" json:"walletId"`
	} `db:"-" json:"walletLines"`
	Costs []struct {
		Amount string `json:"amount"`
	} `db:"-" json:"costs"`
}

func TestBindPartsUsesDeclaredKeyAndRejectsUndeclaredCollections(t *testing.T) {
	identity := entity.Definition{Key: "parts_doc", Name: "PartsDoc", Route: "parts-doc", Table: "doc_parts_docs", Kind: entity.DocumentKind,
		Parts:        []entity.Part{{Key: "wallets", Field: "walletLines"}},
		DerivedParts: []string{"costs"},
	}
	def := Inspect(partsHeader{}, "PartsDoc", TypeDocument)
	if err := BindParts(&def, identity); err != nil {
		t.Fatal(err)
	}
	tables := map[string]string{}
	for _, tp := range def.TableParts {
		tables[tp.Name] = tp.SQLTable
	}
	if tables["walletLines"] != "doc_parts_docs__wallets" || tables["costs"] != "" {
		t.Fatalf("bound tables %v", tables)
	}

	undeclared := identity
	undeclared.DerivedParts = nil
	def = Inspect(partsHeader{}, "PartsDoc", TypeDocument)
	if err := BindParts(&def, undeclared); err == nil {
		t.Fatal("undeclared collection accepted")
	}
	unknown := identity
	unknown.Parts = []entity.Part{{Key: "wallets", Field: "lines"}}
	def = Inspect(partsHeader{}, "PartsDoc", TypeDocument)
	if err := BindParts(&def, unknown); err == nil {
		t.Fatal("part bound to a missing collection accepted")
	}
	unknownDerived := identity
	unknownDerived.DerivedParts = []string{"costs", "missing"}
	def = Inspect(partsHeader{}, "PartsDoc", TypeDocument)
	if err := BindParts(&def, unknownDerived); err == nil {
		t.Fatal("unknown derived collection accepted")
	}
}

func TestAPartWithoutItsOptionLeavesTheForm(t *testing.T) {
	columns := []FieldDef{{Name: "lineId", DBColumn: "line_id"}, {Name: "lineNo", DBColumn: "line_no"}, {Name: "itemId", DBColumn: "item_id"}}
	reg := NewRegistry()
	reg.Register(EntityDef{Key: "order", Name: "Order", Type: TypeDocument, TableParts: []TablePartDef{
		{Name: "advice", Columns: columns}, {Name: "goods", Columns: columns}, {Name: "empty", Columns: columns[:2]}}})
	view := reg.VisibleFields(func(_, part, name string) bool { return part == "advice" && name == "itemId" })
	def, ok := view.Get("Order")
	if !ok || len(def.TableParts) != 2 || def.TableParts[0].Name != "goods" || len(def.DisabledFields) != 1 {
		t.Fatalf("parts of the form: %+v, disabled %v", def.TableParts, def.DisabledFields)
	}
}
