package settings

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// GroupState is a declared group with the values that apply to the tenant.
type GroupState struct {
	GroupDefinition
	Version int
	Fields  []metadata.FieldDef
	Values  json.RawMessage
}

// GroupService shows and changes the declared groups of the tenant.
type GroupService struct {
	groups []DeclaredGroup
	events eventlog.Writer
}

// NewGroupService serves groups; events receives an entry for every change.
func NewGroupService(groups []DeclaredGroup, events eventlog.Writer) *GroupService {
	return &GroupService{groups: slices.Clone(groups), events: events}
}

// List returns every group in the order of declaration.
func (s *GroupService) List(ctx context.Context) ([]GroupState, error) {
	states := make([]GroupState, 0, len(s.groups))
	for _, group := range s.groups {
		state, err := readGroup(ctx, group)
		if err != nil {
			return nil, err
		}
		states = append(states, state)
	}
	return states, nil
}

func readGroup(ctx context.Context, group DeclaredGroup) (GroupState, error) {
	store, err := group.storage()
	if err != nil {
		return GroupState{}, err
	}
	stored, err := store.Load(ctx, group.Definition().Key)
	if err != nil {
		return GroupState{}, err
	}
	values, err := group.effective(stored.Values)
	if err != nil {
		return GroupState{}, err
	}
	return GroupState{GroupDefinition: group.Definition(), Version: stored.Version, Fields: group.Fields(), Values: values}, nil
}

// Set replaces the values of a group if nobody changed them since version,
// and records the change in the event log in the same transaction.
func (s *GroupService) Set(ctx context.Context, key string, sent json.RawMessage, version int) (GroupState, error) {
	i := slices.IndexFunc(s.groups, func(g DeclaredGroup) bool { return g.Definition().Key == key })
	if i < 0 {
		return GroupState{}, apperror.NewNotFound("settings", key)
	}
	group := s.groups[i]
	store, err := group.storage()
	if err != nil {
		return GroupState{}, err
	}
	txm, err := tenant.GetTxManager(ctx)
	if err != nil {
		return GroupState{}, apperror.NewInternal(err)
	}
	var state GroupState
	err = txm.RunInTransaction(ctx, func(ctx context.Context) error {
		values, targets, err := group.accept(ctx, sent)
		if err != nil {
			return err
		}
		references := group.References()
		slices.SortFunc(references, func(a, b Reference) int { // one lock order for concurrent writers
			if c := strings.Compare(a.Type, b.Type); c != 0 {
				return c
			}
			x, y := targets[a.Field], targets[b.Field]
			return bytes.Compare(x[:], y[:])
		})
		for _, ref := range references {
			if target := targets[ref.Field]; !id.IsNil(target) {
				if err := store.LockReference(ctx, ref, target); err != nil {
					return err
				}
			}
		}
		if state, err = readGroup(ctx, group); err != nil {
			return err
		}
		if state.Version != version {
			return apperror.NewConcurrentModification("settings", key)
		}
		if bytes.Equal(state.Values, values) {
			return nil
		}
		if err := store.Save(ctx, key, values, version); err != nil {
			return err
		}
		if err := s.record(ctx, group, state.Values, values); err != nil {
			return err
		}
		state.Values, state.Version = values, version+1
		return nil
	})
	if err != nil {
		return GroupState{}, err
	}
	return state, nil
}

// record writes the changed fields with their old and new values.
func (s *GroupService) record(ctx context.Context, group DeclaredGroup, before, after json.RawMessage) error {
	var from, to map[string]any
	if err := json.Unmarshal(before, &from); err != nil {
		return fmt.Errorf("compare settings: %w", err)
	}
	if err := json.Unmarshal(after, &to); err != nil {
		return fmt.Errorf("compare settings: %w", err)
	}
	var changed []map[string]any
	for _, field := range group.Fields() {
		if from[field.Name] != to[field.Name] {
			changed = append(changed, map[string]any{"field": field.Name, "label": field.Label, "from": from[field.Name], "to": to[field.Name]})
		}
	}
	def := group.Definition()
	return s.events.Write(ctx, eventlog.Event{
		Category: eventlog.CategorySystem, Severity: eventlog.SeverityInfo,
		EventType: eventlog.EventSystemSettingsChanged, Source: "api", UserID: appctx.GetUserID(ctx),
		Message: fmt.Sprintf("Настройки «%s» изменены", def.Label),
		Details: map[string]any{"key": def.Key, "changes": changed},
	})
}
