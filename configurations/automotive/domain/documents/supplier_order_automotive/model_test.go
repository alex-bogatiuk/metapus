package supplier_order_automotive

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGoodsLineAutomotiveValidate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		give    GoodsLineAutomotive
		wantErr bool
	}{
		{name: "empty", give: GoodsLineAutomotive{}},
		{name: "confirmed with external number", give: GoodsLineAutomotive{ExternalNumber: " EXT-1 ", SupplierStatus: StatusConfirmed}},
		{name: "invalid status", give: GoodsLineAutomotive{SupplierStatus: "bogus"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ext := tt.give
			err := ext.Validate(context.Background())
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}
