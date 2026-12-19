package entity

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/json"
)

func TestAttributesScanPreservesNumbers(t *testing.T) {
	t.Parallel()

	const number = json.Number("12345678901234567890.123")
	const payload = `{"n":` + string(number) + `}`
	tests := []struct {
		name string
		give any
		want Attributes
	}{
		{name: "bytes", give: []byte(payload), want: Attributes{"n": number}},
		{name: "string", give: payload, want: Attributes{"n": number}},
		{name: "null", give: nil},
		{name: "empty string", give: ""},
		{name: "empty bytes", give: []byte{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Attributes{"old": true}
			require.NoError(t, got.Scan(tt.give))
			require.Equal(t, tt.want, got)

			encoded, err := got.Value()
			require.NoError(t, err)
			if tt.want == nil {
				require.Nil(t, encoded)
			} else {
				require.Equal(t, []byte(payload), encoded)
			}
		})
	}
}
