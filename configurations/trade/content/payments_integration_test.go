//go:build integration

package content_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"maps"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/cash_desk"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bank_payment"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/cash_funds"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/logger"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

type moneyFixture struct {
	*stockFixture
	router     *gin.Engine
	cash, bank id.ID
}

func newMoney(t *testing.T) *moneyFixture {
	t.Helper()
	f := newStockFixture(t)
	m := &moneyFixture{stockFixture: f, router: f.settlementRouter(t)}
	// Reuse the catalog handlers bound to the platform's ownership graph.
	for _, route := range sdktest.NewRouter(f.reg).Routes() {
		path := strings.TrimPrefix(route.Path, "/api/v1")
		if strings.HasPrefix(path, "/catalog/cash-desks") || strings.HasPrefix(path, "/catalog/bank-accounts") || strings.HasPrefix(path, "/catalog/organizations") {
			m.router.Handle(route.Method, path, route.HandlerFunc)
		}
	}
	m.cash = m.account(t, false, f.organization, f.currency)
	m.bank = m.account(t, true, f.organization, f.currency)
	return m
}

func (m *moneyFixture) account(t *testing.T, bank bool, org, currency id.ID) id.ID {
	t.Helper()
	key := id.New()
	if bank {
		m.exec(t, "INSERT INTO cat_bank_accounts(id,owner_id,currency_id,code,name,account_number) VALUES ($1,$2,$3,$4,$4,$4)", key, org, currency, id.Compact(key))
	} else {
		m.exec(t, "INSERT INTO cat_cash_desks(id,owner_id,currency_id,code,name) VALUES ($1,$2,$3,$4,$4)", key, org, currency, id.Compact(key))
	}
	return key
}

func (m *moneyFixture) call(t *testing.T, method, path string, body map[string]any, status int) map[string]any {
	t.Helper()
	return callDocument(t, m.router, m.ctx, method, path, body, status)
}

func (m *moneyFixture) body(kind, op string, amount int) map[string]any {
	b := map[string]any{"number": id.Compact(id.New())[16:], "date": "2026-11-25T10:00:00Z", "operation": op, "currencyId": m.currency, "amount": strconv.Itoa(amount)}
	if op != "other" {
		b["counterpartyId"] = m.supplier
	}
	if strings.HasPrefix(kind, "bank") {
		b["bankAccountId"] = m.bank
	} else {
		b["cashDeskId"] = m.cash
	}
	return b
}

func (m *moneyFixture) save(t *testing.T, kind string, b map[string]any, post bool) string {
	t.Helper()
	path := "/document/" + kind
	payload := maps.Clone(b)
	payload["postImmediately"] = post
	out := m.call(t, "POST", path, payload, 201)
	require.Equal(t, post, out["posted"])
	b["version"] = out["version"]
	return path + "/" + out["id"].(string)
}

func (m *moneyFixture) postMoney(t *testing.T, kind, op string, amount int) string {
	t.Helper()
	return m.save(t, kind, m.body(kind, op, amount), true)
}

func (m *moneyFixture) funds(t *testing.T, bank bool, account, org, currency id.ID, want int) {
	t.Helper()
	table, col := "reg_cash_funds_balances", "cash_desk_id"
	if bank {
		table, col = "reg_bank_funds_balances", "bank_account_id"
	}
	var got int
	require.NoError(t, m.db.Pool.QueryRow(m.ctx, "SELECT COALESCE(sum(amount),0) FROM "+table+" WHERE "+col+"=$1 AND organization_id=$2 AND currency_id=$3", account, org, currency).Scan(&got))
	require.Equal(t, want, got)
}

func TestCustomerPaymentReducesTheDebt(t *testing.T) {
	m := newMoney(t)
	m.fundIssues(t)
	p := m.addCounterparty(t, "P")
	contract := m.addContract(t, p, "sale", nil)
	org := m.addOrganization(t, "B")
	usd := m.addCurrency(t)
	tests := []struct {
		name          string
		org, currency id.ID
		contract      *id.ID
	}{
		{"плательщик", m.organization, m.currency, &contract}, {"без договора", m.organization, m.currency, nil}, {"организация", org, m.currency, &contract}, {"валюта", m.organization, usd, &contract},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cash, bank := m.account(t, false, tt.org, tt.currency), m.account(t, true, tt.org, tt.currency)
			key := settlementKey(tt.org, p, id.Nil(), tt.currency)
			if tt.contract != nil {
				key["contract_id"] = contract
			}
			buyer := settlementKey(tt.org, m.supplier, id.Nil(), tt.currency)
			b := m.documentBody(goods_issue.Definition, tt.name)
			b["organizationId"], b["currencyId"], b["contractId"], b["payerId"] = tt.org, tt.currency, tt.contract, p
			b["goods"] = []map[string]any{{"itemId": m.oil, "quantity": 1, "amount": "1000"}}
			m.save(t, "goods-issue", b, true)
			require.EqualValues(t, 1000, m.buyerDebt(t, key))
			require.Zero(t, m.buyerDebt(t, buyer))
			for _, step := range []struct {
				kind, field  string
				account      id.ID
				amount, want int
			}{{"cash-receipt", "cashDeskId", cash, 400, 600}, {"bank-receipt", "bankAccountId", bank, 700, -100}} {
				body := m.body(step.kind, "customer_payment", step.amount)
				body[step.field], body["currencyId"], body["counterpartyId"], body["contractId"] = step.account, tt.currency, p, tt.contract
				m.save(t, step.kind, body, true)
				require.EqualValues(t, step.want, m.buyerDebt(t, key))
				require.Zero(t, m.buyerDebt(t, buyer))
				require.Zero(t, m.buyerDebt(t, settlementKey(tt.org, m.supplier, contract, tt.currency)))
				m.funds(t, step.account == bank, step.account, tt.org, tt.currency, step.amount)
				if i > 0 {
					require.EqualValues(t, -100, m.buyerDebt(t, settlementKey(m.organization, p, contract, m.currency)))
				}
			}
		})
	}
}

func TestPaymentsMoveRegistersByOperation(t *testing.T) {
	m := newMoney(t)
	key := settlementKey(m.organization, m.supplier, id.Nil(), m.currency)
	for _, channel := range []string{"cash", "bank"} {
		for _, amount := range []int{300, 500} {
			t.Run(fmt.Sprintf("%s/%d", channel, amount), func(t *testing.T) {
				account := m.cash
				if channel == "bank" {
					account = m.bank
				}
				steps := []struct {
					kind, op                     string
					give, funds, buyer, supplier int
				}{
					{"receipt", "other", 2000, 2000, 0, 0},
					{"payment", "other", 100, 1900, 0, 0},
					{"receipt", "customer_payment", 300, 2200, -300, 0},
					{"payment", "customer_refund", amount, 2200 - amount, amount - 300, 0},
					{"payment", "supplier_payment", 300, 1900 - amount, amount - 300, -300},
					{"receipt", "supplier_refund", amount, 1900, amount - 300, amount - 300},
				}
				paths := make([]string, 0, len(steps))
				for _, step := range steps {
					paths = append(paths, m.postMoney(t, channel+"-"+step.kind, step.op, step.give))
					m.funds(t, channel == "bank", account, m.organization, m.currency, step.funds)
					require.EqualValues(t, step.buyer, m.buyerDebt(t, key))
					require.EqualValues(t, step.supplier, m.supplierDebt(t, key))
				}
				for i := len(paths) - 1; i >= 0; i-- {
					m.call(t, "POST", paths[i]+"/unpost", nil, 200)
				}
			})
		}
	}
}

func TestPaymentsFollowRepostAndUnpost(t *testing.T) {
	m := newMoney(t)
	cash := m.account(t, false, m.organization, m.currency)
	p := m.addCounterparty(t, "P")
	a, b := m.addContract(t, m.supplier, "sale", nil), m.addContract(t, p, "sale", nil)
	old, next := settlementKey(m.organization, m.supplier, a, m.currency), settlementKey(m.organization, p, b, m.currency)
	body := m.body("cash-receipt", "customer_payment", 300)
	body["contractId"] = a
	path := m.save(t, "cash-receipt", body, true)
	require.EqualValues(t, -300, m.buyerDebt(t, old))
	m.funds(t, false, m.cash, m.organization, m.currency, 300)
	body["cashDeskId"], body["counterpartyId"], body["contractId"], body["amount"] = cash, p, b, "500"
	m.call(t, "PUT", path+"/repost", body, 200)
	require.Zero(t, m.buyerDebt(t, old))
	require.EqualValues(t, -500, m.buyerDebt(t, next))
	m.funds(t, false, m.cash, m.organization, m.currency, 0)
	m.funds(t, false, cash, m.organization, m.currency, 500)
	m.call(t, "POST", path+"/unpost", nil, 200)
	m.funds(t, false, cash, m.organization, m.currency, 0)
	require.Zero(t, m.buyerDebt(t, next))
}

// Snapshot all document fields (including posted and version), movements and balances.
func (m *moneyFixture) snapshot(t *testing.T) string {
	t.Helper()
	tables := []string{"doc_cash_receipts", "doc_cash_payments", "doc_bank_receipts", "doc_bank_payments"}
	for _, reg := range []string{"cash_funds", "bank_funds", "customer_settlements", "supplier_settlements"} {
		tables = append(tables, "reg_"+reg+"_movements", "reg_"+reg+"_balances")
	}
	queries := make([]string, 0, len(tables))
	for _, table := range tables {
		queries = append(queries, "SELECT '"+table+"' AS name, to_jsonb(r) AS row FROM "+table+" r")
	}
	var result string
	require.NoError(t, m.db.Pool.QueryRow(m.ctx, "SELECT coalesce(jsonb_agg(x ORDER BY name,row)::text,'') FROM ("+strings.Join(queries, " UNION ALL ")+") x").Scan(&result))
	return result
}

func (m *moneyFixture) reject(t *testing.T, method, path string, b map[string]any, status int, code string) {
	t.Helper()
	before := m.snapshot(t)
	out := m.call(t, method, path, b, status)
	if code != "" {
		require.Equal(t, code, out["code"], out)
	}
	require.Equal(t, before, m.snapshot(t))
}

func (m *moneyFixture) race(t *testing.T, path string, bodies [2]map[string]any, status int, code string) {
	t.Helper()
	var results [2]*httptest.ResponseRecorder
	var requests [2][]byte
	for i, b := range bodies {
		raw, err := json.Marshal(b)
		require.NoError(t, err)
		requests[i] = raw
	}
	start, done := make(chan struct{}), make(chan int, 2)
	for i := range requests {
		go func() {
			req := httptest.NewRequestWithContext(m.ctx, "POST", path, bytes.NewReader(requests[i]))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			<-start
			m.router.ServeHTTP(rec, req)
			results[i] = rec
			done <- i
		}()
	}
	close(start)
	<-done
	<-done
	require.ElementsMatch(t, []int{201, status}, []int{results[0].Code, results[1].Code}, results[0].Body.String(), results[1].Body.String())
	for _, r := range results {
		if r.Code == status {
			var out map[string]any
			require.NoError(t, json.Unmarshal(r.Body.Bytes(), &out))
			require.Equal(t, code, out["code"])
			if code == "CONFLICT" {
				require.Equal(t, "accountNumber", out["details"].(map[string]any)["field"])
			}
		}
	}
}

func TestMoneyCannotGoNegative(t *testing.T) {
	const code = "INSUFFICIENT_BALANCE"
	m := newMoney(t)
	for _, kind := range []string{"cash-payment", "bank-payment"} {
		b := m.body(kind, "supplier_payment", 100)
		b["postImmediately"] = true
		m.reject(t, "POST", "/document/"+kind, b, 422, code)
		path := m.save(t, kind, b, false)
		m.reject(t, "POST", path+"/post", nil, 422, code)
	}
	receipt := m.body("cash-receipt", "customer_payment", 100)
	path := m.save(t, "cash-receipt", receipt, true)
	pair := [2]map[string]any{}
	for i := range pair {
		pair[i] = m.body("cash-payment", "supplier_payment", 100)
		pair[i]["postImmediately"] = true
	}
	m.race(t, "/document/cash-payment", pair, 422, code)
	var created, posted int
	require.NoError(t, m.db.Pool.QueryRow(m.ctx, "SELECT count(*), count(*) FILTER (WHERE posted) FROM doc_cash_payments WHERE number IN ($1,$2)", pair[0]["number"], pair[1]["number"]).Scan(&created, &posted))
	require.Equal(t, 1, created)
	require.Equal(t, 1, posted)
	key := settlementKey(m.organization, m.supplier, id.Nil(), m.currency)
	require.EqualValues(t, -100, m.supplierDebt(t, key))
	require.EqualValues(t, -100, m.buyerDebt(t, key))
	m.funds(t, false, m.cash, m.organization, m.currency, 0)
	m.reject(t, "POST", path+"/unpost", nil, 422, code)
	receipt["amount"] = "99"
	m.reject(t, "PUT", path+"/repost", receipt, 422, code)
	receipt["amount"], receipt["cashDeskId"] = "100", m.account(t, false, m.organization, m.currency)
	m.reject(t, "PUT", path+"/repost", receipt, 422, code)
	future := m.body("cash-receipt", "other", 250)
	future["date"] = "2026-11-26T10:00:00Z"
	m.save(t, "cash-receipt", future, true)
	m.postMoney(t, "cash-payment", "other", 250)
	rows, err := cash_funds.Register.BalancesAt(m.ctx, time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC), nil)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.EqualValues(t, -250, rows[0].Amount)
	m.funds(t, false, m.cash, m.organization, m.currency, 0)
}

func TestPaymentsTakeTheOrganizationFromTheAccount(t *testing.T) {
	m := newMoney(t)
	other, usd := m.addOrganization(t, "B"), m.addCurrency(t)
	m.postMoney(t, "bank-receipt", "other", 10000)
	for _, kind := range []string{"cash-receipt", "bank-payment"} {
		t.Run(kind, func(t *testing.T) {
			tests := []struct {
				name string
				give map[string]any
				want int
			}{
				{"omitted", nil, 200}, {"null", map[string]any{"organizationId": nil}, 200}, {"zero", map[string]any{"organizationId": id.Nil()}, 200}, {"explicit", map[string]any{"organizationId": m.organization}, 200}, {"wrong organization", map[string]any{"organizationId": other}, 422}, {"wrong currency", map[string]any{"currencyId": usd}, 422}, {"null currency", map[string]any{"currencyId": nil}, 400}, {"omitted currency", nil, 400},
			}
			for _, route := range []string{"create", "post", "update", "repost"} {
				for _, tt := range tests {
					t.Run(route+"/"+tt.name, func(t *testing.T) {
						b := m.body(kind, "other", 1)
						method, path := "POST", "/document/"+kind
						want := tt.want
						if route == "update" || route == "repost" {
							method = "PUT"
							path = m.save(t, kind, b, route == "repost")
							if route == "repost" {
								path += "/repost"
							}
						} else {
							b["postImmediately"] = route == "post"
							if want == 200 {
								want = 201
							}
						}
						maps.Copy(b, tt.give)
						if tt.name == "omitted currency" {
							delete(b, "currencyId")
						}
						out := m.call(t, method, path, b, want)
						if want == 422 {
							require.Equal(t, payments.CodeInvalidAccount, out["code"])
						}
						if want < 300 {
							expectOrganization(t, out, m.organization)
							def := cash_receipt.Definition
							if kind == "bank-payment" {
								def = bank_payment.Definition
							}
							require.Equal(t, m.organization, m.storedOrganization(t, def, out["id"].(string)))
						}
					})
				}
			}
		})
	}
	b := m.body("cash-receipt", "other", 1)
	path := m.save(t, "cash-receipt", b, false)
	b["cashDeskId"], b["organizationId"] = m.account(t, false, other, m.currency), m.organization
	m.reject(t, "PUT", path, b, 422, payments.CodeInvalidAccount)
	delete(b, "organizationId")
	expectOrganization(t, m.call(t, "PUT", path, b, 200), other)
	checkPaymentService(t, m, cash_receipt.Definition, other, usd, func() *cash_receipt.CashReceipt {
		return &cash_receipt.CashReceipt{Document: entity.NewDocument(), CashDeskID: m.cash, CurrencyID: m.currency, Operation: "other", Amount: 1}
	}, func(d *cash_receipt.CashReceipt) (**id.ID, *id.ID) { return &d.OrganizationID, &d.CurrencyID })
	checkPaymentService(t, m, bank_payment.Definition, other, usd, func() *bank_payment.BankPayment {
		return &bank_payment.BankPayment{Document: entity.NewDocument(), BankAccountID: m.bank, CurrencyID: m.currency, Operation: "other", Amount: 1}
	}, func(d *bank_payment.BankPayment) (**id.ID, *id.ID) { return &d.OrganizationID, &d.CurrencyID })
}

func checkPaymentService[T entity.DefinitionProvider, PT registry.DocumentModel[T]](t *testing.T, m *moneyFixture, def entity.Definition, other, usd id.ID, makeDoc func() PT, refs func(PT) (**id.ID, *id.ID)) {
	deps, _ := m.documentDeps(t)
	var s *domain.BaseHeaderDocumentService[PT]
	for _, r := range m.reg.Documents() {
		if r.EntityDefinition().Key == def.Key {
			r.(interface {
				Configure(func(*domain.BaseHeaderDocumentService[PT])) *registry.AutoDocument[T, PT]
			}).Configure(func(svc *domain.BaseHeaderDocumentService[PT]) { s = svc })
			r.Build(deps)
		}
	}
	require.NotNil(t, s)
	for i, save := range []func(context.Context, PT) error{s.Create, s.PostAndSave, s.Update, s.UpdateAndRepost} {
		for _, tt := range []struct {
			org      *id.ID
			currency id.ID
			want     int
		}{{nil, m.currency, 0}, {new(id.Nil()), m.currency, 0}, {&m.organization, m.currency, 0}, {&other, m.currency, 422}, {nil, usd, 422}, {nil, id.Nil(), 400}} {
			d := makeDoc()
			d.SetNumber(id.Compact(id.New())[16:])
			if i == 2 {
				require.NoError(t, s.Create(m.ctx, d))
			} else if i == 3 {
				require.NoError(t, s.PostAndSave(m.ctx, d))
			}
			org, currency := refs(d)
			*org, *currency = tt.org, tt.currency
			err := save(m.ctx, d)
			if tt.want == 0 {
				require.NoError(t, err)
				require.Equal(t, m.organization, **org)
				require.Equal(t, m.organization, m.storedOrganization(t, def, d.GetID().String()))
			} else {
				require.Equal(t, tt.want, apperror.GetHTTPStatus(err))
				if tt.want == 422 {
					e, ok := apperror.AsAppError(err)
					require.True(t, ok)
					require.Equal(t, payments.CodeInvalidAccount, e.Code)
				}
			}
		}
	}
}

func TestPaymentPartiesAreCheckedAtPosting(t *testing.T) {
	m := newMoney(t)
	usd := m.addCurrency(t)
	other := m.addCounterparty(t, "P")
	m.postMoney(t, "cash-receipt", "other", 1000)
	m.postMoney(t, "bank-receipt", "other", 1000)
	for _, kind := range []string{"cash-receipt", "cash-payment", "bank-receipt", "bank-payment"} {
		t.Run(kind, func(t *testing.T) {
			op, wrong := "customer_payment", "supply"
			if strings.HasSuffix(kind, "payment") {
				op, wrong = "supplier_payment", "sale"
			}
			account, table := m.cash, "cat_cash_desks"
			if strings.HasPrefix(kind, "bank") {
				account, table = m.bank, "cat_bank_accounts"
			}
			path := "/document/" + kind
			for _, tt := range []struct {
				party    id.ID
				kind     string
				currency *id.ID
			}{
				{other, "other", nil},
				{m.supplier, wrong, nil},
				{m.supplier, "other", &usd},
			} {
				// An eligible contract at save time can change before Post.
				contract := m.addContract(t, m.supplier, "other", nil)
				b := m.body(kind, op, 1)
				b["contractId"] = contract
				draft := m.save(t, kind, b, false)
				m.exec(t, "UPDATE cat_contracts SET counterparty_id=$1, type=$2, currency_id=$3 WHERE id=$4", tt.party, tt.kind, tt.currency, contract)
				m.reject(t, "POST", draft+"/post", nil, 422, "TRADE_INVALID_CONTRACT")
				fresh := m.body(kind, op, 1)
				fresh["contractId"] = contract
				m.reject(t, "POST", path, fresh, 422, "TRADE_INVALID_CONTRACT")
			}
			contract := m.addContract(t, m.supplier, "other", nil)
			b := m.body(kind, op, 1)
			b["contractId"] = contract
			m.save(t, kind, b, true)
			for _, target := range []struct {
				table string
				key   id.ID
				code  string
			}{{table, account, payments.CodeInvalidAccount}, {"cat_organizations", m.organization, "TRADE_INVALID_ORGANIZATION"}, {"cat_contracts", contract, "TRADE_INVALID_CONTRACT"}} {
				b = m.body(kind, op, 1)
				b["contractId"] = contract
				draft := m.save(t, kind, b, false)
				mark := "UPDATE " + target.table + " SET deletion_mark=$1 WHERE id=$2"
				m.exec(t, mark, true, target.key)
				m.reject(t, "POST", draft+"/post", nil, 422, target.code)
				fresh := m.body(kind, op, 1)
				fresh["contractId"] = contract
				m.reject(t, "POST", path, fresh, 422, target.code)
				m.exec(t, mark, false, target.key)
			}
		})
	}
}

func TestInvalidPaymentsAreRejectedOnPosting(t *testing.T) {
	m := newMoney(t)
	usd := m.addCurrency(t)
	foreign := m.addContract(t, m.addCounterparty(t, "P"), "other", nil)
	m.postMoney(t, "cash-receipt", "other", 1000)
	m.postMoney(t, "bank-receipt", "other", 1000)
	for _, kind := range []string{"cash-receipt", "cash-payment", "bank-receipt", "bank-payment"} {
		t.Run(kind, func(t *testing.T) {
			op, wrong := "customer_payment", "supplier_payment"
			if strings.HasSuffix(kind, "payment") {
				op, wrong = wrong, op
			}
			account := "cashDeskId"
			bank := strings.HasPrefix(kind, "bank")
			if bank {
				account = "bankAccountId"
			}
			other := m.account(t, bank, m.organization, usd)
			original := m.body(kind, op, 1)
			path := m.save(t, kind, original, true)
			refund := "customer_refund"
			if strings.HasSuffix(kind, "receipt") {
				refund = "supplier_refund"
			}
			for _, bad := range []map[string]any{
				{"amount": "0"}, {"amount": "-1"}, {account: id.Nil()}, {"operation": wrong},
				{"counterpartyId": nil}, {"counterpartyId": id.Nil()}, {"operation": refund, "counterpartyId": nil},
				{"contractId": id.Nil()}, {"operation": "other", "contractId": foreign},
				{"operation": "other", "contractId": foreign, account: other},
			} {
				for _, post := range []bool{false, true} {
					b := m.body(kind, op, 1)
					maps.Copy(b, bad)
					b["postImmediately"] = post
					m.reject(t, "POST", "/document/"+kind, b, 400, "")
				}
				b := maps.Clone(original)
				maps.Copy(b, bad)
				m.reject(t, "PUT", path+"/repost", b, 400, "")
			}
		})
	}
}

func TestSeedMakesACashDesk(t *testing.T) {
	f := newStockFixture(t)
	env := configuration.SeedEnv{Pool: &postgres.Pool{Pool: f.db.Pool}, Logger: logger.Default(), Currencies: map[string]id.ID{"RUB": f.currency}}
	for i := range 3 {
		env.Demo = i != 0
		require.NoError(t, content.Trade().Seed(f.ctx, env))
		var total, correct int
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT count(*),count(*) FILTER(WHERE owner_id=$1 AND currency_id=$2 AND code='К-001' AND name='Основная касса') FROM cat_cash_desks", f.organization, f.currency).Scan(&total, &correct))
		require.Equal(t, min(i, 1), total)
		require.Equal(t, total, correct)
	}
}

func (m *moneyFixture) importAccount(t *testing.T, path, code, currency, number, want string) {
	t.Helper()
	headers, row := []string{"code", "name", "ownerId", "currencyId"}, []string{code, "Из файла", "ORG-A", currency}
	if number != "" {
		headers = append(headers, "accountNumber", "bic")
		row = append(row, number, "abc")
	}
	book := excelize.NewFile()
	defer func() { require.NoError(t, book.Close()) }()
	require.NoError(t, book.SetSheetRow("Sheet1", "A1", &headers))
	require.NoError(t, book.SetSheetRow("Sheet1", "A2", &row))
	buf, err := book.WriteToBuffer()
	require.NoError(t, err)
	mapping := make(map[string]string, len(headers))
	for _, h := range headers {
		mapping[h] = h
	}
	out := m.call(t, "POST", path+"/import", map[string]any{"fileName": "money.xlsx", "content": base64.StdEncoding.EncodeToString(buf.Bytes()), "mapping": mapping, "matchByCode": true}, 200)
	require.Equal(t, false, out["applied"], out)
	require.Len(t, out["errors"], 1)
	failure := out["errors"].([]any)[0].(map[string]any)
	require.EqualValues(t, 2, failure["line"])
	require.Equal(t, want, failure["code"], failure)
	if want == "CONFLICT" {
		require.Equal(t, "accountNumber", failure["column"])
	}
}

func TestMoneyAccountIdentityIsFixed(t *testing.T) {
	m := newMoney(t)
	other, usd := m.addOrganization(t, "B"), m.addCurrency(t)
	for _, bank := range []bool{false, true} {
		path, kind, field, number := "/catalog/cash-desks", "cash-receipt", "cashDeskId", ""
		b := map[string]any{"ownerId": m.organization, "currencyId": m.currency, "name": "Старое", "code": "FIRST"}
		edits := map[string]any{"currencyId": usd, "ownerId": other}
		if bank {
			path, kind, field, number = "/catalog/bank-accounts", "bank-receipt", "bankAccountId", "40702810"
			b["accountNumber"], b["bic"] = number, "ABC"
			edits["accountNumber"], edits["bic"] = "123", "XYZ"
		}
		created := m.call(t, "POST", path, b, 201)
		b["version"] = created["version"]
		key := id.MustParse(created["id"].(string))
		item := path + "/" + key.String()
		doc := m.body(kind, "other", 300)
		doc[field] = key
		stored := m.save(t, kind, doc, true)
		for k, v := range edits {
			change := maps.Clone(b)
			change[k] = v
			out := m.call(t, "PUT", item, change, 422)
			require.Equal(t, payments.CodeAccountLocked, out["code"])
			require.Equal(t, created, m.call(t, "GET", item, nil, 200))
		}
		m.importAccount(t, path, "FIRST", "USD", number, payments.CodeAccountLocked)
		require.Equal(t, created, m.call(t, "GET", item, nil, 200))
		m.funds(t, bank, key, m.organization, m.currency, 300)
		b["name"] = "Новое"
		if bank {
			b["bankName"] = "Банк"
		}
		updated := m.call(t, "PUT", item, b, 200)
		require.Equal(t, "Новое", updated["name"])
		if bank {
			require.Equal(t, "Банк", updated["bankName"])
		}
		m.call(t, "PUT", stored+"/repost", doc, 200)
		m.funds(t, bank, key, m.organization, m.currency, 300)
	}
}

func TestMoneyAccountsBelongToAnOrganization(t *testing.T) {
	m := newMoney(t)
	other := m.addOrganization(t, "B")
	const path = "/catalog/bank-accounts"
	conflict := func(out map[string]any, field string) {
		t.Helper()
		require.Equal(t, "CONFLICT", out["code"])
		require.Equal(t, field, out["details"].(map[string]any)["field"])
	}
	for _, route := range []string{"/catalog/cash-desks", path} {
		b := map[string]any{"currencyId": m.currency, "code": "SAME", "name": "Карта"}
		if route == path {
			b["accountNumber"], b["bic"] = " 4070 2810 ", " abc "
		}
		out := m.call(t, "POST", route, b, 400)
		require.Equal(t, "ownerId", out["details"].(map[string]any)["field"])
		b["ownerId"] = other
		m.call(t, "POST", route, b, 201)
		b["ownerId"] = m.organization
		created := m.call(t, "POST", route, b, 201)
		if route == path {
			require.Equal(t, "40702810", created["accountNumber"])
			require.Equal(t, "ABC", created["bic"])
			b["accountNumber"] = "123"
		}
		conflict(m.call(t, "POST", route, b, 409), "code")
		if route != path {
			continue
		}
		b["code"], b["accountNumber"] = "DUP", "40-70"
		out = m.call(t, "POST", route, b, 400)
		require.Equal(t, "accountNumber", out["details"].(map[string]any)["field"])
		b["accountNumber"] = "40702810"
		t.Run("invalid_bic", func(t *testing.T) {
			for _, bic := range []string{"AB-1", "123456789012"} {
				bad := maps.Clone(b)
				bad["bic"] = bic
				out := m.call(t, "POST", route, bad, 400)
				require.Equal(t, "bic", out["details"].(map[string]any)["field"])
			}
		})
		conflict(m.call(t, "POST", route, b, 409), "accountNumber")
		m.importAccount(t, path, "DUP", "RUB", "40702810", "CONFLICT")
		mark := path + "/" + created["id"].(string) + "/deletion-mark"
		m.call(t, "POST", mark, map[string]any{"marked": true}, 200)
		m.call(t, "POST", path, b, 201)
		conflict(m.call(t, "POST", mark, map[string]any{"marked": false}, 409), "accountNumber")
		b["code"], b["bic"] = "NOBIC", "  "
		m.call(t, "POST", path, b, 201)
		b["code"] = "NO2"
		delete(b, "bic")
		conflict(m.call(t, "POST", path, b, 409), "accountNumber")
		b["accountNumber"] = "777"
		second := maps.Clone(b)
		second["code"] = "SECOND"
		m.race(t, path, [2]map[string]any{b, second}, 409, "CONFLICT")
	}
	m.call(t, "POST", "/catalog/organizations/"+other.String()+"/deletion-mark", map[string]any{"marked": true}, 200)
	for _, table := range []string{"cat_bank_accounts", "cat_cash_desks"} {
		var marked bool
		require.NoError(t, m.db.Pool.QueryRow(m.ctx, "SELECT deletion_mark FROM "+table+" WHERE owner_id=$1", other).Scan(&marked))
		require.True(t, marked)
	}
}

func (m *moneyFixture) user() context.Context {
	permissions := []string{"catalog:cash_desk:read", "catalog:bank_account:read", "catalog:currency:read", "catalog:organization:read", "catalog:contract:read", "catalog:counterparty:read"}
	permissions = append(permissions, registerReadPermissions(m.reg)...)
	for _, def := range []entity.Definition{cash_receipt.Definition, bank_payment.Definition} {
		for _, action := range []string{"read", "create", "update"} {
			permissions = append(permissions, def.Permission()+":"+action)
		}
	}
	return m.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: permissions})
}

func TestPaymentsAreScopedByOrganization(t *testing.T) {
	m := newMoney(t)
	org := m.addOrganization(t, "B")
	cash, bank := m.account(t, false, org, m.currency), m.account(t, true, org, m.currency)
	ctx := withSecurityProfile(m.user(), map[string][]string{"organization": {org.String()}}, nil)
	body := m.body("cash-receipt", "other", 1)
	path := m.save(t, "cash-receipt", body, false)
	callDocument(t, m.router, ctx, "GET", path, nil, 403)
	callDocument(t, m.router, ctx, "PUT", path, body, 403)
	body = m.body("cash-receipt", "other", 1)
	callDocument(t, m.router, ctx, "POST", "/document/cash-receipt", body, 403)
	body["cashDeskId"] = cash
	b := callDocument(t, m.router, ctx, "POST", "/document/cash-receipt", body, 201)
	expectOrganization(t, b, org)
	m.save(t, "bank-payment", m.body("bank-payment", "other", 1), false)
	pay := m.body("bank-payment", "other", 1)
	pay["bankAccountId"] = bank
	payment := m.call(t, "POST", "/document/bank-payment", pay, 201)
	for route, want := range map[string]any{"/catalog/cash-desks": cash.String(), "/catalog/bank-accounts": bank.String(), "/document/cash-receipt": b["id"], "/document/bank-payment": payment["id"]} {
		list := callDocument(t, m.router, ctx, "GET", route, nil, 200)
		require.Len(t, list["items"], 1, route)
		require.Equal(t, want, list["items"].([]any)[0].(map[string]any)["id"])
	}
}

func TestPaymentMovementsFollowFieldPolicy(t *testing.T) {
	m := newMoney(t)
	m.postMoney(t, "bank-receipt", "other", 200)
	for _, tt := range []struct {
		kind, op, field string
		account         id.ID
	}{{"cash-receipt", "customer_payment", "cash_desk_id", m.cash}, {"bank-payment", "supplier_payment", "bank_account_id", m.bank}} {
		path := m.postMoney(t, tt.kind, tt.op, 100) + "/movements"
		for _, hidden := range []string{"amount", "counterparty_id", "description"} {
			ctx := withSecurityProfile(m.user(), nil, map[string]*security.FieldPolicy{strings.ReplaceAll(tt.kind, "-", "_") + ":read": {AllowedFields: []string{"*", "-" + hidden}}})
			out := callDocument(t, m.router, ctx, "GET", path, nil, 200)
			require.Len(t, out["movements"], 2)
			funds := 0
			for _, item := range out["movements"].([]any) {
				movement := item.(map[string]any)
				data := movement["data"].(map[string]any)
				require.NotContains(t, data, hidden)
				for _, column := range movement["columns"].([]any) {
					require.NotEqual(t, hidden, column.(map[string]any)["key"])
				}
				require.Equal(t, m.organization.String(), data["organization_id"].(map[string]any)["id"])
				require.Equal(t, m.currency.String(), data["currency_id"].(map[string]any)["id"])
				if v, ok := data[tt.field]; ok {
					funds++
					require.Equal(t, tt.account.String(), v.(map[string]any)["id"])
				} else if hidden != "counterparty_id" {
					require.Equal(t, m.supplier.String(), data["counterparty_id"].(map[string]any)["id"])
				}
				if hidden != "amount" {
					require.Equal(t, "100", data["amount"])
				}
			}
			require.Equal(t, 1, funds)
		}
	}
}

func TestMoneyAccountsDeletionPlan(t *testing.T) {
	m := newMoney(t)
	meta := v1.BuildReadRegistry(m.reg)
	ctx := readaccess.WithService(m.ctx, postgres.NewAuthorizedReadService(meta, nil))
	repo := postgres.NewMarkedObjectsRepo(meta, postgres.NewEventLogRepo())
	for _, state := range []string{"unused", "draft", "posted", "unposted", "balance_only"} {
		t.Run(state, func(t *testing.T) {
			key := m.account(t, false, m.organization, m.currency)
			if state != "unused" {
				b := m.body("cash-receipt", "other", 100)
				b["cashDeskId"] = key
				path := m.save(t, "cash-receipt", b, state != "draft")
				if state == "unposted" || state == "balance_only" {
					m.call(t, "POST", path+"/unpost", nil, 200)
					if state == "balance_only" {
						b["version"] = m.call(t, "GET", path, nil, 200)["version"]
						b["cashDeskId"] = m.cash
						m.call(t, "PUT", path, b, 200)
						var refs int
						require.NoError(t, m.db.Pool.QueryRow(ctx, `SELECT
							(SELECT count(*) FROM doc_cash_receipts WHERE cash_desk_id=$1) +
							(SELECT count(*) FROM doc_cash_payments WHERE cash_desk_id=$1) +
							(SELECT count(*) FROM reg_cash_funds_movements WHERE cash_desk_id=$1)`, key).Scan(&refs))
						require.Zero(t, refs)
					}
					var amount int
					require.NoError(t, m.db.Pool.QueryRow(ctx, "SELECT amount FROM reg_cash_funds_balances WHERE cash_desk_id=$1", key).Scan(&amount))
					require.Zero(t, amount)
				}
			}
			m.call(t, "POST", "/catalog/cash-desks/"+key.String()+"/deletion-mark", map[string]any{"marked": true}, 200)
			refs := []domain.MarkedObjectRef{{EntityName: cash_desk.Definition.Name, EntityID: key}}
			plan, err := repo.PlanDeletion(ctx, refs)
			require.NoError(t, err)
			var item domain.MarkedObject
			for _, candidate := range plan.Items {
				if candidate.EntityID == key {
					item = candidate
					break
				}
			}
			require.Equal(t, key, item.EntityID)
			if state == "unused" {
				require.Equal(t, domain.DeletionReady, item.Status)
			} else {
				require.Equal(t, domain.DeletionBlocked, item.Status)
				require.NotEmpty(t, item.Reason)
				require.NotNil(t, item.BlockedBy)
				if state == "balance_only" {
					require.Equal(t, 1, item.RefCount)
					require.Equal(t, "reg_cash_funds_balances.cash_desk_id", item.BlockedBy.SourceField)
				}
			}
			result, err := repo.DeleteMarked(ctx, refs)
			require.NoError(t, err)
			require.Equal(t, state == "unused", result.Deleted == 1)
			var exists bool
			require.NoError(t, m.db.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM cat_cash_desks WHERE id=$1)", key).Scan(&exists))
			require.Equal(t, state != "unused", exists)
		})
	}
}
