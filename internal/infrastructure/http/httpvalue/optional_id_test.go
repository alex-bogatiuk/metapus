package httpvalue

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
)

func TestOptionalID(t *testing.T) {
	t.Parallel()
	value := id.New()
	tests := []struct {
		name string
		give string
		want OptionalID
	}{
		{"omitted", `{}`, OptionalID{}},
		{"cleared", `{"ref":null}`, OptionalID{Set: true}},
		{"populated", `{"ref":"` + value.String() + `"}`, OptionalID{Value: &value, Set: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body struct {
				Ref OptionalID `json:"ref"`
			}
			require.NoError(t, json.UnmarshalStrict([]byte(tt.give), &body))
			require.Equal(t, tt.want, body.Ref)
		})
	}
	for _, give := range []string{`""`, `"invalid"`, `"00000000-0000-0000-0000-000000000000"`, `"` + id.Compact(value) + `"`, `{}`, `[]`, `1`, `true`} {
		var ref OptionalID
		require.ErrorContains(t, json.Unmarshal([]byte(give), &ref), "non-zero UUID or null", give)
	}
}
