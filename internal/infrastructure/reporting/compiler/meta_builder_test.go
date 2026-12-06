package compiler

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

func TestDatasetMetaAlwaysCarriesAFieldTree(t *testing.T) {
	tests := []struct {
		name string
		give schema.Field
		want int
	}{
		{name: "filter only", give: schema.Field{Name: "name", Type: schema.TypeString, FilterOnly: true}, want: 0},
		{name: "selectable field", give: schema.Field{Name: "name", Type: schema.TypeString}, want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			meta := DatasetToMeta(&schema.Dataset{Fields: []schema.Field{tt.give}}, metadata.NewRegistry())
			require.NotNil(t, meta.AvailableFields)
			require.Len(t, meta.AvailableFields, tt.want)

			raw, err := json.Marshal(meta)
			require.NoError(t, err)
			var body map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(raw, &body))
			if tt.want == 0 {
				require.JSONEq(t, "[]", string(body["availableFields"]))
			} else {
				require.Equal(t, "name", meta.AvailableFields[0].Key)
				require.Contains(t, string(body["availableFields"]), `"key":"name"`)
			}
		})
	}
}
