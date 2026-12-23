package v1

import (
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
)

var _pointKey = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

// Point names a replacement point whose implementation satisfies I.
// The same descriptor can be used in independent registries.
type Point[I any] struct{ key string }

// NewPoint creates a descriptor for an interface and a snake_case key.
func NewPoint[I any](key string) *Point[I] {
	if !_pointKey.MatchString(key) {
		panic(fmt.Sprintf("point %q: invalid key", key))
	}
	if reflect.TypeFor[I]().Kind() != reflect.Interface {
		panic(fmt.Sprintf("point %q: implementation type must be an interface", key))
	}
	return &Point[I]{key: key}
}

type pointRegistration interface {
	descriptor() any
	buildImplementation()
	markResolved()
}

// DeclaredPoint holds a point's implementation in a particular registry.
type DeclaredPoint[I any] struct {
	point          *Point[I]
	implementation I
	wrap           func(I) I
	resolved       bool
}

func (d *DeclaredPoint[I]) descriptor() any { return d.point }

// Get returns the implementation after the registry resolves its points.
func (d *DeclaredPoint[I]) Get() I {
	if !d.resolved {
		panic(fmt.Sprintf("point %q: Get called before points were resolved", d.point.key))
	}
	return d.implementation
}

// DeclarePoint binds point to the base implementation in reg. Only the base
// configuration can declare a point.
func DeclarePoint[I any](reg *FactoryRegistry, point *Point[I], base I) *DeclaredPoint[I] {
	key := point.checkRegistration(reg, LayerBase)
	if isNilImplementation(base) {
		panic(fmt.Sprintf("point %q: nil base implementation", key))
	}
	if _, exists := reg.points[key]; exists {
		panic(fmt.Sprintf("point %q: already declared", key))
	}
	if reg.points == nil {
		reg.points = make(map[string]pointRegistration)
	}
	declared := &DeclaredPoint[I]{point: point, implementation: base}
	reg.points[key] = declared
	return declared
}

// ReplacePoint registers the add-on's wrapper around the base implementation.
func ReplacePoint[I any](reg *FactoryRegistry, point *Point[I], wrap func(next I) I) {
	key := point.checkRegistration(reg, LayerAddOn)
	if wrap == nil {
		panic(fmt.Sprintf("point %q: nil wrapper", key))
	}
	entry, exists := reg.points[key]
	if !exists {
		panic(fmt.Sprintf("point %q: not declared", key))
	}
	if entry.descriptor() != any(point) {
		panic(fmt.Sprintf("point %q: different descriptor", key))
	}
	declared := entry.(*DeclaredPoint[I])
	if declared.wrap != nil {
		panic(fmt.Sprintf("point %q: already replaced", key))
	}
	declared.wrap = wrap
}

func (p *Point[I]) checkRegistration(reg *FactoryRegistry, layer LayerKind) string {
	if p == nil {
		panic("point <nil>: nil descriptor")
	}
	if p.key == "" {
		panic("point \"\": use NewPoint to create a descriptor")
	}
	if reg == nil {
		panic(fmt.Sprintf("point %q: nil registry", p.key))
	}
	if reg.declarationsClosed {
		panic(fmt.Sprintf("point %q: registry is closed for point registrations", p.key))
	}
	if reg.layer.Kind != layer {
		panic(fmt.Sprintf("point %q: invalid registration layer %d", p.key, reg.layer.Kind))
	}
	return p.key
}

// ResolvePoints closes point and option registration and builds the implementations once
// during platform assembly. Get becomes available after all wrappers succeed.
func ResolvePoints(reg *FactoryRegistry) {
	if reg.pointsResolved {
		return
	}
	if reg.declarationsClosed {
		panic("points: resolution did not complete")
	}
	reg.registerMassEdit()
	reg.registerRegisterLoad()
	reg.declarationsClosed = true
	reg.checkCatalogOwnership()
	keys := slices.Sorted(maps.Keys(reg.points))
	for _, key := range keys {
		reg.points[key].buildImplementation()
	}
	for _, key := range keys {
		reg.points[key].markResolved()
	}
	reg.pointsResolved = true
}

func (d *DeclaredPoint[I]) buildImplementation() {
	if d.wrap != nil {
		implementation := d.wrap(d.implementation)
		if isNilImplementation(implementation) {
			panic(fmt.Sprintf("point %q: wrapper returned a nil implementation", d.point.key))
		}
		d.implementation = implementation
	}
}

func (d *DeclaredPoint[I]) markResolved() { d.resolved = true }

func isNilImplementation[I any](value I) bool {
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Pointer, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan:
		return v.IsNil()
	default:
		return false
	}
}
