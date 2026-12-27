package v1

import (
	"context"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts/spec"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

func TestFillPartDeclaresItsCommandAndContract(t *testing.T) {
	fill := func(context.Context, *autoInvoice) error { return nil }
	document := func() *AutoDocument[autoInvoice, *autoInvoice] {
		return Document[autoInvoice](metadata.Presentation{Singular: "Счёт", Plural: "Счета"})
	}
	doc := document().FillPart("lines", "Заполнить", fill)

	def := metadata.EntityDef{TableParts: []metadata.TablePartDef{{Name: "lines"}, {Name: "taxes"}}}
	bindPartFills(&def, doc)
	require.Equal(t, "Заполнить", def.TableParts[0].FillLabel)
	require.Empty(t, def.TableParts[1].FillLabel)

	var bundle spec.Bundle
	doc.fillContracts(&bundle, autoShapeFor[autoInvoice]())
	require.Len(t, bundle.Contracts, 1)
	header := bundle.Contracts[0].Type.Field(0)
	require.Equal(t, `json:"document"`, string(header.Tag))
	names := jsonNames(header.Type)
	require.Contains(t, names, "date")
	require.NotContains(t, names, "lines", "the form sends the header alone")
	require.NotContains(t, names, "fee", "a calculated field is the server's")
	require.Equal(t, reflect.Struct, header.Type.Kind())

	require.Panics(t, func() { document().FillPart("missing", "Заполнить", fill) })
	require.Panics(t, func() { document().FillPart("lines", "", fill) })
	require.Panics(t, func() { document().FillPart("lines", "Заполнить", nil) })
	require.Panics(t, func() { document().FillPart("lines", "Раз", fill).FillPart("lines", "Два", fill) })
}

// The command of a disabled option is not offered, and the server refuses it.
func TestFillPartBelongsToItsOption(t *testing.T) {
	fill := func(context.Context, *autoInvoice) error { return nil }
	document := func() *AutoDocument[autoInvoice, *autoInvoice] {
		return Document[autoInvoice](metadata.Presentation{Singular: "Счёт", Plural: "Счета"})
	}
	opt := options.NewOption("details", "Детали")
	require.Panics(t, func() { document().FillPart("lines", "Заполнить", fill, nil) })
	require.Panics(t, func() { document().FillPart("lines", "Заполнить", fill, opt, opt) })
	require.Empty(t, document().FillPart("lines", "Заполнить", fill).partFillOptions())

	undeclared := NewFactoryRegistry()
	RegisterInLayer(undeclared, RegistrationLayer{Kind: LayerBase}, func(r *FactoryRegistry) {
		r.RegisterDocument(document().FillPart("lines", "Заполнить", fill, opt))
	})
	require.PanicsWithValue(t, `auto_invoice.lines: option "details" is not declared in an eligible layer`, undeclared.ResolveMetadata)

	reg := NewFactoryRegistry()
	RegisterInLayer(reg, RegistrationLayer{Kind: LayerBase}, func(r *FactoryRegistry) {
		DeclareOption(r, opt)
		r.RegisterDocument(document().FillPart("lines", "Заполнить", fill, opt))
	})
	reg.ResolveMetadata()
	meta := BuildReadRegistry(reg)
	label := func(r *metadata.Registry) string {
		def, ok := r.Get(autoInvoiceDefinition.Name)
		require.True(t, ok)
		for _, part := range def.TableParts {
			if part.Name == "lines" {
				return part.FillLabel
			}
		}
		t.Fatal("no part")
		return ""
	}
	require.Equal(t, "Заполнить", label(meta))
	require.Empty(t, label(meta.VisibleFields(func(key, part, name string) bool {
		return key == autoInvoiceDefinition.Key && part == "lines" && name == ""
	})))
}
