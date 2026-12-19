package worker

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInternalHostsConfiguration(t *testing.T) {
	hosts, err := parseInternalHosts("")
	require.NoError(t, err)
	require.Empty(t, hosts)
	hosts, err = parseInternalHosts("Chat.INTERNAL:9443, example.com")
	require.NoError(t, err)
	require.Equal(t, map[string]struct{}{"chat.internal:9443": {}, "example.com:443": {}}, hosts)
	for _, raw := range []string{"https://chat.internal", "*.internal", "10.0.0.0/8", "host:99999", "host:", "host:abc", "host/path", "user@host", "host,,other", "host?x=1"} {
		t.Run(raw, func(t *testing.T) {
			_, err := parseInternalHosts(raw)
			require.ErrorContains(t, err, "AUTOMATION_INTERNAL_HOSTS")
		})
	}
}
