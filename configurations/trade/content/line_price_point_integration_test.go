//go:build integration

package content_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/price_setting"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

type linePriceAddOn struct {
	configuration.Configuration
	wrap func(pricing.LinePricer) pricing.LinePricer
}

func (linePriceAddOn) Name() string                      { return "test_line_price" }
func (linePriceAddOn) Base() configuration.Configuration { return content.Trade() }
func (linePriceAddOn) BaseVersion() string               { return content.Version }

func (a linePriceAddOn) Register(reg *registry.Registry) {
	registry.ReplacePoint(reg, content.LinePrices, a.wrap)
}

type orderLinePricerFunc func(context.Context, pricing.Query) (map[id.ID]pricing.LinePrice, error)

func (fn orderLinePricerFunc) LinePrices(ctx context.Context, q pricing.Query) (map[id.ID]pricing.LinePrice, error) {
	return fn(ctx, q)
}

func TestLinePricePointReplacedByAddOn(t *testing.T) {
	path := documentPath(customer_order.Definition)
	seedPrice := func(t *testing.T, f *stockFixture, router *gin.Engine, number, date, price string, retail id.ID) {
		t.Helper()
		body := f.priceSettingBody(retail)
		body["number"], body["date"], body["postImmediately"] = number, date, true
		body["prices"] = []map[string]any{{"itemId": f.oil, "price": price}}
		callDocument(t, router, f.ctx, http.MethodPost, documentPath(price_setting.Definition), body, http.StatusCreated)
	}
	seedPrices := func(t *testing.T, f *stockFixture, router *gin.Engine) {
		t.Helper()
		retail := f.createPriceType(t, router, "Розничная", f.currency, true)
		seedPrice(t, f, router, "Prices A", "2026-11-25T09:00:00Z", "120", retail)
		seedPrice(t, f, router, "Prices B", "2026-11-25T10:30:00Z", "150", retail)
	}
	orderBody := func(f *stockFixture, number string) map[string]any {
		body := f.documentBody(customer_order.Definition, number)
		body["goods"] = []map[string]any{
			{"itemId": f.oil, "quantity": 2},
			{"itemId": f.pads, "quantity": 1.5},
			{"itemId": f.oil, "quantity": 1, "price": "777", "amount": "776"},
		}
		return body
	}
	type priceAndAmount struct{ price, amount string }
	checkPrices := func(t *testing.T, response map[string]any, want ...priceAndAmount) []any {
		t.Helper()
		goods := response["goods"].([]any)
		require.Len(t, goods, len(want))
		for i, line := range goods {
			got := line.(map[string]any)
			require.Equal(t, want[i].price, got["price"], "line %d price", i+1)
			require.Equal(t, want[i].amount, got["amount"], "line %d amount", i+1)
		}
		return goods
	}
	manual := priceAndAmount{"777", "776"}
	saveModes := []struct {
		name string
		post bool
	}{{"draft", false}, {"posted immediately", true}}

	t.Run("with add-on", func(t *testing.T) {
		var f *stockFixture
		foreign := id.New()
		invalidReply := false
		addOn := linePriceAddOn{Configuration: configuration.None(), wrap: func(next pricing.LinePricer) pricing.LinePricer {
			return orderLinePricerFunc(func(ctx context.Context, q pricing.Query) (map[id.ID]pricing.LinePrice, error) {
				if invalidReply {
					return map[id.ID]pricing.LinePrice{foreign: {Price: 6512322}}, nil
				}
				prices, err := next.LinePrices(ctx, q)
				if err != nil {
					return nil, err
				}
				result := make(map[id.ID]pricing.LinePrice, len(q.Lines))
				for _, line := range q.Lines {
					if !line.Price.IsZero() {
						continue
					}
					if line.ItemID == f.pads {
						result[line.LineID] = pricing.LinePrice{Price: 101}
					} else if basePrice, found := prices[line.LineID]; found {
						result[line.LineID] = pricing.LinePrice{Price: basePrice.Price * 2}
					}
				}
				return result, nil
			})
		}}
		f = newStockFixtureFor(t, addOn)
		router := f.priceTypeRouter(t)
		seedPrices(t, f, router)
		wantCreated := []priceAndAmount{{"240", "480"}, {"101", "152"}, manual}
		for _, mode := range saveModes {
			t.Run(mode.name, func(t *testing.T) {
				body := orderBody(f, mode.name)
				body["postImmediately"] = mode.post
				created := callDocument(t, router, f.ctx, http.MethodPost, path, body, http.StatusCreated)
				require.Equal(t, mode.post, created["posted"])
				createdLines := checkPrices(t, created, wantCreated...)
				docPath := path + "/" + created["id"].(string)

				lines := make([]map[string]any, 0, len(createdLines)+2)
				for _, line := range createdLines {
					out := line.(map[string]any)
					lines = append(lines, map[string]any{
						"lineId": out["lineId"], "itemId": out["itemId"], "quantity": out["quantity"],
						"price": out["price"], "amount": out["amount"],
					})
				}
				lines = append(lines,
					map[string]any{"itemId": f.oil, "quantity": 3},
					map[string]any{"itemId": f.pads, "quantity": 2},
				)
				body["goods"], body["date"] = lines, "2026-11-25T11:00:00Z"
				body["version"], body["organizationId"] = created["version"], f.organization
				body["priceTypeId"] = created["priceTypeId"]
				delete(body, "postImmediately")
				updatePath := docPath
				if mode.post {
					updatePath += "/repost"
				}
				updated := callDocument(t, router, f.ctx, http.MethodPut, updatePath, body, http.StatusOK)
				require.Equal(t, mode.post, updated["posted"])
				updatedLines := checkPrices(t, updated, wantCreated[0], wantCreated[1], manual,
					priceAndAmount{"300", "900"}, priceAndAmount{"101", "202"})
				for i, line := range createdLines {
					require.Equal(t, line.(map[string]any)["lineId"], updatedLines[i].(map[string]any)["lineId"])
				}
				stored := callDocument(t, router, f.ctx, http.MethodGet, docPath, nil, http.StatusOK)
				require.Equal(t, updatedLines, stored["goods"])
				require.Equal(t, mode.post, stored["posted"])
			})
		}

		t.Run("invalid reply rolls back", func(t *testing.T) {
			invalidReply = true
			const number = "Rejected pricing"
			body := orderBody(f, number)
			body["postImmediately"] = true
			out := callDocument(t, router, f.ctx, http.MethodPost, path, body, http.StatusInternalServerError)
			generic := apperror.NewInternal(nil)
			require.Equal(t, map[string]any{"code": generic.Code, "message": generic.Message, "details": map[string]any{}}, out)
			var exists bool
			require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT EXISTS (SELECT 1 FROM doc_customer_orders WHERE number = $1)", number).Scan(&exists))
			require.False(t, exists)
		})
	})

	t.Run("base alone", func(t *testing.T) {
		f := newStockFixture(t)
		router := f.priceTypeRouter(t)
		seedPrices(t, f, router)
		for _, mode := range saveModes {
			t.Run(mode.name, func(t *testing.T) {
				body := orderBody(f, mode.name)
				body["postImmediately"] = mode.post
				out := callDocument(t, router, f.ctx, http.MethodPost, path, body, http.StatusCreated)
				require.Equal(t, mode.post, out["posted"])
				checkPrices(t, out, priceAndAmount{"120", "240"}, priceAndAmount{"0", "0"}, manual)
			})
		}
	})
}
