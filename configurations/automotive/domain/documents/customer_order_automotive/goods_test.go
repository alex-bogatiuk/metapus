package customer_order_automotive

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeRequestedArticle(t *testing.T) {
	tests := []struct{ give, want string }{
		{"oc-90", "OC90"},
		{"  w 712/75. ", "W71275"},
		{"", ""},
	}
	for _, tt := range tests {
		ext := &GoodsLineAutomotive{
			RequestedArticle: tt.give, RequestedArticleNormalized: "PREVIOUS", FitmentChecked: true,
		}
		require.NoError(t, BeforeWriteLine(context.Background(), nil, nil, ext))
		require.Equal(t, tt.give, ext.RequestedArticle)
		require.Equal(t, tt.want, ext.RequestedArticleNormalized)
		require.True(t, ext.FitmentChecked)
	}
}
