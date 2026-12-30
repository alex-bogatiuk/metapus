package equipmentapp

import (
	"context"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	e "github.com/alex-bogatiuk/metapus/internal/domain/equipment"
)

// Lock the binding before the agent. A fresh check in PostgreSQL is
// essential even when a different API replica signed the session.
func (s *Service) active(ctx context.Context, agent id.ID, secret string) (e.Installation, error) {
	a, err := s.repo.Installation(ctx, agent, false)
	if err != nil {
		return a, err
	}
	if a.Status != "active" || !matches(ctx, secret, a.SecretDigest) {
		return e.Installation{}, denied()
	}
	places, err := s.repo.Places(ctx, id.Nil(), a.WorkplaceID, true)
	if err != nil {
		return a, err
	}
	if len(places) != 1 || !places[0].Enabled || places[0].ActiveAgent != agent {
		return e.Installation{}, denied()
	}
	a, err = s.repo.Installation(ctx, agent, true)
	if err != nil {
		return a, err
	}
	if a.Status != "active" || !matches(ctx, secret, a.SecretDigest) {
		return e.Installation{}, denied()
	}
	return a, nil
}

func (s *Service) Session(ctx context.Context, agent id.ID, secret string, protocol int) (e.Session, string, error) {
	if s.sessions == nil {
		return e.Session{}, "", denied()
	}
	if protocol != 1 {
		return e.Session{}, "", apperror.NewValidation("Неподдерживаемая версия протокола")
	}
	var session e.Session
	var token string
	err := s.transact(ctx, true, func(ctx context.Context) error {
		a, err := s.active(ctx, agent, secret)
		if err != nil {
			return err
		}
		session = e.Session{Tenant: tenant.GetTenantID(ctx), AgentID: a.ID, WorkplaceID: a.WorkplaceID, Generation: a.Generation, ExpiresAt: s.now().UTC().Add(4 * time.Hour).Truncate(time.Second)}
		token, err = s.sessions.Sign(session)
		return err
	})
	if err != nil {
		return e.Session{}, "", err
	}
	return session, token, nil
}

func (s *Service) Rotate(ctx context.Context, token, secret, nextVerifier string) error {
	if s.sessions == nil {
		return denied()
	}
	session, err := s.sessions.Verify(token, tenant.GetTenantID(ctx), s.now())
	if err != nil {
		return denied()
	}
	verifier, ok := decode(nextVerifier)
	if !ok {
		return denied()
	}
	return s.transact(ctx, true, func(ctx context.Context) error {
		a, err := s.active(ctx, session.AgentID, secret)
		if err != nil {
			return err
		}
		if a.Generation != session.Generation || a.WorkplaceID != session.WorkplaceID || !s.now().Before(session.ExpiresAt) {
			return denied()
		}
		next := bound(ctx, "agent", verifier)
		if next == a.SecretDigest {
			return apperror.NewValidation("Нужен новый секрет установки")
		}
		if err = s.repo.Rotate(ctx, a.ID, next); err != nil {
			return err
		}
		return s.audit(ctx, "rotated", a.ID)
	})
}
