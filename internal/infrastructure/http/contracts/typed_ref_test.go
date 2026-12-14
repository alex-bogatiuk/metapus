package contracts

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

func TestTypedRefContract(t *testing.T) {
	type wire struct {
		Target  entity.TypedRef      `json:"target"`
		Display *postgres.RefDisplay `json:"targetDisplay,omitempty"`
	}
	type document struct {
		Lines []wire `json:"lines"`
	}
	routes, err := GenerateRoutes([]Contract{Request[document]("PairDocument")}, []RouteContract{{Scope: "api", Method: "PUT", Path: "/pairs/:id", Request: "PairDocument"}})
	require.NoError(t, err)
	require.Contains(t, string(routes), `nullablePartFields: { "lines": ["target"] }`)
	roots := []Contract{Request[wire]("InputPair"), Response[wire]("OutputPair")}
	ts, err := Generate(roots)
	require.NoError(t, err)
	require.Contains(t, string(ts), "TypedRef | null")
	require.Contains(t, string(ts), "PostgresRefDisplay")
	z, err := GenerateSchemas(roots)
	require.NoError(t, err)
	require.Contains(t, string(z), "TypedRefSchema.nullable()")
}
