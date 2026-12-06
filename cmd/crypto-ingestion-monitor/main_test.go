package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/tenant"
)

// The worker binds tenant IDs in canonical form; RPC admission scopes start
// with the bound ID, so the monitor must bind the same form whatever form
// TENANT_ID takes.
func TestMonitorContextCarriesTenantID(t *testing.T) {
	const canonical = "7df823db-78c7-4a57-9179-83176b676649"
	for _, given := range []string{
		canonical,
		strings.ToUpper(canonical),
		strings.ReplaceAll(canonical, "-", ""),
	} {
		t.Run(given, func(t *testing.T) {
			parsed, err := id.Parse(given)
			require.NoError(t, err)
			require.Equal(t, canonical, tenant.GetTenantID(monitorContext(t.Context(), parsed)))
		})
	}
}
