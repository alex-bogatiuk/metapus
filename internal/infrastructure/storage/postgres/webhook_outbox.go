package postgres

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/domain"
)

// WebhookOutboxPublisher translates JSONB representation failures at the
// incoming webhook boundary, where the payload is supplied by a caller.
type WebhookOutboxPublisher struct {
	publisher *OutboxPublisher
}

func NewWebhookOutboxPublisher() *WebhookOutboxPublisher {
	return &WebhookOutboxPublisher{publisher: NewOutboxPublisher()}
}

func (p *WebhookOutboxPublisher) Publish(ctx context.Context, event domain.DomainEvent) error {
	err := p.publisher.Publish(ctx, event)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (strings.HasPrefix(pgErr.Code, "22") || strings.HasPrefix(pgErr.Code, "54")) {
		return apperror.NewValidation("webhook body cannot be stored as JSON")
	}
	return err
}
