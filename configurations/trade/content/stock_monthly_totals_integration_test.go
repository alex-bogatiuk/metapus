//go:build integration

package content_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

// Exercise the real document/registration path (COPY, reversal, and a change
// of period) with built checkpoints present between each operation.
func TestStockMonthlyTotalsFollowReposts(t *testing.T) {
	f := newStockFixture(t)
	f.engine = posting.NewLockingEngine(postgres.NewDocLocker())
	f.movements = installTradePosting(t, f.ctx, f.reg, f.engine)
	router := f.settlementRouter(t)
	body := f.documentBody(goods_receipt.Definition, "Monthly receipt")
	body["date"] = "2026-01-15T10:00:00Z"
	body["organizationId"] = f.organization
	body["postImmediately"] = true
	path := documentPath(goods_receipt.Definition)
	saved := callDocument(t, router, f.ctx, http.MethodPost, path, body, 201)
	path += "/" + saved["id"].(string)
	cutoff := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	rebuild := func() {
		t.Helper()
		for i := 0; i < 5; i++ {
			more, err := sdktest.AdvanceMonthlyTotals(f.ctx, stock.Register, cutoff)
			require.NoError(t, err)
			if !more {
				return
			}
		}
		t.Fatal("checkpoint rebuild did not finish")
	}
	at := func(at time.Time, want string) {
		t.Helper()
		rows, err := stock.Register.BalancesAt(f.ctx, at, accumulation.Filter{"warehouse_id": f.warehouse, "item_id": f.oil})
		require.NoError(t, err)
		if want == "0" {
			require.Empty(t, rows)
			return
		}
		require.Len(t, rows, 1)
		require.Equal(t, want+".0000", fmt.Sprint(rows[0].Quantity))
	}
	feb := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	mar := feb.AddDate(0, 1, 0)
	rebuild()
	at(feb, "1")
	delete(body, "postImmediately")
	body["date"] = "2026-02-15T10:00:00Z"
	body["version"] = saved["version"]
	body["goods"] = []map[string]any{{"itemId": f.oil, "quantity": 2, "price": "120", "amount": "240"}}
	callDocument(t, router, f.ctx, http.MethodPut, path+"/repost", body, 200)
	at(feb, "0")
	at(mar, "2")
	rebuild()
	at(feb, "0")
	at(mar, "2")
	callDocument(t, router, f.ctx, http.MethodPost, path+"/unpost", nil, 200)
	at(mar, "0")
	rebuild()
	at(mar, "0")
}
