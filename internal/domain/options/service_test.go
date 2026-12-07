package options

import (
	"context"
	"maps"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
)

type optionWrite struct {
	key     string
	enabled bool
}

type optionMemory struct {
	t      *testing.T
	stored map[string]bool
	writes []optionWrite
	events []eventlog.Event
	user   id.ID
	locked bool
}

type memoryWriteLock struct{}

func (r *optionMemory) Stored(ctx context.Context) (map[string]bool, error) {
	if r.locked {
		require.Equal(r.t, r, ctx.Value(memoryWriteLock{}))
	}
	if len(r.stored) == 0 {
		return nil, nil
	}
	return maps.Clone(r.stored), nil
}

func (r *optionMemory) WithWriteLock(ctx context.Context, fn func(context.Context) error) error {
	require.False(r.t, r.locked)
	r.locked = true
	defer func() { r.locked = false }()
	return fn(context.WithValue(ctx, memoryWriteLock{}, r))
}

func (r *optionMemory) Set(ctx context.Context, key string, enabled bool, user *id.ID) error {
	require.True(r.t, r.locked)
	require.Equal(r.t, r, ctx.Value(memoryWriteLock{}))
	require.Equal(r.t, &r.user, user)
	r.writes = append(r.writes, optionWrite{key, enabled})
	r.stored[key] = enabled
	return nil
}

func (r *optionMemory) Write(ctx context.Context, event eventlog.Event) error {
	require.True(r.t, r.locked)
	require.Equal(r.t, r, ctx.Value(memoryWriteLock{}))
	r.events = append(r.events, event)
	return nil
}

func (r *optionMemory) WriteBatch(ctx context.Context, events []eventlog.Event) error {
	for _, event := range events {
		if err := r.Write(ctx, event); err != nil {
			return err
		}
	}
	return nil
}

func TestServiceSet(t *testing.T) {
	a := NewOption("a", "A")
	b := NewOption("b", "B", DependsOn(a))
	c := NewOption("c", "C", DependsOn(b))
	d := NewOption("d", "D", DependsOn(c, a))
	declared := []Declared{{a, LayerBase}, {b, LayerAddOn}, {c, LayerAddOn}, {d, LayerAddOn}}
	tests := []struct {
		name       string
		give       map[string]bool
		key        string
		enabled    bool
		wantCode   string
		detail     string
		neighbors  []string
		wantWrites []optionWrite
		wantEvents []map[string]any
	}{
		{name: "disabled parent", key: "b", enabled: true, wantCode: apperror.CodeOptionDependencyDisabled, detail: "dependsOn", neighbors: []string{"a"}},
		{name: "hidden value under disabled parent", give: map[string]bool{"b": true}, key: "b", enabled: true, wantCode: apperror.CodeOptionDependencyDisabled, detail: "dependsOn", neighbors: []string{"a"}},
		{name: "enabled child", give: map[string]bool{"a": true, "b": true, "c": true}, key: "a", wantCode: apperror.CodeOptionDependentsEnabled, detail: "dependents", neighbors: []string{"b"}},
		{name: "parents in declaration order", key: "d", enabled: true, wantCode: apperror.CodeOptionDependencyDisabled, detail: "dependsOn", neighbors: []string{"a", "c"}},
		{name: "children in declaration order", give: map[string]bool{"a": true, "b": true, "c": true, "d": true}, key: "a", wantCode: apperror.CodeOptionDependentsEnabled, detail: "dependents", neighbors: []string{"b", "d"}},
		{name: "default unchanged", key: "a"},
		{name: "enable from default", key: "a", enabled: true,
			wantWrites: []optionWrite{{"a", true}},
			wantEvents: []map[string]any{{"key": "a", "from": false, "to": true}}},
		{name: "stored unchanged", give: map[string]bool{"a": true}, key: "a", enabled: true},
		{name: "unknown", key: "unknown", wantCode: apperror.CodeOptionNotFound},
		{name: "clear hidden value", give: map[string]bool{"b": true}, key: "b",
			wantWrites: []optionWrite{{"b", false}},
			wantEvents: []map[string]any{{"key": "b", "from": false, "to": false}}},
		{name: "suppress implicitly enabled children", give: map[string]bool{"b": true, "c": true}, key: "a", enabled: true,
			wantWrites: []optionWrite{{"a", true}, {"b", false}, {"c", false}},
			wantEvents: []map[string]any{{"key": "a", "from": false, "to": true}, {"key": "b", "from": false, "to": false}, {"key": "c", "from": false, "to": false}}},
		{name: "disable enabled option", give: map[string]bool{"a": true, "b": true}, key: "b",
			wantWrites: []optionWrite{{"b", false}},
			wantEvents: []map[string]any{{"key": "b", "from": true, "to": false}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem := &optionMemory{t: t, stored: make(map[string]bool), user: id.New()}
			maps.Copy(mem.stored, tt.give)
			service := NewService(declared, mem, mem)
			states, err := service.Set(t.Context(), tt.key, tt.enabled, &mem.user)
			if tt.wantCode != "" {
				appErr, ok := apperror.AsAppError(err)
				require.True(t, ok, "%v", err)
				require.Equal(t, tt.wantCode, appErr.Code)
				if tt.detail != "" {
					require.Equal(t, tt.neighbors, appErr.Details[tt.detail])
				}
				require.Nil(t, states)
			} else {
				require.NoError(t, err)
				list, err := service.List(t.Context())
				require.NoError(t, err)
				require.Equal(t, list, states)
			}
			require.Equal(t, tt.wantWrites, mem.writes)
			require.Len(t, mem.events, len(tt.wantEvents))
			for i, want := range tt.wantEvents {
				event := mem.events[i]
				require.Equal(t, want, event.Details)
				require.Equal(t, mem.user.String(), event.UserID)
				require.Equal(t, eventlog.EventSystemOptionChanged, event.EventType)
				require.Equal(t, eventlog.CategorySystem, event.Category)
				require.Equal(t, eventlog.SeverityInfo, event.Severity)
				require.Equal(t, "api", event.Source)
				require.NotEmpty(t, event.Message)
			}
		})
	}
}

// A child enabled by default and never stored stays off when its parent,
// switched off by the tenant, is switched on again.
func TestServiceSetSuppressesDefaultChild(t *testing.T) {
	parent := NewOption("parent", "Parent", EnabledByDefault())
	child := NewOption("child", "Child", EnabledByDefault(), DependsOn(parent))
	mem := &optionMemory{t: t, stored: map[string]bool{"parent": false}, user: id.New()}
	service := NewService([]Declared{{parent, LayerBase}, {child, LayerAddOn}}, mem, mem)

	states, err := service.Set(t.Context(), "parent", true, &mem.user)
	require.NoError(t, err)
	require.Equal(t, []optionWrite{{"parent", true}, {"child", false}}, mem.writes)
	require.True(t, states[0].Enabled)
	require.False(t, states[1].Enabled)
	require.Len(t, mem.events, 2)
	require.Equal(t, map[string]any{"key": "child", "from": false, "to": false}, mem.events[1].Details)
}

func TestServiceEnabledRejectsUnknownKey(t *testing.T) {
	a := NewOption("a", "A")
	mem := &optionMemory{t: t, stored: map[string]bool{}, user: id.New()}
	_, err := NewService([]Declared{{a, LayerBase}}, mem, mem).Enabled(t.Context(), "unknown")
	appErr, ok := apperror.AsAppError(err)
	require.True(t, ok, "%v", err)
	require.Equal(t, apperror.CodeOptionNotFound, appErr.Code)
}
