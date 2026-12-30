package equipmentapp

import (
	"context"
	"regexp"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/application/command"
	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	e "github.com/alex-bogatiuk/metapus/internal/domain/equipment"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
)

type Delivery struct {
	Executor   *command.Executor
	Principals *readaccess.PrincipalLoader
	Reads      *readaccess.Service
	Fields     *options.Fields
	Signals    e.Signals
}

func (s *Service) notify(ctx context.Context, place id.ID) {
	if s.Signals != nil {
		s.Signals.Publish(ctx, tenant.GetTenantID(ctx), place)
	}
}

func canProbe(ctx context.Context, w e.Place) (id.ID, error) {
	uid, err := principal(ctx, false)
	if err != nil {
		return id.Nil(), err
	}
	if !allowed(appctx.GetUser(ctx), auth.PermissionEquipmentDiagnose) || !slices.Contains(w.Users, uid) {
		return id.Nil(), apperror.NewForbidden("Нет права проверки на этом рабочем месте")
	}
	if err = security.GetDataScope(ctx).CanMutate(); err != nil {
		return id.Nil(), err
	}
	visible, err := organizations(ctx, []id.ID{w.OrganizationID})
	if err != nil {
		return id.Nil(), err
	}
	if !visible[w.OrganizationID] {
		return id.Nil(), apperror.NewForbidden("Организация недоступна")
	}
	return uid, nil
}

func changed() error {
	return apperror.NewConflict("Проверьте назначение, устройство и состояние попытки")
}

func (s *Service) lockedPlace(ctx context.Context, place id.ID) (e.Place, error) {
	if id.IsNil(place) {
		return e.Place{}, changed()
	}
	rows, err := s.repo.Places(ctx, id.Nil(), place, true)
	if err != nil {
		return e.Place{}, err
	}
	if len(rows) != 1 {
		return e.Place{}, changed()
	}
	return rows[0], nil
}

func (s *Service) target(ctx context.Context, w e.Place, device id.ID, version int64, operation string) (e.Device, error) {
	if !w.Enabled || id.IsNil(w.ActiveAgent) {
		return e.Device{}, changed()
	}
	list, err := s.repo.Devices(ctx, w.ID, true)
	if err != nil {
		return e.Device{}, err
	}
	for _, d := range list {
		if d.ID == device && d.State == e.Active && d.SettingsVersion == version && slices.Contains(d.Capabilities, operation+"@1") {
			return d, nil
		}
	}
	return e.Device{}, changed()
}

var probeKey = regexp.MustCompile("^[!-~]{1,200}$")

// Check authorizes the current binding even on a replay. The durable
// command and queue row share the outer tenant transaction.
func (s *Service) Check(ctx context.Context, place, device id.ID, binding, settings int64, key string) (id.ID, error) {
	return s.enqueueRead(ctx, place, device, binding, settings, key, p.DeviceStatus, []byte("{}"))
}

// CheckMarking queues a diagnostic read on a bound bench register.
func (s *Service) CheckMarking(ctx context.Context, place, device id.ID, binding, settings int64, key string, m p.MarkingRequest) (id.ID, error) {
	payload, err := json.Marshal(m)
	if err != nil {
		return id.Nil(), err
	}
	return s.enqueueRead(ctx, place, device, binding, settings, key, p.MarkingCheck, payload)
}
func (s *Service) enqueueRead(ctx context.Context, place, device id.ID, binding, settings int64, key, operation string, payload []byte) (id.ID, error) {
	if !probeKey.MatchString(key) || binding < 1 || settings < 1 || id.IsNil(device) || id.IsNil(place) {
		return id.Nil(), apperror.NewValidation("Проверьте цель и Idempotency-Key")
	}
	var job id.ID
	err := s.transact(ctx, true, func(ctx context.Context) error {
		w, err := s.lockedPlace(ctx, place)
		if err != nil {
			return err
		}
		user, err := canProbe(ctx, w)
		if err != nil {
			return err
		}
		if w.Version != binding {
			return changed()
		}
		if _, err = s.target(ctx, w, device, settings, operation); err != nil {
			return err
		}
		req := p.Claim{DeviceID: device, BindingVersion: binding, Operation: operation, SchemaVersion: 1, EffectClass: p.Read, Payload: payload}
		fp, err := req.ComputeFingerprint()
		if err != nil {
			return err
		}
		request, err := command.Fingerprint(struct {
			Place       id.ID
			Fingerprint string
			Settings    int64
		}{place, fp, settings})
		if err != nil {
			return err
		}
		meta := command.Metadata{ScopeType: "user", ScopeID: user.String(), Operation: "equipment." + operation, IdempotencyKey: key, RequestFingerprint: request}
		out, err := s.Executor.Execute(ctx, meta, func(ctx context.Context) (command.Result, error) {
			duration, _, err := p.Limits(operation)
			if err != nil {
				return command.Result{}, err
			}
			j := e.Job{ID: id.New(), InitiatorID: user, Owner: "platform", BusinessKey: operation + "/" + user.String() + "/" + key, WorkplaceID: place, DeviceID: device,
				BindingVersion: w.Version, SettingsVersion: settings, Operation: req.Operation, SchemaVersion: 1, Effect: e.Read, Fingerprint: fp, StartBefore: s.now().UTC().Add(duration)}
			uid, err := s.repo.Enqueue(ctx, j, req.Payload)
			return command.Result{Outcome: "queued", ResourceType: "equipment_job", ResourceID: uid.String()}, err
		})
		if err != nil {
			return command.ClientError(key, err)
		}
		job, err = id.Parse(out.Result.ResourceID)
		return err
	})
	if err == nil {
		s.notify(ctx, place)
	}
	return job, err
}

func probe(j e.State) bool {
	return j.Owner == "platform" && (j.Operation == p.DeviceStatus || j.Operation == p.MarkingCheck) && j.Effect == e.Read && j.SchemaVersion == 1
}

func (s *Service) Cancel(ctx context.Context, job id.ID, version int64) error {
	var place id.ID
	err := s.transact(ctx, false, func(ctx context.Context) error {
		j, err := s.repo.State(ctx, job)
		if err != nil {
			return err
		}
		if !probe(j) {
			return apperror.NewNotFound("equipment job", job)
		}
		place = j.WorkplaceID
		w, err := s.lockedPlace(ctx, place)
		if err != nil {
			return err
		}
		actor, err := canProbe(ctx, w)
		if err != nil {
			return err
		}
		if actor != j.InitiatorID && !allowed(appctx.GetUser(ctx), auth.PermissionEquipmentManage) {
			return apperror.NewForbidden("Нет права отменить задание")
		}
		j, err = s.repo.State(ctx, job)
		if err != nil {
			return err
		}
		if j.Version != version {
			return changed()
		}
		c := e.Change{Action: e.Cancel, JobID: job, Version: version, UserID: actor, CorrelationID: id.New()}
		if j.Status == e.Claimed || j.Status == e.Running {
			a, err := s.repo.Attempt(ctx, job, id.Nil())
			if err != nil {
				return err
			}
			c.AttemptID = a.ID
		}
		return s.repo.Apply(ctx, c)
	})
	if err == nil {
		s.notify(ctx, place)
	}
	return err
}
