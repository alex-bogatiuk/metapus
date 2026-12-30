//go:build integration

package agent

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/zalando/go-keyring"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

func TestOSSecretsRoundTrip(t *testing.T) {
	if os.Getenv("METAPUS_TEST_OS_KEYRING") != "1" {
		t.Skip("requires a logged-in test user with an unlocked credential store")
	}
	client, err := NewClient("https://agent-test.invalid", id.New(), nil)
	require.NoError(t, err)
	defer client.Close()
	store := OSSecrets{}
	_, err = store.Load(client.Account())
	require.ErrorIs(t, err, ErrUnpaired)
	t.Cleanup(func() {
		err := keyring.Delete(keyService, client.Account())
		if err != nil && err != keyring.ErrNotFound {
			t.Error("could not delete temporary credential")
		}
	})
	b := binding{Agent: id.New(), Pairing: id.New(), Current: freshKey()}
	require.NoError(t, client.save(store, b))
	b.Next = freshKey()
	require.NoError(t, client.save(store, b))
	got, err := client.load(store)
	require.NoError(t, err)
	require.True(t, b == got)
}
