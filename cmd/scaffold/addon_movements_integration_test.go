//go:build integration

package main

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/numerator"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

const _movementDocumentPath = "/document/movement-orders"

type movementOrder struct {
	entity.Document
	Goods []movementOrderLine `db:"-" json:"goods"`
}

func (movementOrder) EntityDefinition() entity.Definition {
	return entity.Definition{
		Kind: entity.DocumentKind, Key: "movement_order", Name: "MovementOrder", Route: "movement-orders", Table: "doc_movement_orders",
		Parts: []entity.Part{{Key: "goods", Field: "goods"}},
	}
}

func (*movementOrder) GetDocumentType() string { return "MovementOrder" }

func (d *movementOrder) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	for _, line := range d.Goods {
		recordSignedMovement(_baseMovementRegister, out, line.ItemID, line.Quantity)
	}
	return nil
}

type movementOrderLine struct {
	LineID   id.ID          `db:"line_id" json:"lineId"`
	LineNo   int            `db:"line_no" json:"lineNo"`
	ItemID   string         `db:"item_id" json:"itemId"`
	Quantity types.Quantity `db:"quantity" json:"quantity"`
}

type movementOrderHeader struct {
	Boost types.Quantity `db:"boost" json:"boost"`
	Mode  string         `db:"mode" json:"mode"`
}

type movementOrderLineExtension struct {
	Bonus types.Quantity `db:"bonus" json:"bonus"`
}

type movementRecommendation struct {
	LineID   id.ID          `db:"line_id" json:"lineId"`
	LineNo   int            `db:"line_no" json:"lineNo"`
	ItemID   string         `db:"item_id" json:"itemId"`
	Quantity types.Quantity `db:"quantity" json:"quantity"`
}

type movementOrderRegistration struct {
	*v1.AutoDocument[movementOrder, *movementOrder]
}

func (movementOrderRegistration) MovementSources() map[string][]string {
	return map[string][]string{"item_id": {"goods.item_id"}, "quantity": {"goods.quantity"}, "note": {"number"}}
}

type movementRegisterRow struct {
	entity.MovementBase
	ItemID   string         `db:"item_id" register:"dimension"`
	Quantity types.Quantity `db:"quantity" register:"resource"`
}

type movementRecord struct {
	information.RecordBase
	LineID   string         `db:"line_id" register:"dimension"`
	ItemID   string         `db:"item_id" register:"resource"`
	Quantity types.Quantity `db:"quantity" register:"resource"`
	Note     string         `db:"note" register:"resource"`
}

var (
	_baseMovementRegister     = newMovementRegister("base_movement_stock", "Base stock")
	_addOnMovementRegister    = newMovementRegister("shop_movement_stock", "Shop stock")
	_baseInformationRegister  = newMovementInformation("base_movement_notes", "Base notes")
	_addOnInformationRegister = newMovementInformation("shop_movement_notes", "Shop notes")
	_movementHeader           = v1.Extend[movementOrder, movementOrderHeader]("shop", "Shop")
	_movementLine             = v1.ExtendPart[movementOrder, movementOrderLine, movementOrderLineExtension]("shop", "goods")
	_movementPart             = v1.AddPart[movementOrder, movementRecommendation]("shop", "recommendations", "Recommendations")
)

func newMovementRegister(key, label string) *accumulation.Register[movementRegisterRow] {
	return accumulation.New[movementRegisterRow](accumulation.Definition{
		Key: key, Table: "reg_" + key, Label: label, Kind: accumulation.Balances, NonNegative: true,
	})
}

func newMovementInformation(key, label string) *information.Register[movementRecord] {
	return information.New[movementRecord](information.Definition{
		Key: key, Table: "reg_" + key, Label: label, Mode: information.Recorder, Periodicity: information.NonPeriodic,
	})
}

func recordSignedMovement(reg *accumulation.Register[movementRegisterRow], out *accumulation.Movements, item string, qty types.Quantity) {
	if qty < 0 {
		reg.Expense(out, movementRegisterRow{ItemID: item, Quantity: -qty})
	} else {
		reg.Receipt(out, movementRegisterRow{ItemID: item, Quantity: qty})
	}
}

func generateShopMovements(_ context.Context, doc *movementOrder, out *accumulation.Movements) error {
	header := _movementHeader.Read(doc)
	bonus := header.Boost
	for _, line := range doc.Goods {
		bonus += _movementLine.ReadLine(doc, line.LineID).Bonus
	}
	for _, recommendation := range _movementPart.Read(doc) {
		qty := recommendation.Quantity + bonus
		recordSignedMovement(_addOnMovementRegister, out, recommendation.ItemID, qty)
		_addOnInformationRegister.Record(out, movementRecord{
			LineID: recommendation.LineID.String(), ItemID: recommendation.ItemID, Quantity: qty, Note: "unmapped",
		})
	}
	switch header.Mode {
	case "error":
		return apperror.NewValidation("Fixture movement rejected")
	case "base_acc":
		_baseMovementRegister.Receipt(out, movementRegisterRow{ItemID: "forbidden", Quantity: types.Quantity(1)})
	case "base_info":
		_baseInformationRegister.Record(out, movementRecord{LineID: "forbidden", ItemID: "forbidden"})
	}
	return nil
}

type movementBody = map[string]any

type movementFixture struct {
	ctx      context.Context
	db       *testsupport.SecurityTenant
	service  *domain.BaseHeaderDocumentService[*movementOrder]
	router   *gin.Engine
	policies map[string]*security.FieldPolicy
	logs     *observer.ObservedLogs
}

func newMovementFixture(t *testing.T) *movementFixture {
	t.Helper()
	f := &movementFixture{db: extensionTenant(t)}
	principal := appctx.UserContext{UserID: id.New().String(), IsAdmin: true}
	core, logs := observer.New(zap.DebugLevel)
	f.logs = logs
	f.ctx = logger.WithLogger(f.db.Context(principal), &logger.Logger{SugaredLogger: zap.New(core).Sugar()})

	scaffoldEntity(t, f.db, "movement_order", "document")
	_, err := f.db.Pool.Exec(f.ctx, `
		CREATE TABLE doc_movement_orders__goods (
			line_id UUID PRIMARY KEY, line_no INT NOT NULL,
			document_id UUID NOT NULL REFERENCES doc_movement_orders(id) ON DELETE CASCADE,
			item_id TEXT NOT NULL, quantity BIGINT NOT NULL
		);
		CREATE TABLE doc_movement_orders__shop (
			id UUID PRIMARY KEY REFERENCES doc_movement_orders(id) ON DELETE CASCADE,
			boost BIGINT NOT NULL, mode TEXT NOT NULL
		);
		CREATE TABLE doc_movement_orders__goods__shop (
			line_id UUID PRIMARY KEY REFERENCES doc_movement_orders__goods(line_id) ON DELETE CASCADE,
			bonus BIGINT NOT NULL
		);
		CREATE TABLE doc_movement_orders__shop__recommendations (
			line_id UUID PRIMARY KEY, line_no INT NOT NULL,
			document_id UUID NOT NULL REFERENCES doc_movement_orders(id) ON DELETE CASCADE,
			item_id TEXT NOT NULL, quantity BIGINT NOT NULL
		);
	`)
	require.NoError(t, err)
	for _, ddl := range []string{
		migration.AccumulationDDL(_baseMovementRegister.Schema()), migration.AccumulationDDL(_addOnMovementRegister.Schema()),
		migration.InformationDDL(_baseInformationRegister.Schema()), migration.InformationDDL(_addOnInformationRegister.Schema()),
	} {
		_, err := f.db.Pool.Exec(f.ctx, ddl)
		require.NoError(t, err)
	}

	reg := v1.NewFactoryRegistry()
	doc := movementOrderRegistration{v1.Document[movementOrder](metadata.Presentation{}).Configure(
		func(s *domain.BaseHeaderDocumentService[*movementOrder]) { f.service = s })}
	v1.RegisterInLayer(reg, v1.RegistrationLayer{Kind: v1.LayerBase, Name: "store"}, func(r *v1.FactoryRegistry) {
		r.RegisterDocument(doc)
		r.RegisterAccumulation(_baseMovementRegister)
		r.RegisterInformation(_baseInformationRegister)
	})
	v1.RegisterInLayer(reg, v1.RegistrationLayer{Kind: v1.LayerAddOn, Name: "shop"}, func(r *v1.FactoryRegistry) {
		r.RegisterExtension(_movementHeader)
		r.RegisterExtension(_movementLine)
		r.RegisterExtension(_movementPart)
		r.RegisterAccumulation(_addOnMovementRegister)
		r.RegisterInformation(_addOnInformationRegister)
		r.RegisterExtension(v1.AddMovements[movementOrder]("shop", generateShopMovements).
			Sources(_addOnMovementRegister.Key(), map[string][]string{
				"item_id":  {"recommendations.item_id"},
				"quantity": {"recommendations.quantity", "boost", "goods.bonus"},
			}).
			Sources(_addOnInformationRegister.Key(), map[string][]string{
				"item_id":  {"recommendations.item_id"},
				"line_id":  {"recommendations.line_id"},
				"quantity": {"recommendations.quantity", "boost", "goods.bonus"},
			}))
	})
	capture := &captureExtensionMetadata{}
	v1.NewRouter(v1.RouterConfig{
		Registry: reg, Numerator: numerator.Noop(), Logger: logger.Default(),
		TenantManager: &tenantdb.Manager{}, ProfileProvider: security_profile.NewCachedProfileProvider(nil, time.Minute, 10),
		RouteModules: []v1.RouteModule{capture},
	})
	readDef, ok := v1.BuildReadRegistry(reg).Get("MovementOrder")
	require.True(t, ok)
	serverDef, ok := capture.registry.Get("MovementOrder")
	require.True(t, ok)
	require.Equal(t, readDef.MovementSources, serverDef.MovementSources)
	require.Equal(t, readDef.AddOnMovementSources, serverDef.AddOnMovementSources)

	engine := posting.NewEngine(postgres.NewDocLocker())
	providers := v1.InstallRegisters(engine, reg)
	policyEngine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(policyEngine.Stop)
	reads := postgres.NewAuthorizedReadService(capture.registry, policyEngine)
	f.router = gin.New()
	f.router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(security.WithFieldPolicies(readaccess.WithService(f.ctx, reads), f.policies))
		c.Set("permissions_set", map[string]struct{}{})
		c.Next()
	})
	f.router.Use(middleware.ErrorHandler())
	handler := doc.Build(v1.DocumentDeps{
		BaseHandler: handlers.NewBaseHandler(), Numerator: numerator.Noop(), PostingEngine: engine,
		MovementProviders: providers, MovementRefResolver: postgres.NewRefResolverRepo(capture.registry),
	})
	v1.RegisterDocumentRoutes(f.router.Group(_movementDocumentPath), handler, doc.Permission(), doc.DocumentCapabilities())
	return f
}

func (f *movementFixture) request(t *testing.T, method, path string, want int, data movementBody) movementBody {
	t.Helper()
	var raw string
	if data != nil {
		encoded, err := json.Marshal(data)
		require.NoError(t, err)
		raw = string(encoded)
	}
	response := extendedRequest(f.router, method, path, raw)
	require.Equal(t, want, response.Code, response.Body.String())
	var body movementBody
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	if date, ok := body["date"].(string); ok {
		parsed, err := time.Parse(time.RFC3339, date)
		require.NoError(t, err)
		body["date"] = parsed.UTC().Format(time.RFC3339)
	}
	return body
}

func newMovementOrder(number string, base, addOn int, immediate bool) movementBody {
	return movementBody{
		"number": number, "date": "2026-12-01T10:00:00Z", "postImmediately": immediate,
		"goods":           []movementBody{{"itemId": "base-item", "quantity": base}},
		"recommendations": []movementBody{{"itemId": "shop-item", "quantity": addOn}},
	}
}

func movementDocPath(doc movementBody) string {
	return _movementDocumentPath + "/" + doc["id"].(string)
}

type movementSnapshot struct {
	base, addOn           []movementRegisterRow
	baseNotes, addOnNotes []movementRecord
}

func (f *movementFixture) movements(t *testing.T, doc movementBody) movementSnapshot {
	t.Helper()
	uid := id.MustParse(doc["id"].(string))
	base, err := _baseMovementRegister.Movements(f.ctx, uid)
	require.NoError(t, err)
	addOn, err := _addOnMovementRegister.Movements(f.ctx, uid)
	require.NoError(t, err)
	baseNotes, err := _baseInformationRegister.RecordsOf(f.ctx, uid)
	require.NoError(t, err)
	addOnNotes, err := _addOnInformationRegister.RecordsOf(f.ctx, uid)
	require.NoError(t, err)
	return movementSnapshot{base, addOn, baseNotes, addOnNotes}
}

func (f *movementFixture) assertPosted(t *testing.T, doc movementBody, base, addOn int) {
	t.Helper()
	require.Equal(t, true, doc["posted"])
	rows := f.movements(t, doc)
	require.Len(t, rows.base, 1)
	require.Len(t, rows.addOn, 1)
	require.Len(t, rows.addOnNotes, 1)
	require.Empty(t, rows.baseNotes)
	uid := id.MustParse(doc["id"].(string))
	for _, row := range []movementRegisterRow{rows.base[0], rows.addOn[0]} {
		require.Equal(t, uid, row.RecorderID)
		require.Equal(t, "MovementOrder", row.RecorderType)
		require.EqualValues(t, doc["postedVersion"], row.RecorderVersion)
	}
	require.Equal(t, types.NewQuantityFromFloat64(float64(base)), rows.base[0].Quantity)
	require.Equal(t, types.NewQuantityFromFloat64(float64(addOn)), rows.addOn[0].Quantity)
	require.Equal(t, types.NewQuantityFromFloat64(float64(addOn)), rows.addOnNotes[0].Quantity)
	require.Equal(t, uid, rows.addOnNotes[0].RecorderID)
	require.Equal(t, "MovementOrder", rows.addOnNotes[0].RecorderType)
	require.Equal(t, doc["recommendations"].([]any)[0].(movementBody)["lineId"], rows.addOnNotes[0].LineID)
}

func (f *movementFixture) assertNoMovements(t *testing.T, doc movementBody) {
	t.Helper()
	snapshot := f.movements(t, doc)
	require.Empty(t, snapshot.base)
	require.Empty(t, snapshot.addOn)
	require.Empty(t, snapshot.baseNotes)
	require.Empty(t, snapshot.addOnNotes)
}

func TestAddOnMovementsPostWithTheBaseDocument(t *testing.T) {
	f := newMovementFixture(t)
	body := newMovementOrder("immediate", 2, 4, true)
	body["boost"] = 1
	body["goods"].([]movementBody)[0]["bonus"] = 3
	immediate := f.request(t, http.MethodPost, _movementDocumentPath, 201, body)
	f.assertPosted(t, immediate, 2, 8)
	path := movementDocPath(immediate)
	moves := f.request(t, http.MethodGet, path+"/movements", 200, nil)
	wantRegisters := []string{"Base stock", "Shop stock", "Shop notes"}
	var gotRegisters []string
	for _, move := range moves["movements"].([]any) {
		gotRegisters = append(gotRegisters, move.(movementBody)["registerName"].(string))
	}
	require.ElementsMatch(t, wantRegisters, gotRegisters)

	draft := f.request(t, http.MethodPost, _movementDocumentPath, 201, newMovementOrder("draft", 3, 5, false))
	require.Equal(t, false, draft["posted"])
	f.assertNoMovements(t, draft)
	posted := f.request(t, http.MethodPost, movementDocPath(draft)+"/post", 200, nil)
	f.assertPosted(t, posted, 3, 5)

	rec := immediate["recommendations"].([]any)[0].(movementBody)
	reposted := f.request(t, http.MethodPut, path+"/repost", 200, movementBody{
		"version": immediate["version"], "date": immediate["date"], "number": "immediate",
		"recommendations": []movementBody{{"lineId": rec["lineId"], "itemId": "changed", "quantity": 6}},
	})
	f.assertPosted(t, reposted, 2, 10)
	require.Equal(t, "changed", f.movements(t, reposted).addOnNotes[0].ItemID)
	omitted := f.request(t, http.MethodPut, path+"/repost", 200, movementBody{"version": reposted["version"], "date": reposted["date"], "number": "immediate"})
	f.assertPosted(t, omitted, 2, 10)
	require.Equal(t, reposted["recommendations"], omitted["recommendations"])

	reconstructed, err := f.service.GetByID(f.ctx, id.MustParse(immediate["id"].(string)))
	require.NoError(t, err)
	reconstructed.Extensions = nil
	require.NoError(t, f.service.UpdateAndRepost(f.ctx, reconstructed))
	restored := f.request(t, http.MethodGet, path, 200, nil)
	f.assertPosted(t, restored, 2, 10)
	require.Equal(t, omitted["boost"], restored["boost"])
	require.Equal(t, omitted["goods"], restored["goods"])
	require.Equal(t, omitted["recommendations"], restored["recommendations"])

	before := f.movements(t, restored)
	refused := f.request(t, http.MethodPut, path+"/repost", 400, movementBody{"version": restored["version"], "date": restored["date"], "number": "immediate", "mode": "error"})
	require.Equal(t, apperror.CodeValidation, refused["code"])
	require.Equal(t, restored, f.request(t, http.MethodGet, path, 200, nil))
	require.Equal(t, before, f.movements(t, restored))

	unposted := f.request(t, http.MethodPost, path+"/unpost", 200, nil)
	require.Equal(t, false, unposted["posted"])
	f.assertNoMovements(t, unposted)
	reconstructed, err = f.service.GetByID(f.ctx, id.MustParse(immediate["id"].(string)))
	require.NoError(t, err)
	require.Greater(t, reconstructed.GetVersion(), 1)
	reconstructed.Extensions = nil
	require.NoError(t, f.service.PostAndSave(f.ctx, reconstructed))
	resaved := f.request(t, http.MethodGet, path, 200, nil)
	f.assertPosted(t, resaved, 2, 10)
	require.Equal(t, restored["boost"], resaved["boost"])
	require.Equal(t, restored["goods"], resaved["goods"])
	require.Equal(t, restored["recommendations"], resaved["recommendations"])
	marked := f.request(t, http.MethodPost, path+"/deletion-mark", 200, movementBody{"marked": true})
	require.Equal(t, false, marked["posted"])
	require.Equal(t, true, marked["deletionMark"])
	f.assertNoMovements(t, marked)

	batch := f.request(t, http.MethodPost, _movementDocumentPath, 201, newMovementOrder("batch", 4, 7, false))
	result := f.request(t, http.MethodPost, _movementDocumentPath+"/batch-action", 200, movementBody{"action": "post", "ids": []any{batch["id"]}})
	require.EqualValues(t, 1, result["success"])
	f.assertPosted(t, f.request(t, http.MethodGet, movementDocPath(batch), 200, nil), 4, 7)

	legacy := f.request(t, http.MethodPost, _movementDocumentPath, 201, newMovementOrder("without header row", 6, 9, false))
	_, err = f.db.Pool.Exec(f.ctx, `DELETE FROM doc_movement_orders__shop WHERE id=$1`, legacy["id"])
	require.NoError(t, err)
	f.assertPosted(t, f.request(t, http.MethodPost, movementDocPath(legacy)+"/post", 200, nil), 6, 9)
}

func TestAddOnMovementsAreControlled(t *testing.T) {
	f := newMovementFixture(t)
	reject := func(method, path string, body movementBody) movementBody {
		t.Helper()
		refused := f.request(t, method, path, 422, body)
		require.Equal(t, accumulation.CodeInsufficientBalance, refused["code"])
		return refused["details"].(movementBody)["shortages"].([]any)[0].(movementBody)
	}

	expense := f.request(t, http.MethodPost, _movementDocumentPath, 201, newMovementOrder("expense", 1, -8, false))
	expensePath := movementDocPath(expense)
	require.Equal(t, "Shop stock", reject(http.MethodPost, expensePath+"/post", nil)["register"])
	require.Equal(t, expense, f.request(t, http.MethodGet, expensePath, 200, nil))
	f.assertNoMovements(t, expense)

	receipt := f.request(t, http.MethodPost, _movementDocumentPath, 201, newMovementOrder("receipt", 2, 10, true))
	receiptPath := movementDocPath(receipt)
	consumed := f.request(t, http.MethodPost, expensePath+"/post", 200, nil)
	require.Equal(t, true, consumed["posted"])
	receiptMoves, consumedMoves := f.movements(t, receipt), f.movements(t, consumed)
	require.Equal(t, entity.RecordTypeExpense, consumedMoves.addOn[0].RecordType)

	require.Equal(t, "Shop stock", reject(http.MethodPost, receiptPath+"/unpost", nil)["register"])
	require.Equal(t, receipt, f.request(t, http.MethodGet, receiptPath, 200, nil))
	require.Equal(t, receiptMoves, f.movements(t, receipt))
	rec := receipt["recommendations"].([]any)[0].(movementBody)
	require.Equal(t, "Shop stock", reject(http.MethodPut, receiptPath+"/repost", movementBody{
		"version": receipt["version"], "date": receipt["date"], "number": "receipt",
		"recommendations": []movementBody{{"lineId": rec["lineId"], "itemId": "shop-item", "quantity": 7}},
	})["register"])
	require.Equal(t, receipt, f.request(t, http.MethodGet, receiptPath, 200, nil))
	require.Equal(t, receiptMoves, f.movements(t, receipt))
	require.Equal(t, consumedMoves, f.movements(t, consumed))

	baseExpense := f.request(t, http.MethodPost, _movementDocumentPath, 201, newMovementOrder("base expense", -9, 1, false))
	baseExpensePath := movementDocPath(baseExpense)
	require.Equal(t, "Base stock", reject(http.MethodPost, baseExpensePath+"/post", nil)["register"])
	require.Equal(t, baseExpense, f.request(t, http.MethodGet, baseExpensePath, 200, nil))
	f.assertNoMovements(t, baseExpense)
}

func TestAddOnMovementsCannotMoveTheBase(t *testing.T) {
	f := newMovementFixture(t)
	posted := f.request(t, http.MethodPost, _movementDocumentPath, 201, newMovementOrder("posted", 3, 7, true))
	prior := f.movements(t, posted)
	for _, tt := range []struct {
		mode string
		key  string
	}{
		{"base_acc", _baseMovementRegister.Key()},
		{"base_info", _baseInformationRegister.Key()},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			draftBody := newMovementOrder(tt.mode, 3, 7, false)
			draftBody["mode"] = tt.mode
			draft := f.request(t, http.MethodPost, _movementDocumentPath, 201, draftBody)
			draftPath := movementDocPath(draft)
			path := movementDocPath(posted)
			f.logs.TakeAll()
			for _, response := range []movementBody{
				f.request(t, http.MethodPost, draftPath+"/post", 500, nil),
				f.request(t, http.MethodPut, path+"/repost", 500, movementBody{"version": posted["version"], "date": posted["date"], "number": "posted", "mode": tt.mode}),
			} {
				require.Equal(t, apperror.CodeInternal, response["code"])
				require.NotContains(t, fmt.Sprint(response), tt.key)
				require.NotContains(t, fmt.Sprint(response), "SQL")
				require.Empty(t, response["details"])
				require.Equal(t, apperror.NewInternal(nil).Message, response["message"])
			}
			batch := f.request(t, http.MethodPost, _movementDocumentPath+"/batch-action", 200,
				movementBody{"action": "post", "ids": []any{draft["id"]}})
			require.EqualValues(t, 1, batch["failed"])
			require.Equal(t, apperror.CodeInternal, batch["results"].([]any)[0].(movementBody)["code"])
			require.NotContains(t, fmt.Sprint(batch), tt.key)
			logged := f.logs.FilterMessage("add-on register ownership violation").All()
			require.Len(t, logged, 3)
			for i, doc := range []movementBody{draft, posted, draft} {
				fields := logged[i].ContextMap()
				require.Equal(t, "shop", fields["addon"])
				require.Equal(t, tt.key, fields["register"])
				require.Equal(t, "MovementOrder", fields["document_type"])
				require.Equal(t, doc["id"], fmt.Sprint(fields["document_id"]))
			}
			require.Equal(t, draft, f.request(t, http.MethodGet, draftPath, 200, nil))
			f.assertNoMovements(t, draft)
			require.Equal(t, posted, f.request(t, http.MethodGet, path, 200, nil))
			require.Equal(t, prior, f.movements(t, posted))
		})
	}
}

func TestAddOnMovementsFollowFieldPolicy(t *testing.T) {
	f := newMovementFixture(t)
	posted := f.request(t, http.MethodPost, _movementDocumentPath, 201, newMovementOrder("policy", 1, 3, true))
	for _, tt := range []struct {
		name, hidePart                    string
		wantBase, wantAddOn, wantUnmapped bool
	}{
		{name: "without policy", wantBase: true, wantAddOn: true, wantUnmapped: true},
		{name: "recommendations hidden", hidePart: "recommendations", wantBase: true},
		{name: "goods hidden", hidePart: "goods", wantAddOn: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f.policies = nil
			if tt.hidePart != "" {
				f.policies = map[string]*security.FieldPolicy{"movement_order:read": {
					AllowedFields: []string{"*"}, TableParts: map[string][]string{tt.hidePart: {"*", "-item_id"}},
				}}
			}
			response := f.request(t, http.MethodGet, movementDocPath(posted)+"/movements", 200, nil)
			byRegister := make(map[string]movementBody)
			for _, row := range response["movements"].([]any) {
				move := row.(movementBody)
				byRegister[move["registerName"].(string)] = move
			}
			require.Len(t, byRegister, 3)
			for _, reg := range []struct {
				name string
				want bool
			}{
				{"Base stock", tt.wantBase}, {"Shop stock", tt.wantAddOn}, {"Shop notes", tt.wantAddOn},
			} {
				move := byRegister[reg.name]
				_, value := move["data"].(movementBody)["item_id"]
				require.Equal(t, reg.want, value, reg.name)
				var columns []string
				for _, c := range move["columns"].([]any) {
					columns = append(columns, c.(movementBody)["key"].(string))
				}
				require.Contains(t, move["data"], "quantity", reg.name)
				require.Contains(t, columns, "quantity", reg.name)
				if reg.want {
					require.Contains(t, columns, "item_id", reg.name)
				} else {
					require.NotContains(t, columns, "item_id", reg.name)
				}
				if reg.name == "Shop notes" {
					require.Contains(t, move["data"], "line_id")
					require.Contains(t, columns, "line_id")
				}
			}
			notes := byRegister["Shop notes"]
			_, unmapped := notes["data"].(movementBody)["note"]
			require.Equal(t, tt.wantUnmapped, unmapped)
			var noteColumn bool
			for _, column := range notes["columns"].([]any) {
				noteColumn = noteColumn || column.(movementBody)["key"] == "note"
			}
			require.Equal(t, tt.wantUnmapped, noteColumn)
		})
	}
}
