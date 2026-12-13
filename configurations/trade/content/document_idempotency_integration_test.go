//go:build integration

package content_test

import (
	"bytes"
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_receipt"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/middleware"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/numerator"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

const _receiptPath = "/document/cash-receipt"

type commandMoney struct {
	*moneyFixture
	beforeCreate func() error
}

func commandFixture(t *testing.T) *commandMoney {
	f := newStockFixture(t)
	m := &commandMoney{moneyFixture: &moneyFixture{stockFixture: f, router: gin.New()}}
	m.cash = m.account(t, false, f.organization, f.currency)
	m.exec(t, "INSERT INTO auth_users(id,email,password_hash) VALUES ($1,'command@test','fixture')", appctx.GetUser(f.ctx).UserID)
	deps, reads := f.documentDeps(t)
	deps.Numerator = numerator.New()
	deps.EventWriter = postgres.NewEventLogRepo()
	m.ctx = readaccess.WithService(m.ctx, reads)
	m.router.Use(middleware.ErrorHandler())
	for _, d := range f.reg.Documents() {
		if d.RoutePrefix() == "cash-receipt" {
			d.(interface {
				Configure(func(*domain.BaseHeaderDocumentService[*cash_receipt.CashReceipt])) *registry.AutoDocument[cash_receipt.CashReceipt, *cash_receipt.CashReceipt]
			}).Configure(func(s *domain.BaseHeaderDocumentService[*cash_receipt.CashReceipt]) {
				s.GetHooks().OnBeforeCreate(func(context.Context, *cash_receipt.CashReceipt) error {
					if m.beforeCreate != nil {
						return m.beforeCreate()
					}
					return nil
				})
			})
		}
		if d.RoutePrefix() == "cash-receipt" || d.RoutePrefix() == "cash-payment" {
			v1.RegisterDocumentRoutes(m.router.Group("/document/"+d.RoutePrefix()), d.Build(deps), d.Permission(), d.(v1.DocumentCapabilitiesProvider).DocumentCapabilities())
		}
	}
	return m
}

func (m *commandMoney) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, m.db.Pool.QueryRow(m.ctx, query, args...).Scan(&n))
	return n
}

func (m *commandMoney) request(method, path, key string, body map[string]any) func() *httptest.ResponseRecorder {
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			panic(err)
		}
	}
	return func() *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(m.ctx, method, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		m.router.ServeHTTP(w, req)
		return w
	}
}

func commandResult(t *testing.T, w *httptest.ResponseRecorder, status int, replay bool) map[string]any {
	t.Helper()
	require.Equal(t, status, w.Code, w.Body.String())
	if replay {
		require.Equal(t, "true", w.Header().Get("Idempotent-Replayed"))
	} else {
		require.Empty(t, w.Header().Get("Idempotent-Replayed"))
	}
	var out map[string]any
	if status == 204 {
		require.Empty(t, w.Body.Bytes())
	} else {
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	}
	return out
}

type receiptEffects struct{ docs, version, cash, settlements, events, series int }

func (m *commandMoney) effects(t *testing.T) receiptEffects {
	return receiptEffects{
		m.count(t, "SELECT count(*) FROM doc_cash_receipts"),
		m.count(t, "SELECT coalesce(max(version),0) FROM doc_cash_receipts"),
		m.count(t, "SELECT count(*) FROM reg_cash_funds_movements"),
		m.count(t, "SELECT count(*) FROM reg_customer_settlements_movements"),
		m.count(t, "SELECT count(*) FROM sys_event_log"),
		m.count(t, "SELECT coalesce(sum(current_val),0) FROM sys_sequences"),
	}
}

type receiptState struct {
	amount                       int
	posted, marked               bool
	cashBalance, customerBalance int
}

func (m *commandMoney) receiptState(t *testing.T) receiptState {
	t.Helper()
	var state receiptState
	require.NoError(t, m.db.Pool.QueryRow(m.ctx, `
		SELECT amount, posted, deletion_mark,
		       (SELECT coalesce(sum(amount), 0) FROM reg_cash_funds_balances
		        WHERE organization_id=$1 AND currency_id=$2 AND cash_desk_id=$3),
		       (SELECT coalesce(sum(amount), 0) FROM reg_customer_settlements_balances
		        WHERE organization_id=$1 AND currency_id=$2 AND counterparty_id=$4)
		FROM doc_cash_receipts`, m.organization, m.currency, m.cash, m.supplier).
		Scan(&state.amount, &state.posted, &state.marked, &state.cashBalance, &state.customerBalance))
	return state
}

func TestDocumentCommandsAreIdempotent(t *testing.T) {
	draft := receiptState{amount: 300}
	posted := receiptState{amount: 300, posted: true, cashBalance: 300, customerBalance: -300}
	marked := receiptState{amount: 300, marked: true}
	tests := []struct {
		name, method, suffix string
		posted               bool
		want                 int
		wantState            receiptState
	}{
		{"create", "POST", "", false, 201, draft},
		{"create_posted", "POST", "", true, 201, posted},
		{"update", "PUT", "", false, 200, receiptState{amount: 400}},
		{"repost", "PUT", "/repost", true, 200, receiptState{amount: 400, posted: true, cashBalance: 400, customerBalance: -400}},
		{"post", "POST", "/post", false, 200, posted},
		{"unpost", "POST", "/unpost", true, 200, draft},
		{"deletion_mark", "POST", "/deletion-mark", false, 200, marked},
		{"delete", "DELETE", "", false, 204, marked},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := commandFixture(t)
			b := m.body("cash-receipt", "customer_payment", 300)
			delete(b, "number")
			path := _receiptPath
			b["postImmediately"] = tt.posted
			if tt.want != 201 {
				doc := m.call(t, "POST", path, b, 201)
				if tt.posted {
					require.Equal(t, posted, m.receiptState(t))
				} else {
					require.Equal(t, draft, m.receiptState(t))
				}
				delete(b, "postImmediately")
				path += "/" + doc["id"].(string) + tt.suffix
				switch tt.method {
				case "PUT":
					b["version"], b["number"], b["amount"] = doc["version"], doc["number"], "400"
				default:
					b = nil
				}
				if tt.name == "deletion_mark" {
					b = map[string]any{"marked": true}
				}
			}
			run := m.request(tt.method, path, tt.name, b)
			before := m.effects(t)
			first := commandResult(t, run(), tt.want, false)
			after := m.effects(t)
			require.Equal(t, 1, after.docs)
			require.Greater(t, after.version, before.version)
			require.Greater(t, after.events, before.events)
			require.Positive(t, after.series)
			if tt.want == 201 {
				require.Equal(t, before.series+1, after.series)
				require.NotEmpty(t, first["id"])
				require.Equal(t, tt.posted, first["posted"])
				if !tt.posted {
					require.Equal(t, 1, m.count(t, "SELECT count(*) FROM sys_event_log WHERE event_type='document.create'"))
				}
			}
			if tt.name == "create_posted" {
				require.Equal(t, 1, after.cash)
				require.Equal(t, 1, after.settlements)
			}
			checkState := func() {
				t.Helper()
				require.Equal(t, tt.wantState, m.receiptState(t))
				if tt.name == "repost" {
					require.Equal(t, 1, m.count(t, "SELECT count(*) FROM reg_cash_funds_movements WHERE record_type='receipt' AND amount=400"))
					require.Equal(t, 1, m.count(t, "SELECT count(*) FROM reg_customer_settlements_movements WHERE record_type='expense' AND amount=400"))
				}
			}
			checkState()
			second := commandResult(t, run(), tt.want, true)
			if tt.want != 204 {
				require.Equal(t, first["id"], second["id"])
			}
			require.Equal(t, after, m.effects(t))
			checkState()
		})
	}
	t.Run("reused", func(t *testing.T) {
		m := commandFixture(t)
		b := m.body("cash-receipt", "other", 300)
		commandResult(t, m.request("POST", _receiptPath, "same", b)(), 201, false)
		before := m.effects(t)
		b["amount"] = "400"
		out := commandResult(t, m.request("POST", _receiptPath, "same", b)(), 409, false)
		require.Equal(t, "IDEMPOTENCY_KEY_REUSED", out["code"])
		require.Equal(t, before, m.effects(t))
		require.Equal(t, 300, m.count(t, "SELECT amount FROM doc_cash_receipts"))
	})
	t.Run("in_progress", func(t *testing.T) {
		m := commandFixture(t)
		entered, release := make(chan struct{}), make(chan struct{})
		m.beforeCreate = func() error { close(entered); <-release; return nil }
		run := m.request("POST", _receiptPath, "pending", m.body("cash-receipt", "other", 300))
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() { done <- run() }()
		select {
		case <-entered:
		case w := <-done:
			t.Fatal(w.Body.String())
		case <-time.After(10 * time.Second):
			close(release)
			t.Fatal("hook timeout")
		}
		w := run()
		close(release)
		commandResult(t, <-done, 201, false)
		out := commandResult(t, w, 409, false)
		require.Equal(t, "IDEMPOTENCY_IN_PROGRESS", out["code"])
		require.Positive(t, out["details"].(map[string]any)["retryAfterSeconds"])
	})
	t.Run("failure_is_not_stored", func(t *testing.T) {
		m := commandFixture(t)
		absent := func(key string) {
			require.Zero(t, m.count(t, "SELECT count(*) FROM sys_idempotency WHERE idempotency_key=$1", key))
		}
		path := m.save(t, "cash-payment", m.body("cash-payment", "other", 300), false)
		post := m.request("POST", path+"/post", "post", nil)
		require.Equal(t, "INSUFFICIENT_BALANCE", commandResult(t, post(), 422, false)["code"])
		absent("post")
		require.Zero(t, m.effects(t).cash)
		b := m.body("cash-receipt", "other", 500)
		receipt := m.save(t, "cash-receipt", b, false)
		m.call(t, "PUT", receipt, b, 200)
		require.Equal(t, "CONCURRENT_MODIFICATION", commandResult(t, m.request("PUT", receipt, "stale", b)(), 409, false)["code"])
		absent("stale")
		m.call(t, "POST", receipt+"/post", nil, 200)
		require.Equal(t, true, commandResult(t, post(), 200, false)["posted"])
		m.funds(t, false, m.cash, m.organization, m.currency, 200)
		m.beforeCreate = func() error {
			m.beforeCreate = nil
			return apperror.NewValidation("deadlock").WithCause(&pgconn.PgError{Code: "40P01"})
		}
		retry := m.request("POST", _receiptPath, "deadlock", m.body("cash-receipt", "other", 1))
		commandResult(t, retry(), 400, false)
		absent("deadlock")
		commandResult(t, retry(), 201, false)
	})
}
