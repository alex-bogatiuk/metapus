package v1

import (
	"fmt"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type partOrder struct {
	entity.Document
	Items   []plainPartLine `db:"-" json:"items"`
	Reasons []plainPartLine `db:"-" json:"visit_reasons"`
	Costs   []plainPartLine `db:"-" json:"costs"`
}

func (partOrder) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.DocumentKind, Key: "part_order", Name: "PartOrder", Route: "part-orders", Table: "doc_part_orders",
		Parts: []entity.Part{{Key: "goods", Field: "items"}, {Key: "reasons", Field: "visit_reasons"}}, DerivedParts: []string{"costs"}}
}
func (*partOrder) GetDocumentType() string { return "PartOrder" }

type plainPartLine struct {
	LineID id.ID  `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int    `db:"line_no" json:"lineNo"`
	Note   string `db:"note" json:"note"`
}
type otherPartLine plainPartLine

type aliasPartDocument struct {
	*AutoDocument[autoWaybill, *autoWaybill]
}

func (aliasPartDocument) ReferenceTypes() []string { return []string{"trip"} }

type customPartDocument struct{ explicitReceipt }

func (customPartDocument) RegisterRoutes(*gin.RouterGroup, DocumentDeps) {}
func (customPartDocument) ReferenceTypes() []string                      { return []string{"custom_receipt"} }

func TestAddPartRejects(t *testing.T) {
	newRegistry := func() *FactoryRegistry {
		reg := NewFactoryRegistry()
		reg.RegisterCatalog(Catalog[autoProbe](metadata.Presentation{}).References("vehicle"))
		reg.RegisterDocument(Document[partOrder](metadata.Presentation{}))
		reg.RegisterDocument(aliasPartDocument{Document[autoWaybill](metadata.Presentation{})})
		return reg
	}
	registerKey := func(key string) func() {
		return func() {
			reg := newRegistry()
			reg.RegisterExtension(AddPart[partOrder, plainPartLine]("shop", key, ""))
			reg.checkExtensionTargets()
		}
	}
	checkRegistry := func(extensions ...ExtensionRegistration) {
		reg := newRegistry()
		for _, ext := range extensions {
			reg.RegisterExtension(ext)
		}
		reg.checkExtensionTargets()
	}
	header := func() ExtensionRegistration {
		return Extend[partOrder, struct {
			Comment string `db:"comment" json:"comment"`
		}]("shop", "Shop")
	}
	lines := func() ExtensionRegistration { return ExtendPart[partOrder, plainPartLine, lineShop]("goods", "goods") }
	collision := func() ExtensionRegistration { return AddPart[partOrder, plainPartLine]("goods", "goods", "") }

	tests := []struct {
		name string
		give func()
		want string
	}{
		{"catalog", func() { AddPart[extPart, plainPartLine]("shop", "notes", "") }, "target must be a document"},
		{"wrong ref type", rejectAddedLine[badAddedRefType], "a reference must use id.ID or *id.ID"},
		{"wrong column", rejectAddedLine[badAddedColumn], "in snake case"},
		{"duplicate column", rejectAddedLine[badAddedDuplicateColumn], `duplicate column "sku_code"`},
		{"shadowed duplicate column", rejectAddedLine[badAddedShadowedColumn], `duplicate column "sku"`},
		{"shadowed invalid column", rejectAddedLine[badAddedShadowedColumnName], `column "legacy_sku" must be the json name "sku" in snake case`},
		{"unexported column", rejectAddedLine[badAddedUnexportedColumn], `column "sku" must be on an exported field`},
		{"derived collection", registerKey("costs"), `"costs" is already a document collection`},
		{"filter alias", registerKey("visit_reasons"), `part filter prefix "visit_reasons"`},
		{"explicit document", func() {
			reg := NewFactoryRegistry()
			reg.RegisterDocument(explicitReceipt{})
			reg.RegisterExtension(AddPart[autoReceipt, plainPartLine]("shop", "notes", ""))
			reg.checkExtensionTargets()
		}, "not declared with Document"},
		{"owner", func() { AddPart[partOrder, plainPartLine]("Shop", "notes", "") }, "lowercase identifier"},
		{"double underscore", registerKey("visit__reasons"), "single underscores"},
		{"wrong key case", registerKey("visitReasons"), "in snake case"},
		{"header field", registerKey("description"), `"description" is already a field`},
		{"server field", registerKey("posted"), `"posted" is already a field`},
		{"base part", registerKey("items"), `"items" is already a field or part`},
		{"header extension", func() { checkRegistry(header(), AddPart[partOrder, plainPartLine]("shop", "comment", "")) }, "header extension field"},
		{"header extension reverse", func() { checkRegistry(AddPart[partOrder, plainPartLine]("shop", "comment", ""), header()) }, "header extension field"},
		{"another added part", func() {
			checkRegistry(AddPart[partOrder, plainPartLine]("shop", "notes", ""), AddPart[partOrder, otherPartLine]("other", "notes", ""))
		}, "already an add-on part"},
		{"line extension table", func() { checkRegistry(lines(), collision()) }, `table "doc_part_orders__goods__goods" is already used`},
		{"line extension table reverse", func() { checkRegistry(collision(), lines()) }, `table "doc_part_orders__goods__goods" is already used`},
		{"long table", registerKey("abcdefghijklmnopqrstuvwxyz_abcdefghijklmnopqrstuvwxyz"), "63-byte identifier limit"},
		{"no line ID", rejectAddedLine[badAddedNoID], "must map line_id and line_no"},
		{"no line number", rejectAddedLine[badAddedNoNumber], "must map line_id and line_no"},
		{"document ID", rejectAddedLine[badAddedDocumentID], "must not map document_id"},
		{"unknown target", func() { checkRegistry(AddPart[partOrder, badAddedUnknown]("shop", "notes", "")) }, "no registered entity"},
		{"document ref", func() { checkRegistry(AddPart[partOrder, badAddedDoc]("shop", "notes", "")) }, "add-on references to documents are not supported yet"},
		{"document alias", func() { checkRegistry(AddPart[partOrder, badAddedDocAlias]("shop", "notes", "")) }, "add-on references to documents are not supported yet"},
		{"custom document ref", func() {
			reg := newRegistry()
			reg.RegisterCustomDocument(customPartDocument{})
			reg.RegisterExtension(AddPart[partOrder, struct {
				plainPartLine
				ReceiptID *id.ID `db:"receipt_id" json:"receiptId" meta:"ref:custom_receipt"`
			}]("shop", "notes", ""))
			reg.checkExtensionTargets()
		}, "add-on references to documents are not supported yet"},
		{"bare ID", rejectAddedLine[badAddedBareID], "an ID field must declare"},
		{"reference JSON name", rejectAddedLine[badAddedRefName], "must end in Id"},
		{"compound reference", rejectAddedLine[badAddedCompound], "compound references are not allowed"},
		{"nested compound reference", rejectAddedLine[badAddedNestedCompound], "compound references are not allowed"},
		{"slice of compound references", rejectAddedLine[badAddedCompoundSlice], "compound references are not allowed"},
		{"defined compound reference", rejectAddedLine[badAddedDefinedLink], "compound references are not allowed"},
		{"slice of defined compound references", rejectAddedLine[badAddedDefinedLinkSlice], "compound references are not allowed"},
		{"compound reference through map array and pointer", rejectAddedLine[badAddedCompoundMap], "compound references are not allowed"},
		{"repeated line type", func() {
			checkRegistry(AddPart[partOrder, plainPartLine]("shop", "notes", ""), AddPart[partOrder, plainPartLine]("shop", "remarks", ""))
		}, "already used for part_order.notes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() { require.Contains(t, fmt.Sprint(recover()), tt.want) }()
			tt.give()
		})
	}
	t.Run("catalog alias and two parts", func(t *testing.T) {
		reg := newRegistry()
		reg.RegisterExtension(AddPart[partOrder, aliasAddedLine]("shop", "notes", "Notes"))
		reg.RegisterExtension(AddPart[partOrder, otherPartLine]("shop", "remarks", "Remarks"))
		require.NotPanics(t, reg.checkExtensionTargets)
		require.Len(t, reg.Extensions(), 2)
	})
	t.Run("header line extension and owned part", func(t *testing.T) {
		require.NotPanics(t, func() {
			checkRegistry(header(), ExtendPart[partOrder, plainPartLine, lineShop]("shop", "goods"), AddPart[partOrder, otherPartLine]("shop", "notes", ""))
		})
	})
}

func rejectAddedLine[L any]() { AddPart[partOrder, L]("shop", "notes", "") }

type badAddedRefType struct {
	LineID id.ID  `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int    `db:"line_no" json:"lineNo"`
	ItemID string `db:"item_id" json:"itemId" meta:"ref:auto_probe"`
}

type badAddedColumn struct {
	LineID   id.ID  `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo   int    `db:"line_no" json:"lineNo"`
	ItemName string `db:"name" json:"itemName"`
}

type badAddedNoID struct {
	LineNo int `db:"line_no" json:"lineNo"`
}

type badAddedNoNumber struct {
	LineID id.ID `db:"line_id" json:"lineId" meta:"type:id"`
}

type badAddedDocumentID struct {
	LineID     id.ID `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo     int   `db:"line_no" json:"lineNo"`
	DocumentID id.ID `db:"document_id" json:"documentId"`
}

type badAddedUnknown struct {
	LineID id.ID  `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int    `db:"line_no" json:"lineNo"`
	ItemID *id.ID `db:"item_id" json:"itemId" meta:"ref:unknown"`
}

type badAddedDoc struct {
	LineID id.ID `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int   `db:"line_no" json:"lineNo"`
	ItemID id.ID `db:"item_id" json:"itemId" meta:"ref:auto_waybill"`
}

type badAddedDocAlias struct {
	LineID id.ID  `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int    `db:"line_no" json:"lineNo"`
	ItemID *id.ID `db:"item_id" json:"itemId" meta:"ref:trip"`
}

type badAddedBareID struct {
	LineID id.ID `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int   `db:"line_no" json:"lineNo"`
	ItemID id.ID `db:"item_id" json:"itemId"`
}

type badAddedRefName struct {
	LineID id.ID `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int   `db:"line_no" json:"lineNo"`
	ItemID id.ID `db:"item" json:"item" meta:"ref:vehicle"`
}

type badAddedCompound struct {
	LineID   id.ID           `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo   int             `db:"line_no" json:"lineNo"`
	Resource entity.TypedRef `db:"resource" json:"resource"`
}

type aliasAddedLine struct {
	LineID id.ID  `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int    `db:"line_no" json:"lineNo"`
	ItemID *id.ID `db:"item_id" json:"itemId" meta:"ref:vehicle"`
}

type badAddedDuplicateColumn struct {
	plainPartLine
	SKUCode       string `db:"sku_code" json:"skuCode"`
	SKUCodeLegacy string `db:"sku_code" json:"sku_code"`
}

type compoundWrapper struct {
	Ref entity.TypedRef `json:"ref"`
}

type badAddedNestedCompound struct {
	plainPartLine
	Resource compoundWrapper `db:"resource" json:"resource"`
}

type badAddedCompoundSlice struct {
	plainPartLine
	Resources []entity.TypedRef `db:"resources" json:"resources"`
}

type badAddedCompoundMap struct {
	plainPartLine
	Resources map[string][1]*compoundWrapper `db:"resources" json:"resources"`
}

type embeddedAddedSKU struct {
	SKU string `db:"sku" json:"sku"`
}

type badAddedShadowedColumn struct {
	plainPartLine
	SKU string `db:"sku" json:"sku"`
	embeddedAddedSKU
}

type embeddedLegacyAddedSKU struct {
	SKU string `db:"legacy_sku" json:"sku"`
}

type badAddedShadowedColumnName struct {
	plainPartLine
	SKU string `db:"sku" json:"sku"`
	embeddedLegacyAddedSKU
}

type addedLink entity.TypedRef

type badAddedDefinedLink struct {
	plainPartLine
	Link addedLink `db:"link" json:"link"`
}

type badAddedDefinedLinkSlice struct {
	plainPartLine
	Links []addedLink `db:"links" json:"links"`
}

type badAddedUnexportedColumn struct {
	plainPartLine
	sku string `db:"sku"`
}

// The unexported column exists only to be rejected by the declaration check.
var _ = badAddedUnexportedColumn{sku: "unused"}

func TestAddedPartLeftOutOfACopy(t *testing.T) {
	t.Parallel()
	copied, own := AddPart[partOrder, plainPartLine]("shop", "notes", ""), AddPart[partOrder, plainPartLine]("shop", "advice", "").NoCopy()
	require.False(t, copied.spec.addedMetadata().NoCopy)
	require.True(t, own.spec.addedMetadata().NoCopy)
}
