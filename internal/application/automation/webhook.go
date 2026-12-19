package automation

import (
	"context"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/automations"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

type WebhookService struct {
	rules     automations.WebhookRuleRepository
	publisher domain.OutboxPublisher
	events    eventlog.Writer
}

func NewWebhookService(rules automations.WebhookRuleRepository, publisher domain.OutboxPublisher, events eventlog.Writer) *WebhookService {
	return &WebhookService{rules: rules, publisher: publisher, events: events}
}

func (s *WebhookService) IssueToken(ctx context.Context, ruleID id.ID) (automations.WebhookToken, error) {
	token, hash := automations.GenerateWebhookToken()
	var result automations.WebhookToken
	err := (tenant.ContextTxManager{}).RunInTransaction(ctx, func(ctx context.Context) error {
		issuedAt, err := s.rules.SetWebhookToken(ctx, ruleID, hash)
		if err != nil {
			return err
		}
		result = automations.WebhookToken{Token: token, IssuedAt: issuedAt}
		return s.events.Write(ctx, eventlog.Event{
			Category: eventlog.CategorySecurity, Severity: eventlog.SeverityWarning,
			EventType: "automation.webhook_token.issued", EntityType: "automation_rule", EntityID: &ruleID,
			Message: "Automation webhook token issued",
		})
	})
	if err != nil {
		return automations.WebhookToken{}, err
	}
	return result, nil
}

func (s *WebhookService) Authenticate(ctx context.Context, ruleID id.ID, token string) (bool, error) {
	credential, err := s.rules.WebhookCredential(ctx, ruleID)
	matched := automations.VerifyWebhookToken(token, credential.Hash)
	if err != nil && !apperror.IsNotFound(err) {
		return false, err
	}
	var reason string
	switch {
	case err != nil:
		reason = "rule not found"
	case credential.TriggerType != automations.TriggerWebhook:
		reason = "wrong trigger"
	case len(credential.Hash) == 0:
		reason = "token not issued"
	case !matched:
		reason = "invalid token"
	default:
		return credential.IsActive, nil
	}
	logger.Warn(ctx, "incoming webhook authentication failed", "reason", reason, "rule_id", ruleID)
	return false, apperror.NewUnauthorized("invalid webhook credentials")
}

func (s *WebhookService) Accept(ctx context.Context, ruleID id.ID, body []byte) error {
	// Decode the complete envelope using the same profile as the worker, including
	// the additional nesting level around the supplied object.
	payload := struct {
		Action     string          `json:"action"`
		EntityType string          `json:"entityType"`
		EntityID   id.ID           `json:"entityId"`
		Doc        json.RawMessage `json:"doc"`
	}{string(automations.TriggerWebhook), automations.WebhookAggregate, ruleID, body}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return apperror.NewValidation("webhook body must be a JSON object")
	}
	var decoded map[string]any
	if err := json.UnmarshalPreserveNumbers(encoded, &decoded); err != nil {
		return apperror.NewValidation("webhook body must be a JSON object")
	}
	if _, ok := decoded["doc"].(map[string]any); !ok {
		return apperror.NewValidation("webhook body must be a JSON object")
	}
	return (tenant.ContextTxManager{}).RunInTransaction(ctx, func(ctx context.Context) error {
		return s.publisher.Publish(ctx, domain.DomainEvent{
			AggregateType: automations.WebhookAggregate, AggregateID: ruleID,
			EventType: string(automations.TriggerWebhook), Payload: json.RawMessage(encoded),
		})
	})
}
