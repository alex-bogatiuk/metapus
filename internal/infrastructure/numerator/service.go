// Package numerator provides the PostgreSQL implementation of auto-numbering.
// This is the infrastructure layer - it implements core/numerator.Generator.
package numerator

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	corenumerator "github.com/alex-bogatiuk/metapus/internal/core/numerator"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
)

// Querier interface for database operations.
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Service issues numbers from counters in sys_sequences of the tenant
// database. Each number increments its counter row inside the caller's
// transaction, so the number commits or rolls back with the record that holds
// it; a concurrent write of the same series waits for that commit.
type Service struct {
	// querierFn overrides the default querier resolution (for testing only).
	querierFn func(ctx context.Context) Querier
}

// Ensure compile-time interface compliance.
var _ corenumerator.Generator = (*Service)(nil)

// nextDuration is how long taking a number takes, by series. It includes the
// wait for the counter row held by a concurrent uncommitted write, so a hot
// series shows up here first.
var nextDuration, _ = otel.Meter("github.com/alex-bogatiuk/metapus/numerator").Float64Histogram("numerator.next.duration",
	metric.WithUnit("s"), metric.WithDescription("Time to take the next number of a series, including the wait for its counter"))

// New creates a new numerator service.
// Uses Database-per-Tenant architecture: tenant pool from context.
func New() *Service { return &Service{} }

// getQuerier returns the querier for the current context.
// Uses querierFn override if set (tests), otherwise tenant pool from context.
func (s *Service) getQuerier(ctx context.Context) Querier {
	if s.querierFn != nil {
		return s.querierFn(ctx)
	}
	// Numbering is part of the command that writes the record. Prefer a
	// transaction-aware adapter so the counter increment commits or rolls back
	// with the record instead of escaping through a separate pool connection.
	if txm, err := tenant.GetTxManager(ctx); err == nil {
		if querier, ok := txm.(Querier); ok {
			return querier
		}
	}
	return tenantdb.MustGetPool(ctx)
}

// GetNextNumber takes the next number of the series for the period, e.g.
// INV-2026-00001. The year and month are the period's in the tenant's time zone.
func (s *Service) GetNextNumber(ctx context.Context, cfg corenumerator.Config, period time.Time) (string, error) {
	if s == nil {
		return "", fmt.Errorf("numerator service is not initialized")
	}
	started := time.Now()
	period, err := s.localPeriod(ctx, cfg, period)
	if err != nil {
		return "", err
	}
	var num int64
	err = s.getQuerier(ctx).QueryRow(ctx, `
		INSERT INTO sys_sequences (key, current_val)
		VALUES ($1, 1)
		ON CONFLICT (key) DO UPDATE SET current_val = sys_sequences.current_val + 1
		RETURNING current_val
	`, cfg.SequenceKey(period)).Scan(&num)
	nextDuration.Record(ctx, time.Since(started).Seconds(), metric.WithAttributes(attribute.String("series", seriesName(cfg))))
	if err != nil {
		return "", fmt.Errorf("next number: %w", err)
	}
	return cfg.Format(period, num), nil
}

// The time zones farthest from UTC.
var (
	westmost = time.FixedZone("UTC-12", -12*60*60)
	eastmost = time.FixedZone("UTC+14", 14*60*60)
)

// localPeriod is the period in the tenant's time zone. The zone is read only
// for a moment near the turn of the series' year or month, when the number
// depends on it.
func (s *Service) localPeriod(ctx context.Context, cfg corenumerator.Config, period time.Time) (time.Time, error) {
	west, east := period.In(westmost), period.In(eastmost)
	if cfg.SequenceKey(west) == cfg.SequenceKey(east) && cfg.Format(west, 0) == cfg.Format(east, 0) {
		return west, nil
	}
	loc, err := tenantdb.Location(ctx, s.getQuerier(ctx))
	if err != nil {
		return time.Time{}, err
	}
	return period.In(loc), nil
}

// seriesName labels a series without its period, so the metric keeps one
// stream per series.
func seriesName(cfg corenumerator.Config) string {
	if cfg.Key != "" {
		return cfg.Key
	}
	return cfg.Prefix
}
