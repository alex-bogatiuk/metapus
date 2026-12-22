//go:build integration

package content_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/catalogs/contract"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
)

// A contract's first and last days are calendar days: the day the user picked
// is the day stored, read, filtered and sorted by, in any time zone.
func TestContractDatesAreCalendarDays(t *testing.T) {
	f := newStockFixture(t)
	router, _ := f.contractPriceRouter(t)
	for _, zone := range []string{"America/New_York", "Europe/Moscow"} {
		t.Run(zone, func(t *testing.T) {
			_, err := f.db.Pool.Exec(f.ctx, `UPDATE sys_settings SET general = jsonb_build_object('timezone', $1::text)`, zone)
			require.NoError(t, err)
			_, err = f.db.Pool.Exec(f.ctx, `DELETE FROM cat_contracts__trade; DELETE FROM cat_contracts`)
			require.NoError(t, err)
			create := func(code string, dates map[string]any, status int) map[string]any {
				body := f.contractBody(code, contract.TypeSale)
				for field, day := range dates {
					body[field] = day
				}
				return callDocument(t, router, f.ctx, http.MethodPost, _contractsPath, body, status)
			}
			year := create("YEAR", map[string]any{"validFrom": "2026-01-01", "validTo": "2026-12-31"}, 201)
			next := create("NEXT", map[string]any{"validFrom": "2027-01-01", "validTo": "2027-12-31"}, 201)
			open := create("OPEN", nil, 201)

			var stored string
			require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT valid_to::text FROM cat_contracts WHERE id = $1`, year["id"]).Scan(&stored))
			require.Equal(t, "2026-12-31", stored)
			read := callDocument(t, router, f.ctx, http.MethodGet, _contractsPath+"/"+year["id"].(string), nil, 200)
			require.Equal(t, "2026-01-01", read["validFrom"])
			require.Equal(t, "2026-12-31", read["validTo"])
			require.Nil(t, open["validTo"])

			list := func(query string) []string {
				t.Helper()
				page := callDocument(t, router, f.ctx, http.MethodGet, _contractsPath+"?"+query, nil, 200)
				var codes []string
				for _, item := range page["items"].([]any) {
					codes = append(codes, item.(map[string]any)["code"].(string))
				}
				return codes
			}
			filter := func(operator string, value any) string {
				raw, err := json.Marshal([]map[string]any{{"field": "valid_to", "operator": operator, "value": value}})
				require.NoError(t, err)
				return "filter=" + url.QueryEscape(string(raw))
			}
			require.Equal(t, []string{"YEAR"}, list(filter("eq", "2026-12-31")))
			require.Equal(t, []string{"YEAR"}, list(filter("lte", "2026-12-31")))
			require.Empty(t, list(filter("lt", "2026-12-31")))
			require.Equal(t, []string{"NEXT"}, list(filter("gt", "2026-12-31")))
			require.Equal(t, []string{"OPEN"}, list(filter("null", nil)))

			// Pages sorted by the day follow one another.
			first := callDocument(t, router, f.ctx, http.MethodGet, _contractsPath+"?orderBy=-valid_to&limit=2", nil, 200)
			require.NotEmpty(t, first["nextCursor"])
			codes := list("orderBy=-valid_to&limit=2&after=" + url.QueryEscape(first["nextCursor"].(string)))
			require.Len(t, codes, 1)

			body := f.contractBody("NEXT", contract.TypeSale)
			body["version"], body["validFrom"], body["validTo"] = next["version"], "2027-01-01", nil
			updated := callDocument(t, router, f.ctx, http.MethodPut, _contractsPath+"/"+next["id"].(string), body, 200)
			require.Nil(t, updated["validTo"], "a day can be cleared")

			create("WRONG", map[string]any{"validFrom": "2026-12-31", "validTo": "2026-12-30"}, 400)
			create("MOMENT", map[string]any{"validTo": "2026-12-30T21:00:00Z"}, 400)
		})
	}
}
