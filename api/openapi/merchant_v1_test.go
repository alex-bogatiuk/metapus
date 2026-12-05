package openapi_test

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestMerchantV1OpenAPIIsParseableAndAllLocalReferencesResolve(t *testing.T) {
	raw, err := os.ReadFile("merchant-v1.yaml")
	require.NoError(t, err)

	var document map[string]any
	require.NoError(t, yaml.Unmarshal(raw, &document))
	require.Equal(t, "3.1.0", document["openapi"])

	paths := document["paths"].(map[string]any)
	require.Contains(t, paths, "/invoices")
	require.Contains(t, paths, "/webhook-endpoints")
	require.Contains(t, paths, "/events/{id}/redeliver")

	var visit func(any)
	visit = func(value any) {
		switch node := value.(type) {
		case map[string]any:
			if ref, ok := node["$ref"].(string); ok {
				require.True(t, strings.HasPrefix(ref, "#/"), "only local refs are allowed: %s", ref)
				current := any(document)
				for _, segment := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
					mapping, ok := current.(map[string]any)
					require.True(t, ok, "invalid ref path %s", ref)
					current, ok = mapping[segment]
					require.True(t, ok, "unresolved ref %s", ref)
				}
			}
			for _, child := range node {
				visit(child)
			}
		case []any:
			for _, child := range node {
				visit(child)
			}
		}
	}
	visit(document)
}

func TestMerchantV1PublicJSONPropertiesAreCamelCase(t *testing.T) {
	raw, err := os.ReadFile("merchant-v1.yaml")
	require.NoError(t, err)
	var document map[string]any
	require.NoError(t, yaml.Unmarshal(raw, &document))

	schemas := document["components"].(map[string]any)["schemas"].(map[string]any)
	for schemaName, rawSchema := range schemas {
		schema, ok := rawSchema.(map[string]any)
		if !ok {
			continue
		}
		properties, _ := schema["properties"].(map[string]any)
		for property := range properties {
			require.NotContains(t, property, "_", "%s.%s must use camelCase", schemaName, property)
		}
	}
}

func TestMerchantV1PaymentEventIdentity(t *testing.T) {
	raw, err := os.ReadFile("merchant-v1.yaml")
	require.NoError(t, err)
	var document map[string]any
	require.NoError(t, yaml.Unmarshal(raw, &document))
	require.Equal(t, "2026-12-05", document["info"].(map[string]any)["version"])

	schemas := document["components"].(map[string]any)["schemas"].(map[string]any)
	payment := schemas["Payment"].(map[string]any)
	required := payment["required"].([]any)
	require.Contains(t, required, "eventKind")
	require.Contains(t, required, "eventIndex")
	require.NotContains(t, required, "logIndex")

	properties := payment["properties"].(map[string]any)
	require.NotContains(t, properties, "logIndex")
	require.Equal(t, "string", properties["eventKind"].(map[string]any)["type"])
	eventIndex := properties["eventIndex"].(map[string]any)
	require.Equal(t, "integer", eventIndex["type"])
	require.Equal(t, "int64", eventIndex["format"])
}
