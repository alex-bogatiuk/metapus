package automation

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/automations"
)

type webhookRules struct {
	automations.RuleRepository
	rules  map[id.ID]*automations.Rule
	getErr error
	reads  []id.ID
	stats  []id.ID
}

func (r *webhookRules) GetByID(_ context.Context, ruleID id.ID) (*automations.Rule, error) {
	r.reads = append(r.reads, ruleID)
	if r.getErr != nil {
		return nil, r.getErr
	}
	if rule := r.rules[ruleID]; rule != nil {
		return rule, nil
	}
	return nil, apperror.NewNotFound("rule", ruleID)
}

func (r *webhookRules) IncrementStats(_ context.Context, ruleID id.ID, _ bool) error {
	r.stats = append(r.stats, ruleID)
	return nil
}

type webhookHistory struct {
	automations.HistoryRepository
	mu      sync.Mutex
	entries []automations.HistoryEntry
}

func (h *webhookHistory) Create(_ context.Context, entry *automations.HistoryEntry) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.entries = append(h.entries, *entry)
	return nil
}

type webhookAdapter struct {
	mu       sync.Mutex
	messages []string
	err      error
}

func (a *webhookAdapter) Deliver(_ context.Context, _, _ map[string]any, _ []byte, message Message, _ []Attachment) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.messages = append(a.messages, message.Text)
	return a.err
}

type webhookRoleResolver struct {
	role  string
	users []id.ID
}

func (webhookRoleResolver) UserExists(context.Context, id.ID) (bool, error) { return true, nil }

func (r webhookRoleResolver) ResolveUserIDsByRole(_ context.Context, role string) ([]id.ID, error) {
	if role != r.role {
		return nil, errors.New("unexpected role")
	}
	return r.users, nil
}

func TestHandleWebhook(t *testing.T) {
	key, other, user := id.New(), id.New(), id.New()
	condition := `doc.alert == "firing" && action == "incoming_webhook" && entityType == "automation_webhook"`
	base := automations.Rule{ID: key, Name: "Webhook", TriggerType: automations.TriggerWebhook, IsActive: true, ReactionType: automations.ReactionNotify,
		ConditionCEL: &condition, ActionTemplate: "{{ .action }} {{ .entityType }} {{ .doc.alert }}", Subscribers: []automations.Subscriber{{SubscriberType: automations.SubUser, UserID: &user}}}
	payload := map[string]any{"action": "incoming_webhook", "entityType": "automation_webhook", "entityId": key.String(), "doc": map[string]any{"alert": "firing"}}
	now := time.Now()
	falseCondition := "false"
	failure := errors.New("temporary failure")
	for _, tt := range []struct {
		name                 string
		change               func(*automations.Rule)
		missing              bool
		readErr, deliveryErr error
		wantStatus           automations.HistoryStatus
		wantDelivery         bool
	}{
		{name: "delivers", wantDelivery: true, wantStatus: automations.HistorySuccess},
		{name: "cooldown", change: func(r *automations.Rule) { r.CooldownSecs = 60; r.LastExecutedAt = &now }, wantStatus: automations.HistorySkipped},
		{name: "condition false", change: func(r *automations.Rule) { r.ConditionCEL = &falseCondition }, wantStatus: automations.HistoryConditionFalse},
		{name: "missing", missing: true},
		{name: "disabled", change: func(r *automations.Rule) { r.IsActive = false }},
		{name: "changed trigger", change: func(r *automations.Rule) { r.TriggerType = automations.TriggerEntityEvent }},
		{name: "read failure", readErr: failure},
		{name: "delivery failure", deliveryErr: failure, wantDelivery: true, wantStatus: automations.HistoryError},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rule := base
			if tt.change != nil {
				tt.change(&rule)
			}
			otherRule := base
			otherRule.ID = other
			rules := &webhookRules{rules: map[id.ID]*automations.Rule{key: &rule, other: &otherRule}, getErr: tt.readErr}
			if tt.missing {
				delete(rules.rules, key)
			}
			history := &webhookHistory{}
			adapter := &webhookAdapter{err: tt.deliveryErr}
			engine, err := NewEngine(rules, history, nil, nil, nil, map[string]Adapter{"internal_notification": adapter}, nil)
			require.NoError(t, err)
			err = engine.HandleWebhook(t.Context(), key, payload)
			if tt.readErr != nil {
				require.ErrorIs(t, err, tt.readErr)
			} else if tt.deliveryErr != nil {
				require.ErrorIs(t, err, tt.deliveryErr)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, []id.ID{key}, rules.reads)
			if tt.wantDelivery {
				require.Len(t, adapter.messages, 1)
				var message map[string]any
				require.NoError(t, json.Unmarshal([]byte(adapter.messages[0]), &message))
				require.Equal(t, "incoming_webhook automation_webhook firing", message["message"])
				require.Equal(t, []id.ID{key}, rules.stats)
			} else {
				require.Empty(t, adapter.messages)
				require.Empty(t, rules.stats)
			}
			if tt.wantStatus != "" {
				require.Len(t, history.entries, 1)
				require.Equal(t, tt.wantStatus, history.entries[0].Status)
				require.Equal(t, key, history.entries[0].RuleID)
			} else {
				require.Empty(t, history.entries)
			}
		})
	}
}

func TestHandleWebhookTemplateLimit(t *testing.T) {
	key, user := id.New(), id.New()
	rule := &automations.Rule{ID: key, Name: "Webhook", TriggerType: automations.TriggerWebhook, IsActive: true,
		ReactionType: automations.ReactionNotify, ActionTemplate: "{{ json .doc }}",
		Subscribers: []automations.Subscriber{{SubscriberType: automations.SubUser, UserID: &user}}}
	rules := &webhookRules{rules: map[id.ID]*automations.Rule{key: rule}}
	history := &webhookHistory{}
	adapter := &webhookAdapter{}
	engine, err := NewEngine(rules, history, nil, nil, nil, map[string]Adapter{"internal_notification": adapter}, nil)
	require.NoError(t, err)
	payload := map[string]any{"action": "incoming_webhook", "entityType": "automation_webhook", "entityId": key.String(),
		"doc": map[string]any{"message": strings.Repeat("x", 64*1024)}}

	require.NoError(t, engine.HandleWebhook(t.Context(), key, payload), "a template error must not retry the outbox message")
	require.Empty(t, adapter.messages)
	require.Empty(t, rules.stats)
	require.Len(t, history.entries, 1)
	require.Equal(t, automations.HistoryError, history.entries[0].Status)
	require.NotNil(t, history.entries[0].ErrorText)
	require.Contains(t, *history.entries[0].ErrorText, "rendered output exceeds 65536 bytes limit")
}

func TestWebhookNotificationIsNotControlled(t *testing.T) {
	user, roleUser, attacker := id.New(), id.New(), id.New()
	role := "ops"
	rule := &automations.Rule{ID: id.New(), Name: "Rule name", TriggerType: automations.TriggerWebhook, IsActive: true, ReactionType: automations.ReactionNotify, ActionTemplate: "{{ json .doc }}",
		Subscribers: []automations.Subscriber{{SubscriberType: automations.SubUser, UserID: &user}, {SubscriberType: automations.SubRole, RoleName: &role}}}
	rules := &webhookRules{rules: map[id.ID]*automations.Rule{rule.ID: rule}}
	adapter := &webhookAdapter{}
	history := &webhookHistory{}
	engine, err := NewEngine(rules, history, nil, nil, nil, map[string]Adapter{"internal_notification": adapter}, webhookRoleResolver{role: role, users: []id.ID{roleUser}})
	require.NoError(t, err)
	for _, doc := range []map[string]any{
		{"target_users": []string{attacker.String()}, "title": "evil", "link": "evil", "message": "evil"},
		{"alert": "x"},
	} {
		adapter.messages = nil
		history.entries = nil
		payload := map[string]any{"doc": doc, "action": "incoming_webhook", "entityType": "automation_webhook"}
		want, err := engine.RenderTemplate(t.Context(), rule.ActionTemplate, payload)
		require.NoError(t, err)
		require.NoError(t, engine.HandleWebhook(t.Context(), rule.ID, payload))
		require.Len(t, adapter.messages, 2)
		require.Len(t, history.entries, 2)
		var targets []string
		for _, text := range adapter.messages {
			var message struct {
				TargetUsers []string `json:"target_users"`
			}
			var raw map[string]any
			require.NoError(t, json.Unmarshal([]byte(text), &raw))
			require.NoError(t, json.Unmarshal([]byte(text), &message))
			targets = append(targets, message.TargetUsers...)
			require.Equal(t, rule.Name, raw["title"])
			messageText, ok := raw["message"].(string)
			require.True(t, ok)
			require.JSONEq(t, want, messageText)
			for _, entry := range history.entries {
				require.NotNil(t, entry.RenderedPayload)
				require.Equal(t, *entry.RenderedPayload, messageText)
			}
			require.NotContains(t, raw, "link")
		}
		require.ElementsMatch(t, []string{user.String(), roleUser.String()}, targets)
	}
	// Document-rule templates retain their structured notification semantics.
	rule.TriggerType = automations.TriggerEntityEvent
	adapter.messages = nil
	structured := `{"target_users":["` + attacker.String() + `"],"title":"title","message":"body","link":"/doc"}`
	require.NoError(t, engine.deliverInternal(t.Context(), DeliveryTask{Rule: rule, Subscriber: rule.Subscribers[0], Message: Message{Text: structured}}))
	require.Len(t, adapter.messages, 1)
	require.JSONEq(t, structured, adapter.messages[0])
}
