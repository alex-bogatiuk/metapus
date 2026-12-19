//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"net"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
)

func TestConnectTenantBindsTheTenantDatabase(t *testing.T) {
	dsn, err := url.Parse(testsupport.ExchangeRateDSN(t))
	require.NoError(t, err)
	params := dsn.Query()
	params.Set("pool_max_conns", "7")
	params.Set("pool_min_conns", "1")
	params.Set("statement_timeout", "7s")
	params.Set("default_transaction_isolation", "serializable")
	dsn.RawQuery = params.Encode()

	parent, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	ctx, closeDB, err := postgres.ConnectTenant(parent, dsn.String(), 2)
	require.NoError(t, err)
	t.Cleanup(closeDB)
	deadline, ok := ctx.Deadline()
	require.True(t, ok)
	wantDeadline, _ := parent.Deadline()
	require.Equal(t, wantDeadline, deadline)
	require.NoError(t, ctx.Err())
	require.Nil(t, tenant.GetTenant(ctx))

	pool, err := tenantdb.GetPool(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 2, pool.Config().MaxConns)
	require.Zero(t, pool.Config().MinConns)
	txm := postgres.MustGetTxManager(ctx)
	bound, err := tenant.GetTxManager(ctx)
	require.NoError(t, err)
	require.Same(t, txm, bound)
	q := txm.GetQuerier(ctx)
	_, err = q.Exec(ctx, "CREATE TABLE connection_test (id int PRIMARY KEY, payload jsonb)")
	require.NoError(t, err)

	type payload struct {
		WaitSeconds int64    `json:"waitSeconds"`
		Items       []string `json:"items"`
	}
	value := payload{WaitSeconds: 2}
	require.NoError(t, txm.RunInTransaction(ctx, func(txCtx context.Context) error {
		_, err := txm.GetQuerier(txCtx).Exec(txCtx, "INSERT INTO connection_test VALUES (1, $1)", value)
		return err
	}))
	var decoded payload
	var raw string
	require.NoError(t, q.QueryRow(ctx, "SELECT payload, payload::text FROM connection_test WHERE id=1").Scan(&decoded, &raw))
	require.JSONEq(t, `{"waitSeconds":2,"items":[]}`, raw)
	require.Equal(t, payload{WaitSeconds: value.WaitSeconds, Items: []string{}}, decoded)

	durationPayload := struct {
		Wait time.Duration `json:"waitSeconds"`
	}{Wait: 2 * time.Second}
	_, err = q.Exec(ctx, "INSERT INTO connection_test VALUES (2, $1)", durationPayload)
	require.ErrorContains(t, err, "no default representation")
	err = q.QueryRow(ctx, "SELECT payload FROM connection_test WHERE id=1").Scan(&durationPayload)
	require.ErrorContains(t, err, "no default representation")

	abort := errors.New("abort the transaction")
	require.ErrorIs(t, txm.RunInTransaction(ctx, func(txCtx context.Context) error {
		if _, err := txm.GetQuerier(txCtx).Exec(txCtx, "DELETE FROM connection_test WHERE id=1"); err != nil {
			return err
		}
		return abort
	}), abort)
	var count int
	require.NoError(t, q.QueryRow(ctx, "SELECT count(*) FROM connection_test WHERE id=1").Scan(&count))
	require.Equal(t, 1, count)

	opts := postgres.DefaultTxOptions()
	opts.IsolationLevel = pgx.ReadCommitted
	opts.StatementTimeout = 0
	var isolation, statementTimeout string
	require.NoError(t, txm.RunInTransactionWithOptions(ctx, opts, func(txCtx context.Context) error {
		q := txm.GetQuerier(txCtx)
		if err := q.QueryRow(txCtx, "SHOW transaction_isolation").Scan(&isolation); err != nil {
			return err
		}
		return q.QueryRow(txCtx, "SHOW statement_timeout").Scan(&statementTimeout)
	}))
	require.Equal(t, "read committed", isolation)
	require.Equal(t, "7s", statementTimeout)

	const waitingQuery = "SELECT pg_sleep(60)"
	queryDone := make(chan error, 1)
	go func() {
		_, err := q.Exec(ctx, waitingQuery)
		queryDone <- err
	}()
	require.Eventually(t, func() bool {
		var active bool
		err := q.QueryRow(parent, `
			SELECT EXISTS (SELECT 1 FROM pg_stat_activity
				WHERE datname = current_database() AND state = 'active' AND query = $1)
		`, waitingQuery).Scan(&active)
		return err == nil && active
	}, 5*time.Second, 20*time.Millisecond, "wait for the query to reach PostgreSQL")
	cancel()
	select {
	case err := <-queryDone:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(5 * time.Second):
		t.Fatal("cancelling the parent did not stop the query")
	}
	closeDB()
	openCtx := context.WithoutCancel(ctx)
	_, err = q.Exec(openCtx, "SELECT 1")
	require.Error(t, err)
}

func TestConnectTenantRejectsBadInput(t *testing.T) {
	parent := t.Context()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	host := listener.Addr().String()
	require.NoError(t, listener.Close())
	unreachable := "postgres://unreachable_ds_user:unreachable_ds_password@" + host + "/unreachable_ds_database?sslmode=disable"
	const invalid = "postgres://invalid_ds_user:invalid_ds_password@invalid-ds-host.example/invalid_ds_database?sslmode=broken"
	dsn := os.Getenv("METAPUS_TEST_DATABASE_DSN")
	otherDSN := os.Getenv("METAPUS_TEST_MIGRATION_DSN")
	require.NotEmpty(t, dsn)
	require.NotEmpty(t, otherDSN)
	require.NotEqual(t, dsn, otherDSN)
	ctx, closeDB, err := postgres.ConnectTenant(parent, dsn, 2)
	require.NoError(t, err)
	t.Cleanup(closeDB)
	pool := tenantdb.MustGetPool(ctx)
	txm := postgres.MustGetTxManager(ctx)

	assertRejected := func(t *testing.T, ctx context.Context, dsn string, maxConns int32) error {
		t.Helper()
		bound, closeDB, err := postgres.ConnectTenant(ctx, dsn, maxConns)
		if closeDB != nil {
			t.Cleanup(closeDB)
		}
		require.Nil(t, bound)
		require.Nil(t, closeDB)
		require.Error(t, err)
		for _, marker := range []string{
			invalid, "invalid_ds_user", "invalid_ds_password", "invalid-ds-host.example", "invalid_ds_database",
			unreachable, "unreachable_ds_user", "unreachable_ds_password", "127.0.0.1", "unreachable_ds_database",
		} {
			require.NotContains(t, err.Error(), marker)
		}
		return err
	}
	tests := []struct {
		name        string
		giveCtx     context.Context
		giveDSN     string
		giveMax     int32
		wantErr     error
		wantMessage string
	}{
		{name: "invalid DSN", giveCtx: parent, giveDSN: invalid, giveMax: 2, wantErr: postgres.ErrTenantDSNInvalid},
		{name: "unreachable database", giveCtx: parent, giveDSN: unreachable, giveMax: 2, wantErr: postgres.ErrTenantDatabaseUnavailable},
		{name: "zero capacity", giveCtx: parent, giveDSN: invalid, giveMax: 0, wantMessage: "at least one connection"},
		{name: "negative capacity", giveCtx: parent, giveDSN: invalid, giveMax: -1, wantMessage: "at least one connection"},
		{name: "manager only", giveCtx: tenant.WithTxManager(parent, txm), giveDSN: invalid, giveMax: 2, wantMessage: "already bound"},
		{name: "pool only", giveCtx: tenantdb.WithPool(parent, pool), giveDSN: invalid, giveMax: 2, wantMessage: "already bound"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := assertRejected(t, tt.giveCtx, tt.giveDSN, tt.giveMax)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			} else {
				require.ErrorContains(t, err, tt.wantMessage)
			}
		})
	}

	t.Run("transaction on another database", func(t *testing.T) {
		require.NoError(t, txm.RunInTransaction(ctx, func(txCtx context.Context) error {
			tx := txm.GetTx(txCtx)
			require.NotNil(t, tx)
			require.ErrorContains(t, assertRejected(t, txCtx, otherDSN, 2), "already bound")
			require.Same(t, pool, tenantdb.MustGetPool(txCtx))
			require.Same(t, txm, postgres.MustGetTxManager(txCtx))
			require.Same(t, tx, txm.GetTx(txCtx))
			_, err := txm.GetQuerier(txCtx).Exec(txCtx, "SELECT 1")
			return err
		}))
	})
	t.Run("transaction without a tenant binding", func(t *testing.T) {
		require.NoError(t, txm.RunInTransaction(t.Context(), func(txCtx context.Context) error {
			require.ErrorContains(t, assertRejected(t, txCtx, otherDSN, 2), "already bound")
			return nil
		}))
	})
}

// A server that accepts the connection and never answers is given up on when
// the connection budget ends, not when the caller's context does, and the
// accepted connection is closed.
func TestConnectTenantGivesUpWithinItsBudget(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	released := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			released <- err
			return
		}
		defer func() { _ = conn.Close() }()
		buf := make([]byte, 1024)
		for {
			if _, err := conn.Read(buf); err != nil {
				released <- err
				return
			}
		}
	}()

	parent, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	dsn := "postgres://silent_user:silent_password@" + listener.Addr().String() + "/silent_database?sslmode=disable"
	started := time.Now()
	bound, closeDB, err := postgres.ConnectTenantWithin(parent, dsn, 2, 300*time.Millisecond)
	require.ErrorIs(t, err, postgres.ErrTenantDatabaseUnavailable)
	require.Nil(t, bound)
	require.Nil(t, closeDB)
	require.Less(t, time.Since(started), 10*time.Second)
	require.NoError(t, parent.Err())
	select {
	case err := <-released:
		require.Error(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("the accepted connection was not closed")
	}
}
