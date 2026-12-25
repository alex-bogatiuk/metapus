//go:build integration

package content_test

import (
	"context"
	"encoding/base64"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/price_setting"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/item_prices"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/price_type_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const _priceTypesPath = "/catalog/price-types"

func (f *stockFixture) priceTypeRouter(t *testing.T) *gin.Engine {
	t.Helper()
	router := f.settlementRouter(t)
	deps, _ := f.documentDeps(t)
	for _, catalog := range f.reg.Catalogs() {
		if catalog.EntityDefinition().Key == price_type.Definition.Key {
			sdktest.RegisterCatalogRoutes(router.Group(_priceTypesPath), catalog.Build(v1.CatalogDeps{
				BaseHandler: deps.BaseHandler, Numerator: deps.Numerator, PolicyEngine: deps.PolicyEngine,
			}), catalog.Permission())
		}
	}
	return router
}

func (f *stockFixture) createPriceType(t *testing.T, router *gin.Engine, name string, currency id.ID, main bool) id.ID {
	t.Helper()
	out := callDocument(t, router, f.ctx, http.MethodPost, _priceTypesPath,
		map[string]any{"code": "TEST-" + id.Compact(id.New()), "name": name, "currencyId": currency, "isMain": main}, 201)
	return id.MustParse(out["id"].(string))
}

func (f *stockFixture) priceSetting(priceType id.ID, at time.Time, price types.MinorUnits) *price_setting.PriceSetting {
	doc := &price_setting.PriceSetting{Document: entity.NewDocument(), PriceTypeID: priceType, CurrencyID: f.currency,
		Prices: []price_setting.PriceLine{{LineID: id.New(), LineNo: 1, ItemID: f.oil, Price: price}}}
	doc.Date = at
	return doc
}

func (f *stockFixture) priceSettingBody(priceType id.ID) map[string]any {
	return map[string]any{
		"number": "УЦ-TEST", "date": "2026-11-25T09:00:00Z", "priceTypeId": priceType, "currencyId": f.currency,
		"prices": []map[string]any{{"itemId": f.oil, "price": "120"}},
	}
}

func TestPriceTypeMainFillsANewOrder(t *testing.T) {
	f := newStockFixture(t)
	router := f.priceTypeRouter(t)
	path := documentPath(customer_order.Definition)
	orderBody := func(number string) map[string]any {
		body := f.documentBody(customer_order.Definition, number)
		body["goods"] = []map[string]any{{"itemId": f.oil, "quantity": 2}}
		return body
	}
	checkStored := func(out map[string]any, wantType *id.ID, wantPrice, wantAmount types.MinorUnits) {
		t.Helper()
		var storedType *id.ID
		var price, amount types.MinorUnits
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, `
			SELECT d.price_type_id, g.price, g.amount FROM doc_customer_orders d
			JOIN doc_customer_orders__goods g ON g.document_id = d.id WHERE d.id = $1`, out["id"]).Scan(&storedType, &price, &amount))
		require.Equal(t, wantType, storedType)
		require.Equal(t, wantPrice, price)
		require.Equal(t, wantAmount, amount)
	}

	// Keep an untouched version-1 draft from before a main price type exists.
	draft := callDocument(t, router, f.ctx, http.MethodPost, path, orderBody("draft"), 201)
	require.Equal(t, float64(1), draft["version"])
	checkStored(draft, nil, 0, 0)
	main := f.createPriceType(t, router, "Розничная", f.currency, true)
	settingBody := f.priceSettingBody(main)
	settingBody["postImmediately"] = true
	callDocument(t, router, f.ctx, http.MethodPost, documentPath(price_setting.Definition), settingBody, 201)

	tests := []struct {
		name          string
		giveNull      bool
		giveImmediate bool
	}{
		{name: "omitted"},
		{name: "null", giveNull: true},
		{name: "post_immediately", giveImmediate: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := orderBody(tt.name)
			if tt.giveNull {
				body["priceTypeId"] = nil
			}
			body["postImmediately"] = tt.giveImmediate
			out := callDocument(t, router, f.ctx, http.MethodPost, path, body, 201)
			require.Equal(t, main.String(), out["priceTypeId"])
			require.Equal(t, tt.giveImmediate, out["posted"])
			checkStored(out, &main, 120, 240)
			if !tt.giveImmediate {
				body["priceTypeId"], body["version"], body["organizationId"] = nil, out["version"], f.organization
				delete(body, "postImmediately")
				out = callDocument(t, router, f.ctx, http.MethodPut, path+"/"+out["id"].(string), body, 200)
				require.Nil(t, out["priceTypeId"])
				checkStored(out, nil, 0, 0)
			}
		})
	}

	body := orderBody("zero")
	body["priceTypeId"] = id.Nil()
	out := callDocument(t, router, f.ctx, http.MethodPost, path, body, 400)
	require.Equal(t, apperror.CodeValidation, out["code"])

	out = callDocument(t, router, f.ctx, http.MethodPost, path+"/"+draft["id"].(string)+"/post", nil, 200)
	require.True(t, out["posted"].(bool))
	require.Nil(t, out["priceTypeId"])
	checkStored(out, nil, 0, 0)
}

func TestPriceTypeMainPerCurrency(t *testing.T) {
	f := newStockFixture(t)
	router := f.priceTypeRouter(t)
	usd := f.addCurrency(t)
	a := f.createPriceType(t, router, "A", f.currency, true)
	c := f.createPriceType(t, router, "C", usd, true)
	state := func(uid id.ID, wantMain, wantMarked bool) int {
		t.Helper()
		var main, marked bool
		var version int
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT is_main, deletion_mark, version FROM cat_price_types WHERE id = $1`, uid).
			Scan(&main, &marked, &version))
		require.Equal(t, wantMain, main)
		require.Equal(t, wantMarked, marked)
		return version
	}
	versionA := state(a, true, false)
	state(c, true, false)
	b := f.createPriceType(t, router, "B", f.currency, true)
	require.Equal(t, versionA+1, state(a, false, false))
	state(b, true, false)
	state(c, true, false)

	path := _priceTypesPath + "/" + b.String() + "/deletion-mark"
	callDocument(t, router, f.ctx, http.MethodPost, path, map[string]any{"marked": true}, 200)
	state(b, false, true)
	callDocument(t, router, f.ctx, http.MethodPost, path, map[string]any{"marked": false}, 200)
	versionB := state(b, false, false)

	var service *domain.CatalogService[*price_type.PriceType]
	deps, _ := f.documentDeps(t)
	for _, catalog := range f.reg.Catalogs() {
		if registration, ok := catalog.(*registry.AutoCatalog[price_type.PriceType, *price_type.PriceType]); ok {
			registration.Configure(func(s *domain.CatalogService[*price_type.PriceType]) { service = s })
			registration.Build(v1.CatalogDeps{BaseHandler: deps.BaseHandler, Numerator: deps.Numerator, PolicyEngine: deps.PolicyEngine})
			break
		}
	}
	require.NotNil(t, service)
	docA, err := service.GetByID(f.ctx, a)
	require.NoError(t, err)
	docB, err := service.GetByID(f.ctx, b)
	require.NoError(t, err)
	require.Equal(t, versionB, docB.Version)
	docA.IsMain, docB.IsMain = true, true

	// Both transactions are open before either one tries to become main.
	ready := make(chan struct{}, 2)
	start := make(chan struct{})
	done := make(chan error, 2)
	ctx, cancel := context.WithTimeout(f.ctx, 10*time.Second)
	defer cancel()
	for _, doc := range []*price_type.PriceType{docA, docB} {
		go func() {
			done <- f.db.RunInTransaction(ctx, func(ctx context.Context) error {
				ready <- struct{}{}
				select {
				case <-start:
					return service.Update(ctx, doc)
				case <-ctx.Done():
					return ctx.Err()
				}
			})
		}()
	}
	for range 2 {
		select {
		case <-ready:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	close(start)
	first, second := <-done, <-done
	require.NoError(t, first)
	require.NoError(t, second)
	var main id.ID
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT id FROM cat_price_types WHERE currency_id = $1 AND is_main`, f.currency).Scan(&main))
	require.Contains(t, []id.ID{a, b}, main)
	var count int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT count(*) FROM cat_price_types WHERE currency_id = $1 AND is_main`, f.currency).Scan(&count))
	require.Equal(t, 1, count)
	state(c, true, false)
}

// pausingPriceTypes stops a writer of a price type right after it locks the
// row, until the test resumes it.
type pausingPriceTypes struct {
	price_type_repo.Writer
	locked chan<- int
	resume <-chan struct{}
}

func (r pausingPriceTypes) Lock(ctx context.Context, priceTypeID id.ID) (price_type.Info, bool, error) {
	stored, found, err := r.Writer.Lock(ctx, priceTypeID)
	if err != nil {
		return stored, found, err
	}
	var pid int
	if err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
		return stored, found, err
	}
	r.locked <- pid
	select {
	case <-r.resume:
		return stored, found, err
	case <-ctx.Done():
		return stored, found, ctx.Err()
	}
}

// The catalog lock orders the two writers before they take their rows.
// Each writer would otherwise need the other's row in ClearMain.
func TestPriceTypeMainsSwapCurrencies(t *testing.T) {
	f := newStockFixture(t)
	router := f.priceTypeRouter(t)
	usd := f.addCurrency(t)
	a := f.createPriceType(t, router, "A", f.currency, true)
	c := f.createPriceType(t, router, "C", usd, true)
	ctx, cancel := context.WithTimeout(f.ctx, 15*time.Second)
	defer cancel()

	type writer struct {
		locked chan int
		resume chan struct{}
		done   chan error
	}
	// write runs the catalog's hook and stores the new currency and main mark,
	// as the price type's update does.
	write := func(priceType id.ID, currency id.ID) *writer {
		w := &writer{locked: make(chan int, 1), resume: make(chan struct{}), done: make(chan error, 1)}
		save := price_type.BeforeSave(pausingPriceTypes{locked: w.locked, resume: w.resume})
		go func() {
			w.done <- f.db.RunInTransaction(ctx, func(ctx context.Context) error {
				e := &price_type.PriceType{Catalog: entity.NewCatalog("PT", "Основная"), CurrencyID: currency, IsMain: true}
				e.ID = priceType
				if err := save(ctx, e); err != nil {
					return err
				}
				_, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, `
					UPDATE cat_price_types SET currency_id = $2, is_main = TRUE WHERE id = $1`, priceType, currency)
				return err
			})
		}()
		return w
	}
	first := write(a, usd)
	var firstPID int
	select {
	case firstPID = <-first.locked:
	case err := <-first.done:
		t.Fatalf("first writer stopped before locking the row: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	second := write(c, f.currency)
	wait := f.waitForPriceTypeBlocker(t, ctx, firstPID)
	require.Equal(t, "advisory", wait.event)
	require.Equal(t, "ExclusiveLock", wait.catalogMode)
	close(first.resume)
	close(second.resume)
	require.NoError(t, <-first.done)
	require.NoError(t, <-second.done)

	var mains []id.ID
	rows, err := f.db.Pool.Query(f.ctx, `
		SELECT id FROM cat_price_types WHERE is_main AND (id, currency_id) IN (($1::uuid, $2::uuid), ($3::uuid, $4::uuid))`,
		a, usd, c, f.currency)
	require.NoError(t, err)
	for rows.Next() {
		var main id.ID
		require.NoError(t, rows.Scan(&main))
		mains = append(mains, main)
	}
	require.NoError(t, rows.Err())
	require.ElementsMatch(t, []id.ID{a, c}, mains)
}

func TestPriceTypeCurrencyIsLockedOnceUsed(t *testing.T) {
	f := newStockFixture(t)
	router := f.priceTypeRouter(t)
	usd := f.addCurrency(t)
	priceType := f.createPriceType(t, router, "Розничная", usd, false)
	catalogPath := _priceTypesPath + "/" + priceType.String()
	body := map[string]any{"version": 1, "name": "Розничная", "currencyId": f.currency}
	out := callDocument(t, router, f.ctx, http.MethodPut, catalogPath, body, 200)
	require.Equal(t, f.currency.String(), out["currencyId"])

	path := documentPath(price_setting.Definition)
	setting := callDocument(t, router, f.ctx, http.MethodPost, path, f.priceSettingBody(priceType), 201)
	require.Equal(t, false, setting["posted"])
	body["version"], body["currencyId"] = out["version"], usd
	out = callDocument(t, router, f.ctx, http.MethodPut, catalogPath, body, 422)
	require.Equal(t, price_type.CodeCurrencyLocked, out["code"])

	out = callDocument(t, router, f.ctx, http.MethodPost, path+"/"+setting["id"].(string)+"/post", nil, 200)
	require.Equal(t, true, out["posted"])
	records, err := item_prices.Register.RecordsOf(f.ctx, id.MustParse(out["id"].(string)))
	require.NoError(t, err)
	require.Len(t, records, 1)
	var storedCurrency id.ID
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT currency_id FROM cat_price_types WHERE id = $1`, priceType).Scan(&storedCurrency))
	require.Equal(t, f.currency, storedCurrency)
	require.Equal(t, storedCurrency, records[0].CurrencyID)
	require.Equal(t, priceType, records[0].PriceTypeID)
}

func TestPriceTypeReferencedIsNotDeleted(t *testing.T) {
	f := newStockFixture(t)
	router := f.priceTypeRouter(t)
	settingType := f.createPriceType(t, router, "Установка", f.currency, false)
	orderType := f.createPriceType(t, router, "Заказ", f.currency, false)
	registerType := f.createPriceType(t, router, "Регистр", f.currency, false)
	unusedType := f.createPriceType(t, router, "Без ссылок", f.currency, false)
	setting := callDocument(t, router, f.ctx, http.MethodPost, documentPath(price_setting.Definition), f.priceSettingBody(settingType), 201)
	require.Equal(t, false, setting["posted"])
	order := f.documentBody(customer_order.Definition, "marked-price-type")
	order["priceTypeId"] = orderType
	callDocument(t, router, f.ctx, http.MethodPost, documentPath(customer_order.Definition), order, 201)
	require.NoError(t, f.post(f.priceSetting(registerType, time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC), 500)))

	refs := make([]domain.MarkedObjectRef, 0, 4)
	for _, uid := range []id.ID{settingType, orderType, registerType, unusedType} {
		callDocument(t, router, f.ctx, http.MethodPost, _priceTypesPath+"/"+uid.String()+"/deletion-mark", map[string]any{"marked": true}, 200)
		refs = append(refs, domain.MarkedObjectRef{EntityName: price_type.Definition.Name, EntityID: uid})
	}
	meta := sdktest.BuildReadRegistry(f.reg)
	ctx := sdktest.WithReadService(f.ctx, sdktest.NewAuthorizedReadService(meta, nil))
	repo := sdktest.NewMarkedObjectsRepo(meta, postgres.NewEventLogRepo())
	plan, err := repo.PlanDeletion(ctx, refs)
	require.NoError(t, err)
	statuses := make(map[id.ID]string, len(plan.Items))
	for _, item := range plan.Items {
		statuses[item.EntityID] = string(item.Status)
	}
	for _, blocked := range []id.ID{settingType, orderType, registerType} {
		require.Equal(t, string(domain.DeletionBlocked), statuses[blocked])
	}
	require.Equal(t, string(domain.DeletionReady), statuses[unusedType])

	result, err := repo.DeleteMarked(ctx, refs)
	require.NoError(t, err)
	require.Equal(t, 3, result.Skipped)
	require.Equal(t, 1, result.Deleted)
	for _, ref := range refs {
		var exists bool
		require.NoError(t, f.db.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cat_price_types WHERE id = $1)`, ref.EntityID).Scan(&exists))
		require.Equal(t, ref.EntityID != unusedType, exists)
	}
}

func TestPriceSettingMovementsFollowFieldPolicy(t *testing.T) {
	f := newStockFixture(t)
	router := f.priceTypeRouter(t)
	priceType := f.createPriceType(t, router, "Розничная", f.currency, true)
	body := f.priceSettingBody(priceType)
	body["postImmediately"] = true
	path := documentPath(price_setting.Definition)
	posted := callDocument(t, router, f.ctx, http.MethodPost, path, body, 201)
	path += "/" + posted["id"].(string) + "/movements"
	permissions := []string{price_setting.Definition.Permission() + ":read", "catalog:price_type:read", "catalog:item:read", "catalog:currency:read"}
	reader := f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: permissions})
	require.Empty(t, callDocument(t, router, reader, http.MethodGet, path, nil, 200)["movements"], "the document's permission does not open the prices register")
	user := f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: append(permissions, "register:item_prices:read")})

	for _, hidden := range []string{"description", "price_type_id"} {
		t.Run(hidden, func(t *testing.T) {
			policy := &security.FieldPolicy{AllowedFields: []string{"*", "-" + hidden}}
			ctx := withSecurityProfile(user, nil, map[string]*security.FieldPolicy{price_setting.Definition.Key + ":read": policy})
			out := callDocument(t, router, ctx, http.MethodGet, path, nil, 200)
			movements := out["movements"].([]any)
			require.Len(t, movements, 1)
			movement := movements[0].(map[string]any)
			require.Equal(t, "Цены номенклатуры", movement["registerName"])
			columns := map[string]map[string]any{}
			for _, value := range movement["columns"].([]any) {
				column := value.(map[string]any)
				columns[column["key"].(string)] = column
			}
			data := movement["data"].(map[string]any)
			for key, uid := range map[string]id.ID{"price_type_id": priceType, "item_id": f.oil, "currency_id": f.currency} {
				if key == hidden {
					require.NotContains(t, columns, key)
					require.NotContains(t, data, key)
					continue
				}
				require.Contains(t, columns, key)
				require.Equal(t, uid.String(), data[key].(map[string]any)["id"])
			}
			require.Equal(t, "currency_id", columns["price"]["currencyRef"])
			require.Equal(t, "120", data["price"])
		})
	}
}

func TestPriceTypeImportTwoMains(t *testing.T) {
	f := newStockFixture(t)
	router := f.priceTypeRouter(t)
	book := excelize.NewFile()
	t.Cleanup(func() { require.NoError(t, book.Close()) })
	for i, row := range [][]any{
		{"Код", "Наименование", "Валюта", "Основной"},
		{"PT-R", "Розничная", "RUB", "Да"},
		{"PT-W", "Оптовая", "RUB", "Да"},
	} {
		cell, err := excelize.CoordinatesToCellName(1, i+1)
		require.NoError(t, err)
		require.NoError(t, book.SetSheetRow("Sheet1", cell, &row))
	}
	buf, err := book.WriteToBuffer()
	require.NoError(t, err)
	out := callDocument(t, router, f.ctx, http.MethodPost, _priceTypesPath+"/import", map[string]any{
		"fileName": "Виды цен.xlsx", "content": base64.StdEncoding.EncodeToString(buf.Bytes()),
		"mapping": map[string]string{"Код": "code", "Наименование": "name", "Валюта": "currencyId", "Основной": "isMain"},
	}, 200)
	require.Equal(t, true, out["applied"], "%v", out)
	require.Equal(t, float64(2), out["created"])
	require.Empty(t, out["errors"])
	var count int
	var code string
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT count(*), max(code) FILTER (WHERE is_main)
		FROM cat_price_types WHERE currency_id = $1`, f.currency).Scan(&count, &code))
	require.Equal(t, 2, count)
	require.Equal(t, "PT-W", code)
	var retailMain bool
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT is_main FROM cat_price_types WHERE code = 'PT-R'`).Scan(&retailMain))
	require.False(t, retailMain)
}

// A line that changes its item comes without the price of the old one
// (GoodsLine.Price, meta clearOn) and takes the price of the new item; a
// price given with the item stands.
func TestOrderLineTakesThePriceOfItsNewItem(t *testing.T) {
	f := newStockFixture(t)
	router := f.priceTypeRouter(t)
	retail := f.createPriceType(t, router, "Розничная", f.currency, true)
	setting := f.priceSettingBody(retail)
	setting["postImmediately"] = true
	setting["prices"] = []map[string]any{{"itemId": f.oil, "price": "12000"}, {"itemId": f.pads, "price": "50000"}}
	callDocument(t, router, f.ctx, http.MethodPost, documentPath(price_setting.Definition), setting, http.StatusCreated)

	orders := documentPath(customer_order.Definition)
	body := f.documentBody(customer_order.Definition, "ЗК-070")
	body["organizationId"], body["priceTypeId"] = f.organization, retail
	body["goods"] = []map[string]any{{"itemId": f.oil, "quantity": 2}}
	order := callDocument(t, router, f.ctx, http.MethodPost, orders, body, http.StatusCreated)
	first := order["goods"].([]any)[0].(map[string]any)
	require.Equal(t, "24000", first["amount"])

	save := func(line map[string]any) map[string]any {
		t.Helper()
		line["lineId"] = first["lineId"]
		body["version"], body["goods"] = order["version"], []map[string]any{line}
		order = callDocument(t, router, f.ctx, http.MethodPut, orders+"/"+order["id"].(string), body, http.StatusOK)
		return order["goods"].([]any)[0].(map[string]any)
	}
	line := save(map[string]any{"itemId": f.pads, "quantity": 2, "amount": "0"})
	require.Equal(t, first["lineId"], line["lineId"])
	require.Equal(t, []any{"50000", "100000"}, []any{line["price"], line["amount"]})
	line = save(map[string]any{"itemId": f.oil, "quantity": 2, "price": "11000", "amount": "22000"})
	require.Equal(t, []any{"11000", "22000"}, []any{line["price"], line["amount"]})
}
