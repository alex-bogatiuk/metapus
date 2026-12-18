package v1

import (
	"context"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/domain"
)

func TestTypedRefDeclaration(t *testing.T) {
	type extra struct {
		Target entity.TypedRef `db:"target" json:"target" meta:"refs:auto_probe"`
	}
	type line struct {
		autoReceiptItem
		Target entity.TypedRef `db:"target" json:"target" meta:"refs:auto_probe"`
	}
	require.NotPanics(t, func() { Extend[autoReceipt, extra]("addon", "group") })
	require.NotPanics(t, func() { ExtendPart[autoReceipt, autoReceiptItem, extra]("addon", "goods") })
	require.NotPanics(t, func() { AddPart[autoReceipt, line]("addon", "pairs", "Pairs") })
}

func TestTypedRefEmbeddedHeader(t *testing.T) {
	type Embedded struct {
		Target entity.TypedRef `db:"target" json:"target" meta:"refs:pair_cat"`
	}
	type model struct {
		entity.Catalog
		Embedded
	}
	fields := newAutoFields()
	require.NoError(t, fields.addColumns(reflect.TypeFor[model](), false, nil))
	require.Equal(t, "Target", fields.names["target"])
	require.PanicsWithValue(t, "v1.model: missing typed reference registration", func() {
		domain.NewCatalogService(domain.CatalogServiceConfig[*model]{Definition: &extensionPartDefinition})
	})
}

func TestTypedRefBasisRequiresDeclaredSource(t *testing.T) {
	require.Panics(t, func() {
		Basis("missing basis", func(context.Context, *autoWaybill, *autoReceipt) error { return nil })
	})
	require.Panics(t, func() {
		Basis("undeclared source", func(context.Context, *autoWaybill, *autoWaybill) error { return nil })
	})
}
