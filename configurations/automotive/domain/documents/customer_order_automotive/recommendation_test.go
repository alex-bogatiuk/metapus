package customer_order_automotive

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

func TestRecommendationValidate(t *testing.T) {
	item := id.New()
	tests := []struct {
		name    string
		give    Recommendation
		want    string
		wantErr string
	}{
		{name: "item only", give: Recommendation{ItemID: &item}},
		{name: "description only", give: Recommendation{Description: "  Проверить ремень \t"}, want: "Проверить ремень"},
		{name: "item and description", give: Recommendation{ItemID: &item, Description: "  Проверить диски "}, want: "Проверить диски"},
		{name: "empty", give: Recommendation{Description: " \n "}, wantErr: "Укажите номенклатуру или опишите рекомендацию"},
		{name: "negative quantity", give: Recommendation{ItemID: &item, Quantity: -1}, wantErr: "Количество в рекомендации не может быть отрицательным"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.give.Validate(t.Context())
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tt.want, tt.give.Description)
		})
	}
}
