package contracts_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts/spec"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/httpvalue"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type lineContractOrder struct {
	entity.Document
	Basis entity.TypedRef `db:"basis" json:"basis" meta:"label:Основание,refs:contract_basis"`

	Goods []contractGoodsLine `db:"-" json:"goods"`
}

type contractGoodsLine struct {
	LineID   id.ID `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo   int   `db:"line_no" json:"lineNo"`
	Quantity int   `db:"quantity" json:"quantity"`
}

func (lineContractOrder) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.DocumentKind, Key: "contract_order", Name: "ContractOrder",
		Route: "contract-orders", Table: "doc_contract_orders", Parts: []entity.Part{{Key: "goods", Field: "goods"}}}
}

func (*lineContractOrder) GetDocumentType() string { return "ContractOrder" }

type lineContractBasis struct{ entity.Document }

func (lineContractBasis) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.DocumentKind, Key: "contract_basis", Name: "ContractBasis",
		Route: "contract-bases", Table: "doc_contract_bases"}
}

func (*lineContractBasis) GetDocumentType() string { return "ContractBasis" }

type contractOrderHeader struct {
	VIN string `db:"vin" json:"vin"`
}

type contractOrderGoods struct {
	Article    string `db:"requested_article" json:"requestedArticle"`
	Normalized string `db:"normalized" json:"normalized" meta:"readOnly:true"`
}

func TestGeneratorPartExtension(t *testing.T) {
	base := v1.NewFactoryRegistry()
	base.RegisterDocument(v1.Document[lineContractOrder](metadata.Presentation{}))
	base.RegisterDocument(v1.Document[lineContractBasis](metadata.Presentation{}))
	base.RegisterBasis(v1.Basis[lineContractBasis, lineContractOrder]("Order", func(context.Context, *lineContractBasis, *lineContractOrder) error {
		return nil
	}))
	baseBundle := base.HTTPContracts()
	const path = "/document/contract-orders"
	for _, route := range baseBundle.Routes {
		if strings.HasPrefix(route.Path, path) && route.Response == "ContractOrderResponse" {
			require.Equal(t, []string{"goods"}, route.ResponseParts, route)
		}
	}

	addOn := v1.NewFactoryRegistry()
	addOn.RegisterExtension(v1.Extend[lineContractOrder, contractOrderHeader]("shop", "Shop"))
	addOn.RegisterExtension(v1.ExtendPart[lineContractOrder, contractGoodsLine, contractOrderGoods]("shop", "goods"))
	ext := addOn.HTTPContractsWithBase(baseBundle.Routes)
	require.Len(t, ext.Routes, 9)
	require.Len(t, ext.Contracts, 5)
	require.Equal(t, "ContractOrderShopListRow", ext.Routes[0].ResponseItem)
	require.Empty(t, ext.Routes[0].ResponsePartSchemas)
	baseLayer, err := contracts.NewLayer(contracts.PlatformModules, baseBundle.Contracts)
	require.NoError(t, err)
	routeTable, err := contracts.GenerateRoutesOn(baseLayer, contracts.PlatformModules, ext.Contracts, ext.Routes)
	require.NoError(t, err)
	for _, tt := range []struct {
		method, suffix string
		write          bool
	}{
		{"GET", "/:id", false}, {"POST", "", true}, {"PUT", "/:id", true},
		{"PUT", "/:id/repost", true}, {"POST", "/:id/deletion-mark", false},
		{"POST", "/:id/post", false}, {"POST", "/:id/unpost", false},
		{"GET", "/based-on/contract_basis/:id", false},
	} {
		t.Run(tt.method+" "+tt.suffix, func(t *testing.T) {
			key := `method: "` + tt.method + `", path: "` + path + tt.suffix + `"`
			require.Equal(t, 1, strings.Count(string(routeTable), key))
			start := strings.Index(string(routeTable), key)
			line, _, _ := strings.Cut(string(routeTable[start:]), "\n")
			require.Contains(t, line, `response: Wire.ContractOrderShopResponseSchema`)
			require.Contains(t, line, `responsePartSchemas: { "goods": Wire.ContractOrderGoodsLineShopResponseSchema }`)
			if tt.write {
				require.Contains(t, line, `request: Wire.ContractOrderShopRequestSchema`)
				require.Contains(t, line, `requestPartSchemas: { "goods": Wire.ContractOrderGoodsLineShopRequestSchema }`)
				require.Contains(t, line, `requestParts: { "goods": ["requestedArticle"] }`)
			} else {
				require.NotContains(t, line, "requestPartSchemas:")
			}
		})
	}

	declared := spec.Request[struct {
		Article httpvalue.Optional[string] `json:"article"`
	}]("DeclaredOptional")
	all := append(ext.Contracts, declared)
	types, err := contracts.Generate(all)
	require.NoError(t, err)
	require.Contains(t, string(types), `"requestedArticle"?: string | null`)
	require.Contains(t, string(types), `"article"?: string | null`)
	runtime, err := contracts.GenerateSchemas(all)
	require.NoError(t, err)
	require.Contains(t, string(runtime), `"requestedArticle": z.string().nullable().optional()`)
	require.Contains(t, string(runtime), `"article": z.string().nullable().optional()`)
	field, ok := ext.Contracts[3].Type.FieldByName("Article")
	require.True(t, ok)
	elem, ok := httpvalue.OptionalElement(field.Type)
	require.True(t, ok)
	require.Equal(t, reflect.TypeFor[string](), elem)
}

type contractOrderNote struct {
	LineID id.ID  `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int    `db:"line_no" json:"lineNo"`
	Note   string `db:"note" json:"note"`
}

func TestGeneratorAddedPart(t *testing.T) {
	base := v1.NewFactoryRegistry()
	base.RegisterDocument(v1.Document[lineContractOrder](metadata.Presentation{}))
	base.RegisterDocument(v1.Document[lineContractBasis](metadata.Presentation{}))
	base.RegisterBasis(v1.Basis[lineContractBasis, lineContractOrder]("Order", func(context.Context, *lineContractBasis, *lineContractOrder) error { return nil }))
	baseBundle := base.HTTPContracts()
	addon := v1.NewFactoryRegistry()
	addon.RegisterExtension(v1.Extend[lineContractOrder, contractOrderHeader]("shop", "Shop"))
	addon.RegisterExtension(v1.ExtendPart[lineContractOrder, contractGoodsLine, contractOrderGoods]("shop", "goods"))
	addon.RegisterExtension(v1.AddPart[lineContractOrder, contractOrderNote]("shop", "visit_notes", "Visit notes"))
	ext := addon.HTTPContractsWithBase(baseBundle.Routes)
	require.Len(t, ext.Routes, 9)
	require.Len(t, ext.Contracts, 7)
	require.Equal(t, "ContractOrderShopListRow", ext.Routes[0].ResponseItem)
	require.Empty(t, ext.Routes[0].ResponseParts)
	require.Empty(t, ext.Routes[0].ResponsePartSchemas)
	baseLayer, err := contracts.NewLayer(contracts.PlatformModules, baseBundle.Contracts)
	require.NoError(t, err)
	routeTable, err := contracts.GenerateRoutesOn(baseLayer, contracts.PlatformModules, ext.Contracts, ext.Routes)
	require.NoError(t, err)
	for _, route := range ext.Routes {
		t.Run(route.Method+" "+route.Path, func(t *testing.T) {
			key := `method: "` + route.Method + `", path: "` + route.Path + `"`
			table := string(routeTable)
			require.Equal(t, 1, strings.Count(table, key))
			line, _, _ := strings.Cut(table[strings.Index(table, key):], "\n")
			if route.Method == "GET" && route.Path == "/document/contract-orders" {
				require.Contains(t, line, `responseItem: Wire.ContractOrderShopListRowSchema`)
				require.NotContains(t, line, `responseParts:`)
				require.NotContains(t, line, `responsePartSchemas:`)
				return
			}
			require.Contains(t, line, `responseParts: ["visitNotes"]`)
			require.Contains(t, line, `"visitNotes": Wire.ContractOrderShopVisitNotesLineResponseSchema`)
			require.Contains(t, line, `"goods": Wire.ContractOrderGoodsLineShopResponseSchema`)
			require.Contains(t, line, `response: Wire.ContractOrderShopResponseSchema`)
			writes := route.Method == "PUT" || (route.Method == "POST" && route.Path == "/document/contract-orders")
			if writes {
				require.Contains(t, line, `requestFields: ["vin", "visitNotes"]`)
				require.Contains(t, line, `"visitNotes": ["lineId", "note"]`)
				require.Contains(t, line, `"visitNotes": Wire.ContractOrderShopVisitNotesLineRequestSchema`)
				require.Contains(t, line, `"goods": Wire.ContractOrderGoodsLineShopRequestSchema`)
			} else {
				require.Contains(t, line, `requestFields: null`)
				require.NotContains(t, line, `requestParts:`)
			}
		})
	}
}
