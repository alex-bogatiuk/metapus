package equipmentapp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	e "github.com/alex-bogatiuk/metapus/internal/domain/equipment"
)

const maxTries = 5

func denied() error {
	return apperror.NewUnauthorized("Удостоверение агента недействительно")
}

// A code or installation secret is 32 random bytes in canonical base64url.
// Only the verifier is sent during initial enrollment and key replacement.
func decode(s string) ([32]byte, bool) {
	var b [32]byte
	if len(s) != 43 {
		return b, false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(s)
	if err != nil || len(raw) != 32 {
		return b, false
	}
	copy(b[:], raw)
	return b, b != [32]byte{}
}

func bound(ctx context.Context, purpose string, value [32]byte) [32]byte {
	return sha256.Sum256(append([]byte("equipment/"+purpose+"/"+tenant.GetTenantID(ctx)+"/"), value[:]...))
}

func matches(ctx context.Context, secret string, want [32]byte) bool {
	b, ok := decode(secret)
	got := bound(ctx, "agent", sha256.Sum256(b[:]))
	return ok && subtle.ConstantTimeCompare(got[:], want[:]) == 1
}

func (s *Service) Issue(ctx context.Context, place id.ID) (e.Pairing, string, error) {
	var p e.Pairing
	var code [32]byte
	rand.Read(code[:])
	err := s.transact(ctx, true, func(ctx context.Context) error {
		if id.IsNil(place) {
			return denied()
		}
		places, err := s.places(ctx, place, true)
		if err != nil {
			return err
		}
		if !places[0].Enabled || !id.IsNil(places[0].ActiveAgent) {
			return apperror.NewConflict("Требуется включённое место без действующей установки")
		}
		actor, err := principal(ctx, true)
		if err != nil {
			return err
		}
		if err = s.repo.InvalidatePairings(ctx, place); err != nil {
			return err
		}
		p = e.Pairing{ID: id.New(), WorkplaceID: place, InitiatorID: actor, CodeDigest: bound(ctx, "pair", code), ExpiresAt: s.now().UTC().Add(5 * time.Minute)}
		if err = s.repo.IssuePairing(ctx, p); err != nil {
			return err
		}
		return s.audit(ctx, "pairing_issued", p.ID)
	})
	if err != nil {
		return e.Pairing{}, "", err
	}
	return p, base64.RawURLEncoding.EncodeToString(code[:]), nil
}

// Pair consumes the code exactly once. If the reply is lost, the agent
// looks up the same pairing using its saved installation secret instead.
func (s *Service) Pair(ctx context.Context, pair id.ID, code, verifier string) (e.Enrollment, error) {
	digest, ok := decode(verifier)
	if !ok {
		return e.Enrollment{}, denied()
	}
	var result e.Enrollment
	err := s.transact(ctx, true, func(ctx context.Context) error {
		p, err := s.repo.Enrollment(ctx, pair, false)
		if err != nil {
			return err
		}
		if p.Status != "issued" {
			return denied()
		}
		places, err := s.repo.Places(ctx, id.Nil(), p.WorkplaceID, true)
		if err != nil {
			return err
		}
		if len(places) != 1 || !places[0].Enabled || !id.IsNil(places[0].ActiveAgent) {
			return denied()
		}
		p, err = s.repo.Enrollment(ctx, pair, true)
		if err != nil {
			return err
		}
		if p.Status != "issued" || p.Tries >= maxTries || !s.now().Before(p.ExpiresAt) {
			return denied()
		}
		key, valid := decode(code)
		got := bound(ctx, "pair", key)
		if !valid || subtle.ConstantTimeCompare(got[:], p.CodeDigest[:]) != 1 {
			// Commit the failed attempt before returning the generic denial.
			p.Tries++
			if p.Tries >= maxTries {
				p.Status = "revoked"
			}
			return s.repo.SetPairing(ctx, p.ID, p.Status, id.Nil(), p.Tries)
		}
		p.AgentID, p.Status = id.New(), "pending"
		if err = s.repo.RegisterAgent(ctx, e.Agent{ID: p.AgentID, WorkplaceID: p.WorkplaceID, SecretDigest: bound(ctx, "agent", digest)}); err != nil {
			return err
		}
		if err = s.repo.SetPairing(ctx, p.ID, p.Status, p.AgentID, p.Tries+1); err != nil {
			return err
		}
		result = p
		return s.audit(ctx, "pairing_requested", p.AgentID)
	})
	if err != nil {
		return e.Enrollment{}, err
	}
	if id.IsNil(result.AgentID) {
		return result, denied()
	}
	return result, nil
}

func (s *Service) Status(ctx context.Context, pair id.ID, secret string) (e.Enrollment, error) {
	var p e.Enrollment
	err := s.transact(ctx, true, func(ctx context.Context) error {
		var err error
		p, err = s.repo.Enrollment(ctx, pair, true)
		if err != nil {
			return err
		}
		if p.Status != "approved" && (p.Status != "pending" || !s.now().Before(p.ExpiresAt)) {
			return denied()
		}
		a, err := s.repo.Installation(ctx, p.AgentID, false)
		if err != nil {
			return err
		}
		if !matches(ctx, secret, a.SecretDigest) || a.Status == "revoked" {
			return denied()
		}
		return nil
	})
	return p, err
}

func (s *Service) Approve(ctx context.Context, pair, agent id.ID) error {
	return s.transact(ctx, true, func(ctx context.Context) error {
		if _, err := principal(ctx, true); err != nil {
			return err
		}
		p, err := s.repo.Enrollment(ctx, pair, false)
		if err != nil {
			return err
		}
		if p.Status != "pending" || id.IsNil(agent) {
			return apperror.NewConflict("Заявка недействительна")
		}
		places, err := s.places(ctx, p.WorkplaceID, true)
		if err != nil {
			return err
		}
		p, err = s.repo.Enrollment(ctx, pair, true)
		if err != nil {
			return err
		}
		if !places[0].Enabled || !id.IsNil(places[0].ActiveAgent) || p.Status != "pending" || p.AgentID != agent || !s.now().Before(p.ExpiresAt) {
			return apperror.NewConflict("Проверьте установку и срок заявки")
		}
		if err = s.repo.Activate(ctx, agent); err != nil {
			return err
		}
		if err = s.repo.SetPairing(ctx, pair, "approved", agent, p.Tries); err != nil {
			return err
		}
		return s.audit(ctx, "approved", agent)
	})
}

func (s *Service) Revoke(ctx context.Context, agent id.ID) error {
	return s.transact(ctx, false, func(ctx context.Context) error {
		actor, err := principal(ctx, true)
		if err != nil {
			return err
		}
		a, err := s.repo.Installation(ctx, agent, false)
		if err != nil {
			return err
		}
		if id.IsNil(a.ID) {
			return apperror.NewNotFound("equipment agent", agent)
		}
		if _, err = s.places(ctx, a.WorkplaceID, true); err != nil {
			return err
		}
		if err = s.repo.Revoke(ctx, agent, actor); err != nil {
			return err
		}
		return s.audit(ctx, "revoked", agent)
	})
}
