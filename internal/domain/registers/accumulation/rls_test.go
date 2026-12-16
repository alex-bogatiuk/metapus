package accumulation_test

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
)

type rlsMovement struct {
	entity.MovementBase
	OrganizationID id.ID           `db:"organization_id" json:"organizationId" meta:"ref:organization" register:"dimension"`
	Lot            string          `db:"lot" json:"lot" register:"dimension"`
	Basis          entity.TypedRef `db:"basis" json:"basis" meta:"refs:goods_issue" register:"dimension"`
	Quantity       types.Quantity  `db:"quantity" json:"quantity" register:"resource"`
}

func TestDefinitionRLSDimensions(t *testing.T) {
	t.Parallel()
	def := accumulation.Definition{Key: "lots", Label: "Партии", Table: "reg_lots", Kind: accumulation.Balances,
		RLSDimensions: map[string]string{"organization": "organization_id"}}
	schema, err := accumulation.NewSchema(def, reflect.TypeFor[rlsMovement]())
	require.NoError(t, err)
	require.Equal(t, map[string]string{"organization": "organization_id"}, schema.RLSDimensions)
	def.RLSDimensions["organization"] = "lot"
	require.Equal(t, "organization_id", schema.RLSDimensions["organization"], "the schema keeps its own copy")
	require.IsType(t, &rlsMovement{}, schema.MovementZero())

	for name, column := range map[string]string{"text dimension": "lot", "composite dimension": "basis", "resource": "quantity", "unknown column": "warehouse_id"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wrong := def
			wrong.RLSDimensions = map[string]string{"organization": column}
			_, err := accumulation.NewSchema(wrong, reflect.TypeFor[rlsMovement]())
			require.ErrorContains(t, err, `RLS dimension "organization" names "`+column+`"`)
			require.ErrorContains(t, err, `"lots"`)
			require.Panics(t, func() { accumulation.New[rlsMovement](wrong) })
		})
	}
	t.Run("empty name", func(t *testing.T) {
		t.Parallel()
		wrong := def
		wrong.RLSDimensions = map[string]string{" ": "organization_id"}
		_, err := accumulation.NewSchema(wrong, reflect.TypeFor[rlsMovement]())
		require.ErrorContains(t, err, "an RLS dimension has no name")
	})
}
