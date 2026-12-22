package settings_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/domain/settings"
)

func TestGeneralSettingsTakeOnlyAnIANATimezone(t *testing.T) {
	t.Parallel()
	require.NoError(t, settings.DefaultGeneral().Validate())
	require.NoError(t, settings.GeneralSettings{Timezone: "Asia/Shanghai"}.Validate())
	for _, zone := range []string{"", "Local", "Moscow", "+03:00"} {
		require.Error(t, settings.GeneralSettings{Timezone: zone}.Validate(), zone)
	}
}
