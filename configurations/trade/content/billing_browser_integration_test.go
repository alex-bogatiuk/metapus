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

	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

// TestInvoiceBrowser exposes only this test's local processing, on a random
// loopback port and unguessable prefix. No credentials leave the fixture.
func TestInvoiceBrowser(t *testing.T) {
	if os.Getenv("METAPUS_INVOICE_BROWSER") != "1" || os.Getenv("METAPUS_TEST_ADMIN_DSN") == "" {
		t.Skip("requires Playwright invoice test")
	}
	f := newBills(t)
	f.issue(t, "", "", "1200")
	manager := *appctx.GetUser(f.roleUser(t, registry.RoleManager))
	manager.SessionID = id.New().String()
	f.exec(t, `INSERT INTO auth_users(id,email,password_hash,is_admin,first_name,last_name) VALUES($1,'manager@example.test','fixture',false,'Имя','Фамилия')`, manager.UserID)
	f.exec(t, `INSERT INTO auth_user_roles(user_id,role_id) SELECT $1,id FROM auth_roles WHERE code=$2`, manager.UserID, registry.RoleManager)
	managerCtx := f.db.Context(manager)
	deps, _ := f.documentDeps(t)
	done := make(chan struct{}, 1)
	prefix := "/" + id.New().String()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, ok := strings.CutPrefix(r.URL.Path, prefix)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if path == "/done" && r.Method == "POST" {
			select {
			case done <- struct{}{}:
			default:
			}
			return
		}
		if path != "/processings/invoice_payments" && !strings.HasPrefix(path, "/processings/invoice_payments/") {
			http.NotFound(w, r)
			return
		}
		r.URL.Path = path
		rec := httptest.NewRecorder()
		principal := f.accountant
		if r.Header.Get("X-Fixture-Role") == "manager" {
			principal = managerCtx
		}
		f.router.ServeHTTP(rec, r.WithContext(principal))
		if path == _desk+"sbp/run" && rec.Code == 202 {
			f.gateway.mu.Lock()
			if f.gateway.inits > 0 {
				f.gateway.status = "CONFIRMED"
			}
			f.gateway.mu.Unlock()
			worked, err := sdktest.RunProcessing(f.db.Context(appctx.UserContext{}), f.reg, deps.PolicyEngine, "processing.invoice_payments.sbp")
			if err != nil || !worked {
				http.Error(w, "worker failure", 500)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
	}))
	defer srv.Close()
	purpose := "SBP:12345"
	if os.Getenv("METAPUS_INVOICE_MANUAL") == "1" {
		purpose = "INV:" + f.state(t)["number"].(string)
	}
	fmt.Println("INVOICE_BROWSER", srv.URL+prefix, f.uid, statementFile(t, "12", "12.00", purpose))
	select {
	case <-done:
	case <-time.After(5 * time.Minute):
		t.Fatal("browser timeout")
	}
	srv.Close()
	f.totals(t, 1, 1200, -1200, 0)
}
