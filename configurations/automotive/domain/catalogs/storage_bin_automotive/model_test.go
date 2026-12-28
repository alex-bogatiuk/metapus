package storage_bin_automotive

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStorageBinAutomotiveValidate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		give    StorageBinAutomotive
		wantErr bool
		wantBC  string
	}{
		{name: "empty is valid", give: StorageBinAutomotive{}},
		{name: "valid pickup zone normalizes barcode", give: StorageBinAutomotive{Zone: ZonePickup, Rack: " A ", Row: "1", Shelf: "2", Barcode: " bin-01 "}, wantBC: "BIN-01"},
		{name: "invalid zone refused", give: StorageBinAutomotive{Zone: "unknown"}, wantErr: true},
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
			require.Equal(t, tt.wantBC, ext.Barcode)
		})
	}
}
