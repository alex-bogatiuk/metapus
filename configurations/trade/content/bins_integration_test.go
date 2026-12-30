//go:build integration

package content_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/storage_bin"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bin_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

const optionPath = "/options/" + storage_bin.Option

// binFixture is a warehouse with bins A-01 and A-02 and another one with B-01,
// served as the server serves them. The option starts disabled.
type binFixture struct {
	*stockFixture
	router         *gin.Engine
	a, b           id.ID
	other, foreign id.ID
}

func newBins(t *testing.T) *binFixture {
	t.Helper()
	f := &binFixture{stockFixture: newStockFixture(t)}
	f.addBins(t)
	// The server binds the options of the tenant to every request.
	f.router = f.settlementRouter(t, sdktest.ErrorHandler(), func(c *gin.Context) {
		ctx, err := f.reg.FieldOptions().Bind(c.Request.Context())
		if err != nil {
			_ = c.Error(err)
			c.Abort()
			return
		}
		c.Request = c.Request.WithContext(ctx)
	})
	policies, err := sdktest.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(policies.Stop)
	meta := sdktest.BuildReadRegistry(f.reg)
	sdktest.EntityRoutes(f.router.Group("/all"), f.reg, meta, policies)
	sdktest.ReportRoutes(f.router.Group("/reports"), f.reg, meta, policies)
	for _, route := range sdktest.NewRouter(f.reg).Routes() {
		if path := strings.TrimPrefix(route.Path, "/api/v1"); strings.HasPrefix(path, "/options") {
			f.router.Handle(route.Method, path, route.HandlerFunc)
		}
	}
	return f
}

func (f *binFixture) addBins(t *testing.T) {
	t.Helper()
	f.a, f.b, f.other, f.foreign = id.New(), id.New(), id.New(), id.New()
	f.exec(t, `INSERT INTO cat_warehouses (id, code, name) VALUES ($1, 'WH-2', 'Зал')`, f.other)
	f.exec(t, `INSERT INTO cat_storage_bins (id, owner_id, code, name) VALUES ($1, $4, 'A-01', 'А-01'), ($2, $4, 'A-02', 'А-02'), ($3, $5, 'B-01', 'Б-01')`,
		f.a, f.b, f.foreign, f.warehouse, f.other)
}

func (f *binFixture) call(t *testing.T, method, path string, body map[string]any, want int) map[string]any {
	t.Helper()
	return callDocument(t, f.router, f.ctx, method, path, body, want)
}

func (f *binFixture) enable(t *testing.T) {
	t.Helper()
	f.turn(t, true)
}

func (f *binFixture) turn(t *testing.T, on bool) {
	t.Helper()
	got := <-f.start(t, http.MethodPut, optionPath, map[string]any{"enabled": on})
	require.Equal(t, 200, got.status, got.body)
}

// refused checks the refusal of a request and returns its message.
func (f *binFixture) refused(t *testing.T, method, path string, body map[string]any, status int, code string) string {
	t.Helper()
	out := f.call(t, method, path, body, status)
	require.Equal(t, code, out["code"], out)
	return out["message"].(string)
}

type binLine = map[string]any

func (f *binFixture) line(quantity int, more ...any) binLine {
	line := binLine{"itemId": f.oil, "quantity": quantity}
	for i := 0; i < len(more); i += 2 {
		line[more[i].(string)] = more[i+1]
	}
	return line
}

func (f *binFixture) body(def entity.Definition, lines ...binLine) map[string]any {
	body := f.documentBody(def, id.Compact(id.New())[16:])
	if def.Key == bin_transfer.Definition.Key {
		delete(body, "customerId")
		delete(body, "currencyId")
	}
	body["goods"] = lines
	return body
}

// posted creates and posts a document and returns its path.
func (f *binFixture) posted(t *testing.T, def entity.Definition, lines ...binLine) string {
	t.Helper()
	body := f.body(def, lines...)
	body["postImmediately"] = true
	return documentPath(def) + "/" + f.call(t, http.MethodPost, documentPath(def), body, 201)["id"].(string)
}

func (f *binFixture) refusedPosting(t *testing.T, code string, def entity.Definition, lines ...binLine) string {
	t.Helper()
	body := f.body(def, lines...)
	body["postImmediately"] = true
	return f.refused(t, http.MethodPost, documentPath(def), body, 422, code)
}

// lies is how much oil lies in the bin; without one, outside the bins.
func (f *binFixture) lies(t *testing.T, bin id.ID, want int64) {
	t.Helper()
	balances, err := bin_stock.Register.Balances(f.ctx, accumulation.Filter{"warehouse_id": f.warehouse, "item_id": f.oil, "bin_id": bin})
	require.NoError(t, err)
	got := pieces(0)
	for _, balance := range balances {
		got += balance.Quantity
	}
	require.Equal(t, pieces(want), got)
}

// A shop without bins sees none of them, and a shortage is named once.
func TestBinsOff(t *testing.T) {
	f := newBins(t)
	receipt := f.posted(t, goods_receipt.Definition, f.line(10))
	f.posted(t, goods_issue.Definition, f.line(4))
	message := f.refusedPosting(t, accumulation.CodeInsufficientBalance, goods_issue.Definition, f.line(7))
	require.Equal(t, 1, strings.Count(message, "не хватает"), message)
	f.lies(t, bin_stock.Outside(), 6)

	raw, err := json.Marshal(f.call(t, http.MethodGet, receipt+"/movements", nil, 200))
	require.NoError(t, err)
	require.Contains(t, string(raw), "Запасы")
	require.NotContains(t, string(raw), "Запасы в ячейках")
	require.NotContains(t, f.call(t, http.MethodGet, receipt, nil, 200)["goods"].([]any)[0], "binId")

	f.call(t, http.MethodPost, documentPath(goods_receipt.Definition), f.body(goods_receipt.Definition, f.line(1, "binId", f.a)), 403)
	f.refused(t, http.MethodPost, documentPath(bin_transfer.Definition), f.body(bin_transfer.Definition, f.line(1, "toBinId", f.a)), 422, "OPTION_DISABLED")
	f.refused(t, http.MethodPost, "/all/catalog/storage-bins", map[string]any{"ownerId": f.warehouse, "name": "А-03"}, 422, "OPTION_DISABLED")
	f.call(t, http.MethodPost, "/reports/"+content.BinStockReport, map[string]any{}, 403)
}

// binsMatchStock checks that over the bins of each warehouse the quantities add
// up to its stock.
func (f *binFixture) binsMatchStock(t *testing.T, step string) {
	t.Helper()
	var differ, stocked int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `
		SELECT count(*) FILTER (WHERE s.q IS DISTINCT FROM b.q), count(*) FILTER (WHERE s.q <> 0) FROM
		(SELECT organization_id, warehouse_id, item_id, sum(quantity) q FROM reg_stock_balances GROUP BY 1, 2, 3) s FULL JOIN
		(SELECT organization_id, warehouse_id, item_id, sum(quantity) q FROM reg_bin_stock_balances GROUP BY 1, 2, 3) b
		USING (organization_id, warehouse_id, item_id)`).Scan(&differ, &stocked))
	require.Zero(t, differ, step)
	require.Positive(t, stocked, step)
}

// Over the bins the quantities add up to the stock after every step.
func TestBinTotalsMatchStock(t *testing.T) {
	f := newBins(t)
	f.enable(t)
	match := func(step string) {
		t.Helper()
		f.binsMatchStock(t, step)
	}
	receipt := f.body(goods_receipt.Definition, f.line(10, "binId", f.a), f.line(5), binLine{"itemId": f.pads, "quantity": 3, "binId": f.b})
	receipt["postImmediately"] = true
	created := f.call(t, http.MethodPost, documentPath(goods_receipt.Definition), receipt, 201)
	match("receipt")
	order := f.order(customer_order.GoodsLine{ItemID: f.oil, Quantity: pieces(6), Reserve: pieces(4), Price: 1, Amount: 6})
	require.NoError(t, f.post(order))
	match("reserve")
	issue := f.posted(t, goods_issue.Definition, f.line(7, "binId", f.a), binLine{"itemId": f.pads, "quantity": 1, "binId": f.b})
	match("issue")
	f.posted(t, bin_transfer.Definition, f.line(2, "fromBinId", f.a, "toBinId", f.b), f.line(5, "toBinId", f.a))
	match("transfer")
	f.lies(t, f.a, 6)
	f.lies(t, f.b, 2)
	f.lies(t, bin_stock.Outside(), 0)
	receipt["version"], receipt["organizationId"] = created["version"], f.organization
	delete(receipt, "postImmediately")
	receipt["goods"].([]binLine)[0]["quantity"] = 12
	f.call(t, http.MethodPut, documentPath(goods_receipt.Definition)+"/"+created["id"].(string)+"/repost", receipt, 200)
	match("repost")
	f.lies(t, f.a, 8)
	f.call(t, http.MethodPost, issue+"/unpost", nil, 200)
	match("unpost")
	f.lies(t, f.a, 15)
}

// The goods a shop had before it enabled the bins lie outside them and are
// put into them by transfers.
func TestEnablingBinsKeepsStock(t *testing.T) {
	f := newBins(t)
	f.posted(t, goods_receipt.Definition, f.line(10))
	f.enable(t)
	f.lies(t, bin_stock.Outside(), 10)
	f.posted(t, bin_transfer.Definition, f.line(6, "toBinId", f.a))
	f.lies(t, bin_stock.Outside(), 4)
	f.lies(t, f.a, 6)
	require.Equal(t, pieces(10), f.stock(t, f.oil), "a transfer does not change the warehouse")
	f.posted(t, goods_issue.Definition, f.line(6, "binId", f.a))
	f.lies(t, f.a, 0)

	for name, line := range map[string]binLine{
		"no bin":     f.line(1),
		"same bin":   f.line(1, "fromBinId", f.a, "toBinId", f.a),
		"no goods":   f.line(0, "toBinId", f.a),
		"nil as bin": f.line(1, "toBinId", id.Nil()),
	} {
		t.Run(name, func(t *testing.T) {
			f.call(t, http.MethodPost, documentPath(bin_transfer.Definition), f.body(bin_transfer.Definition, line), 400)
		})
	}
}

// No more is taken from a place than lies there, whatever the warehouse holds.
func TestBinShortage(t *testing.T) {
	f := newBins(t)
	f.enable(t)
	receipt := f.posted(t, goods_receipt.Definition, f.line(3, "binId", f.a), f.line(7))
	message := f.refusedPosting(t, bins.CodeShortage, goods_issue.Definition, f.line(5, "binId", f.a))
	require.Equal(t, "Недостаточно товара: ячейка «А-01 (A-01)», номенклатура «Масло 5W-30 (IT-1)»: не хватает 2", message)
	message = f.refusedPosting(t, bins.CodeShortage, goods_issue.Definition, f.line(8))
	require.Equal(t, "Недостаточно товара: вне ячеек, номенклатура «Масло 5W-30 (IT-1)»: не хватает 1, остальное лежит в ячейках", message)
	f.refusedPosting(t, bins.CodeShortage, bin_transfer.Definition, f.line(1, "fromBinId", f.b, "toBinId", f.a))
	f.lies(t, f.a, 3)

	// One order line leaves from two bins.
	order := f.order(customer_order.GoodsLine{ItemID: f.oil, Quantity: pieces(5), Reserve: pieces(5), Price: 1, Amount: 5})
	require.NoError(t, f.post(order))
	issue := f.issue(
		goods_issue.GoodsLine{ItemID: f.oil, Quantity: pieces(3), Reserve: pieces(3), OrderLine: &order.Goods[0].Code, BinID: &f.a},
		goods_issue.GoodsLine{ItemID: f.oil, Quantity: pieces(2), Reserve: pieces(2), OrderLine: &order.Goods[0].Code},
	)
	issue.CustomerOrderID = &order.ID
	require.NoError(t, f.post(issue))
	f.lies(t, f.a, 0)
	f.lies(t, bin_stock.Outside(), 5)
	require.Zero(t, f.awaited(t, f.oil, order.ID))

	// The receipt cannot be undone under what has left its bin.
	f.posted(t, goods_receipt.Definition, f.line(20))
	f.refused(t, http.MethodPost, receipt+"/unpost", nil, 422, bins.CodeShortage)
}

// The bins are disabled once they are empty.
func TestDisablingBins(t *testing.T) {
	f := newBins(t)
	f.enable(t)
	receipt := f.posted(t, goods_receipt.Definition, f.line(3, "binId", f.a))
	off := map[string]any{"enabled": false}
	message := f.refused(t, http.MethodPut, optionPath, off, 422, bins.CodeNotEmpty)
	require.Contains(t, message, "«Основной склад»")
	require.NotContains(t, message, "«Зал»")
	transfer := f.posted(t, bin_transfer.Definition, f.line(3, "fromBinId", f.a))
	f.turn(t, false)

	// The goods of an old document have left the bin: it is posted again.
	old := f.call(t, http.MethodGet, receipt, nil, 200)
	f.call(t, http.MethodPut, receipt+"/repost", f.edited(goods_receipt.Definition, old), 200)
	f.lies(t, f.a, 0)
	f.refused(t, http.MethodPost, transfer+"/unpost", nil, 422, bins.CodeDisabled)
	f.lies(t, f.a, 0)
}

// edited is the body that writes a document back as it was read.
func (f *binFixture) edited(def entity.Definition, stored map[string]any) map[string]any {
	body := f.body(def)
	body["number"], body["version"], body["organizationId"], body["warehouseId"] = stored["number"], stored["version"], stored["organizationId"], stored["warehouseId"]
	var lines []binLine
	for _, raw := range stored["goods"].([]any) {
		line := binLine{}
		for _, key := range []string{"lineId", "itemId", "quantity", "binId", "fromBinId", "toBinId"} {
			if value, ok := raw.(map[string]any)[key]; ok {
				line[key] = value
			}
		}
		lines = append(lines, line)
	}
	body["goods"] = lines
	return body
}

// elsewhere is the body that moves a bin to the other warehouse.
func (f *binFixture) elsewhere(t *testing.T, bin id.ID) map[string]any {
	t.Helper()
	stored := f.call(t, http.MethodGet, "/all/catalog/storage-bins/"+bin.String(), nil, 200)
	return map[string]any{"code": stored["code"], "name": stored["name"], "version": stored["version"], "ownerId": f.other}
}

// waiting blocks until a connection of the tenant waits for a lock.
func (f *binFixture) waiting(t *testing.T) {
	t.Helper()
	require.Eventually(t, func() bool {
		var n int
		err := f.db.Pool.QueryRow(f.ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n)
		return err == nil && n > 0
	}, 10*time.Second, 5*time.Millisecond)
}

type answer struct {
	status int
	body   map[string]any
}

// start sends a request that another transaction may keep waiting.
func (f *binFixture) start(t *testing.T, method, path string, body map[string]any) <-chan answer {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	done := make(chan answer, 1)
	go func() {
		req := httptest.NewRequestWithContext(f.ctx, method, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		f.router.ServeHTTP(rec, req)
		got := answer{status: rec.Code}
		// The options answer with a list, a refusal with an object.
		_ = json.Unmarshal(rec.Body.Bytes(), &got.body)
		done <- got
	}()
	return done
}

// Goods never stay in a bin nobody sees, whichever comes first: the posting
// or the switch. A bin does not change its warehouse under a posting either.
func TestDisablingRacesPosting(t *testing.T) {
	off := map[string]any{"enabled": false}
	t.Run("posting first", func(t *testing.T) {
		f := newBins(t)
		f.enable(t)
		var disabled <-chan answer
		doc := f.receipt(goods_receipt.GoodsLine{ItemID: f.oil, Quantity: pieces(3), BinID: &f.a})
		require.NoError(t, f.db.RunInTransaction(f.ctx, func(ctx context.Context) error {
			if err := f.postIn(ctx, doc); err != nil {
				return err
			}
			disabled = f.start(t, http.MethodPut, optionPath, off)
			f.waiting(t)
			return nil
		}))
		got := <-disabled
		require.Equal(t, 422, got.status, got.body)
		require.Equal(t, bins.CodeNotEmpty, got.body["code"])
	})
	t.Run("switch first", func(t *testing.T) {
		f := newBins(t)
		f.enable(t)
		var lockClass int
		tx, err := f.db.Pool.Begin(f.ctx)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback(f.ctx) }()
		// The class of the writers' lock is seen on a writer that waits.
		_, err = tx.Exec(f.ctx, `UPDATE sys_functional_options SET enabled = enabled`)
		require.NoError(t, err)
		probe := f.start(t, http.MethodPut, optionPath, off)
		f.waiting(t)
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT classid::int FROM pg_locks WHERE locktype = 'advisory' AND granted AND objid = 0 AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`).Scan(&lockClass))
		body := f.body(goods_receipt.Definition, f.line(3, "binId", f.a))
		body["postImmediately"] = true
		posting := f.start(t, http.MethodPost, documentPath(goods_receipt.Definition), body)
		require.Eventually(t, func() bool {
			var n int
			err := f.db.Pool.QueryRow(f.ctx, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted AND classid::int = $1`, lockClass).Scan(&n)
			return err == nil && n > 0
		}, 10*time.Second, 5*time.Millisecond, "the posting waits for the switch")
		require.NoError(t, tx.Commit(f.ctx))
		require.Equal(t, 200, (<-probe).status)
		got := <-posting
		require.Equal(t, 422, got.status, got.body)
		require.Equal(t, bins.CodeDisabled, got.body["code"])
		f.lies(t, f.a, 0)
	})
	t.Run("another warehouse", func(t *testing.T) {
		f := newBins(t)
		f.enable(t)
		var moved <-chan answer
		doc := f.receipt(goods_receipt.GoodsLine{ItemID: f.oil, Quantity: pieces(3), BinID: &f.a})
		require.NoError(t, f.db.RunInTransaction(f.ctx, func(ctx context.Context) error {
			if err := f.postIn(ctx, doc); err != nil {
				return err
			}
			moved = f.start(t, http.MethodPut, "/all/catalog/storage-bins/"+f.a.String(), f.elsewhere(t, f.a))
			f.waiting(t)
			return nil
		}))
		got := <-moved
		require.Equal(t, 422, got.status, got.body)
		require.Equal(t, storage_bin.CodeInUse, got.body["code"])
	})
	t.Run("two issues from one bin", func(t *testing.T) {
		f := newBins(t)
		f.enable(t)
		f.posted(t, goods_receipt.Definition, f.line(3, "binId", f.a), f.line(10))
		body := func() map[string]any {
			b := f.body(goods_issue.Definition, f.line(2, "binId", f.a))
			b["postImmediately"] = true
			return b
		}
		first, second := f.start(t, http.MethodPost, documentPath(goods_issue.Definition), body()), f.start(t, http.MethodPost, documentPath(goods_issue.Definition), body())
		one, two := <-first, <-second
		require.ElementsMatch(t, []int{201, 422}, []int{one.status, two.status}, "%v %v", one.body, two.body)
		f.lies(t, f.a, 1)
	})
}

// A bin of another warehouse is refused when the document is written and,
// should the bin have moved since, when it is posted.
func TestBinOfAnotherWarehouse(t *testing.T) {
	f := newBins(t)
	f.enable(t)
	f.posted(t, goods_receipt.Definition, f.line(10))
	for _, tt := range []struct {
		def   entity.Definition
		field string
	}{{goods_receipt.Definition, "binId"}, {goods_issue.Definition, "binId"}, {bin_transfer.Definition, "toBinId"}} {
		message := f.call(t, http.MethodPost, documentPath(tt.def), f.body(tt.def, f.line(1, tt.field, f.foreign)), 400)["message"]
		require.Equal(t, "Строка 1: ячейка «Б-01» относится к другому складу. Выберите ячейку склада, указанного в документе", message)
	}

	draft := f.call(t, http.MethodPost, documentPath(goods_receipt.Definition), f.body(goods_receipt.Definition, f.line(1, "binId", f.b)), 201)
	path := documentPath(goods_receipt.Definition) + "/" + draft["id"].(string)
	f.call(t, http.MethodPut, "/all/catalog/storage-bins/"+f.b.String(), f.elsewhere(t, f.b), 200)
	f.call(t, http.MethodPost, path+"/post", nil, 400)

	// A marked bin is not chosen anew but stays where it was.
	kept := f.call(t, http.MethodPost, documentPath(goods_receipt.Definition), f.body(goods_receipt.Definition, f.line(1, "binId", f.a)), 201)
	f.exec(t, `UPDATE cat_storage_bins SET deletion_mark = TRUE WHERE id = $1`, f.a)
	require.Contains(t, f.call(t, http.MethodPost, documentPath(goods_receipt.Definition), f.body(goods_receipt.Definition, f.line(1, "binId", f.a)), 400)["message"], "помечена на удаление")
	f.call(t, http.MethodPut, documentPath(goods_receipt.Definition)+"/"+kept["id"].(string), f.edited(goods_receipt.Definition, kept), 200)
}

// Disabled bins stay in the old documents and come back with the option.
func TestReenablingBins(t *testing.T) {
	f := newBins(t)
	f.enable(t)
	create := func() string {
		return documentPath(goods_receipt.Definition) + "/" + f.call(t, http.MethodPost, documentPath(goods_receipt.Definition), f.body(goods_receipt.Definition, f.line(1, "binId", f.a)), 201)["id"].(string)
	}
	kept, moved := create(), create()
	f.turn(t, false)
	stored := f.call(t, http.MethodGet, kept, nil, 200)
	require.NotContains(t, stored["goods"].([]any)[0], "binId")
	f.call(t, http.MethodPut, kept, f.edited(goods_receipt.Definition, stored), 200)
	elsewhere := f.edited(goods_receipt.Definition, f.call(t, http.MethodGet, moved, nil, 200))
	elsewhere["warehouseId"] = f.other
	f.call(t, http.MethodPut, moved, elsewhere, 200)
	f.enable(t)
	require.Equal(t, f.a.String(), f.call(t, http.MethodGet, kept, nil, 200)["goods"].([]any)[0].(map[string]any)["binId"])
	require.Nil(t, f.call(t, http.MethodGet, moved, nil, 200)["goods"].([]any)[0].(map[string]any)["binId"], "the bins of the former warehouse are gone")
}

// Every tenant has its own setting in one server process.
func TestBinsPerTenant(t *testing.T) {
	with := newBins(t)
	without := &binFixture{stockFixture: newStockFixture(t), router: with.router}
	without.addBins(t)
	with.enable(t)
	for range 2 {
		with.posted(t, goods_receipt.Definition, with.line(1, "binId", with.a))
		without.call(t, http.MethodPost, documentPath(goods_receipt.Definition), without.body(goods_receipt.Definition, without.line(1, "binId", without.a)), 403)
		without.posted(t, goods_receipt.Definition, without.line(1))
	}
	with.lies(t, with.a, 2)
	without.lies(t, bin_stock.Outside(), 2)
}

// The storekeeper keeps the bins, the manager and the accountant see them.
func TestBinRoles(t *testing.T) {
	f := newBins(t)
	f.enable(t)
	f.posted(t, goods_receipt.Definition, f.line(10))
	for role, status := range map[string]int{content.RoleStorekeeper: 201, registry.RoleManager: 403, registry.RoleAccountant: 403, content.RoleCashier: 403} {
		t.Run(role, func(t *testing.T) {
			user := f.roleUser(t, role)
			body := f.body(bin_transfer.Definition, f.line(1, "toBinId", f.a))
			body["postImmediately"] = true
			callDocument(t, f.router, user, http.MethodPost, documentPath(bin_transfer.Definition), body, status)
			callDocument(t, f.router, user, http.MethodPost, "/all/catalog/storage-bins", map[string]any{"ownerId": f.warehouse, "code": "NEW", "name": "Новая"}, status)
			reads := 200
			if role == content.RoleCashier {
				reads = 403
			}
			// Cashier can read storage bins to pick them in retail POS/receipts,
			// while bin transfers and the bin stock report remain restricted.
			callDocument(t, f.router, user, http.MethodGet, "/all/catalog/storage-bins", nil, 200)
			callDocument(t, f.router, user, http.MethodGet, documentPath(bin_transfer.Definition), nil, reads)
			callDocument(t, f.router, user, http.MethodPost, "/reports/"+content.BinStockReport, map[string]any{}, reads)
		})
	}
}
