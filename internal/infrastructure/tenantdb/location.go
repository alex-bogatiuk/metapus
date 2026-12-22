package tenantdb

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Location reads the tenant's time zone, in which a moment is given its day,
// month and year (types.DateOf), through q, a connection to the tenant's
// database. Without settings or with an unknown zone it is UTC.
func Location(ctx context.Context, q interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}) (*time.Location, error) {
	var timezone string
	err := q.QueryRow(ctx, `SELECT COALESCE(general->>'timezone', 'UTC') FROM sys_settings WHERE singleton = TRUE`).Scan(&timezone)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.UTC, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read tenant timezone: %w", err)
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return time.UTC, nil
	}
	return location, nil
}
