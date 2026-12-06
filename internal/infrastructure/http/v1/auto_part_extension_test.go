package v1

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type lineShop struct {
	RequestedArticle string `db:"requested_article" json:"requestedArticle" binding:"max=8"`
}

func TestExtendPartRejects(t *testing.T) {
	tests := []struct {
		name string
		give func()
		want string
	}{
		{"catalog", func() { ExtendPart[extPart, autoReceiptItem, lineShop]("shop", "goods") }, "target must be a document"},
		{"missing part", func() { ExtendPart[autoReceipt, autoReceiptItem, lineShop]("shop", "items") }, "unknown part"},
		{"line type", func() { ExtendPart[autoReceipt, autoReceiptService, lineShop]("shop", "goods") }, "line type"},
		{"owner", func() { ExtendPart[autoReceipt, autoReceiptItem, lineShop]("Shop", "goods") }, "lowercase identifier"},
		{"base JSON name", rejectLineField[struct {
			Product string `db:"product" json:"product"`
		}], `json name "product"`},
		{"base column", rejectLineField[struct {
			Product string `db:"product_id" json:"product_id"`
		}], `column "product_id"`},
		{"line ID", rejectLineField[struct {
			Field string `db:"line_id" json:"line_id"`
		}], `column "line_id"`},
		{"line number", rejectLineField[struct {
			Field string `db:"line_no" json:"lineNo"`
		}], `json name "lineNo"`},
		{"document ID", rejectLineField[struct {
			Field string `db:"document_id" json:"document_id"`
		}], `column "document_id"`},
		{"ref", rejectLineField[struct {
			Field *id.ID `db:"brand_id" json:"brandId" meta:"ref:brand"`
		}], "references are not allowed"},
		{"calc", rejectLineField[struct {
			Field int `db:"field" json:"field" meta:"calc:a*b"`
		}], "calculated field"},
		{"required", rejectLineField[struct {
			Field string `db:"field" json:"field" binding:"required"`
		}], "binding required is not allowed"},
		{"bare ID", rejectLineField[struct {
			Field id.ID `db:"field" json:"field"`
		}], "ID fields are not allowed"},
		{"bare ID pointer", rejectLineField[struct {
			Field *id.ID `db:"field" json:"field"`
		}], "ID fields are not allowed"},
		{"nested", rejectLineField[struct {
			Field lineShop `db:"field" json:"field"`
		}], "nested field type"},
		{"embedded", rejectLineField[struct{ lineShop }], "embedded field"},
		{"column format", rejectLineField[struct {
			Field string `db:"requestedArticle" json:"requestedArticle"`
		}], "snake case"},
		{"second extension with same json name", func() {
			reg := receiptPartRegistry()
			reg.RegisterExtension(ExtendPart[autoReceipt, autoReceiptItem, struct {
				Article string `db:"requested_article" json:"requestedArticle"`
			}]("other", "goods"))
		}, "already declared by shop"},
		{"second extension with same column", func() {
			reg := receiptPartRegistry()
			reg.RegisterExtension(ExtendPart[autoReceipt, autoReceiptItem, struct {
				Article string `db:"requested_article" json:"requested_article"`
			}]("other", "goods"))
		}, "already declared by shop"},
		{"duplicate part", func() {
			reg := receiptPartRegistry()
			reg.RegisterExtension(ExtendPart[autoReceipt, autoReceiptItem, lineShop]("shop", "goods"))
		}, "duplicate extension"},
		{"same type for two parts", func() {
			reg := receiptPartRegistry()
			reg.RegisterExtension(ExtendPart[autoReceipt, autoReceiptService, lineShop]("shop", "services"))
		}, "already used for auto_receipt.goods"},
		{"undeclared document", func() {
			reg := receiptPartRegistry()
			reg.RegisterDocument(explicitReceipt{})
			reg.checkExtensionTargets()
		}, "not declared with Document"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() { require.Contains(t, fmt.Sprint(recover()), tt.want) }()
			tt.give()
		})
	}
	t.Run("header and part coexist", func(t *testing.T) {
		reg := receiptPartRegistry()
		reg.RegisterExtension(Extend[autoReceipt, receiptShop]("shop", "Shop"))
		doc := Document[autoReceipt](metadata.Presentation{})
		reg.RegisterDocument(doc)
		require.NotPanics(t, reg.checkExtensionTargets)
		require.Len(t, doc.extensionSpecs(), 2)
	})
	t.Run("zero line id", func(t *testing.T) {
		part := ExtendPart[autoReceipt, autoReceiptItem, lineShop]("shop", "goods")
		require.PanicsWithValue(t, "OfLine requires a nonzero line_id", func() {
			part.OfLine(&autoReceipt{}, id.ID{})
		})
	})
}

func rejectLineField[E any]() { ExtendPart[autoReceipt, autoReceiptItem, E]("shop", "goods") }

func receiptPartRegistry() *FactoryRegistry {
	reg := NewFactoryRegistry()
	reg.RegisterExtension(ExtendPart[autoReceipt, autoReceiptItem, lineShop]("shop", "goods"))
	return reg
}

func TestLineExtensionDecodesOptionalValue(t *testing.T) {
	reg := receiptPartRegistry()
	document := Document[autoReceipt](metadata.Presentation{})
	reg.RegisterDocument(document)
	shape := extendAutoShape(autoShapeFor[autoReceipt](), document.extensionSpecs())
	extension := ExtendPart[autoReceipt, autoReceiptItem, lineShop]("shop", "goods")
	key := id.New()
	model := &autoReceipt{Items: []autoReceiptItem{{LineID: key}}}
	extension.OfLine(model, key).RequestedArticle = "stored"
	for _, tt := range []struct {
		give, want string
	}{
		{"", "stored"},
		{`,"requestedArticle":"value"`, "value"},
		{`,"requestedArticle":null`, ""},
	} {
		body := fmt.Sprintf(`{"version":1,"date":"2026-11-28T10:00:00Z","items":[{"lineId":%q,"productId":%q,"quantity":1%s}]}`, key, id.New(), tt.give)
		update := AutoUpdate[autoReceipt]{shape: shape}
		require.NoError(t, json.UnmarshalStrict([]byte(body), &update))
		shape.applyAutoRequest(update.value, model)
		require.Equal(t, tt.want, extension.OfLine(model, key).RequestedArticle)
	}
}

func TestBasisMasksExtensions(t *testing.T) {
	reg := NewFactoryRegistry()
	source := Document[autoReceipt](metadata.Presentation{})
	reg.RegisterDocument(source)
	reg.RegisterDocument(Document[autoWaybill](metadata.Presentation{}))
	head := Extend[autoReceipt, receiptShop]("shop", "Shop")
	part := ExtendPart[autoReceipt, autoReceiptItem, lineShop]("shop", "goods")
	reg.RegisterExtension(head)
	reg.RegisterExtension(part)
	lineID := id.New()
	var seen [2]string
	rule := Basis[autoReceipt, autoWaybill]("fill", func(_ context.Context, doc *autoReceipt, _ *autoWaybill) error {
		seen = [2]string{head.Of(doc).Vehicle, part.OfLine(doc, doc.Items[0].LineID).RequestedArticle}
		return nil
	})
	reg.RegisterBasis(rule)
	reg.checkBasisRules()
	source.storeBasisReader(func(_ context.Context, _ id.ID) (*autoReceipt, error) {
		doc := &autoReceipt{Items: []autoReceiptItem{{LineID: lineID}}}
		head.Of(doc).Vehicle = "vin"
		part.OfLine(doc, lineID).RequestedArticle = "OC90"
		return doc, nil
	}, source.extensionSpecs())

	ctx := context.Background()
	for _, tt := range []struct {
		name string
		give context.Context
		want [2]string
	}{
		{"visible", ctx, [2]string{"vin", "OC90"}},
		{"masked", security.WithFieldPolicies(ctx, map[string]*security.FieldPolicy{
			"auto_receipt:read": {AllowedFields: []string{"*", "-vehicle"}, TableParts: map[string][]string{"items": {"*", "-requested_article"}}},
		}), [2]string{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			doc, err := reg.readBasis(tt.give, rule.SourceKey(), id.New())
			require.NoError(t, err)
			require.NoError(t, rule.fill(tt.give, doc, &autoWaybill{}))
			require.Equal(t, tt.want, seen)
		})
	}
}

func TestLineExtensionMetadata(t *testing.T) {
	reg := receiptPartRegistry()
	doc := Document[autoReceipt](metadata.Presentation{})
	reg.RegisterDocument(doc)
	meta := metadata.NewRegistry()
	registerDocumentMetadata(doc, reg, meta, nil, autoDocumentCapabilities)
	def, ok := meta.Get(autoReceiptDefinition.Name)
	require.True(t, ok)
	part := def.TableParts[0]
	require.Equal(t, "items", part.Name)
	column := part.Columns[len(part.Columns)-1]
	require.Equal(t, "requestedArticle", column.Name)
	require.Empty(t, column.DBColumn)
	require.Equal(t, &metadata.ExtensionColumn{Table: "doc_auto_receipts__goods__shop", Column: "requested_article"}, column.Extension)
}
