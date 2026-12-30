package v1

import (
	"context"
	"fmt"
	"math"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// DeclareOption adds an option during registration of the platform, a base or an add-on.
func DeclareOption(reg *FactoryRegistry, opt *options.Option) {
	if opt == nil {
		panic("option <nil>: nil descriptor")
	}
	key := opt.Key()
	if key == "" {
		panic("option \"\": use NewOption to create a descriptor")
	}
	if reg == nil {
		panic(fmt.Sprintf("option %q: nil registry", key))
	}
	if reg.declarationsClosed {
		panic(fmt.Sprintf("option %q: registry is closed for option declarations", key))
	}
	var layer options.Layer
	switch reg.layer.Kind {
	case LayerPlatform:
		layer = options.LayerPlatform
	case LayerBase:
		layer = options.LayerBase
	case LayerAddOn:
		layer = options.LayerAddOn
	default:
		panic(fmt.Sprintf("option %q: invalid registration layer %d", key, reg.layer.Kind))
	}
	if reg.declaredOption(key).Option != nil {
		panic(fmt.Sprintf("option %q: duplicate declaration", key))
	}
	for _, dep := range opt.DependsOn() {
		declared := reg.declaredOption(dep.Key())
		if declared.Option != dep || (layer == options.LayerPlatform && declared.Layer != options.LayerPlatform) || (layer == options.LayerBase && declared.Layer == options.LayerAddOn) {
			panic(fmt.Sprintf("option %q: dependency %q must be declared in an eligible layer with the same descriptor", key, dep.Key()))
		}
		if opt.EnabledByDefault() && !dep.EnabledByDefault() {
			panic(fmt.Sprintf("option %q: dependency %q is disabled by default", key, dep.Key()))
		}
	}
	reg.options = append(reg.options, options.Declared{Option: opt, Layer: layer})
}

// DeclaredOptions returns a copy in registration order.
func (r *FactoryRegistry) DeclaredOptions() []options.Declared {
	return slices.Clone(r.options)
}

func (r *FactoryRegistry) declaredOption(key string) options.Declared {
	for _, declared := range r.options {
		if declared.Option.Key() == key {
			return declared
		}
	}
	return options.Declared{}
}

func (a *autoRegistry) setOption(key string, opt *options.Option) {
	switch {
	case opt == nil:
		panic(fmt.Sprintf("entity %q: option <nil>", key))
	case a.registry != nil:
		panic(fmt.Sprintf("entity %q: cannot set option %q after registration", key, opt.Key()))
	case a.functionalOption != nil:
		panic(fmt.Sprintf("entity %q: option %q is already set; cannot set %q", key, a.functionalOption.Key(), opt.Key()))
	}
	a.functionalOption = opt
}

func (a *autoRegistry) optionDescriptor() *options.Option { return a.functionalOption }

func entityOption(reg any) *options.Option {
	if provider, ok := reg.(interface{ optionDescriptor() *options.Option }); ok {
		return provider.optionDescriptor()
	}
	return nil
}

func entityOptionKey(reg any) string {
	if opt := entityOption(reg); opt != nil {
		return opt.Key()
	}
	return ""
}

func (r *FactoryRegistry) checkEntityOption(reg entity.DefinitionProvider) {
	if opt := entityOption(reg); opt != nil && r.declaredOption(opt.Key()).Option != opt {
		panic(fmt.Sprintf("entity %q: option %q must be declared with the same descriptor", reg.EntityDefinition().Key, opt.Key()))
	}
}

// HoldOption returns the function that keeps opt as it is until the caller's
// transaction ends and tells whether it is enabled (options.Service.Hold).
// The option is declared in reg by the time the function is called.
func HoldOption(reg *FactoryRegistry, opt *options.Option) func(context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) {
		return options.NewService(reg.options, postgres.NewOptionsRepo(), nil).Hold(ctx, opt.Key())
	}
}

type optionGate struct {
	opt      *options.Option
	service  *options.Service
	singular string
}

func (a *autoRegistry) optionGate(singular string) optionGate {
	if a.functionalOption == nil {
		return optionGate{}
	}
	if a.registry == nil {
		panic(fmt.Sprintf("option %q: entity is built before it is registered", a.functionalOption.Key()))
	}
	// The gate only reads; changes go through the options routes.
	return optionGate{
		opt: a.functionalOption, singular: singular,
		service: options.NewService(a.registry.options, postgres.NewOptionsRepo(), nil),
	}
}

func (g optionGate) check(ctx context.Context) error {
	if g.opt == nil {
		return nil
	}
	enabled, err := g.service.Enabled(ctx, g.opt.Key())
	if err != nil {
		return err
	}
	if !enabled {
		return apperror.NewOptionDisabled(g.opt.Key(), g.opt.Label(), g.singular)
	}
	return nil
}

func installOptionHook[T any](hooks *domain.HookRegistry[T], gate optionGate) {
	if gate.opt == nil {
		return
	}
	hooks.OnWithPriority(domain.BeforeCreate, math.MinInt, "functional_option", func(ctx context.Context, _ T) error {
		return gate.check(ctx)
	})
}
