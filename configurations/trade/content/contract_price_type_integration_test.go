//go:build integration

package content_test

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/contract_trade"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/price_setting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/catalogs/contract"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/middleware"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const _contractsPath = "/catalog/contracts"

type contractRouteCapture struct{ routes v1.RouteContext }

func (c *contractRouteCapture) RegisterRoutes(ctx v1.RouteContext) { c.routes = ctx }

func (f *stockFixture) contractPriceRouter(t *testing.T) (*gin.Engine, v1.RouteContext) {
	t.Helper()
	capture := &contractRouteCapture{}
	sdktest.NewRouter(f.reg, capture)
	require.NotNil(t, capture.routes.Metadata)
	deps, _ := f.documentDeps(t)
	reads := postgres.NewAuthorizedReadService(capture.routes.Metadata, deps.PolicyEngine)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		ctx := c.Request.Context()
		c.Request = c.Request.WithContext(readaccess.WithService(ctx, reads))
		permissions := appctx.GetUser(ctx).Permissions
		set := make(map[string]struct{}, len(permissions))
		for _, permission := range permissions {
			set[permission] = struct{}{}
		}
		c.Set("permissions_set", set)
	}, middleware.ErrorHandler())
	for _, catalog := range f.reg.Catalogs() {
		path := "/catalog/" + catalog.RoutePrefix()
		if path == _contractsPath || path == _priceTypesPath {
			v1.RegisterCatalogRoutes(router.Group(path), catalog.Build(v1.CatalogDeps{
				BaseHandler: deps.BaseHandler, Numerator: deps.Numerator, PolicyEngine: deps.PolicyEngine,
			}), catalog.Permission())
		}
	}
	for _, document := range f.reg.Documents() {
		v1.RegisterDocumentRoutes(router.Group("/document/"+document.RoutePrefix()), document.Build(deps),
			document.Permission(), document.(v1.DocumentCapabilitiesProvider).DocumentCapabilities())
	}
	return router, capture.routes
}

func (f *stockFixture) contractBody(code string, kind contract.ContractType) map[string]any {
	return map[string]any{
		"code": code, "name": "Договор " + code, "type": kind, "counterpartyId": f.supplier, "currencyId": f.currency,
	}
}

func (f *stockFixture) storedContractPriceType(t *testing.T, contractID string) *id.ID {
	t.Helper()
	var stored *id.ID
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `
		SELECT price_type_id FROM cat_contracts__trade WHERE id = $1`, contractID).Scan(&stored))
	return stored
}

func contractPriceFilter(t *testing.T, operator string, value any) string {
	t.Helper()
	filter, err := json.Marshal([]map[string]any{{"field": "price_type_id", "operator": operator, "value": value}})
	require.NoError(t, err)
	return _contractsPath + "?filter=" + url.QueryEscape(string(filter))
}

func TestContractPriceTypeIsServedWithTheContract(t *testing.T) {
	f := newStockFixture(t)
	router, _ := f.contractPriceRouter(t)
	usd := f.addCurrency(t)
	price := callDocument(t, router, f.ctx, http.MethodPost, _priceTypesPath, map[string]any{
		"code": "PT-W", "name": "Оптовая", "currencyId": f.currency,
	}, 201)
	priceID := id.MustParse(price["id"].(string))
	body := f.contractBody("SALE", contract.TypeSale)
	body["priceTypeId"] = priceID
	created := callDocument(t, router, f.ctx, http.MethodPost, _contractsPath, body, 201)
	contractID := created["id"].(string)
	path := _contractsPath + "/" + contractID
	require.Equal(t, &priceID, f.storedContractPriceType(t, contractID))
	read := callDocument(t, router, f.ctx, http.MethodGet, path, nil, 200)
	require.Equal(t, priceID.String(), read["priceTypeId"])
	require.Equal(t, map[string]any{"id": priceID.String(), "name": "Оптовая", "code": "PT-W"}, read["priceType"])
	noPriceRead := f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: []string{"catalog:contract:read"}})
	withoutRef := callDocument(t, router, noPriceRead, http.MethodGet, path, nil, 200)
	require.Equal(t, priceID.String(), withoutRef["priceTypeId"])
	require.NotContains(t, withoutRef, "priceType")

	legacy := f.addContract(t, f.supplier, string(contract.TypeSale), &f.currency)
	for _, tt := range []struct {
		operator string
		value    any
		wantID   string
	}{
		{"eq", priceID, contractID}, {"not_null", nil, contractID}, {"null", nil, legacy.String()},
	} {
		list := callDocument(t, router, f.ctx, http.MethodGet, contractPriceFilter(t, tt.operator, tt.value), nil, 200)
		require.Len(t, list["items"], 1, tt.operator)
		require.Equal(t, tt.wantID, list["items"].([]any)[0].(map[string]any)["id"], tt.operator)
	}

	supply := f.contractBody("SUPPLY", contract.TypeSupply)
	supply["priceTypeId"] = priceID
	out := callDocument(t, router, f.ctx, http.MethodPost, _contractsPath, supply, 422)
	require.Equal(t, contract_trade.CodePriceTypeForSupply, out["code"])

	delete(body, "priceTypeId")
	body["version"], body["name"] = created["version"], "Договор с покупателем"
	updated := callDocument(t, router, f.ctx, http.MethodPut, path, body, 200)
	require.Equal(t, priceID.String(), updated["priceTypeId"])
	require.Equal(t, &priceID, f.storedContractPriceType(t, contractID))
	body["version"] = updated["version"]
	for _, tt := range []struct {
		field string
		give  any
		want  any
		code  string
	}{
		{"currencyId", usd, f.currency, price_type.CodeCurrencyMismatch},
		{"type", contract.TypeSupply, contract.TypeSale, contract_trade.CodePriceTypeForSupply},
	} {
		t.Run(tt.field, func(t *testing.T) {
			body[tt.field] = tt.give
			out := callDocument(t, router, f.ctx, http.MethodPut, path, body, 422)
			body[tt.field] = tt.want
			require.Equal(t, tt.code, out["code"])
			read := callDocument(t, router, f.ctx, http.MethodGet, path, nil, 200)
			require.Equal(t, updated["version"], read["version"])
			require.Equal(t, updated[tt.field], read[tt.field])
			require.Equal(t, &priceID, f.storedContractPriceType(t, contractID))
		})
	}

	callDocument(t, router, f.ctx, http.MethodPost, _priceTypesPath+"/"+priceID.String()+"/deletion-mark", map[string]any{"marked": true}, 200)
	updated = callDocument(t, router, f.ctx, http.MethodPut, path, body, 200)
	require.Equal(t, priceID.String(), updated["priceTypeId"])
	require.Equal(t, &priceID, f.storedContractPriceType(t, contractID))
	body["version"], body["priceTypeId"] = updated["version"], id.Nil()
	out = callDocument(t, router, f.ctx, http.MethodPut, path, body, 400)
	require.Equal(t, apperror.CodeValidation, out["code"])
	require.Equal(t, &priceID, f.storedContractPriceType(t, contractID))
	body["priceTypeId"] = nil
	cleared := callDocument(t, router, f.ctx, http.MethodPut, path, body, 200)
	require.Nil(t, cleared["priceTypeId"])
	require.NotContains(t, cleared, "priceType")
	require.Nil(t, f.storedContractPriceType(t, contractID))
}

func TestContractPriceTypeFillsANewOrder(t *testing.T) {
	f := newStockFixture(t)
	router, _ := f.contractPriceRouter(t)
	path := documentPath(customer_order.Definition)
	orderBody := func(number string, contractID any) map[string]any {
		body := f.documentBody(customer_order.Definition, number)
		body["goods"] = []map[string]any{{"itemId": f.oil, "quantity": 2}}
		if contractID != nil {
			body["contractId"] = contractID
		}
		return body
	}
	createContract := func(code string, kind contract.ContractType, price *id.ID, currency *id.ID) string {
		body := f.contractBody(code, kind)
		body["priceTypeId"], body["currencyId"] = price, currency
		return callDocument(t, router, f.ctx, http.MethodPost, _contractsPath, body, 201)["id"].(string)
	}
	checkStored := func(t *testing.T, out map[string]any, wantType *id.ID, wantPrice types.MinorUnits) {
		t.Helper()
		var storedType *id.ID
		var price, amount types.MinorUnits
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, `
			SELECT d.price_type_id, g.price, g.amount FROM doc_customer_orders d
			JOIN doc_customer_orders__goods g ON g.document_id = d.id WHERE d.id = $1`, out["id"]).Scan(&storedType, &price, &amount))
		require.Equal(t, wantType, storedType)
		require.Equal(t, wantPrice, price)
		require.Equal(t, wantPrice*2, amount)
	}

	withoutPrice := createContract("LATER", contract.TypeSale, nil, &f.currency)
	draft := callDocument(t, router, f.ctx, http.MethodPost, path, orderBody("draft", withoutPrice), 201)
	require.EqualValues(t, 1, draft["version"])
	checkStored(t, draft, nil, 0)
	retail := f.createPriceType(t, router, "Розничная", f.currency, true)
	wholesale := f.createPriceType(t, router, "Оптовая", f.currency, false)
	for _, list := range []struct {
		id     id.ID
		number string
		price  string
	}{{retail, "Розничная", "120"}, {wholesale, "Оптовая", "90"}} {
		setting := f.priceSettingBody(list.id)
		setting["number"], setting["postImmediately"] = list.number, true
		setting["prices"] = []map[string]any{{"itemId": f.oil, "price": list.price}}
		out := callDocument(t, router, f.ctx, http.MethodPost, documentPath(price_setting.Definition), setting, 201)
		require.Equal(t, true, out["posted"])
	}
	body := f.contractBody("LATER", contract.TypeSale)
	body["version"], body["priceTypeId"] = 1, wholesale
	callDocument(t, router, f.ctx, http.MethodPut, _contractsPath+"/"+withoutPrice, body, 200)

	sale := createContract("SALE", contract.TypeSale, &wholesale, &f.currency)
	other := createContract("OTHER", contract.TypeOther, &wholesale, &f.currency)
	noPrice := createContract("EMPTY", contract.TypeSale, nil, &f.currency)
	noExtension := f.addContract(t, f.supplier, string(contract.TypeSale), &f.currency)
	tests := []struct {
		name         string
		giveContract any
		giveExplicit *id.ID
		givePost     bool
		wantType     id.ID
		wantPrice    types.MinorUnits
	}{
		{name: "sale", giveContract: sale, wantType: wholesale, wantPrice: 90},
		{name: "post_immediately", giveContract: sale, givePost: true, wantType: wholesale, wantPrice: 90},
		{name: "other", giveContract: other, wantType: wholesale, wantPrice: 90},
		{name: "no_contract", wantType: retail, wantPrice: 120},
		{name: "contract_without_price", giveContract: noPrice, wantType: retail, wantPrice: 120},
		{name: "contract_without_extension", giveContract: noExtension, wantType: retail, wantPrice: 120},
		{name: "explicit", giveContract: sale, giveExplicit: &retail, wantType: retail, wantPrice: 120},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := orderBody(tt.name, tt.giveContract)
			if tt.giveExplicit != nil {
				body["priceTypeId"] = tt.giveExplicit
			}
			body["postImmediately"] = tt.givePost
			out := callDocument(t, router, f.ctx, http.MethodPost, path, body, 201)
			require.Equal(t, tt.wantType.String(), out["priceTypeId"])
			require.Equal(t, tt.givePost, out["posted"])
			checkStored(t, out, &tt.wantType, tt.wantPrice)
		})
	}
	out := callDocument(t, router, f.ctx, http.MethodPost, path, orderBody("change_contract", sale), 201)
	require.Equal(t, wholesale.String(), out["priceTypeId"])
	retailContract := createContract("RETAIL", contract.TypeSale, &retail, &f.currency)
	body = orderBody("change_contract", retailContract)
	body["organizationId"], body["version"], body["priceTypeId"] = f.organization, out["version"], out["priceTypeId"]
	out = callDocument(t, router, f.ctx, http.MethodPut, path+"/"+out["id"].(string), body, 200)
	require.Equal(t, retailContract, out["contractId"])
	require.Equal(t, wholesale.String(), out["priceTypeId"])
	checkStored(t, out, &wholesale, 90)
	delete(body, "priceTypeId")
	body["version"] = out["version"]
	out = callDocument(t, router, f.ctx, http.MethodPut, path+"/"+out["id"].(string), body, 200)
	require.Nil(t, out["priceTypeId"])
	checkStored(t, out, nil, 0)

	t.Run("stored_version_one_before_create", func(t *testing.T) {
		// Stop PostAndSave after its BeforeCreate hooks so it exercises the
		// existing-draft branch without attempting a second version-1 INSERT.
		stop := errors.New("observed PostAndSave hooks")
		var service *domain.BaseDocumentService[*customer_order.CustomerOrder]
		deps, _ := f.documentDeps(t)
		for _, document := range f.reg.Documents() {
			if document.EntityDefinition().Key != customer_order.Definition.Key {
				continue
			}
			document.(interface {
				Configure(func(*domain.BaseDocumentService[*customer_order.CustomerOrder])) *registry.AutoDocument[customer_order.CustomerOrder, *customer_order.CustomerOrder]
			}).Configure(func(s *domain.BaseDocumentService[*customer_order.CustomerOrder]) {
				service = s
				s.GetHooks().OnBeforeCreate(func(_ context.Context, doc *customer_order.CustomerOrder) error {
					require.Nil(t, doc.PriceTypeID)
					require.Zero(t, doc.Goods[0].Price)
					return stop
				})
			})
			document.Build(deps)
			break
		}
		require.NotNil(t, service)
		doc, err := service.GetByID(f.ctx, id.MustParse(draft["id"].(string)))
		require.NoError(t, err)
		require.Equal(t, 1, doc.GetVersion())
		require.NotNil(t, doc.ContractID)
		require.Equal(t, withoutPrice, doc.ContractID.String())
		require.ErrorIs(t, service.PostAndSave(f.ctx, doc), stop)
	})
	out = callDocument(t, router, f.ctx, http.MethodPost, path+"/"+draft["id"].(string)+"/post", nil, 200)
	require.Equal(t, true, out["posted"])
	require.Nil(t, out["priceTypeId"])
	checkStored(t, out, nil, 0)

	callDocument(t, router, f.ctx, http.MethodPost, _priceTypesPath+"/"+wholesale.String()+"/deletion-mark", map[string]any{"marked": true}, 200)
	out = callDocument(t, router, f.ctx, http.MethodPost, path, orderBody("marked", sale), 422)
	require.Equal(t, price_type.CodeInvalid, out["code"])
	usd := f.addCurrency(t)
	foreign := f.createPriceType(t, router, "Оптовая в USD", usd, false)
	noCurrency := createContract("NO-CURRENCY", contract.TypeSale, &foreign, nil)
	out = callDocument(t, router, f.ctx, http.MethodPost, path, orderBody("foreign", noCurrency), 422)
	require.Equal(t, price_type.CodeCurrencyMismatch, out["code"])
}

func TestContractPriceTypeLocksCurrency(t *testing.T) {
	f := newStockFixture(t)
	router, _ := f.contractPriceRouter(t)
	usd := f.addCurrency(t)
	price := f.createPriceType(t, router, "Оптовая", f.currency, false)
	pricePath := _priceTypesPath + "/" + price.String()
	change := map[string]any{"name": "Оптовая", "version": 1, "currencyId": usd}
	body := f.contractBody("SALE", contract.TypeSale)
	body["priceTypeId"] = price
	created := callDocument(t, router, f.ctx, http.MethodPost, _contractsPath, body, 201)
	contractPath := _contractsPath + "/" + created["id"].(string)
	out := callDocument(t, router, f.ctx, http.MethodPut, pricePath, change, 422)
	require.Equal(t, price_type.CodeCurrencyLocked, out["code"])
	require.Contains(t, out["message"], "по нему уже есть цены, заказы или договоры")

	callDocument(t, router, f.ctx, http.MethodPost, contractPath+"/deletion-mark", map[string]any{"marked": true}, 200)
	out = callDocument(t, router, f.ctx, http.MethodPut, pricePath, change, 422)
	require.Equal(t, price_type.CodeCurrencyLocked, out["code"])
	callDocument(t, router, f.ctx, http.MethodPost, contractPath+"/deletion-mark", map[string]any{"marked": false}, 200)
	unmarked := callDocument(t, router, f.ctx, http.MethodGet, contractPath, nil, 200)
	body["priceTypeId"], body["version"] = nil, unmarked["version"]
	callDocument(t, router, f.ctx, http.MethodPut, contractPath, body, 200)
	out = callDocument(t, router, f.ctx, http.MethodPut, pricePath, change, 200)
	require.Equal(t, usd.String(), out["currencyId"])

	f.installPriceTypeGates(t)
	for _, tt := range []struct {
		name      string
		code      string
		mark      bool
		wantEvent string
		wantMode  string
	}{
		{"currency_update_waits_for_contract_commit", "GATE", false, "advisory", "ExclusiveLock"},
		{"deletion_mark_waits_for_contract_commit", "GATE-MARK", true, "transactionid", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			price := f.createPriceType(t, router, "Договорная", f.currency, false)
			body := f.contractBody(tt.code, contract.TypeSale)
			body["priceTypeId"] = price
			start := startPriceTypeRequests(t, f.ctx, router)
			release, gatePID := f.holdPriceTypeGate(t, f.ctx)
			// The contract hook has read the price type. The gate stops the
			// POST at the header INSERT, before writing the extension row.
			created := start(http.MethodPost, _contractsPath, body)
			writer := f.waitForPriceTypeBlocker(t, f.ctx, gatePID)
			require.Equal(t, "advisory", writer.event)
			method, path := http.MethodPut, _priceTypesPath+"/"+price.String()
			change := map[string]any{"name": "Договорная", "version": 1, "currencyId": usd}
			if tt.mark {
				method, path = http.MethodPost, path+"/deletion-mark"
				change = map[string]any{"marked": true}
			}
			updated := start(method, path, change)
			wait := f.waitForPriceTypeBlocker(t, f.ctx, writer.pid)
			assert.Equal(t, tt.wantEvent, wait.event, "wait query: %s", wait.query)
			assert.Equal(t, tt.wantMode, wait.catalogMode, "advisory lock must use the price type catalog OID")
			if tt.mark {
				require.Contains(t, wait.query, "UPDATE cat_price_types")
			}
			release()
			saved := priceTypeResponse(t, created, 201)
			require.Equal(t, price.String(), saved["priceTypeId"])
			require.Equal(t, &price, f.storedContractPriceType(t, saved["id"].(string)))
			if tt.mark {
				priceTypeResponse(t, updated, 200)
				var marked bool
				require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT deletion_mark FROM cat_price_types WHERE id = $1", price).Scan(&marked))
				require.True(t, marked)
			} else {
				out := priceTypeResponse(t, updated, 422)
				require.Equal(t, price_type.CodeCurrencyLocked, out["code"])
			}
		})
	}
}

func TestContractPriceTypeBlocksDeletion(t *testing.T) {
	f := newStockFixture(t)
	router, routes := f.contractPriceRouter(t)
	meta := routes.Metadata
	price := f.createPriceType(t, router, "Оптовая", f.currency, false)
	body := f.contractBody("SALE", contract.TypeSale)
	body["priceTypeId"] = price
	created := callDocument(t, router, f.ctx, http.MethodPost, _contractsPath, body, 201)
	contractID := id.MustParse(created["id"].(string))
	marked := map[string]any{"marked": true}
	callDocument(t, router, f.ctx, http.MethodPost, _priceTypesPath+"/"+price.String()+"/deletion-mark", marked, 200)
	deleter := postgres.NewMarkedObjectsRepo(meta, nil)
	ctx := readaccess.WithService(f.ctx, postgres.NewAuthorizedReadService(meta, nil))
	target := domain.MarkedObjectRef{EntityName: price_type.Definition.Name, EntityID: price}
	plan, err := deleter.PlanDeletion(ctx, []domain.MarkedObjectRef{target})
	require.NoError(t, err)
	require.Len(t, plan.Items, 1)
	item := plan.Items[0]
	require.Equal(t, domain.DeletionBlocked, item.Status)
	require.Equal(t, domain.BlockLiveReference, item.Reason)
	require.Len(t, item.References, 1)
	ref := item.References[0]
	contractName := contract.Contract{}.EntityDefinition().Name
	require.Equal(t, contractName, ref.SourceEntityName)
	require.Equal(t, contractID, ref.SourceID)
	require.Equal(t, "priceTypeId", ref.SourceField)
	source, found := meta.Get(ref.SourceEntityName)
	require.True(t, found)
	require.Equal(t, "Договор", source.Presentation.Singular)

	callDocument(t, router, f.ctx, http.MethodPost, _contractsPath+"/"+contractID.String()+"/deletion-mark", marked, 200)
	result, err := deleter.DeleteMarked(ctx, []domain.MarkedObjectRef{
		{EntityName: contractName, EntityID: contractID}, target,
	})
	require.NoError(t, err)
	require.Equal(t, 2, result.Deleted, result.Items)
	var contractExists, extensionExists, priceExists bool
	require.NoError(t, f.db.Pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM cat_contracts WHERE id = $1),
		       EXISTS (SELECT 1 FROM cat_contracts__trade WHERE id = $1),
		       EXISTS (SELECT 1 FROM cat_price_types WHERE id = $2)`, contractID, price).
		Scan(&contractExists, &extensionExists, &priceExists))
	require.False(t, contractExists)
	require.False(t, extensionExists)
	require.False(t, priceExists)
}

// A writer of a marked contract holds its price type FOR SHARE before the
// contract row. Deleting both marked objects locks the price type first, so
// it waits for the writer instead of holding the contract row the writer needs.
func TestContractPriceTypeDeletionWaitsForContractWriter(t *testing.T) {
	f := newStockFixture(t)
	router, routes := f.contractPriceRouter(t)
	price := f.createPriceType(t, router, "Оптовая", f.currency, false)
	body := f.contractBody("SALE", contract.TypeSale)
	body["priceTypeId"] = price
	created := callDocument(t, router, f.ctx, http.MethodPost, _contractsPath, body, 201)
	contractID := id.MustParse(created["id"].(string))
	contractPath := _contractsPath + "/" + contractID.String()
	marked := map[string]any{"marked": true}
	callDocument(t, router, f.ctx, http.MethodPost, _priceTypesPath+"/"+price.String()+"/deletion-mark", marked, 200)
	callDocument(t, router, f.ctx, http.MethodPost, contractPath+"/deletion-mark", marked, 200)
	stored := callDocument(t, router, f.ctx, http.MethodGet, contractPath, nil, 200)
	body["version"], body["name"] = stored["version"], "renamed while marked"

	f.installPriceTypeGates(t)
	// A statement trigger pauses the contract UPDATE before it locks the row.
	f.exec(t, `CREATE TRIGGER test_pause_contract_update BEFORE UPDATE ON cat_contracts
		FOR EACH STATEMENT EXECUTE FUNCTION test_pause_price_type_queue()`)
	start := startPriceTypeRequests(t, f.ctx, router)
	var deletion sync.WaitGroup
	t.Cleanup(deletion.Wait)
	release, gatePID := f.holdPriceTypeGate(t, f.ctx)
	written := start(http.MethodPut, contractPath, body)
	writer := f.waitForPriceTypeBlocker(t, f.ctx, gatePID)
	require.Equal(t, "advisory", writer.event)

	contractName := contract.Contract{}.EntityDefinition().Name
	deleter := postgres.NewMarkedObjectsRepo(routes.Metadata, nil)
	ctx := readaccess.WithService(f.ctx, postgres.NewAuthorizedReadService(routes.Metadata, nil))
	type deletionResult struct {
		result domain.DeleteMarkedResult
		err    error
	}
	deleted := make(chan deletionResult, 1)
	deletion.Go(func() {
		result, err := deleter.DeleteMarked(ctx, []domain.MarkedObjectRef{
			{EntityName: contractName, EntityID: contractID},
			{EntityName: price_type.Definition.Name, EntityID: price},
		})
		deleted <- deletionResult{result, err}
	})
	wait := f.waitForPriceTypeBlocker(t, f.ctx, writer.pid)
	require.Contains(t, wait.query, "cat_price_types", "deletion waits for the price type the writer holds")
	var contractLocked bool
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `
		SELECT EXISTS (SELECT 1 FROM pg_locks l JOIN pg_class c ON c.oid = l.relation
			WHERE l.pid = $1 AND c.relname = 'cat_contracts' AND l.mode = 'RowShareLock')`, wait.pid).Scan(&contractLocked))
	require.False(t, contractLocked, "deletion has not touched the contract rows yet")

	release()
	saved := priceTypeResponse(t, written, 200)
	require.Equal(t, "renamed while marked", saved["name"])
	select {
	case out := <-deleted:
		require.NoError(t, out.err)
		require.Equal(t, 2, out.result.Deleted, out.result.Items)
	case <-time.After(12 * time.Second):
		t.Fatal("deletion did not complete")
	}
	var contracts, prices int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `
		SELECT (SELECT count(*) FROM cat_contracts WHERE id = $1), (SELECT count(*) FROM cat_price_types WHERE id = $2)`,
		contractID, price).Scan(&contracts, &prices))
	require.Zero(t, contracts)
	require.Zero(t, prices)
}

func TestContractPriceTypeFollowsFieldPolicy(t *testing.T) {
	f := newStockFixture(t)
	router, _ := f.contractPriceRouter(t)
	price := f.createPriceType(t, router, "Оптовая", f.currency, false)
	other := f.createPriceType(t, router, "Вторая оптовая", f.currency, false)
	body := f.contractBody("SALE", contract.TypeSale)
	body["priceTypeId"] = price
	created := callDocument(t, router, f.ctx, http.MethodPost, _contractsPath, body, 201)
	contractID := created["id"].(string)
	path := _contractsPath + "/" + contractID
	clerk := f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: []string{
		"catalog:contract:read", "catalog:contract:create", "catalog:contract:update", "catalog:price_type:read",
	}})
	denied := &security.FieldPolicy{AllowedFields: []string{"*", "-price_type_id"}}
	hidden := security.WithFieldPolicies(clerk, map[string]*security.FieldPolicy{
		"contract:read": denied, "contract:write": denied,
	})
	masked := callDocument(t, router, hidden, http.MethodGet, path, nil, 200)
	require.NotContains(t, masked, "priceTypeId")
	require.NotContains(t, masked, "priceType")
	forbidden := f.contractBody("FORBIDDEN", contract.TypeSale)
	forbidden["priceTypeId"] = price
	out := callDocument(t, router, hidden, http.MethodPost, _contractsPath, forbidden, 403)
	require.Equal(t, "price_type_id", out["details"].(map[string]any)["field"])
	callDocument(t, router, hidden, http.MethodGet, contractPriceFilter(t, "eq", price), nil, 403)

	delete(body, "priceTypeId")
	body["version"], body["name"] = masked["version"], "Новое имя"
	saved := callDocument(t, router, hidden, http.MethodPut, path, body, 200)
	require.Equal(t, body["name"], saved["name"])
	require.Equal(t, &price, f.storedContractPriceType(t, contractID))
	body["version"], body["priceTypeId"] = saved["version"], nil
	saved = callDocument(t, router, hidden, http.MethodPut, path, body, 200)
	require.Equal(t, &price, f.storedContractPriceType(t, contractID))

	readOnly := security.WithFieldPolicies(clerk, map[string]*security.FieldPolicy{"contract:write": denied})
	read := callDocument(t, router, readOnly, http.MethodGet, path, nil, 200)
	require.Equal(t, price.String(), read["priceTypeId"])
	require.Equal(t, price.String(), read["priceType"].(map[string]any)["id"])
	body["version"], body["priceTypeId"] = saved["version"], other
	out = callDocument(t, router, readOnly, http.MethodPut, path, body, 403)
	require.Equal(t, "price_type_id", out["details"].(map[string]any)["field"])
	require.Equal(t, &price, f.storedContractPriceType(t, contractID))
}

func TestContractPriceTypeImport(t *testing.T) {
	f := newStockFixture(t)
	router, _ := f.contractPriceRouter(t)
	price := callDocument(t, router, f.ctx, http.MethodPost, _priceTypesPath,
		map[string]any{"code": "PT-W", "name": "Оптовая", "currencyId": f.currency}, 201)
	priceID := id.MustParse(price["id"].(string))
	file := func(rows ...[]any) map[string]any {
		t.Helper()
		book := excelize.NewFile()
		defer func() { require.NoError(t, book.Close()) }()
		for i, row := range rows {
			cell, err := excelize.CoordinatesToCellName(1, i+1)
			require.NoError(t, err)
			require.NoError(t, book.SetSheetRow("Sheet1", cell, &row))
		}
		buf, err := book.WriteToBuffer()
		require.NoError(t, err)
		return map[string]any{"fileName": "Договоры.xlsx", "content": base64.StdEncoding.EncodeToString(buf.Bytes())}
	}
	headers := []any{"Код", "Наименование", "Контрагент", "Тип", "Валюта", "Вид цен продажи", "Дата окончания"}
	mapping := map[string]string{
		"Код": "code", "Наименование": "name", "Контрагент": "counterpartyId",
		"Тип": "type", "Валюта": "currencyId", "Вид цен продажи": "priceTypeId", "Дата окончания": "validTo",
	}
	find := func(code string) (string, string, id.ID) {
		t.Helper()
		var contractID, name string
		var stored id.ID
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, `
			SELECT c.id, c.name, ext.price_type_id FROM cat_contracts c
			JOIN cat_contracts__trade ext USING (id) WHERE c.code = $1`, code).Scan(&contractID, &name, &stored))
		return contractID, name, stored
	}
	book := file(headers, []any{"SALE", "Договор", "SUP-1", "sale", "RUB", "PT-W", "31.12.2026"})
	preview := callDocument(t, router, f.ctx, http.MethodPost, _contractsPath+"/import/preview", book, 200)
	require.Contains(t, preview["columns"], map[string]any{"header": "Вид цен продажи", "field": "priceTypeId"})
	book["mapping"] = mapping
	loaded := callDocument(t, router, f.ctx, http.MethodPost, _contractsPath+"/import", book, 200)
	require.Equal(t, true, loaded["applied"], loaded)
	require.EqualValues(t, 1, loaded["created"])
	require.Empty(t, loaded["errors"])
	contractID, _, stored := find("SALE")
	require.Equal(t, priceID, stored)
	read := callDocument(t, router, f.ctx, http.MethodGet, _contractsPath+"/"+contractID, nil, 200)
	require.Equal(t, "2026-12-31", read["validTo"])

	failed := file(headers,
		[]any{"SALE", "Это имя откатится", "SUP-1", "sale", "RUB", "PT-W"},
		[]any{"ANOTHER", "Этот договор откатится", "SUP-1", "sale", "RUB", "PT-W"},
		[]any{"SUPPLY", "Договор поставки", "SUP-1", "supply", "RUB", "PT-W"},
	)
	failed["mapping"], failed["matchByCode"] = mapping, true
	out := callDocument(t, router, f.ctx, http.MethodPost, _contractsPath+"/import", failed, 200)
	require.Equal(t, false, out["applied"], out)
	require.Len(t, out["errors"], 1)
	rowError := out["errors"].([]any)[0].(map[string]any)
	require.EqualValues(t, 4, rowError["line"])
	require.Contains(t, rowError["message"], "Вид цен продажи нельзя указать в договоре с поставщиком")
	var count int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `
		SELECT count(*) FROM cat_contracts WHERE code IN ('ANOTHER', 'SUPPLY')`).Scan(&count))
	require.Zero(t, count)
	sameID, name, stored := find("SALE")
	require.Equal(t, contractID, sameID)
	require.Equal(t, "Договор", name)
	require.Equal(t, priceID, stored)

	renamed := file([]any{"Код", "Наименование"}, []any{"SALE", "Переименованный договор"})
	renamed["mapping"] = map[string]string{"Код": "code", "Наименование": "name"}
	renamed["matchByCode"] = true
	loaded = callDocument(t, router, f.ctx, http.MethodPost, _contractsPath+"/import", renamed, 200)
	require.Equal(t, true, loaded["applied"], loaded)
	require.EqualValues(t, 1, loaded["updated"])
	sameID, name, stored = find("SALE")
	require.Equal(t, contractID, sameID)
	require.Equal(t, "Переименованный договор", name)
	require.Equal(t, priceID, stored)
}
