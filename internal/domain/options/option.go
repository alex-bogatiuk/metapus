// Package options defines the functional options declared by the platform and configurations.
package options

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var _optionKey = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

// Option is an immutable descriptor. Tenant state is stored separately.
type Option struct {
	label    string
	settings optionSettings
}

type optionSettings struct {
	key              string
	enabledByDefault bool
	dependsOn        []*Option
	canEnable        func(context.Context) error
	canDisable       func(context.Context) error
}

// Setting configures an option descriptor at construction time.
type Setting func(*optionSettings)

func NewOption(key, label string, settings ...Setting) *Option {
	if len(key) > 64 || !_optionKey.MatchString(key) {
		panic(fmt.Sprintf("option %q: invalid key", key))
	}
	if strings.TrimSpace(label) == "" {
		panic(fmt.Sprintf("option %q: empty label", key))
	}
	opt := &Option{label: label, settings: optionSettings{key: key}}
	for _, setting := range settings {
		if setting == nil {
			panic(fmt.Sprintf("option %q: nil setting", key))
		}
		setting(&opt.settings)
	}
	return opt
}

func EnabledByDefault() Setting {
	return func(s *optionSettings) { s.enabledByDefault = true }
}

func DependsOn(opts ...*Option) Setting {
	deps := slices.Clone(opts)
	return func(s *optionSettings) {
		for _, dep := range deps {
			if dep == nil {
				panic(fmt.Sprintf("option %q: nil dependency", s.key))
			}
			if slices.Contains(s.dependsOn, dep) {
				panic(fmt.Sprintf("option %q: duplicate dependency %q", s.key, dep.Key()))
			}
			s.dependsOn = append(s.dependsOn, dep)
		}
	}
}

// CanEnable checks a prerequisite inside the same lock as the change.
func CanEnable(check func(context.Context) error) Setting {
	return func(s *optionSettings) {
		if check == nil || s.canEnable != nil {
			panic(fmt.Sprintf("option %q: one check before it is enabled is expected", s.key))
		}
		s.canEnable = check
	}
}

// CanDisable lets check refuse to switch the option off, for example while the
// objects it adds still hold something. It runs in the transaction of the
// change with the other changes of options and every holder (Service.Hold)
// waiting; its error rolls the change back and reaches the user as it is.
func CanDisable(check func(context.Context) error) Setting {
	return func(s *optionSettings) {
		if check == nil || s.canDisable != nil {
			panic(fmt.Sprintf("option %q: one check before it is disabled is expected", s.key))
		}
		s.canDisable = check
	}
}

func (o *Option) Key() string            { return o.settings.key }
func (o *Option) Label() string          { return o.label }
func (o *Option) EnabledByDefault() bool { return o.settings.enabledByDefault }
func (o *Option) DependsOn() []*Option   { return slices.Clone(o.settings.dependsOn) }

type Layer string

const (
	LayerPlatform Layer = "platform"
	LayerBase     Layer = "base"
	LayerAddOn    Layer = "addon"
)

type Declared struct {
	Option *Option
	Layer  Layer
}

// Effective evaluates options in declaration order, with dependencies first.
func Effective(declared []Declared, stored map[string]bool) map[string]bool {
	effective := make(map[string]bool, len(declared))
	for _, decl := range declared {
		opt := decl.Option
		enabled, ok := stored[opt.Key()]
		if !ok {
			enabled = opt.EnabledByDefault()
		}
		for _, dep := range opt.settings.dependsOn {
			enabled = enabled && effective[dep.Key()]
		}
		effective[opt.Key()] = enabled
	}
	return effective
}
