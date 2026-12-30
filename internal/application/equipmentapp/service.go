// Package equipmentapp authorizes workplace and installation operations.
// HTTP authentication and tenant binding precede this service.
package equipmentapp

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	e "github.com/alex-bogatiuk/metapus/internal/domain/equipment"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
)

type Sessions interface {
	Sign(e.Session) (string, error)
	Verify(token, tenant string, now time.Time) (e.Session, error)
}

type Service struct {
	Delivery
	contacts e.Contacts
	repo     e.Bindings
	options  *options.Service
	events   eventlog.Writer
	sessions Sessions
	now      func() time.Time
}

func New(repo e.Bindings, opts *options.Service, events eventlog.Writer, sessions Sessions, contacts e.Contacts, now func() time.Time) *Service {
	return &Service{contacts: contacts, repo: repo, options: opts, events: events, sessions: sessions, now: now}
}

func (s *Service) transact(ctx context.Context, requireEnabled bool, fn func(context.Context) error) error {
	if tenant.GetTenantID(ctx) == "" {
		return denied()
	}
	return tenant.ContextTxManager{}.RunInTransaction(ctx, func(ctx context.Context) error {
		if requireEnabled {
			enabled, err := s.options.Hold(ctx, e.OptionKey)
			if err != nil {
				return err
			}
			if !enabled {
				return apperror.NewOptionDisabled(e.OptionKey, "Подключаемое оборудование", "Оборудование")
			}
		}
		return fn(ctx)
	})
}

func (s *Service) audit(ctx context.Context, action string, object id.ID) error {
	return s.events.Write(ctx, eventlog.Event{Category: eventlog.CategorySecurity, Severity: eventlog.SeverityInfo,
		EventType: eventlog.EventType("equipment." + action), Source: "api", UserID: appctx.GetUserID(ctx),
		Message: "equipment." + action, Details: map[string]any{"objectId": object.String()}})
}

func allowed(u *appctx.UserContext, permission string) bool {
	return u != nil && (appctx.IsSystemAdmin(u) || slices.Contains(u.Permissions, permission))
}

func principal(ctx context.Context, write bool) (id.ID, error) {
	u := appctx.GetUser(ctx)
	if u == nil || u.TenantID == "" || u.TenantID != tenant.GetTenantID(ctx) {
		return id.Nil(), denied()
	}
	uid, err := id.Parse(u.UserID)
	if err != nil || id.IsNil(uid) {
		return id.Nil(), denied()
	}
	if write {
		if !allowed(u, auth.PermissionEquipmentManage) {
			return id.Nil(), apperror.NewForbidden("Нет права управления оборудованием")
		}
		if err := security.GetDataScope(ctx).CanMutate(); err != nil {
			return id.Nil(), err
		}
	} else if !allowed(u, auth.PermissionEquipmentRead) {
		return id.Nil(), apperror.NewForbidden("Нет права просмотра оборудования")
	}
	return uid, nil
}

// Use both organization dimensions and the catalog reader (including CEL).
func organizations(ctx context.Context, ids []id.ID) (map[id.ID]bool, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, apperror.NewForbidden("Недоступна проверка организаций")
	}
	rows, err := reads.ReadIDs(ctx, "organization", ids)
	if err != nil {
		return nil, err
	}
	out := make(map[id.ID]bool, len(rows))
	scope := security.GetDataScope(ctx)
	for _, row := range rows {
		out[row.ID] = scope.CanAccessRecord("organization", map[string]string{security.DimOrganization: row.ID.String()})
	}
	return out, nil
}

func (s *Service) places(ctx context.Context, place id.ID, write bool) ([]e.Place, error) {
	user, err := principal(ctx, write)
	if err != nil {
		return nil, err
	}
	manage := allowed(appctx.GetUser(ctx), auth.PermissionEquipmentManage)
	if manage {
		user = id.Nil()
	}
	rows, err := s.repo.Places(ctx, user, place, write)
	if err != nil {
		return nil, err
	}
	ids := make([]id.ID, 0, len(rows))
	for _, p := range rows {
		ids = append(ids, p.OrganizationID)
	}
	visible, err := organizations(ctx, ids)
	if err != nil {
		return nil, err
	}
	result := make([]e.Place, 0, len(rows))
	for _, p := range rows {
		if !visible[p.OrganizationID] {
			continue
		}
		if !manage {
			p.Users = nil
			p.PendingAgent = id.Nil()
			p.PendingPairing = id.Nil()
		}
		result = append(result, p)
	}
	if !id.IsNil(place) && len(result) != 1 {
		return nil, apperror.NewNotFound("equipment workplace", place)
	}
	return result, nil
}

func (s *Service) Places(ctx context.Context, place id.ID) ([]e.Place, error) {
	return s.withContacts(ctx, place)
}

func (s *Service) Users(ctx context.Context, search string, ids []id.ID) ([]e.UserCard, error) {
	if _, err := principal(ctx, true); err != nil {
		return nil, err
	}
	search = strings.TrimSpace(search)
	if len(search) > 128 || len(ids) > 500 {
		return nil, apperror.NewValidation("Проверьте параметры поиска пользователей")
	}
	return s.repo.Users(ctx, search, ids)
}

func (s *Service) Save(ctx context.Context, p e.Place) (e.Place, error) {
	p.Code, p.Name = strings.TrimSpace(p.Code), strings.TrimSpace(p.Name)
	if p.Code == "" || p.Name == "" || len(p.Code) > 128 || len(p.Name) > 512 || len(p.Users) > 500 || p.Users == nil ||
		id.IsNil(p.OrganizationID) || p.Version < 0 || id.IsNil(p.ID) != (p.Version == 0) {
		return e.Place{}, apperror.NewValidation("Проверьте реквизиты рабочего места")
	}
	err := s.transact(ctx, true, func(ctx context.Context) error {
		if p.Version == 0 {
			if _, err := principal(ctx, true); err != nil {
				return err
			}
			visible, err := organizations(ctx, []id.ID{p.OrganizationID})
			if err != nil {
				return err
			}
			if !visible[p.OrganizationID] {
				return apperror.NewForbidden("Организация недоступна")
			}
			p.ID = id.New()
			if err = s.repo.CreateWorkplace(ctx, p.Workplace); err != nil {
				return err
			}
		} else {
			existing, err := s.places(ctx, p.ID, true)
			if err != nil {
				return err
			}
			if existing[0].OrganizationID != p.OrganizationID {
				return apperror.NewValidation("Организацию рабочего места изменить нельзя")
			}
			if err = s.repo.InvalidatePairings(ctx, p.ID); err != nil {
				return err
			}
		}
		if err := s.repo.SavePlace(ctx, p); err != nil {
			return err
		}
		rows, err := s.places(ctx, p.ID, true)
		if err != nil {
			return err
		}
		p = rows[0]
		return s.audit(ctx, "workplace_saved", p.ID)
	})
	return p, err
}

// Business jobs need owner-specific authorization, so this projection
// only exposes platform diagnostics and never their sealed data.
func (s *Service) Diagnostics(ctx context.Context, place, after id.ID) ([]e.State, error) {
	if id.IsNil(place) {
		return nil, apperror.NewValidation("Укажите рабочее место")
	}
	if _, err := s.places(ctx, place, false); err != nil {
		return nil, err
	}
	return s.repo.Diagnostics(ctx, place, after)
}

type Diagnostic struct {
	e.State
	Code, DeviceState string
	Marking           *p.MarkingEvidence
}

func (s *Service) Diagnostic(ctx context.Context, job id.ID) (Diagnostic, error) {
	if _, err := principal(ctx, false); err != nil {
		return Diagnostic{}, err
	}
	state, err := s.repo.State(ctx, job)
	if err != nil {
		return Diagnostic{}, err
	}
	if state.Owner != "platform" || (state.Operation != "device.status" && state.Operation != "label.print" && state.Operation != p.MarkingCheck) {
		return Diagnostic{}, apperror.NewNotFound("equipment job", job)
	}
	if _, err = s.places(ctx, state.WorkplaceID, false); err != nil {
		return Diagnostic{}, err
	}
	out := Diagnostic{State: state}
	// A live job can advance between the state and result queries. It
	// has no result yet, so return the snapshot just read.
	switch state.Status {
	case e.Queued, e.Claimed, e.Running, e.Cancelled:
		return out, nil
	case e.Expired:
		out.Code = "start_deadline"
		return out, nil
	}
	raw, err := s.repo.DiagnosticResult(ctx, job, state.Version)
	if err != nil {
		return Diagnostic{}, err
	}
	if len(raw) == 0 {
		if state.Status == e.Failed && (state.Operation == p.DeviceStatus || state.Operation == p.MarkingCheck) {
			out.Code = "lease_expired"
		}
		return out, nil
	}
	// Only closed protocol values are public. Never expose a device serial,
	// a driver message, a receipt or a journal record.
	var result p.Result
	if json.UnmarshalStrict(raw, &result) != nil || result.JobID != job || result.Fingerprint != state.Fingerprint || result.Outcome != string(state.Status) {
		return out, nil
	}
	switch result.Code {
	case p.MarkingChecked:
		var m p.MarkingEvidence
		if state.Operation == p.MarkingCheck && json.UnmarshalStrict(result.Result, &m) == nil && m.Fresh(state.CreatedAt, s.now().UTC()) {
			if _, err := id.Parse(m.Reference); err == nil {
				m.PhysicalID = ""
				out.Marking = &m
				out.Code = result.Code
			}
		}
	case p.StatusRead:
		var status p.Status
		if state.Operation == p.DeviceStatus && json.UnmarshalStrict(result.Result, &status) == nil &&
			(status.State == "ready" || status.State == "busy" || status.State == "offline") {
			out.DeviceState = status.State
			out.Code = result.Code
		}
	case p.SpoolAccepted, p.Unavailable, p.Rejected, p.Timeout, p.LostReply, p.Incomplete:
		out.Code = result.Code
	}
	return out, nil
}
