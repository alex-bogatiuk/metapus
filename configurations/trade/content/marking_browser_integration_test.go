//go:build integration

package content_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_transfer"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// TestMarkingBrowser exposes only the storekeeper's read-only processing
// on a random loopback URL. All business data comes from a disposable tenant.
func TestMarkingBrowser(t *testing.T) {
	if os.Getenv("D01_BROWSER") != "1" || os.Getenv("METAPUS_TEST_ADMIN_DSN") == "" {
		t.Skip("requires isolated browser fixture")
	}
	f := newS02Fixture(t)
	product := f.call(t, http.MethodPost, "/all/catalog/items", fields{"code": "D01", "name": "Масло 5W-30", "unit": "л", "markingGroup": "oil", "gtin": "04601234567893", "markingCapacity": 20, "okeiCode": "112"}, 201)["id"]
	f.postDoc(t, goods_receipt.Definition, day(time.February, 2), fields{"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency}, fields{"itemId": product, "quantity": 20, "price": "1500", "markingCodes": "0104601234567893215AbC123456789\x1d93abcd"})
	const second = "0104601234567893215BbC123456789\x1d93abcd"
	f.postDoc(t, goods_receipt.Definition, day(time.February, 3), fields{"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency}, fields{"itemId": product, "quantity": 20, "price": "1500", "markingCodes": second})
	f.postDoc(t, stock_transfer.Definition, day(time.February, 4), fields{"fromWarehouseId": f.warehouse, "toWarehouseId": f.other}, fields{"itemId": product, "quantity": 20, "markingCodes": second})
	ctx := f.roleCtx(t, content.RoleStorekeeper)
	f.previewProcessing(t, ctx, content.MarkingTrace, "trace", fields{"code": "0104601234567893215AbC123456789\x1d93abcd"}, 200)
	done := make(chan struct{}, 1)
	prefix := "/" + id.New().String()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, ok := strings.CutPrefix(r.URL.Path, prefix)
		if ok && path == "/done" && r.Method == "POST" {
			select {
			case done <- struct{}{}:
			default:
			}
			return
		}
		if !ok || path != "/processings/marking_trace" && path != "/processings/marking_trace/commands/trace/preview" {
			http.NotFound(w, r)
			return
		}
		r.URL.Path = path
		f.router.ServeHTTP(w, r.WithContext(ctx))
	}))
	defer server.Close()
	fmt.Println("D01_BROWSER", server.URL+prefix)
	select {
	case <-done:
	case <-time.After(22 * time.Minute):
		t.Fatal("browser timeout")
	}
}
