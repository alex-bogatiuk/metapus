// Package service_analytics_repo implements authorized DatasetExecutor and
// DrillDownExecutor queries for all 5 automotive service analytics reports:
// conversion funnel, repeat clients, lost clients, refusal reasons and
// time-in-states durations.
package service_analytics_repo

import (
	"context"
	"strings"
	"time"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/interaction"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readpolicy"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/tenant"
)

// Report keys shared between schema declarations, executors, roles and navigation.
const (
	ConversionReport     = "automotive-service-conversion"
	RepeatClientsReport  = "automotive-repeat-clients"
	LostClientsReport    = "automotive-lost-clients"
	RefusalReasonsReport = "automotive-refusal-reasons"
	TimeInStatesReport   = "automotive-time-in-states"
)

// OptionGuard verifies that auto_service is enabled before running a service report.
type OptionGuard struct {
	Enabled func(context.Context) (bool, error)
}

func (g OptionGuard) requireEnabled(ctx context.Context) error {
	if g.Enabled == nil {
		return nil
	}
	txm, err := tenant.GetTxManager(ctx)
	if err != nil {
		return err
	}
	var on bool
	if err := txm.RunInTransaction(ctx, func(txCtx context.Context) error {
		var e error
		on, e = g.Enabled(txCtx)
		return e
	}); err != nil {
		return err
	}
	if !on {
		return apperror.NewBusinessRule(apperror.CodeOptionDisabled, "Включите функциональную опцию «Автосервис»")
	}
	return nil
}

// authorizedEventsSelect returns a SELECT over sys_customer_events restricted by
// customer_event RBAC, RLS (organization/counterparty/employee) and read FLS.
// Never selects or exposes contact-book fields (phone/email/sys_customer_contacts).
func authorizedEventsSelect(ctx context.Context) (squirrel.SelectBuilder, bool) {
	if !trade.CanReadInteractionAnalytics(ctx) {
		return squirrel.Select("NULL::uuid AS id").Where("FALSE"), false
	}
	if policy := security.GetFieldPolicy(ctx, interaction.EventKey, "read"); policy != nil {
		for _, col := range []string{"id", "organization_id", "created_at", "channel", "state"} {
			if !policy.IsFieldAllowed(col) {
				return squirrel.Select("NULL::uuid AS id").Where("FALSE"), false
			}
		}
	}
	scope := security.GetDataScope(ctx)
	q := squirrel.Select(
		"ev.id",
		"ev.organization_id",
		"ev.created_at",
		"ev.channel",
		"ev.customer_id",
		"ev.employee_id",
		"ev.state",
		"ev.refusal",
	).From("sys_customer_events ev")
	for _, cond := range readpolicy.ApplyConditions(scope, interaction.EventKey, map[string]string{
		"organization": "ev.organization_id",
		"counterparty": "ev.customer_id",
		"employee":     "ev.employee_id",
	}) {
		q = q.Where(cond)
	}
	return q, true
}

func stringFilter(params map[string]any, key string) string {
	raw, ok := params[key]
	if !ok || raw == nil {
		return ""
	}
	s, _ := raw.(string)
	return strings.TrimSpace(s)
}

func boolFilter(params map[string]any, key string) bool {
	raw, ok := params[key]
	if !ok || raw == nil {
		return false
	}
	switch v := raw.(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(strings.TrimSpace(v), "true") || strings.TrimSpace(v) == "1"
	default:
		return false
	}
}

func tenantLocOrUTC(ctx context.Context) *time.Location {
	loc, err := postgres.TenantLocation(ctx)
	if err != nil || loc == nil {
		return time.UTC
	}
	return loc
}

func defaultCurrencyFallback(ctx context.Context) (idStr, code string, decimals int) {
	c, err := catalog_repo.AccountingCurrency(ctx)
	if err != nil {
		return "", "RUB", 2
	}
	return c.ID.String(), c.Code, c.DecimalPlaces
}
