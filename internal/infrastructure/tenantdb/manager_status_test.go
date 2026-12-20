package tenantdb

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	tenantcore "github.com/alex-bogatiuk/metapus/internal/core/tenant"
)

// statusRegistry lists the tenants active returns and knows none by ID.
type statusRegistry struct {
	tenantcore.Registry
	active func() ([]string, error)
}

func (r statusRegistry) ListActive(context.Context) ([]*tenantcore.Tenant, error) {
	ids, err := r.active()
	tenants := make([]*tenantcore.Tenant, 0, len(ids))
	for _, id := range ids {
		tenants = append(tenants, &tenantcore.Tenant{ID: id, Status: tenantcore.StatusActive})
	}
	return tenants, err
}

func TestInactiveTenantPoolIsNotHandedOut(t *testing.T) {
	active := []string{"a", "b"}
	var outage error
	m := newTestManager(t, statusRegistry{active: func() ([]string, error) { return active, outage }})
	storedPool(t, m, "a")
	other := storedPool(t, m, "b")

	held, release, err := m.Acquire(t.Context(), "a")
	require.NoError(t, err)
	m.checkTenantStatuses()
	require.NoError(t, held.rejection())

	// Suspended while a request is running: that request keeps its pool, the
	// next one is refused.
	active = []string{"b"}
	m.checkTenantStatuses()
	_, _, err = m.Acquire(t.Context(), "a")
	require.ErrorIs(t, err, tenantcore.ErrTenantNotActive)
	_, err = m.GetPool(t.Context(), "a")
	require.ErrorIs(t, err, tenantcore.ErrTenantNotActive)
	require.False(t, held.closed)
	require.False(t, held.acquire(), "a lookup started before revocation cannot take a new reference")

	// An outage of the registry changes nothing, in either direction.
	outage = errors.New("meta database down")
	active = nil
	m.checkTenantStatuses()
	_, _, err = m.Acquire(t.Context(), "a")
	require.ErrorIs(t, err, tenantcore.ErrTenantNotActive)
	got, releaseOther, err := m.Acquire(t.Context(), "b")
	require.NoError(t, err)
	require.Same(t, other, got)
	releaseOther()

	// Activated before the pool was closed: the same pool serves again.
	outage = nil
	active = []string{"a", "b"}
	m.checkTenantStatuses()
	got, releaseAgain, err := m.Acquire(t.Context(), "a")
	require.NoError(t, err)
	require.Same(t, held, got)
	releaseAgain()

	// Suspended with nobody using it: the pool closes and gives its slot back.
	release()
	active = []string{"b"}
	m.checkTenantStatuses()
	require.True(t, held.closed)
	require.EqualValues(t, 1, m.poolCount.Load())
	_, ok := m.pools.Load("a")
	require.False(t, ok)
}

func TestPoolOpenedDuringTheStatusCheckIsKept(t *testing.T) {
	var m *Manager
	m = newTestManager(t, statusRegistry{active: func() ([]string, error) {
		// Activated and opened after the registry read its list.
		storedPool(t, m, "late")
		return []string{"a"}, nil
	}})
	storedPool(t, m, "a")

	m.checkTenantStatuses()
	_, release, err := m.Acquire(t.Context(), "late")
	require.NoError(t, err)
	release()
}
