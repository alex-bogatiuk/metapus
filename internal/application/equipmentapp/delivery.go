package equipmentapp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	e "github.com/alex-bogatiuk/metapus/internal/domain/equipment"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
)

func (s *Service) machine(ctx context.Context, token string, dispatch bool, fn func(context.Context, e.Session, e.Place) error) error {
	if s.sessions == nil {
		return denied()
	}
	session, err := s.sessions.Verify(token, tenant.GetTenantID(ctx), s.now())
	if err != nil {
		return denied()
	}
	return s.transact(ctx, dispatch, func(ctx context.Context) error {
		w, err := s.lockedPlace(ctx, session.WorkplaceID)
		if err != nil {
			return err
		}
		a, err := s.repo.Installation(ctx, session.AgentID, false)
		if err != nil {
			return err
		}
		if w.ActiveAgent != session.AgentID || a.Status != "active" || a.Generation != session.Generation || a.WorkplaceID != w.ID || !s.now().Before(session.ExpiresAt) {
			return denied()
		}
		return fn(ctx, session, w)
	})
}

func claimFor(j e.State, attempt id.ID, payload []byte) p.Claim {
	return p.Claim{ProtocolVersion: p.ProtocolVersion, Attempt: p.Attempt{JobID: j.ID, AttemptID: attempt, Fingerprint: j.Fingerprint},
		DeviceID: j.DeviceID, BindingVersion: j.BindingVersion, Operation: j.Operation, SchemaVersion: j.SchemaVersion, EffectClass: string(j.Effect), Payload: payload}
}

func (s *Service) Claim(ctx context.Context, token string, busy []id.ID) (*p.EquipmentDelivery, error) {
	if busy == nil || len(busy) > p.MaxDevices {
		return nil, apperror.NewValidation("Проверьте список занятых устройств")
	}
	var delivery *p.EquipmentDelivery
	err := s.machine(ctx, token, true, func(ctx context.Context, session e.Session, w e.Place) error {
		j, err := s.repo.NextProbe(ctx, w.ID, busy)
		if err != nil || id.IsNil(j.ID) {
			return err
		}
		d, err := s.target(ctx, w, j.DeviceID, j.SettingsVersion, j.Operation)
		if err != nil {
			return err
		}
		data, err := s.repo.ProbePayload(ctx, j.ID)
		if err != nil {
			return err
		}
		c := claimFor(j, id.New(), data)
		fp, err := c.ComputeFingerprint()
		if err != nil || fp != j.Fingerprint || w.Version != j.BindingVersion {
			return changed()
		}
		var key [32]byte
		rand.Read(key[:])
		c.LeaseToken = base64.RawURLEncoding.EncodeToString(key[:])
		c.LeaseUntil = s.now().UTC().Add(p.StatusLease).Truncate(time.Microsecond)
		delivery = &p.EquipmentDelivery{Claim: c, PhysicalKey: d.PhysicalKey, SettingsVersion: j.SettingsVersion}
		return s.repo.Apply(ctx, e.Change{Action: e.Claim, Version: j.Version, JobID: j.ID, AttemptID: c.AttemptID, CorrelationID: id.New(),
			AgentID: session.AgentID, Generation: session.Generation, LeaseDigest: sha256.Sum256(key[:]), LeaseUntil: c.LeaseUntil})
	})
	return delivery, err
}

type lockedProbe struct {
	job     e.State
	attempt e.Attempt
	change  e.Change
	place   e.Place
}

// Check the identity, target revision and credential again after waiting
// for locks. A closed attempt is only valid for a result receipt replay.
func (s *Service) withLease(ctx context.Context, token string, lease p.EquipmentLease, start, receipt bool, fn func(context.Context, lockedProbe) error) error {
	raw, ok := decode(lease.LeaseToken)
	if !ok || id.IsNil(lease.AttemptID) || id.IsNil(lease.JobID) {
		return changed()
	}
	digest := sha256.Sum256(raw[:])
	return s.machine(ctx, token, start, func(ctx context.Context, session e.Session, w e.Place) error {
		j, err := s.repo.State(ctx, lease.JobID)
		if err != nil {
			return err
		}
		if !probe(j) || j.WorkplaceID != w.ID || j.BindingVersion != w.Version || lease.SettingsVersion != j.SettingsVersion || j.Fingerprint != lease.Fingerprint {
			return changed()
		}
		d, err := s.target(ctx, w, j.DeviceID, j.SettingsVersion, j.Operation)
		if err != nil {
			return err
		}
		if d.PhysicalKey != lease.PhysicalKey {
			return changed()
		}
		a, err := s.repo.Attempt(ctx, j.ID, lease.AttemptID)
		if err != nil {
			return err
		}
		if a.AgentID != session.AgentID || a.Generation != session.Generation || subtle.ConstantTimeCompare(digest[:], a.LeaseDigest[:]) != 1 {
			return changed()
		}
		now := s.now()
		if !now.Before(session.ExpiresAt) {
			return denied()
		}
		if a.Closed && !receipt || !a.Closed && !now.Before(a.Until) {
			return changed()
		}
		change := e.Change{Version: j.Version, JobID: j.ID, AttemptID: a.ID, CorrelationID: id.New(), AgentID: session.AgentID, Generation: session.Generation, LeaseDigest: digest}
		return fn(ctx, lockedProbe{j, a, change, w})
	})
}

func (s *Service) Start(ctx context.Context, token string, l p.EquipmentLease) (p.EquipmentStart, error) {
	out := p.EquipmentStart{Attempt: l.Attempt}
	err := s.withLease(ctx, token, l, true, false, func(ctx context.Context, b lockedProbe) error {
		out.StartBefore = b.job.StartBefore.UTC()
		out.ServerTime = s.now().UTC()
		if b.job.Status == e.Running {
			return nil
		}
		if b.job.Status != e.Claimed {
			return changed()
		}
		actor, err := s.Principals.ContextFor(ctx, b.job.InitiatorID)
		if err != nil {
			return err
		}
		actor, err = s.Fields.Rebind(actor)
		if err != nil {
			return err
		}
		if _, err = canProbe(readaccess.WithService(actor, s.Reads), b.place); err != nil {
			return err
		}
		b.change.Action = e.Start
		if err = s.repo.Apply(ctx, b.change); err != nil {
			return err
		}
		out.ServerTime = s.now().UTC()
		out.Execute = true
		return nil
	})
	return out, err
}

func (s *Service) Renew(ctx context.Context, token string, l p.EquipmentLease) (p.Renewal, error) {
	out := p.Renewal{Attempt: l.Attempt}
	err := s.withLease(ctx, token, l, false, false, func(ctx context.Context, b lockedProbe) error {
		if b.job.Status != e.Running {
			return changed()
		}
		out.CancelRequested = &b.job.CancelRequested
		b.change.LeaseUntil = s.now().UTC().Add(p.StatusLease)
		return s.repo.Renew(ctx, b.change)
	})
	return out, err
}

func (s *Service) Complete(ctx context.Context, token string, in p.EquipmentCompletion) error {
	raw, err := json.Marshal(in.Reply)
	if err != nil {
		return err
	}
	var conflict bool
	err = s.withLease(ctx, token, in.Lease, false, true, func(ctx context.Context, b lockedProbe) error {
		result, err := p.DecodeResult(raw, claimFor(b.job, b.attempt.ID, []byte("{}")), p.Prior{PhysicalID: in.Lease.PhysicalKey})
		if err != nil {
			return err
		}
		canonical, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if b.attempt.Closed {
			sum := sha256.Sum256(canonical)
			if b.attempt.ResultFingerprint == hex.EncodeToString(sum[:]) {
				return nil
			}
			conflict = true
			return s.audit(ctx, "conflicting_result", b.job.ID)
		}
		if b.job.Status != e.Running {
			return changed()
		}
		b.change.Action = e.Complete
		if result.Outcome == p.Failed {
			b.change.Action = e.Refused
		}
		b.change.Result = canonical
		return s.repo.Apply(ctx, b.change)
	})
	if err == nil && conflict {
		return changed()
	}
	return err
}
