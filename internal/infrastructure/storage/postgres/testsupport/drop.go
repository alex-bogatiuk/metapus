//go:build integration

package testsupport

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// DropUnlessFailed removes a fixture database once its test passes. A failed
// test keeps its database for inspection until the disposable cluster is
// recreated, so only failures accumulate in the cluster.
func DropUnlessFailed(t testing.TB, adminDSN, name string) {
	t.Helper()
	t.Cleanup(func() {
		if t.Failed() {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		conn, err := pgx.Connect(ctx, adminDSN)
		if err != nil {
			t.Errorf("drop fixture database %s: %v", name, err)
			return
		}
		defer func() { _ = conn.Close(context.Background()) }()
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)"); err != nil {
			t.Errorf("drop fixture database %s: %v", name, err)
		}
	})
}
