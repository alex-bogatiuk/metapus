package options

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewOptionRejectsMisuse(t *testing.T) {
	dep := NewOption("parent", "Родитель")
	for _, key := range []string{"Upper", "1first", "two__words", "trailing_", strings.Repeat("a", 65)} {
		t.Run(key, func(t *testing.T) {
			require.PanicsWithValue(t, fmt.Sprintf("option %q: invalid key", key), func() {
				NewOption(key, "Опция")
			})
		})
	}
	tests := []struct {
		name  string
		label string
		give  []Setting
		want  string
	}{
		{"empty label", "", nil, "empty label"},
		{"blank label", " \t\n", nil, "empty label"},
		{"nil setting", "Опция", []Setting{nil}, "nil setting"},
		{"nil dependency", "Опция", []Setting{DependsOn(nil)}, "nil dependency"},
		{"duplicate in one call", "Опция", []Setting{DependsOn(dep, dep)}, `duplicate dependency "parent"`},
		{"duplicate across calls", "Опция", []Setting{DependsOn(dep), DependsOn(dep)}, `duplicate dependency "parent"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.PanicsWithValue(t, `option "child": `+tt.want, func() {
				NewOption("child", tt.label, tt.give...)
			})
		})
	}
	t.Run("dependency slices are independent", func(t *testing.T) {
		deps := []*Option{dep}
		setting := DependsOn(deps...)
		opt := NewOption("child", "Опция", setting)
		deps[0] = nil
		opt.DependsOn()[0] = nil
		require.Equal(t, []*Option{dep}, opt.DependsOn())
		require.Equal(t, []*Option{dep}, NewOption("another", "Ещё", setting).DependsOn())
	})
}

func TestEffective(t *testing.T) {
	a := NewOption("a", "A", EnabledByDefault())
	b := NewOption("b", "B", EnabledByDefault(), DependsOn(a))
	c := NewOption("c", "C", DependsOn(b))
	declared := []Declared{{a, LayerBase}, {b, LayerAddOn}, {c, LayerAddOn}}
	tests := []struct {
		name string
		give map[string]bool
		want map[string]bool
	}{
		{"defaults", nil, map[string]bool{"a": true, "b": true, "c": false}},
		{"stored override and unknown key", map[string]bool{"c": true, "unknown": true}, map[string]bool{"a": true, "b": true, "c": true}},
		{"disabled parent propagates through chain", map[string]bool{"a": false, "b": true, "c": true}, map[string]bool{"a": false, "b": false, "c": false}},
		{"disabled middle of chain", map[string]bool{"b": false, "c": true}, map[string]bool{"a": true, "b": false, "c": false}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, Effective(declared, tt.give))
		})
	}
}
