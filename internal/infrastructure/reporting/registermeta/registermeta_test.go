package registermeta_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/registermeta"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

func TestDescribeNamesFieldsByJSON(t *testing.T) {
	type movement struct {
		entity.MovementBase
		OrganizationID id.ID          `db:"organization_id" json:"organizationId" register:"dimension" meta:"ref:organization"`
		Units          types.Quantity `db:"total_units" json:"units" register:"resource"`
	}
	register := accumulation.New[movement](accumulation.Definition{Key: "probe", Table: "reg_probe", Kind: accumulation.Balances, Label: "Probe"})
	reg := metadata.NewRegistry()
	reg.Register(registermeta.Describe(register.Schema(), []string{"invoice"}))
	def, ok := reg.ByKey("probe")
	require.True(t, ok)
	want := map[string]string{"period": "period", "recorder": "recorder", "recordType": "record_type", "organizationId": "organization_id", "units": "total_units"}
	require.Len(t, def.Fields, len(want))
	columns := map[string]bool{}
	for name, column := range want {
		columns[column] = true
		var got metadata.FieldDef
		for _, field := range def.Fields {
			if field.Name == name {
				got = field
			}
		}
		require.Equal(t, column, got.DBColumn, name)
		require.Equal(t, column, got.PolicyKey, name)
	}
	fields, _, ok := reg.FieldPolicyVocabulary("probe")
	require.True(t, ok)
	require.Equal(t, columns, fields)
}
