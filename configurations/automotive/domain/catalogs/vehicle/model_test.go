package vehicle_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle"
)

func TestNormalizeVINDropsSeparatorsAndCase(t *testing.T) {
	t.Parallel()
	for vin, want := range map[string]string{
		"wvw-zzz-1jz-xw-000001": "WVWZZZ1JZXW000001",
		" XTA 21074 0Y1234567 ": "XTA210740Y1234567",
		"":                      "",
	} {
		require.Equal(t, want, vehicle.NormalizeVIN(vin), vin)
	}
}
