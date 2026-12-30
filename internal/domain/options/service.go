package options

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
)

type Repository interface {
	Stored(ctx context.Context) (map[string]bool, error)
	// StoredHeld is Stored that also keeps every option as it is until the
	// caller's transaction ends.
	StoredHeld(ctx context.Context) (map[string]bool, error)
	WithWriteLock(ctx context.Context, fn func(context.Context) error) error
	Set(ctx context.Context, key string, enabled bool, userID *id.ID) error
}

type State struct {
	Key              string
	Label            string
	Layer            Layer
	Enabled          bool
	EnabledByDefault bool
	DependsOn        []string
}

type Service struct {
	declared []Declared
	repo     Repository
	events   eventlog.Writer
}

func NewService(declared []Declared, repo Repository, events eventlog.Writer) *Service {
	return &Service{declared: slices.Clone(declared), repo: repo, events: events}
}

func (s *Service) List(ctx context.Context) ([]State, error) {
	effective, err := s.EnabledKeys(ctx)
	if err != nil {
		return nil, err
	}
	return s.states(effective), nil
}

// EnabledKeys reads the effective state of all declared options in one lookup.
func (s *Service) EnabledKeys(ctx context.Context) (map[string]bool, error) {
	if snapshot, ok := ctx.Value(snapshotKey{}).(*snapshot); ok && snapshot != nil && slices.Equal(snapshot.fields.service.declared, s.declared) {
		return maps.Clone(snapshot.enabled), nil
	}
	if len(s.declared) == 0 {
		return map[string]bool{}, nil
	}
	stored, err := s.repo.Stored(ctx)
	if err != nil {
		return nil, err
	}
	return Effective(s.declared, stored), nil
}

func (s *Service) Enabled(ctx context.Context, key string) (bool, error) {
	if s.find(key) == nil {
		return false, apperror.NewOptionNotFound(key)
	}
	effective, err := s.EnabledKeys(ctx)
	if err != nil {
		return false, err
	}
	return effective[key], nil
}

// Hold reports whether the option is enabled and keeps it so until the caller's
// transaction ends: an option that is being changed is waited for, and a
// later change waits for the caller. Use it for what is only right with the
// option in this state, such as goods put where it lets them be.
func (s *Service) Hold(ctx context.Context, key string) (bool, error) {
	if s.find(key) == nil {
		return false, apperror.NewOptionNotFound(key)
	}
	stored, err := s.repo.StoredHeld(ctx)
	if err != nil {
		return false, err
	}
	return Effective(s.declared, stored)[key], nil
}

func (s *Service) Set(ctx context.Context, key string, enabled bool, user *id.ID) ([]State, error) {
	var result []State
	err := s.repo.WithWriteLock(ctx, func(ctx context.Context) error {
		opt := s.find(key)
		if opt == nil {
			return apperror.NewOptionNotFound(key)
		}
		stored, err := s.repo.Stored(ctx)
		if err != nil {
			return err
		}
		before := Effective(s.declared, stored)
		if err := s.checkChange(opt, enabled, before); err != nil {
			return err
		}
		if value, ok := stored[key]; before[key] == enabled && (!ok || value == enabled) {
			result = s.states(before)
			return nil
		}

		if check := opt.settings.canEnable; check != nil && !before[key] && enabled {
			if err := check(ctx); err != nil {
				return err
			}
		}
		if check := opt.settings.canDisable; check != nil && before[key] && !enabled {
			if err := check(ctx); err != nil {
				return err
			}
		}
		if err := s.repo.Set(ctx, key, enabled, user); err != nil {
			return err
		}
		next := make(map[string]bool, len(stored)+1)
		maps.Copy(next, stored)
		next[key] = enabled
		changed := []*Option{opt}
		if enabled {
			// Compare against the whole tentative state before suppressing any
			// implicit activation, including those further down a chain.
			tentative := Effective(s.declared, next)
			for _, decl := range s.declared {
				child := decl.Option.Key()
				if child == key || before[child] || !tentative[child] {
					continue
				}
				if err := s.repo.Set(ctx, child, false, user); err != nil {
					return err
				}
				next[child] = false
				changed = append(changed, decl.Option)
			}
		}

		after := Effective(s.declared, next)
		for _, changedOption := range changed {
			k := changedOption.Key()
			if err := s.writeEvent(ctx, changedOption, before[k], after[k], user); err != nil {
				return err
			}
		}
		result = s.states(after)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Service) find(key string) *Option {
	for _, decl := range s.declared {
		if decl.Option.Key() == key {
			return decl.Option
		}
	}
	return nil
}

func (s *Service) states(effective map[string]bool) []State {
	result := make([]State, 0, len(s.declared))
	for _, decl := range s.declared {
		opt := decl.Option
		deps := make([]string, 0, len(opt.settings.dependsOn))
		for _, dep := range opt.settings.dependsOn {
			deps = append(deps, dep.Key())
		}
		result = append(result, State{
			Key: opt.Key(), Label: opt.Label(), Layer: decl.Layer,
			Enabled: effective[opt.Key()], EnabledByDefault: opt.EnabledByDefault(), DependsOn: deps,
		})
	}
	return result
}

func (s *Service) checkChange(opt *Option, enabled bool, before map[string]bool) error {
	var blocked []string
	for _, decl := range s.declared {
		other := decl.Option
		if enabled && !before[other.Key()] && slices.Contains(opt.settings.dependsOn, other) {
			blocked = append(blocked, other.Key())
		}
		if !enabled && before[other.Key()] && slices.Contains(other.settings.dependsOn, opt) {
			blocked = append(blocked, other.Key())
		}
	}
	if len(blocked) == 0 {
		return nil
	}
	if enabled {
		return apperror.NewOptionDependencyDisabled(blocked)
	}
	return apperror.NewOptionDependentsEnabled(blocked)
}

func (s *Service) writeEvent(ctx context.Context, opt *Option, from, to bool, user *id.ID) error {
	status := "выключена"
	if to {
		status = "включена"
	}
	event := eventlog.Event{
		Category: eventlog.CategorySystem, Severity: eventlog.SeverityInfo,
		EventType: eventlog.EventSystemOptionChanged, Source: "api",
		Message: fmt.Sprintf("Опция «%s»: %s", opt.Label(), status),
		Details: map[string]any{"key": opt.Key(), "from": from, "to": to},
	}
	if user != nil {
		event.UserID = user.String()
	}
	return s.events.Write(ctx, event)
}
