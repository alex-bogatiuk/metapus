package registry_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

func TestRegistryDoesNotExposePointResolution(t *testing.T) {
	t.Parallel()
	_, exposed := any(new(registry.Registry)).(interface{ ResolvePoints() })
	require.False(t, exposed, "point resolution belongs to platform assembly")
}
