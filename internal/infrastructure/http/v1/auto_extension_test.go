package v1

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts/spec"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

var extensionPartDefinition = entity.Definition{Kind: entity.CatalogKind, Key: "ext_part", Name: "ExtPart", Route: "ext-parts", Table: "cat_ext_parts"}

type extPart struct {
	entity.Catalog
	Article string `db:"article" json:"article" meta:"label:Артикул"`
}

func (extPart) EntityDefinition() entity.Definition { return extensionPartDefinition }

type extPartShop struct {
	Brand      string `db:"brand" json:"brand" meta:"label:Бренд"`
	Original   bool   `db:"original" json:"original" meta:"label:Оригинал"`
	Normalized string `db:"normalized" json:"normalized" meta:"label:Нормализованный,readOnly:true"`
}

type extPartReference struct {
	BrandID    *id.ID `db:"brand_id" json:"brandId" meta:"label:Бренд,ref:part_alias"`
	Normalized string `db:"normalized" json:"normalized" meta:"readOnly:true"`
}

func TestExtendRefusesFieldsThePlatformCannotServe(t *testing.T) {
	t.Parallel()
	def := extensionPartDefinition
	cases := map[string]struct {
		owner string
		model any
		want  string
	}{
		"owner":    {"Auto Shop", extPartShop{}, "lowercase identifier"},
		"embedded": {"shop", struct{ extPartShop }{}, "embedded field"},
		"no column": {"shop", struct {
			Brand string `json:"brand"`
		}{}, "needs a db column"},
		"snake case": {"shop", struct {
			Brand string `db:"brand_name" json:"brand"`
		}{}, "snake case"},
		"id": {"shop", struct {
			ID string `db:"id" json:"id"`
		}{}, "entity's id"},
		"reference": {"shop", struct {
			BrandID id.ID `db:"brand_id" json:"brandId" meta:"ref:brand"`
		}{}, "must use *id.ID"},
		"untyped ID": {"shop", struct {
			BrandID id.ID `db:"brand_id" json:"brandId"`
		}{}, "must declare meta"},
		"untyped ID pointer": {"shop", struct {
			BrandID *id.ID `db:"brand_id" json:"brandId"`
		}{}, "must declare meta"},
		"reference name": {"shop", struct {
			BrandID *id.ID `db:"brand" json:"brand" meta:"ref:ext_part"`
		}{}, "must end in Id"},
		"required": {"shop", struct {
			Brand string `db:"brand" json:"brand" binding:"required,min=1"`
		}{}, "binding required is not allowed"},
		"display collision": {"shop", struct {
			Brand   string `db:"brand" json:"brand"`
			BrandID *id.ID `db:"brand_id" json:"brandId" meta:"ref:ext_part"`
		}{}, `reference display "brand"`},
		"calculated": {"shop", struct {
			Total int `db:"total" json:"total" meta:"calc:a*b"`
		}{}, "OnWrite"},
		"no fields": {"shop", struct{}{}, "declares no fields"},
	}
	for name, tc := range cases {
		_, err := deriveExtensionSpec(tc.owner, "Магазин", def, reflect.TypeOf(tc.model))
		require.ErrorContains(t, err, tc.want, name)
	}
	other := def
	other.Kind = "register"
	_, err := deriveExtensionSpec("shop", "Магазин", other, reflect.TypeFor[extPartShop]())
	require.ErrorContains(t, err, "neither a catalog nor a document")
	_, err = deriveExtensionSpec("goods", "Магазин", autoReceiptDefinition, reflect.TypeFor[extPartShop]())
	require.ErrorContains(t, err, "the table of its part goods", "doc_auto_receipts__goods is the part's table")
}

func TestExtensionReferenceRegistration(t *testing.T) {
	t.Parallel()
	catalog := Catalog[extPart](metadata.Presentation{}).References("part_alias")
	reg := NewFactoryRegistry()
	reg.RegisterCatalog(catalog)
	reg.RegisterExtension(Extend[extPart, extPartReference]("shop", "Магазин"))
	shape := extendAutoShape(autoShapeFor[extPart](), catalog.extensionSpecs())
	require.Equal(t, map[string]string{"part_alias": "cat_ext_parts"}, catalog.referenceTables(shape))

	require.PanicsWithValue(t, `extension fleet of ext_part: field "brand" is a reference display of shop`, func() {
		reg.RegisterExtension(Extend[extPart, extPartShop]("fleet", "Автопарк"))
	})

	other := NewFactoryRegistry()
	otherCatalog := Catalog[extPart](metadata.Presentation{})
	other.RegisterCatalog(otherCatalog)
	other.RegisterExtension(Extend[extPart, struct {
		ArticleID *id.ID `db:"article_id" json:"articleId" meta:"ref:ext_part"`
	}]("shop", "Магазин"))
	require.PanicsWithValue(t, `extension shop of ext_part: reference display "article" is already a field of the catalog`, func() {
		otherCatalog.extensionSpecs()
	})

	docs := NewFactoryRegistry()
	docCatalog := Catalog[extPart](metadata.Presentation{})
	docs.RegisterCatalog(docCatalog)
	docs.RegisterDocument(Document[autoReceipt](metadata.Presentation{}))
	docs.RegisterExtension(Extend[extPart, struct {
		ReceiptID *id.ID `db:"receipt_id" json:"receiptId" meta:"ref:auto_receipt"`
	}]("shop", "Магазин"))
	require.PanicsWithValue(t, `extension shop of ext_part: field ReceiptID references "auto_receipt"; add-on references to documents are not supported yet`,
		func() { docCatalog.Build(CatalogDeps{}) })
}

func TestExtensionReferenceFilterMetadataAndContracts(t *testing.T) {
	t.Parallel()
	ext := Extend[extPart, extPartReference]("shop", "Магазин")
	def := metadata.Inspect(extPart{}, "ExtPart", metadata.TypeCatalog)
	def.Fields = append(def.Fields, ext.spec.metadataFields()...)
	def.RoutePrefix = "ext-parts"
	reg := metadata.NewRegistry()
	reg.Register(def)
	reg.RegisterReferenceMapping("part_alias", def.Name)
	filters := map[string]metadata.FilterFieldMeta{}
	for _, field := range def.ToFilterMeta(reg) {
		filters[field.Key] = field
	}
	require.Equal(t, "/catalog/ext-parts", filters["brandId"].RefEndpoint)
	var keys []string
	for _, field := range filters["brandId"].RefFields {
		keys = append(keys, field.Key)
	}
	require.Contains(t, keys, "article", "an extension's reference leads to the object's fields")
	require.Contains(t, keys, "normalized", "and to those an extension adds to it")

	reads := postgres.NewAuthorizedReadService(reg, nil)
	def.TableName = extPart{}.EntityDefinition().Table
	reg.Register(def)
	read, ok := reads.Definition(def.Name)
	require.True(t, ok)
	for _, field := range read.Fields {
		require.NotContains(t, []string{"brand_id", "normalized"}, field.Column)
	}

	bundle := ext.HTTPContracts()
	types, err := contracts.Generate(bundle.Contracts)
	require.NoError(t, err)
	require.Contains(t, string(types), `"brandId"?: string | null`)
	require.Contains(t, string(types), `"brand"?: PostgresRefDisplay`)
	schemas, err := contracts.GenerateSchemas(bundle.Contracts)
	require.NoError(t, err)
	require.Contains(t, string(schemas), `"brandId": z.guid().refine(`)
	require.Contains(t, string(schemas), `"brand": PostgresRefDisplaySchema.optional()`)
	routes, err := contracts.GenerateRoutesOn(nil, contracts.PlatformModules, bundle.Contracts, bundle.Routes)
	require.NoError(t, err)
	require.Contains(t, string(routes), `requestFields: ["brandId"]`)
	require.Contains(t, string(routes), `response: Wire.ExtPartShopResponseSchema`)
}

func TestExtensionIsNamedAfterItsCatalogAndAddOn(t *testing.T) {
	t.Parallel()
	ext := Extend[extPart, extPartShop]("auto_shop", "Магазин")
	require.Equal(t, "cat_ext_parts__auto_shop", ext.Table())
	bundle := ext.HTTPContracts()
	require.Equal(t, "ExtPartAutoShopRequest", bundle.Contracts[0].Name)
	require.Equal(t, "ExtPartAutoShopResponse", bundle.Contracts[1].Name)
	request := bundle.Contracts[0].Type
	require.Equal(t, 2, request.NumField(), "the read-only field is not writable")
	brand, _ := request.FieldByName("Brand")
	require.Equal(t, reflect.TypeFor[*string](), brand.Type, "an omitted field keeps its value")
	var routes []string
	for _, route := range bundle.Routes {
		require.True(t, route.Extends)
		routes = append(routes, route.Method+" "+route.Path)
	}
	require.Equal(t, []string{"GET /catalog/ext-parts", "GET /catalog/ext-parts/:id", "POST /catalog/ext-parts", "PUT /catalog/ext-parts/:id"}, routes)
}

func TestExtendedShapeCarriesTheExtensionBesideTheCatalog(t *testing.T) {
	t.Parallel()
	reg := NewFactoryRegistry()
	catalog := Catalog[extPart](metadata.Presentation{Singular: "Деталь", Plural: "Детали"})
	reg.RegisterCatalog(catalog)
	reg.RegisterExtension(Extend[extPart, extPartShop]("shop", "Магазин"))
	shape := extendAutoShape(autoShapeFor[extPart](), catalog.extensionSpecs())

	request := AutoCreate[extPart]{shape: shape}
	require.NoError(t, json.Unmarshal([]byte(`{"name":"Фильтр","article":"OC-90","brand":"MAHLE","original":true}`), &request))
	model := newAutoModel[extPart](request.value, entity.CatalogKind)
	shape.applyAutoRequest(request.value, model)
	ext := entity.ExtensionOf[extPartShop](model)
	require.Equal(t, extPartShop{Brand: "MAHLE", Original: true}, *ext)

	update := AutoUpdate[extPart]{shape: shape}
	require.NoError(t, json.Unmarshal([]byte(`{"name":"Фильтр","article":"OC-90","original":false,"version":1}`), &update))
	shape.applyAutoRequest(update.value, model)
	require.Equal(t, extPartShop{Brand: "MAHLE"}, *ext, "an omitted field keeps its value, a sent one replaces it")

	strict := AutoCreate[extPart]{shape: shape}
	require.Error(t, json.UnmarshalStrict([]byte(`{"name":"Фильтр","normalized":"X"}`), &strict), "a read-only field is not writable")
	base := AutoCreate[extPart]{}
	require.Error(t, json.UnmarshalStrict([]byte(`{"name":"Фильтр","brand":"MAHLE"}`), &base), "the catalog alone does not know the extension")

	ext.Normalized = "OC90"
	out, err := json.Marshal(shape.response(model, nil, nil))
	require.NoError(t, err)
	var body map[string]any
	require.NoError(t, json.Unmarshal(out, &body))
	require.Equal(t, "OC-90", body["article"])
	require.Equal(t, "MAHLE", body["brand"])
	require.Equal(t, "OC90", body["normalized"])

	bare, err := json.Marshal(shape.response(&extPart{Catalog: entity.NewCatalog("", "Без расширения")}, nil, nil))
	require.NoError(t, err)
	require.Contains(t, string(bare), `"brand":""`, "an item stored before the add-on reads as the zero extension")
}

func TestExtensionFieldsJoinTheCatalogMetadataInTheAddOnGroup(t *testing.T) {
	t.Parallel()
	reg := NewFactoryRegistry()
	catalog := Catalog[extPart](metadata.Presentation{Singular: "Деталь", Plural: "Детали"})
	reg.RegisterExtension(Extend[extPart, extPartShop]("shop", "Магазин"))
	reg.RegisterCatalog(catalog) // the extension may come first
	def := metadata.Inspect(extPart{}, "ExtPart", metadata.TypeCatalog)
	appendExtensionMetadata(&def, catalog)
	fields := map[string]metadata.FieldDef{}
	for _, f := range def.Fields {
		fields[f.Name] = f
	}
	require.Equal(t, "article", fields["article"].DBColumn)
	brand := fields["brand"]
	require.Equal(t, "Бренд", brand.Label)
	require.Equal(t, "Магазин", brand.Group)
	require.Empty(t, brand.DBColumn, "the catalog's table has no such column: reports and authorized reads skip it")
	require.True(t, fields["normalized"].ReadOnly)
}

func TestRegistryRefusesConflictingExtensions(t *testing.T) {
	t.Parallel()
	require.PanicsWithValue(t, "duplicate extension shop of ext_part", func() {
		reg := NewFactoryRegistry()
		reg.RegisterExtension(Extend[extPart, extPartShop]("shop", "Магазин"))
		reg.RegisterExtension(Extend[extPart, extPartShop]("shop", "Магазин"))
	})
	require.Panics(t, func() {
		reg := NewFactoryRegistry()
		reg.RegisterExtension(Extend[extPart, extPartShop]("shop", "Магазин"))
		reg.RegisterExtension(Extend[extPart, struct {
			Brand string `db:"brand" json:"brand"`
		}]("fleet", "Автопарк"))
	}, "two add-ons may not declare one field")

	reg := NewFactoryRegistry()
	catalog := Catalog[extPart](metadata.Presentation{Singular: "Деталь", Plural: "Детали"})
	reg.RegisterCatalog(catalog)
	reg.RegisterExtension(Extend[extPart, struct {
		Article string `db:"article" json:"article"`
	}]("shop", "Магазин"))
	require.PanicsWithValue(t, `extension shop of ext_part: json name "article" is already a field of the catalog`, func() { catalog.extensionSpecs() })

	orphan := NewFactoryRegistry()
	orphan.RegisterExtension(Extend[extPart, extPartShop]("shop", "Магазин"))
	require.PanicsWithValue(t, "extension shop of ext_part: the catalog is not registered", orphan.checkExtensionTargets)
}

func TestExtensionFieldsFollowTheFieldPolicies(t *testing.T) {
	t.Parallel()
	s, err := deriveExtensionSpec("shop", "Магазин", extensionPartDefinition, reflect.TypeFor[extPartShop]())
	require.NoError(t, err)
	ctx := security.WithFieldPolicies(context.Background(), map[string]*security.FieldPolicy{
		"ext_part:read":  {AllowedFields: []string{"*", "-original"}},
		"ext_part:write": {AllowedFields: []string{"*", "-brand", "-original"}},
	})
	edited := func(value extPartShop) reflect.Value { return reflect.ValueOf(&value).Elem() }
	stored := edited(extPartShop{Brand: "MANN", Original: true})

	forbidden := func(err error) bool { return apperror.IsAppError(err) && strings.Contains(err.Error(), "read-only") }
	require.True(t, forbidden(checkExtensionWrite(ctx, "ext_part", s, edited(extPartShop{Brand: "MANN"}), reflect.Value{})), "a new item may not fill a field the editor may not write")
	require.NoError(t, checkExtensionWrite(ctx, "ext_part", s, edited(extPartShop{Normalized: "X"}), reflect.Value{}), "server-owned fields are the hook's")

	value := edited(extPartShop{Brand: "MANN"})
	require.NoError(t, checkExtensionWrite(ctx, "ext_part", s, value, stored))
	require.True(t, value.FieldByName("Original").Bool(), "a hidden field the masked form sent back empty keeps its stored value")
	require.True(t, forbidden(checkExtensionWrite(ctx, "ext_part", s, edited(extPartShop{Brand: "BOSCH", Original: true}), stored)), "a readable field the editor may not write keeps its value")

	item := &extPart{Catalog: entity.NewCatalog("", "Фильтр")}
	*entity.ExtensionOf[extPartShop](item) = extPartShop{Brand: "MANN", Original: true}
	maskExtensions(ctx, "ext_part", []*extensionSpec{s}, []*extPart{item})
	require.Equal(t, extPartShop{Brand: "MANN"}, *entity.ExtensionOf[extPartShop](item), "the read projection hides what the read policy hides")
}

type receiptShop struct {
	Vehicle string `db:"vehicle" json:"vehicle" meta:"label:Автомобиль" binding:"max=17"`
	Mileage int    `db:"mileage" json:"mileage" meta:"label:Пробег"`
	Key     string `db:"key" json:"key" meta:"label:Ключ поиска,readOnly:true"`
}

func TestDocumentExtensionIsTheHeaderBesideTheParts(t *testing.T) {
	t.Parallel()
	ext := Extend[autoReceipt, receiptShop]("shop", "Магазин")
	require.Equal(t, "doc_auto_receipts__shop", ext.Table())
	var routes []string
	for _, route := range ext.HTTPContracts().Routes {
		routes = append(routes, route.Method+" "+route.Path)
	}
	require.Equal(t, []string{"GET /document/auto-receipts", "GET /document/auto-receipts/:id", "POST /document/auto-receipts", "PUT /document/auto-receipts/:id",
		"PUT /document/auto-receipts/:id/repost"}, routes, "a repost takes the update body")

	reg := NewFactoryRegistry()
	document := Document[autoReceipt](metadata.Presentation{Singular: "Приход", Plural: "Приходы"})
	reg.RegisterExtension(ext)
	reg.RegisterDocument(document)
	reg.checkExtensionTargets()
	shape := extendAutoShape(autoShapeFor[autoReceipt](), document.extensionSpecs())

	request := AutoCreate[autoReceipt]{shape: shape}
	require.NoError(t, json.Unmarshal([]byte(`{"date":"2026-11-28T10:00:00Z","warehouse":"Main","items":[{"productId":"`+id.New().String()+`","quantity":2}],"vehicle":"WVWZZZ1JZXW000001","mileage":120500,"postImmediately":true}`), &request))
	require.True(t, request.value.FieldByName("PostImmediately").Bool())
	model := newAutoModel[autoReceipt](request.value, entity.DocumentKind)
	shape.applyAutoRequest(request.value, model)
	require.Len(t, model.Items, 1)
	require.Equal(t, receiptShop{Vehicle: "WVWZZZ1JZXW000001", Mileage: 120500}, *entity.ExtensionOf[receiptShop](model))
	require.Error(t, json.UnmarshalStrict([]byte(`{"date":"2026-11-28T10:00:00Z","warehouse":"Main","key":"X"}`), &AutoCreate[autoReceipt]{shape: shape}), "a read-only field is not writable")

	out, err := json.Marshal(shape.response(model, nil, nil))
	require.NoError(t, err)
	var body map[string]any
	require.NoError(t, json.Unmarshal(out, &body))
	require.Equal(t, "Main", body["warehouse"])
	require.Equal(t, "WVWZZZ1JZXW000001", body["vehicle"])
	require.EqualValues(t, 120500, body["mileage"])
	require.Len(t, body["items"], 1)

	def := metadata.Inspect(autoReceipt{}, "AutoReceipt", metadata.TypeDocument)
	appendExtensionMetadata(&def, document)
	var group string
	for _, f := range def.Fields {
		if f.Name == "mileage" {
			group = f.Group
		}
	}
	require.Equal(t, "Магазин", group)
}

func TestDocumentExtensionNeedsItsDeclaredDocument(t *testing.T) {
	t.Parallel()
	ext := func() ExtensionRegistration { return Extend[autoReceipt, receiptShop]("shop", "Магазин") }
	orphan := NewFactoryRegistry()
	orphan.RegisterCatalog(Catalog[extPart](metadata.Presentation{Singular: "Деталь", Plural: "Детали"}))
	orphan.RegisterExtension(ext())
	require.PanicsWithValue(t, "extension shop of auto_receipt: the document is not registered", orphan.checkExtensionTargets,
		"a catalog of the same key would not do")

	explicit := NewFactoryRegistry()
	explicit.RegisterDocument(explicitReceipt{})
	explicit.RegisterExtension(ext())
	require.PanicsWithValue(t, "extension shop of auto_receipt: the document is not declared with Document", explicit.checkExtensionTargets)

	reg := NewFactoryRegistry()
	document := Document[autoReceipt](metadata.Presentation{Singular: "Приход", Plural: "Приходы"})
	reg.RegisterDocument(document)
	reg.RegisterExtension(Extend[autoReceipt, struct {
		Warehouse string `db:"warehouse" json:"warehouse"`
	}]("shop", "Магазин"))
	require.PanicsWithValue(t, `extension shop of auto_receipt: json name "warehouse" is already a field of the document`, func() { document.extensionSpecs() })
}

// explicitReceipt is a document registered by hand, which serves no extensions.
type explicitReceipt struct {
	EntityRegistration[autoReceipt]
}

func (explicitReceipt) HTTPContracts() spec.Bundle              { return spec.Bundle{} }
func (explicitReceipt) Build(DocumentDeps) DocumentRouteHandler { return nil }

func TestExtensionHooksRunInTheTransaction(t *testing.T) {
	t.Parallel()
	ext := Extend[autoReceipt, receiptShop]("shop", "Магазин")
	require.PanicsWithValue(t, `extension v1.receiptShop: "before_create" is not a transaction event`, func() {
		ext.On(domain.BeforeCreate, func(context.Context, *autoReceipt) error { return nil })
	})
	var seen []string
	for _, event := range []domain.HookEvent{domain.TransactionCreate, domain.TransactionPost} {
		ext.On(event, func(context.Context, *autoReceipt) error {
			seen = append(seen, "add-on:"+string(event))
			return nil
		})
	}
	hooks := domain.NewHookRegistry[*autoReceipt]()
	hooks.On(domain.TransactionPost, func(context.Context, *autoReceipt) error {
		seen = append(seen, "base")
		return nil
	})
	ext.installHooks(hooks, nil)
	require.NoError(t, hooks.Run(t.Context(), domain.TransactionPost, &autoReceipt{}))
	require.Equal(t, []string{"base", "add-on:transaction_post"}, seen)
}
