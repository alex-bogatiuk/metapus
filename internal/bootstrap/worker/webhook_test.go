package worker

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/automation"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/automations"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

type webhookRoutingRules struct {
	automations.RuleRepository
	requested []id.ID
}

func (r *webhookRoutingRules) GetByID(_ context.Context, ruleID id.ID) (*automations.Rule, error) {
	r.requested = append(r.requested, ruleID)
	return &automations.Rule{ID: ruleID, TriggerType: automations.TriggerWebhook, IsActive: false}, nil
}

func TestWebhookOutboxRouting(t *testing.T) {
	rules := &webhookRoutingRules{}
	engine, err := automation.NewEngine(rules, nil, nil, nil, nil, nil, nil)
	require.NoError(t, err)
	handler := newOutboxHandler(engine, logger.Default(), nil)
	key := id.New()
	require.NoError(t, handler.Handle(t.Context(), &postgres.OutboxMessage{
		AggregateType: automations.WebhookAggregate, AggregateID: key, EventType: "incoming_webhook", Payload: []byte(`{"action":"incoming_webhook","entityType":"automation_webhook","doc":{}}`),
	}))
	require.Equal(t, []id.ID{key}, rules.requested)
	type filter struct {
		job              string
		include, exclude []string
	}
	var relays []filter
	launchAutomationRelays(func(job string, include, exclude []string) { relays = append(relays, filter{job, include, exclude}) }, []string{"configuration_aggregate"})
	require.Equal(t, []filter{
		{"outbox.automation_webhook", []string{automations.WebhookAggregate}, nil},
		{"outbox.automation", nil, []string{"configuration_aggregate", automations.WebhookAggregate}},
		{"outbox.automation", nil, []string{"configuration_aggregate", automations.WebhookAggregate}},
	}, relays)
}
