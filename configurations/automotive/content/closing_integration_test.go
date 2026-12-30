//go:build integration

package content_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

// TestClosingShopWithoutService verifies R04 works cleanly in an automotive
// parts shop when auto_service and work_orders are OFF.
func TestClosingShopWithoutService(t *testing.T) {
	db := sdktest.NewTenant(t, content.Automotive())
	customer, currency, warehouse, itemID := seedCustomerOrderRefs(t, db)
	ctx := db.AdminContext()

	_, err := db.Pool.Exec(ctx, `UPDATE cat_currencies SET is_base = TRUE, iso_numeric_code = '643', name = 'Российский рубль' WHERE id = $1`, currency)
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, `UPDATE cat_organizations SET full_name = 'ООО «Автомагазин»', inn = '7708806062', kpp = '770801001', legal_address = 'г. Москва, ул. Складочная, д. 1', director = 'Иванов И.И.', accountant = 'Петрова А.С.', vat_payer = TRUE`)
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, `UPDATE cat_counterparties SET full_name = 'ООО «Автопарк»', inn = '7710140679', kpp = '771001001', legal_address = 'г. Москва, ул. Лесная, д. 5' WHERE id = $1`, customer)
	require.NoError(t, err)

	call := serveTradeDocuments(t, db)

	// Receive stock & post GoodsIssue without auto_service enabled.
	supplier := id.New()
	_, err = db.Pool.Exec(ctx, `INSERT INTO cat_counterparties(id, code, name, type, legal_form) VALUES ($1, 'SUP-1', 'Поставщик', 'supplier', 'company')`, supplier)
	require.NoError(t, err)
	code, out := call("POST", "/document/goods-receipt", fmt.Sprintf(
		`{"date":"2026-11-25T09:00:00Z","supplierId":%q,"warehouseId":%q,"currencyId":%q,"postImmediately":true,"goods":[{"itemId":%q,"quantity":10,"price":"100000","amount":"1000000"}]}`,
		supplier, warehouse, currency, itemID,
	))
	require.Equal(t, 201, code, out)

	code, gi := call("POST", "/document/goods-issue", fmt.Sprintf(
		`{"date":"2026-11-25T10:00:00Z","customerId":%q,"warehouseId":%q,"currencyId":%q,"vatMode":"included","postImmediately":true,"goods":[{"itemId":%q,"quantity":2,"price":"122000","amount":"244000"}]}`,
		customer, warehouse, currency, itemID,
	))
	require.Equal(t, 201, code, gi)

	// Issue UPD-1 via closing_documents
	code, issued := call("POST", "/processings/closing_documents/commands/issue/run", fmt.Sprintf(
		`{"basisType":"GoodsIssue","basisId":%q,"docFunction":"upd_1"}`, gi["id"],
	))
	require.Equal(t, 200, code, issued)
	invID := issued["result"].(fields)["data"].(fields)["id"].(string)

	// Partial SalesReturn -> issue UKD-1
	code, sr := call("POST", "/document/sales-returns", fmt.Sprintf(
		`{"date":"2026-11-26T10:00:00Z","goodsIssueId":%q,"postImmediately":true,"goods":[{"sourceLine":1,"itemId":%q,"quantity":1}]}`,
		gi["id"], itemID,
	))
	require.Equal(t, 201, code, sr)

	code, ukd := call("POST", "/processings/closing_documents/commands/issue/run", fmt.Sprintf(
		`{"basisType":"SalesReturn","basisId":%q,"docFunction":"ukd_1"}`, sr["id"],
	))
	require.Equal(t, 200, code, ukd)
	ukdID := ukd["result"].(fields)["data"].(fields)["id"].(string)

	var linkedPrimary string
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT tax_invoice_id::text FROM doc_tax_corrections WHERE id = $1`, ukdID).Scan(&linkedPrimary))
	require.Equal(t, invID, linkedPrimary)
}

// TestClosingAutomotiveWorkshop verifies R04 closing documents on an automotive
// service work order: no duplicates on re-closing, pack printing, and preservation
// across option toggling.
func TestClosingAutomotiveWorkshop(t *testing.T) {
	w := openWorkshop(t)
	w.exec(`UPDATE cat_currencies SET iso_numeric_code = '643', name = 'Российский рубль' WHERE id = $1`, w.currency)
	w.exec(`UPDATE cat_organizations SET full_name = 'ООО «Автосервис»', inn = '7708806062', kpp = '770801001', legal_address = 'г. Москва, Варшавское ш., д. 10', director = 'Иванов И.И.', accountant = 'Петрова А.С.', vat_payer = TRUE WHERE id = $1`, w.organization)
	w.exec(`UPDATE cat_counterparties SET full_name = 'ООО «Клиент СТО»', inn = '7710140679', kpp = '771001001', legal_address = 'г. Москва, ул. Профсоюзная, д. 2' WHERE id = $1`, w.customer)
	w.exec(`INSERT INTO cat_organizations__trade(id, default_closing_function, auto_issue_on_work_order_close)
		VALUES ($1, 'upd_1', TRUE)
		ON CONFLICT (id) DO UPDATE SET auto_issue_on_work_order_close = TRUE`, w.organization)

	o := w.call(201, "POST", workOrders, fields{
		"number": "ЗН-СТО-R04", "date": "2026-12-01T10:00:00Z", "customerId": w.customer,
		"organizationId": w.organization, "currencyId": w.currency, "stateId": stateWorking,
		"vehicleId": w.car, "advisorId": w.advisor, "mileage": 42000,
		"works":           []fields{{"itemId": w.service, "quantity": 1, "price": "366000"}},
		"postImmediately": true,
	})
	woID := o["id"].(string)
	orderURL := workOrders + "/" + woID
	w.finish(orderURL)
	w.move(orderURL, stateClosed)

	// Auto-issued exactly 1 TaxInvoice on closing
	var count int
	require.NoError(t, w.db.Pool.QueryRow(w.db.AdminContext(), `SELECT count(*) FROM doc_tax_invoices WHERE basis_id = $1`, woID).Scan(&count))
	require.Equal(t, 1, count)

	// Re-calling issue as accountant is idempotent (no duplicate)
	accountant := w.as(registry.RoleAccountant, nil)
	res := send(t, accountant, 200, "POST", "/processings/closing_documents/commands/issue/run", fields{"basisType": "WorkOrder", "basisId": woID})
	invID := res["result"].(fields)["data"].(fields)["id"].(string)
	require.Equal(t, true, res["result"].(fields)["data"].(fields)["alreadyExisted"])

	// Pack printing bundles UPD + WorkAct + WorkOrder
	pack := send(t, accountant, 200, "POST", "/processings/closing_documents/commands/print_revision/preview", fields{
		"docKind": "tax_invoice", "documentId": invID, "printVariant": "pack",
	})
	require.Contains(t, pack["page"].(string), "Универсальный передаточный документ")
	require.Contains(t, pack["page"].(string), "Заказ-наряд")

	// Disabling and re-enabling auto_service keeps the issued closing document intact
	w.option("auto_service", false)
	st := send(t, accountant, 200, "POST", "/processings/closing_documents/commands/state/preview", fields{"docKind": "tax_invoice", "documentId": invID})
	require.Equal(t, invID, st["data"].(fields)["existing"].(fields)["id"])
	w.option("auto_service", true)
}
