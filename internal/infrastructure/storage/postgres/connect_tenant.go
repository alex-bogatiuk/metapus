package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
)

var (
	// ErrTenantDSNInvalid means the tenant database DSN could not be parsed.
	ErrTenantDSNInvalid = errors.New("invalid tenant database DSN")
	// ErrTenantDatabaseUnavailable means the tenant database connection could not be established or verified.
	ErrTenantDatabaseUnavailable = errors.New("tenant database unavailable")
)

const _tenantConnectTimeout = 10 * time.Second

// ConnectTenant opens a tenant database by DSN and binds its pool and transaction
// manager to a child of ctx. Call close when the command finishes.
func ConnectTenant(ctx context.Context, dsn string, maxConns int32) (context.Context, func(), error) {
	return connectTenant(ctx, dsn, maxConns, _tenantConnectTimeout)
}

// connectTenant is ConnectTenant with its connection budget as a parameter.
func connectTenant(ctx context.Context, dsn string, maxConns int32, connectTimeout time.Duration) (context.Context, func(), error) {
	if maxConns < 1 {
		return nil, nil, errors.New("tenant database pool requires at least one connection")
	}
	txm, _ := tenant.GetTxManager(ctx)
	boundPool, _ := tenantdb.GetPool(ctx)
	activeTx, _ := ctx.Value(txKey{}).(*Tx)
	if txm != nil || boundPool != nil || activeTx != nil {
		return nil, nil, errors.New("context already bound to a tenant database")
	}

	cfg := DefaultPoolConfig(dsn)
	cfg.MaxConns = maxConns
	cfg.MinConns = 0
	connectCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	pool, err := NewPool(connectCtx, cfg)
	if err != nil {
		// The driver error may contain credentials, host, or database names.
		var parseErr *pgconn.ParseConfigError
		if errors.As(err, &parseErr) {
			return nil, nil, ErrTenantDSNInvalid
		}
		return nil, nil, ErrTenantDatabaseUnavailable
	}

	bound := security.WithSystemScope(tenantdb.WithPool(ctx, pool.Unwrap()))
	return tenant.WithTxManager(bound, NewTxManager(pool)), pool.Close, nil
}
