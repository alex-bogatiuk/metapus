package variants

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
)

func TestSavedVariantReadsFilterWithoutScale(t *testing.T) {
	const saved = `{"advancedFilters":[{"field":"quantity","fieldType":"number","operator":"eq","value":"922337203685477.5807","scale":10000}]}`
	var config VariantConfig
	require.NoError(t, json.Unmarshal([]byte(saved), &config))
	require.Equal(t, []filter.Item{
		{Field: "quantity", FieldType: "number", Operator: filter.Equal, Value: "922337203685477.5807"},
	}, config.AdvancedFilters)

	wire, err := json.Marshal(config.AdvancedFilters)
	require.NoError(t, err)
	require.JSONEq(t, `[{"field":"quantity","fieldType":"number","operator":"eq","value":"922337203685477.5807"}]`, string(wire))
}
