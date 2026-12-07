package v1_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/v1test"
)

func TestNewRouterResolvesReplacementPoints(t *testing.T) {
	reg := v1.NewFactoryRegistry()
	point := v1.NewPoint[error]("router_point")
	var declared *v1.DeclaredPoint[error]
	v1.RegisterInLayer(reg, v1.RegistrationLayer{Kind: v1.LayerBase}, func(reg *v1.FactoryRegistry) {
		declared = v1.DeclarePoint(reg, point, errors.New("base"))
	})
	v1.RegisterInLayer(reg, v1.RegistrationLayer{Kind: v1.LayerAddOn}, func(reg *v1.FactoryRegistry) {
		v1.ReplacePoint(reg, point, func(next error) error { return errors.New(next.Error() + " wrapped") })
	})

	v1.NewRouter(v1test.RouterConfig(reg))
	require.EqualError(t, declared.Get(), "base wrapped")
}
