//go:build integration

package postgres_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/automations"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

func TestListActiveByEventIgnoresWebhookRules(t *testing.T) {
	db := testsupport.NewSecurityTenants(t)[0]
	ctx := db.Context(appctx.UserContext{UserID: id.New().String(), IsAdmin: true})
	var expected []id.ID
	for _, trigger := range []automations.TriggerType{automations.TriggerWebhook, automations.TriggerScheduled, automations.TriggerEntityEvent, automations.TriggerBusinessEvent} {
		key := id.New()
		_, err := db.Pool.Exec(ctx, `INSERT INTO sys_automation_rules (id, name, trigger_type, event_type) VALUES ($1, $2, $2, 'posted')`, key, trigger)
		require.NoError(t, err)
		if trigger == automations.TriggerEntityEvent || trigger == automations.TriggerBusinessEvent {
			expected = append(expected, key)
		}
	}
	rules, err := postgres.NewAutomationRuleRepo().ListActiveByEvent(ctx, "posted", "document")
	require.NoError(t, err)
	got := make([]id.ID, 0, len(rules))
	for _, rule := range rules {
		got = append(got, rule.ID)
	}
	require.ElementsMatch(t, expected, got)
}
