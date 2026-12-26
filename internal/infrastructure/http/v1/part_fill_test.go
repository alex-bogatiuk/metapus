package v1

import (
	"context"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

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
