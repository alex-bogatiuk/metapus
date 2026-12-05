package platformcontent

import (
	"testing"

	"github.com/stretchr/testify/require"

	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
)

func TestRateSourceMetadataHasNoAPIKey(t *testing.T) {
	factories := v1.NewFactoryRegistry()
	Register(factories, Integrations{})
	source, ok := v1.BuildReadRegistry(factories).Get("rate_source")
	require.True(t, ok)
	fields := make([]string, 0, len(source.Fields))
	for _, field := range source.Fields {
		fields = append(fields, field.Name)
	}
	require.NotContains(t, fields, "apiKey")
	require.Contains(t, fields, "integrationPoolId")
}
