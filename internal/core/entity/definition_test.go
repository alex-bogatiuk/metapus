package entity

import (
	"fmt"
	"strings"
	"testing"
)

func TestDefinitionTablePartNamesAreReservedAndExplicit(t *testing.T) {
	base := Definition{Key: "crypto_sweep", Name: "CryptoSweep", Route: "crypto-sweep", Table: "doc_crypto_sweeps", Kind: DocumentKind}
	valid := base
	valid.Parts = []Part{{Key: "lines", Field: "walletLines"}}
	valid.DerivedParts = []string{"platformCostLines"}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	if table := valid.MustPartTable("lines"); table != "doc_crypto_sweeps__lines" {
		t.Fatalf("part table %q", table)
	}
	if _, ok := valid.PartTable("walletLines"); ok {
		t.Fatal("part table must be addressed by its SQL key, not the field")
	}
	for name, mutate := range map[string]func(*Definition){
		"separator in header":     func(d *Definition) { d.Table = "doc_crypto__sweeps" },
		"trailing underscore":     func(d *Definition) { d.Table = "doc_crypto_sweeps_" },
		"separator in key":        func(d *Definition) { d.Parts = []Part{{Key: "wallet__lines", Field: "lines"}} },
		"key with underscore end": func(d *Definition) { d.Parts = []Part{{Key: "lines_", Field: "lines"}} },
		"camel key":               func(d *Definition) { d.Parts = []Part{{Key: "walletLines", Field: "lines"}} },
		"missing field":           func(d *Definition) { d.Parts = []Part{{Key: "lines"}} },
		"duplicate key":           func(d *Definition) { d.Parts = []Part{{Key: "lines", Field: "a"}, {Key: "lines", Field: "b"}} },
		"duplicate field":         func(d *Definition) { d.Parts = []Part{{Key: "a", Field: "lines"}, {Key: "b", Field: "lines"}} },
		"field also derived": func(d *Definition) {
			d.Parts = []Part{{Key: "lines", Field: "lines"}}
			d.DerivedParts = []string{"lines"}
		},
		"long part name": func(d *Definition) { d.Parts = []Part{{Key: strings.Repeat("x", 63-len(d.Table)-1), Field: "lines"}} },
		"long header":    func(d *Definition) { d.Table = "doc_" + strings.Repeat("x", 60) },
	} {
		t.Run(name, func(t *testing.T) {
			d := base
			mutate(&d)
			if err := d.Validate(); err == nil {
				t.Fatalf("accepted %+v", d)
			}
		})
	}
	edge := base
	edge.Parts = []Part{{Key: strings.Repeat("x", 63-len(base.Table)-2), Field: "lines"}}
	if err := edge.Validate(); err != nil {
		t.Fatalf("63-byte part name rejected: %v", err)
	}
}

func TestDefinitionRejectsPartAndDerivedPartFilterPrefixCollisions(t *testing.T) {
	tests := []struct {
		name        string
		givePart    string
		giveDerived string
	}{
		{"camel stored", "visitReasons", "visit_reasons"},
		{"snake stored", "visit_reasons", "visitReasons"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := Definition{
				Kind: DocumentKind, Key: "visit", Name: "Visit", Route: "visits", Table: "doc_visits",
				Parts:        []Part{{Key: "reasons", Field: tt.givePart}},
				DerivedParts: []string{tt.giveDerived},
			}
			err := d.Validate()
			want := fmt.Sprintf(`part filter prefix "visit_reasons" conflicts between parts %q and %q`, tt.givePart, tt.giveDerived)
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("Validate: got %v, want %q", err, want)
			}
		})
	}
}

func TestDefinitionCodeRuleDefaultsToASeriesOfTheCatalog(t *testing.T) {
	catalog := Definition{Key: "fuel_card", Name: "FuelCard", Route: "fuel-cards", Table: "cat_fuel_cards", Kind: CatalogKind}
	if err := catalog.Validate(); err != nil {
		t.Fatal(err)
	}
	if source, series := catalog.CodeSource(), catalog.CodeSeries(); source != CodeFromSeries || series != (CodeSeries{Key: "catalog.fuel_card", Prefix: "FC", Width: 6}) {
		t.Fatalf("default rule %s %+v", source, series)
	}
	catalog.Code = CodeRule{Prefix: "ТК", Width: 4}
	if series := catalog.CodeSeries(); series != (CodeSeries{Key: "catalog.fuel_card", Prefix: "ТК", Width: 4}) {
		t.Fatalf("declared series %+v", series)
	}
	if got := DefaultCodePrefix("vehicle"); got != "VE" {
		t.Fatalf("single-word prefix %q", got)
	}
	for name, rule := range map[string]CodeRule{
		"unknown source":    {Source: "random"},
		"spaced prefix":     {Prefix: "OR G"},
		"dashed prefix":     {Prefix: "OR-G"},
		"long prefix":       {Prefix: strings.Repeat("A", 11)},
		"negative width":    {Width: -1},
		"wide":              {Width: 13},
		"derived format":    {Source: CodeDerived, Prefix: "X"},
		"manual with width": {Source: CodeManual, Width: 3},
	} {
		d := catalog
		d.Code = rule
		if err := d.Validate(); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	document := Definition{Key: "waybill", Name: "Waybill", Route: "waybill", Table: "doc_waybills", Kind: DocumentKind, Code: CodeRule{Prefix: "W"}}
	if err := document.Validate(); err == nil {
		t.Fatal("a document declared a catalog code rule")
	}
}

func TestDefinitionNumberRuleGivesTheDocumentPrefix(t *testing.T) {
	document := Definition{Key: "fuel_waybill", Name: "FuelWaybill", Route: "fuel-waybill", Table: "doc_fuel_waybills", Kind: DocumentKind}
	if got := document.NumberPrefix(); got != "FW" {
		t.Fatalf("default prefix = %q, want one derived from the key", got)
	}
	document.Number = NumberRule{Prefix: "ПЛ"}
	if err := document.Validate(); err != nil || document.NumberPrefix() != "ПЛ" {
		t.Fatalf("declared prefix: %q, %v", document.NumberPrefix(), err)
	}
	for name, prefix := range map[string]string{"dash": "P-L", "space": "P L", "too long": "ABCDEFGHIJK"} {
		document.Number = NumberRule{Prefix: prefix}
		if err := document.Validate(); err == nil {
			t.Fatalf("%s prefix %q accepted", name, prefix)
		}
	}
	catalog := Definition{Key: "vehicle", Name: "Vehicle", Route: "vehicles", Table: "cat_vehicles", Kind: CatalogKind, Number: NumberRule{Prefix: "V"}}
	if err := catalog.Validate(); err == nil || !strings.Contains(err.Error(), "only a document") {
		t.Fatalf("a catalog declared a number rule: %v", err)
	}
}
