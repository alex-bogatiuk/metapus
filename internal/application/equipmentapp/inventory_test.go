package equipmentapp

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	e "github.com/alex-bogatiuk/metapus/internal/domain/equipment"
)

type heartbeatStore struct {
	e.Contacts
	seen []e.Contact
}

func (h *heartbeatStore) Observe(_ context.Context, c e.Contact) error {
	h.seen = append(h.seen, c)
	return nil
}

type waitSessions struct {
	Sessions
	session e.Session
}

func (w waitSessions) Verify(string, string, time.Time) (e.Session, error) {
	return w.session, nil
}

func TestWaitWithoutTenantPool(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tid, installation := id.New(), id.New()
		store := &heartbeatStore{}
		start := time.Now().UTC()
		sessions := waitSessions{session: e.Session{AgentID: installation, ExpiresAt: start.Add(28 * time.Second)}}
		s := Service{now: time.Now, sessions: sessions, contacts: store}
		wait := func() error { return s.Wait(t.Context(), tid.String(), "token", "0.1.0") }
		require.NoError(t, wait())
		require.Equal(t, 25*time.Second, time.Since(start))
		require.Equal(t, []e.Contact{{TenantID: tid, AgentID: installation, LastSeen: start, Version: "0.1.0"}}, store.seen)
		require.NoError(t, wait())
		require.Equal(t, 28*time.Second, time.Since(start))
		require.Len(t, store.seen, 2)
		require.True(t, store.seen[0].Online(time.Now()))
		time.Sleep(17 * time.Second)
		require.False(t, store.seen[0].Online(time.Now()))
	})
}
