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

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

// TestRetailBrowser serves only the disposable POS fixture, bound by httptest
// to loopback. The web test receives an unguessable prefix from this process.
func TestRetailBrowser(t *testing.T) {
	if os.Getenv("METAPUS_RETAIL_BROWSER") != "1" || os.Getenv("METAPUS_TEST_ADMIN_DSN") == "" {
		t.Skip("requires Playwright retail browser test")
	}
	f := newCloud(t)
	f.stockGoods(t)
	f.terminal.lose = true
	deps, _ := f.documentDeps(t)
	done := make(chan struct{}, 1)
	prefix := "/" + id.New().String()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, ok := strings.CutPrefix(r.URL.Path, prefix)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if path == "/done" && r.Method == http.MethodPost {
			select {
			case done <- struct{}{}:
			default:
			}
			return
		}
		ctx := f.cashier
		if strings.HasPrefix(path, "/manager/") {
			ctx = f.manager
			path = strings.TrimPrefix(path, "/manager")
		}
		if path != "/processings/retail_pos" && !strings.HasPrefix(path, "/processings/retail_pos/") {
			http.NotFound(w, r)
			return
		}
		r.URL.Path = path
		wrec := httptest.NewRecorder()
		f.router.ServeHTTP(wrec, r.WithContext(ctx))
		if path == "/processings/retail_pos/commands/dispatch/run" && wrec.Code == 202 {
			worked, err := sdktest.RunProcessing(f.db.Context(appctx.UserContext{}), f.reg, deps.PolicyEngine, "processing.retail_pos.dispatch")
			if err != nil || !worked {
				http.Error(w, "worker failure", 500)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(wrec.Code)
		_, _ = w.Write(wrec.Body.Bytes())
	}))
	defer srv.Close()
	fmt.Println("RETAIL_BROWSER", srv.URL+prefix, f.pads.String())
	select {
	case <-done:
	case <-time.After(4 * time.Minute):
		t.Fatal("browser timeout")
	}
	srv.Close()
	require.Equal(t, 1, f.terminal.documents)
	require.Equal(t, 1, f.terminal.debits)
	require.EqualValues(t, 5000, f.posFundsBalance(t))
}
