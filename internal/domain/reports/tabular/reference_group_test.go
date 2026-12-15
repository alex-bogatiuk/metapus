package tabular_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/domain/reports/tabular"
)

// A reference groups by its ID and is labelled by its presentation: two
// orders with one number stay two groups.
func TestReferenceGroupsByIDLabelledByPresentation(t *testing.T) {
	rows, err := tabular.BuildDisplayRows([]map[string]any{
		{"customer_order_id": "a", "customer_order_id__number": "ЗК-1"},
		{"customer_order_id": "b", "customer_order_id__number": "ЗК-1"},
		{"customer_order_id": "a", "customer_order_id__number": "ЗК-1"},
	}, []string{"customer_order_id"}, nil)
	require.NoError(t, err)
	var groups [][2]any
	for _, row := range rows {
		if row.Kind == "group" {
			groups = append(groups, [2]any{row.Label, row.Count})
		}
	}
	require.Equal(t, [][2]any{{"ЗК-1", 2}, {"ЗК-1", 1}}, groups)
}
