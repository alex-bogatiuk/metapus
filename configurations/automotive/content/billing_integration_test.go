//go:build integration

package content_test

import (
	"encoding/base64"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/text/encoding/charmap"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

func TestInvoiceShopAndService(t *testing.T) {
	db := sdktest.NewTenant(t, content.Automotive())
	customer, currency, _, _ := seedCustomerOrderRefs(t, db)
	ctx := db.AdminContext()
	bank := id.New()
	_, err := db.Pool.Exec(ctx, "UPDATE cat_organizations SET inn='7708806062'")
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, "UPDATE cat_counterparties SET inn='7710140679' WHERE id=$1", customer)
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, "INSERT INTO cat_bank_accounts(id,owner_id,currency_id,code,name,account_number) SELECT $1,id,$2,'A','Банк','40702810000000000001' FROM cat_organizations WHERE is_default", bank, currency)
	require.NoError(t, err)
	call := serveTradeDocuments(t, db)
	for i, opt := range []bool{false, true} {
		if opt {
			for _, key := range []string{"work_orders", "auto_service"} {
				code, out := call("PUT", "/options/"+key, `{"enabled":true}`)
				require.Equal(t, 200, code, out)
			}
		}
		code, doc := call("POST", "/document/payment-invoice", fmt.Sprintf(`{"date":"2026-11-25T10:00:00Z","bankAccountId":%q,"currencyId":%q,"counterpartyId":%q,"purpose":"Запчасти","amount":"120","postImmediately":true}`, bank, currency, customer))
		require.Equal(t, 201, code, doc)
		statement := invoiceStatement(t, i+1, doc)
		for range 2 {
			code, out := call("POST", "/processings/invoice_payments/commands/settle/run", fmt.Sprintf(`{"invoiceId":%q,"invoiceVersion":%v,"statement":%q,"row":1}`, doc["id"], doc["version"], statement))
			require.Equal(t, 200, code, out)
		}
		var total int
		require.NoError(t, db.Pool.QueryRow(ctx, "SELECT sum(amount) FROM reg_funds_balances WHERE account_id=$1", bank).Scan(&total))
		require.Equal(t, 120*(i+1), total)
	}
}

func invoiceStatement(t *testing.T, n int, doc fields) string {
	t.Helper()
	data, err := charmap.Windows1251.NewEncoder().String(fmt.Sprintf(`1CClientBankExchange
ВерсияФормата=1.03
Кодировка=Windows
СекцияДокумент=Платежное поручение
Номер=%d
Дата=02.12.2026
ДатаПоступило=03.12.2026
ПлательщикСчет=40702810000000000002
ПлательщикИНН=7710140679
ПолучательИНН=7708806062
ПолучательСчет=40702810000000000001
Сумма=1.20
НазначениеПлатежа=INV:%s
КонецДокумента
КонецФайла`, n, doc["number"]))
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString([]byte(data))
}

func TestInvoiceWorkshop(t *testing.T) {
	w := openWorkshop(t)
	bank := id.New()
	w.exec("UPDATE cat_organizations SET inn='7708806062' WHERE id=$1", w.organization)
	w.exec("UPDATE cat_counterparties SET inn='7710140679' WHERE id=$1", w.customer)
	w.exec("INSERT INTO cat_bank_accounts(id,owner_id,currency_id,code,name,account_number) VALUES ($1,$2,$3,'A','Банк','40702810000000000001')", bank, w.organization, w.currency)
	o := w.call(201, "POST", workOrders, fields{
		"number": "ЗН-СО-1", "date": "2026-12-01T10:00:00Z", "customerId": w.customer, "organizationId": w.organization, "currencyId": w.currency, "stateId": stateWorking,
		"vehicleId": w.car, "advisorId": w.advisor, "mileage": 2000, "works": []fields{{"itemId": w.service, "quantity": 1, "price": "120"}}, "postImmediately": true,
	})
	order := workOrders + "/" + o["id"].(string)
	w.finish(order)
	w.move(order, stateClosed)
	const invoices = "/document/payment-invoice"
	draft := w.call(200, "GET", invoices+"/based-on/work_order/"+o["id"].(string), nil)
	require.Equal(t, "120", draft["amount"])
	body := fields{"date": "2026-12-01T14:00:00Z", "postImmediately": true, "bankAccountId": bank}
	for _, k := range []string{"counterpartyId", "organizationId", "contractId", "basis", "currencyId", "purpose", "amount"} {
		body[k] = draft[k]
	}
	doc := w.call(201, "POST", invoices, body)
	p := fields{"invoiceId": doc["id"], "invoiceVersion": doc["version"], "statement": invoiceStatement(t, 1, doc), "row": 1}
	accountant := w.as(registry.RoleAccountant, nil)
	const settle = "/processings/invoice_payments/commands/settle/run"
	for range 2 {
		send(t, accountant, 200, "POST", settle, p)
	}
	// Race duplicate submissions against the option switch. Historical
	// settlement evidence must stay readable, including with both options off.
	raw, err := json.Marshal(p)
	require.NoError(t, err)
	start := make(chan struct{})
	done := make(chan int, 4)
	for range cap(done) {
		go func() {
			<-start
			status, _ := accountant("POST", settle, string(raw))
			done <- status
		}()
	}
	close(start)
	w.option("auto_service", false)
	for range cap(done) {
		require.Equal(t, 200, <-done)
	}
	send(t, accountant, 200, "POST", settle, p)
	w.option("work_orders", false)
	state := w.preview("invoice_payments", "state", fields{"invoiceId": doc["id"]})
	require.Equal(t, "paid", state["state"])
	w.option("work_orders", true)
	w.option("auto_service", true)
	send(t, accountant, 200, "POST", settle, p)
	for query, want := range map[string]int{
		"SELECT count(*) FROM doc_bank_receipts":                                1,
		"SELECT coalesce(sum(amount),0) FROM reg_customer_settlements_balances": 0,
		"SELECT sum(amount) FROM reg_funds_balances":                            120,
		"SELECT sum(revenue+vat_amount) FROM reg_sales_movements":               120,
		"SELECT count(*) FROM doc_work_orders__automotive":                      1,
	} {
		var got int
		require.NoError(t, w.db.Pool.QueryRow(w.db.AdminContext(), query).Scan(&got))
		require.Equal(t, want, got, query)
	}
}
