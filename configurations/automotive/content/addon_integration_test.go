//go:build integration

package content_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/migration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

// A tenant of the add-on holds the platform's, the base's and the add-on's
// migrations, each in a goose history of its own, and the base's tables.
func TestAnAutomotiveTenantHoldsItsBase(t *testing.T) {
	db := sdktest.NewTenant(t, content.Automotive())
	ctx := db.AdminContext()
	for _, history := range []string{migration.PlatformVersionTable, migration.ConfigurationVersionTable("trade"), migration.ConfigurationVersionTable(content.Name)} {
		var exists bool
		require.NoError(t, db.Pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, history).Scan(&exists))
		require.True(t, exists, history)
	}
	var tables bool
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT to_regclass('cat_items') IS NOT NULL AND to_regclass('doc_month_closings') IS NOT NULL`).Scan(&tables))
	require.True(t, tables, "the base's tables")

	t.Run("base refuses a foreign contract at posting", func(t *testing.T) {
		customer, currency, warehouse, item := seedCustomerOrderRefs(t, db)
		foreign, contract := id.New(), id.New()
		_, err := db.Pool.Exec(ctx, `INSERT INTO cat_counterparties (id, code, name) VALUES ($1, 'FOREIGN', 'Другой покупатель')`, foreign)
		require.NoError(t, err)
		_, err = db.Pool.Exec(ctx, `INSERT INTO cat_contracts (id, code, name, counterparty_id, type, currency_id)
			VALUES ($1, 'SALE', 'Договор продажи', $2, 'sale', $3)`, contract, customer, currency)
		require.NoError(t, err)

		call := serveTradeDocuments(t, db)
		const path = "/document/goods-issue"
		status, draft := call(http.MethodPost, path, fmt.Sprintf(`{
			"number":"РН-1","date":"2026-11-28T10:00:00Z","customerId":%q,"warehouseId":%q,"currencyId":%q,"contractId":%q,
			"goods":[{"itemId":%q,"quantity":1,"amount":"120"}]
		}`, customer, warehouse, currency, contract, item))
		require.Equal(t, 201, status, draft)
		require.Equal(t, false, draft["posted"])

		_, err = db.Pool.Exec(ctx, `UPDATE cat_contracts SET counterparty_id = $1 WHERE id = $2`, foreign, contract)
		require.NoError(t, err)
		docPath := path + "/" + draft["id"].(string)
		status, refused := call(http.MethodPost, docPath+"/post", "")
		require.Equal(t, 422, status, refused)
		require.Equal(t, settlement_parties.CodeInvalidContract, refused["code"])
		status, after := call(http.MethodGet, docPath, "")
		require.Equal(t, 200, status, after)
		require.Equal(t, false, after["posted"])
	})
}
