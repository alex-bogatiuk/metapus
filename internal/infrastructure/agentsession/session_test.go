package agentsession

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/equipment"
)

func TestSessionScope(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	want := equipment.Session{Tenant: id.New().String(), AgentID: id.New(), WorkplaceID: id.New(), Generation: 3, ExpiresAt: now.Add(time.Minute)}
	first, second := New("test root"), New("test root")
	token, err := first.Sign(want)
	require.NoError(t, err)
	got, err := second.Verify(token, want.Tenant, now)
	require.NoError(t, err)
	require.Equal(t, want, got)
	_, err = second.Verify(token, want.Tenant, want.ExpiresAt)
	require.Error(t, err)
	_, err = second.Verify(token, id.New().String(), now)
	require.Error(t, err)
	_, err = New("other root").Verify(token, want.Tenant, now)
	require.Error(t, err)
	_, err = New("").Sign(want)
	require.Error(t, err)
}
