package v1

import (
	"context"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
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
		Shared string          `db:"shared" json:"shared" meta:"readOnly:true"`
	}
	type model struct {
		entity.Catalog
		Embedded
	}
	fields := newAutoFields()
	require.NoError(t, fields.addColumns(reflect.TypeFor[model](), false, nil))
	require.Equal(t, map[string]string{"target": "Target", "shared": "Shared"}, fields.names, "the base of the platform is mapped apart")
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

type linkedDoc struct {
	entity.Document
	ReceiptID *id.ID `db:"receipt_id" json:"receiptId" meta:"ref:auto_receipt"`
}

func (linkedDoc) EntityDefinition() entity.Definition {
	return entity.Definition{Key: "linked_doc", Name: "LinkedDoc", Kind: entity.DocumentKind, Table: "doc_linked", Route: "linked-docs"}
}
func (*linkedDoc) GetDocumentType() string { return "LinkedDoc" }

// A target without a Basis keeps the source in an ordinary reference, unless
// the platform would have to guess which one.
func TestBasisThroughAnOrdinaryReference(t *testing.T) {
	rule := Basis("Связанный", func(context.Context, *autoReceipt, *linkedDoc) error { return nil })
	var draft linkedDoc
	source := id.New()
	rule.keep(reflect.ValueOf(&draft).Elem(), source)
	require.Equal(t, &source, draft.ReceiptID)

	key := autoReceiptDefinition.Key
	require.Equal(t, "ReceiptID", basisLink(reflect.TypeFor[linkedDoc](), key))
	require.Empty(t, basisLink(reflect.TypeFor[linkedDoc](), "another"))
	type two struct {
		linkedDoc
		First  *id.ID `db:"first_id" json:"firstId" meta:"ref:auto_receipt"`
		Second *id.ID `db:"second_id" json:"secondId" meta:"ref:auto_receipt"`
	}
	require.Empty(t, basisLink(reflect.TypeFor[two](), key), "two candidates")
	type calculated struct {
		entity.Document
		ReceiptID *id.ID `db:"receipt_id" json:"receiptId" meta:"ref:auto_receipt,readOnly:true"`
	}
	require.Empty(t, basisLink(reflect.TypeFor[calculated](), key), "the server's field")
	type required struct {
		entity.Document
		ReceiptID id.ID `db:"receipt_id" json:"receiptId" meta:"ref:auto_receipt"`
	}
	require.Empty(t, basisLink(reflect.TypeFor[required](), key))
}
