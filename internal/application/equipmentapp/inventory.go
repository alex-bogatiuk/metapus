package equipmentapp

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	e "github.com/alex-bogatiuk/metapus/internal/domain/equipment"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
)

var (
	ErrWork      = errors.New("equipment signal")
	ErrStopping  = errors.New("equipment relay is stopping")
	physicalKey  = regexp.MustCompile("^[0-9a-f]{64}$")
	agentVersion = regexp.MustCompile("^[0-9]{1,5}[.][0-9]{1,5}[.][0-9]{1,5}$")
)

func (s *Service) withContacts(ctx context.Context, place id.ID) ([]e.Place, error) {
	places, err := s.places(ctx, place, false)
	if err != nil {
		return nil, err
	}
	var agents []id.ID
	for _, w := range places {
		if !id.IsNil(w.ActiveAgent) {
			agents = append(agents, w.ActiveAgent)
		}
	}
	if len(agents) == 0 {
		return places, nil
	}
	var latest map[id.ID]e.Contact
	if s.contacts != nil {
		tid, err := id.Parse(tenant.GetTenantID(ctx))
		if err != nil {
			return nil, denied()
		}
		latest, err = s.contacts.Latest(ctx, tid, agents)
		if err != nil {
			return nil, err
		}
	}
	manage := allowed(appctx.GetUser(ctx), auth.PermissionEquipmentManage)
	for i, w := range places {
		c := latest[w.ActiveAgent]
		places[i].Online = c.Online(s.now())
		places[i].Contact = c
		if !manage {
			places[i].ActiveAgent = id.Nil()
		}
	}
	return places, nil
}

// Wait records only connectivity in the metadata database. A heartbeat
// never grants a right to issue commands or change a binding.
func (s *Service) Wait(ctx context.Context, tid, token, version string) error {
	if s.sessions == nil || s.contacts == nil {
		return denied()
	}
	now := s.now().UTC()
	session, err := s.sessions.Verify(token, tid, now)
	if err != nil {
		return denied()
	}
	if !agentVersion.MatchString(version) {
		return apperror.NewValidation("Проверьте версию агента")
	}
	uid, err := id.Parse(tid)
	if err != nil {
		return denied()
	}
	var wake, stop <-chan struct{}
	if s.Signals != nil {
		var release func()
		wake, release = s.Signals.Subscribe(tid, session.WorkplaceID)
		defer release()
		stop = s.Signals.Done()
	}
	if err = s.contacts.Observe(ctx, e.Contact{TenantID: uid, AgentID: session.AgentID, LastSeen: now, Version: version}); err != nil {
		return err
	}
	timer := time.NewTimer(min(25*time.Second, session.ExpiresAt.Sub(now)))
	defer timer.Stop()
	select {
	case <-wake:
		return ErrWork
	case <-stop:
		return ErrStopping
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Inventory is a complete snapshot. Only exact, compiled-in driver
// contracts can become candidates. An incompatible driver withdraws its
// old binding, even if the device serial is unchanged.
func (s *Service) Inventory(ctx context.Context, token string, in p.Inventory) error {
	if s.sessions == nil {
		return denied()
	}
	session, err := s.sessions.Verify(token, tenant.GetTenantID(ctx), s.now())
	if err != nil {
		return denied()
	}
	if in.ProtocolVersion != p.ProtocolVersion || in.Devices == nil || len(in.Devices) > p.MaxDevices {
		return apperror.NewValidation("Проверьте версию протокола и список устройств")
	}
	seen := make(map[string]bool)
	var current []e.Device
	for _, d := range in.Devices {
		if !physicalKey.MatchString(d.PhysicalKey) || seen[d.PhysicalKey] || d.Version < 1 ||
			(d.Adapter != p.EmulatedPrinter && d.Adapter != p.EmulatedRegister) {
			return apperror.NewValidation("Проверьте данные устройства")
		}
		seen[d.PhysicalKey] = true
		caps := p.Capabilities(d.Adapter, d.Version)
		if len(caps) == 0 {
			continue
		}
		current = append(current, e.Device{WorkplaceID: session.WorkplaceID, PhysicalKey: d.PhysicalKey,
			Adapter: d.Adapter + "@" + strconv.Itoa(d.Version), Capabilities: caps, State: e.Candidate})
	}
	return s.transact(ctx, true, func(ctx context.Context) error {
		places, err := s.repo.Places(ctx, id.Nil(), session.WorkplaceID, true)
		if err != nil {
			return err
		}
		if len(places) != 1 || !places[0].Enabled || places[0].ActiveAgent != session.AgentID {
			return denied()
		}
		a, err := s.repo.Installation(ctx, session.AgentID, false)
		if err != nil {
			return err
		}
		if a.Status != "active" || a.Generation != session.Generation || a.WorkplaceID != session.WorkplaceID || !s.now().Before(session.ExpiresAt) {
			return denied()
		}
		return s.syncDevices(ctx, session.WorkplaceID, current)
	})
}

func (s *Service) syncDevices(ctx context.Context, place id.ID, current []e.Device) error {
	prior, err := s.repo.Devices(ctx, place, true)
	if err != nil {
		return err
	}
	for _, old := range prior {
		idx := slices.IndexFunc(current, func(d e.Device) bool {
			return d.PhysicalKey == old.PhysicalKey && d.Adapter == old.Adapter && slices.Equal(d.Capabilities, old.Capabilities)
		})
		if idx >= 0 {
			current = slices.Delete(current, idx, idx+1)
			continue
		}
		if err = s.repo.SetDeviceState(ctx, old, e.Disabled); err != nil {
			return err
		}
		if err = s.audit(ctx, "device_removed", old.ID); err != nil {
			return err
		}
	}
	for _, d := range current {
		d.ID = id.New()
		if err = s.repo.RegisterDevice(ctx, d); err != nil {
			return err
		}
		if err = s.audit(ctx, "device_discovered", d.ID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) Devices(ctx context.Context, place id.ID) ([]e.Device, error) {
	if id.IsNil(place) {
		return nil, denied()
	}
	if _, err := s.places(ctx, place, false); err != nil {
		return nil, err
	}
	devices, err := s.repo.Devices(ctx, place, false)
	if err != nil {
		return nil, err
	}
	if !allowed(appctx.GetUser(ctx), auth.PermissionEquipmentManage) {
		devices = slices.DeleteFunc(devices, func(d e.Device) bool { return d.State != e.Active })
		for i := range devices {
			devices[i].PhysicalKey = ""
		}
	}
	return devices, nil
}

func (s *Service) DecideDevice(ctx context.Context, place, uid id.ID, version int64, approve bool) error {
	if id.IsNil(place) || version < 1 {
		return apperror.NewValidation("Укажите место и версию устройства")
	}
	return s.transact(ctx, approve, func(ctx context.Context) error {
		places, err := s.places(ctx, place, true)
		if err != nil {
			return err
		}
		devices, err := s.repo.Devices(ctx, place, true)
		if err != nil {
			return err
		}
		for _, d := range devices {
			if d.ID != uid {
				continue
			}
			if d.SettingsVersion != version {
				return apperror.NewConcurrentModification("equipment_device", uid)
			}
			next, action := e.Disabled, "device_disabled"
			if approve {
				if d.State != e.Candidate || !places[0].Enabled || id.IsNil(places[0].ActiveAgent) {
					return apperror.NewConflict("Устройство недоступно для подтверждения")
				}
				next, action = e.Active, "device_approved"
			}
			if err = s.repo.SetDeviceState(ctx, d, next); err != nil {
				return err
			}
			return s.audit(ctx, action, uid)
		}
		return apperror.NewNotFound("equipment device", uid)
	})
}
