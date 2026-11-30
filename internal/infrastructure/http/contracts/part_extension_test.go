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
	Goods []contractGoodsLine `db:"-" json:"goods"`
}

type contractGoodsLine struct {
	LineID   id.ID `db:"line_id" json:"lineId"`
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
	require.Len(t, ext.Routes, 8)
	require.Len(t, ext.Contracts, 4)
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
	field, ok := ext.Contracts[2].Type.FieldByName("Article")
	require.True(t, ok)
	elem, ok := httpvalue.OptionalElement(field.Type)
	require.True(t, ok)
	require.Equal(t, reflect.TypeFor[string](), elem)
}
