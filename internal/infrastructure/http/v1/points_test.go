package v1

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

type pointString string

func (s *pointString) String() string { return string(*s) }

func TestReplacementPointWrapsTheBase(t *testing.T) {
	t.Parallel()
	point := NewPoint[fmt.Stringer]("test_price")
	var base fmt.Stringer = new(pointString("base"))
	alone, stacked := NewFactoryRegistry(), NewFactoryRegistry()
	declare := func(reg *FactoryRegistry) *DeclaredPoint[fmt.Stringer] {
		var declared *DeclaredPoint[fmt.Stringer]
		RegisterInLayer(reg, RegistrationLayer{Kind: LayerBase}, func(reg *FactoryRegistry) {
			declared = DeclarePoint(reg, point, base)
		})
		return declared
	}
	alonePoint, stackedPoint := declare(alone), declare(stacked)

	calls := 0
	RegisterInLayer(stacked, RegistrationLayer{Kind: LayerAddOn}, func(reg *FactoryRegistry) {
		ReplacePoint(reg, point, func(next fmt.Stringer) fmt.Stringer {
			calls++
			require.Same(t, base, next)
			return new(pointString(next.String() + " wrapped"))
		})
	})
	require.Zero(t, calls)

	ResolvePoints(stacked)
	require.Equal(t, 1, calls, "the wrapper runs during resolution")
	ResolvePoints(alone)
	require.Same(t, base, alonePoint.Get())
	require.Equal(t, "base wrapped", stackedPoint.Get().String())
	ResolvePoints(stacked)
	require.Equal(t, "base wrapped", stackedPoint.Get().String())
	require.Equal(t, 1, calls)
}

func TestReplacementPointGetWaitsForAllWrappers(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name         string
		reader, read string
	}{
		{"reads earlier point", "second", "first"},
		{"reads later point", "first", "second"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reg := NewFactoryRegistry()
			first := NewPoint[fmt.Stringer]("first")
			second := NewPoint[fmt.Stringer]("second")
			var firstDeclared, secondDeclared *DeclaredPoint[fmt.Stringer]
			var base fmt.Stringer = new(pointString("base"))
			RegisterInLayer(reg, RegistrationLayer{Kind: LayerBase}, func(reg *FactoryRegistry) {
				firstDeclared = DeclarePoint(reg, first, base)
				secondDeclared = DeclarePoint(reg, second, base)
			})
			RegisterInLayer(reg, RegistrationLayer{Kind: LayerAddOn}, func(reg *FactoryRegistry) {
				ReplacePoint(reg, first, func(next fmt.Stringer) fmt.Stringer {
					if tt.reader == "first" {
						return secondDeclared.Get()
					}
					return next
				})
				ReplacePoint(reg, second, func(next fmt.Stringer) fmt.Stringer {
					if tt.reader == "second" {
						return firstDeclared.Get()
					}
					return next
				})
			})

			require.PanicsWithValue(t, fmt.Sprintf("point %q: Get called before points were resolved", tt.read), func() {
				ResolvePoints(reg)
			})
			require.PanicsWithValue(t, `point "first": Get called before points were resolved`, func() { firstDeclared.Get() })
			require.PanicsWithValue(t, `point "second": Get called before points were resolved`, func() { secondDeclared.Get() })
			require.PanicsWithValue(t, "points: resolution did not complete", func() { ResolvePoints(reg) })
		})
	}
}

func TestReplacementPointResolutionUsesSortedKeys(t *testing.T) {
	t.Parallel()
	first, second := NewPoint[fmt.Stringer]("first"), NewPoint[fmt.Stringer]("second")
	var base fmt.Stringer = new(pointString("base"))
	fail := func(fmt.Stringer) fmt.Stringer { return nil }
	for range 32 {
		reg := NewFactoryRegistry()
		RegisterInLayer(reg, RegistrationLayer{Kind: LayerBase}, func(reg *FactoryRegistry) {
			DeclarePoint(reg, second, base)
			DeclarePoint(reg, first, base)
		})
		RegisterInLayer(reg, RegistrationLayer{Kind: LayerAddOn}, func(reg *FactoryRegistry) {
			ReplacePoint(reg, second, fail)
			ReplacePoint(reg, first, fail)
		})
		require.PanicsWithValue(t, `point "first": wrapper returned a nil implementation`, func() { ResolvePoints(reg) })
	}
}

type pointFunc func()
type pointMap map[int]int
type pointSlice []int
type pointChan chan int

func (pointFunc) String() string  { return "" }
func (pointMap) String() string   { return "" }
func (pointSlice) String() string { return "" }
func (pointChan) String() string  { return "" }

func TestReplacementPointRejectsMisuse(t *testing.T) {
	t.Parallel()
	const key = "test_price"
	point, other := NewPoint[fmt.Stringer](key), NewPoint[fmt.Stringer](key)
	var base fmt.Stringer = new(pointString("base"))
	baseLayer, addOnLayer := RegistrationLayer{Kind: LayerBase}, RegistrationLayer{Kind: LayerAddOn}
	identity := func(next fmt.Stringer) fmt.Stringer { return next }
	declare := func(reg *FactoryRegistry) *DeclaredPoint[fmt.Stringer] {
		var declared *DeclaredPoint[fmt.Stringer]
		RegisterInLayer(reg, baseLayer, func(reg *FactoryRegistry) { declared = DeclarePoint(reg, point, base) })
		return declared
	}
	replace := func(reg *FactoryRegistry, wrap func(fmt.Stringer) fmt.Stringer) {
		RegisterInLayer(reg, addOnLayer, func(reg *FactoryRegistry) { ReplacePoint(reg, point, wrap) })
	}
	for _, tt := range []struct {
		name        string
		layer       RegistrationLayer
		wantDeclare bool
		wantReplace bool
	}{
		{"base", baseLayer, false, true},
		{"add-on", addOnLayer, true, false},
		{"platform", RegistrationLayer{Kind: LayerPlatform}, true, true},
		{"extensions", RegistrationLayer{Kind: LayerExtensions}, true, true},
		{"zero", RegistrationLayer{}, true, true},
	} {
		t.Run(tt.name+" layer", func(t *testing.T) {
			reg := NewFactoryRegistry()
			want := fmt.Sprintf("point %q: invalid registration layer %d", key, tt.layer.Kind)
			if tt.wantDeclare {
				require.PanicsWithValue(t, want, func() {
					RegisterInLayer(reg, tt.layer, func(reg *FactoryRegistry) { DeclarePoint(reg, point, base) })
				})
			}
			if tt.wantReplace {
				declare(reg)
				require.PanicsWithValue(t, want, func() {
					RegisterInLayer(reg, tt.layer, func(reg *FactoryRegistry) { ReplacePoint(reg, point, identity) })
				})
			}
		})
	}

	tests := []struct {
		name string
		give func(*FactoryRegistry)
		want string
	}{
		{"duplicate descriptor", func(reg *FactoryRegistry) { declare(reg); declare(reg) }, "already declared"},
		{"duplicate key", func(reg *FactoryRegistry) {
			declare(reg)
			RegisterInLayer(reg, baseLayer, func(reg *FactoryRegistry) { DeclarePoint(reg, other, base) })
		}, "already declared"},
		{"undeclared", func(reg *FactoryRegistry) { replace(reg, identity) }, "not declared"},
		{"different descriptor", func(reg *FactoryRegistry) {
			declare(reg)
			RegisterInLayer(reg, addOnLayer, func(reg *FactoryRegistry) { ReplacePoint(reg, other, identity) })
		}, "different descriptor"},
		{"different interface", func(reg *FactoryRegistry) {
			declare(reg)
			RegisterInLayer(reg, addOnLayer, func(reg *FactoryRegistry) {
				ReplacePoint(reg, NewPoint[error](key), func(next error) error { return next })
			})
		}, "different descriptor"},
		{"second replacement", func(reg *FactoryRegistry) {
			declare(reg)
			replace(reg, identity)
			replace(reg, identity)
		}, "already replaced"},
		{"declare during resolve", func(reg *FactoryRegistry) {
			declare(reg)
			replace(reg, func(next fmt.Stringer) fmt.Stringer {
				declare(reg)
				return next
			})
			ResolvePoints(reg)
		}, "registry is closed for point registrations"},
		{"replace during resolve", func(reg *FactoryRegistry) {
			declare(reg)
			replace(reg, func(next fmt.Stringer) fmt.Stringer {
				replace(reg, identity)
				return next
			})
			ResolvePoints(reg)
		}, "registry is closed for point registrations"},
		{"declare after resolve", func(reg *FactoryRegistry) {
			ResolvePoints(reg)
			declare(reg)
		}, "registry is closed for point registrations"},
		{"replace after resolve", func(reg *FactoryRegistry) {
			declare(reg)
			ResolvePoints(reg)
			replace(reg, identity)
		}, "registry is closed for point registrations"},
		{"get before resolve", func(reg *FactoryRegistry) { declare(reg).Get() }, "Get called before points were resolved"},
		{"declare without registry", func(*FactoryRegistry) { DeclarePoint(nil, point, base) }, "nil registry"},
		{"replace without registry", func(*FactoryRegistry) { ReplacePoint(nil, point, identity) }, "nil registry"},
		{"nil wrapper", func(reg *FactoryRegistry) {
			declare(reg)
			replace(reg, nil)
		}, "nil wrapper"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.PanicsWithValue(t, fmt.Sprintf("point %q: %s", key, tt.want), func() { tt.give(NewFactoryRegistry()) })
		})
	}

	t.Run("nil descriptors", func(t *testing.T) {
		reg := NewFactoryRegistry()
		RegisterInLayer(reg, baseLayer, func(reg *FactoryRegistry) {
			require.PanicsWithValue(t, "point <nil>: nil descriptor", func() { DeclarePoint[fmt.Stringer](reg, nil, base) })
		})
		RegisterInLayer(reg, addOnLayer, func(reg *FactoryRegistry) {
			require.PanicsWithValue(t, "point <nil>: nil descriptor", func() { ReplacePoint(reg, nil, identity) })
		})
	})

	t.Run("zero descriptor", func(t *testing.T) {
		reg := NewFactoryRegistry()
		zero := &Point[fmt.Stringer]{}
		const want = `point "": use NewPoint to create a descriptor`
		RegisterInLayer(reg, baseLayer, func(reg *FactoryRegistry) {
			require.PanicsWithValue(t, want, func() { DeclarePoint(reg, zero, base) })
		})
		RegisterInLayer(reg, addOnLayer, func(reg *FactoryRegistry) {
			require.PanicsWithValue(t, want, func() { ReplacePoint(reg, zero, identity) })
		})
	})

	for _, tt := range []struct {
		name string
		give fmt.Stringer
	}{
		{"nil interface", nil},
		{"nil pointer", (*pointString)(nil)},
		{"nil function", pointFunc(nil)},
		{"nil map", pointMap(nil)},
		{"nil slice", pointSlice(nil)},
		{"nil channel", pointChan(nil)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reg := NewFactoryRegistry()
			RegisterInLayer(reg, baseLayer, func(reg *FactoryRegistry) {
				require.PanicsWithValue(t, `point "test_price": nil base implementation`, func() { DeclarePoint(reg, point, tt.give) })
			})
			declare(reg)
			replace(reg, func(fmt.Stringer) fmt.Stringer { return tt.give })
			require.PanicsWithValue(t, `point "test_price": wrapper returned a nil implementation`, func() { ResolvePoints(reg) })
		})
	}
	t.Run("non-interface type", func(t *testing.T) {
		require.PanicsWithValue(t, `point "test_price": implementation type must be an interface`, func() { NewPoint[int](key) })
	})
	for _, badKey := range []string{"Line", "_line", "line__prices", "line_"} {
		t.Run(badKey, func(t *testing.T) {
			require.PanicsWithValue(t, fmt.Sprintf("point %q: invalid key", badKey), func() { NewPoint[fmt.Stringer](badKey) })
		})
	}
}
