package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gofrs/flock"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/agent"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

func TestServiceStop(t *testing.T) {
	started := make(chan struct{})
	proc := &program{done: make(chan struct{}), run: func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}}
	require.NoError(t, proc.Start(nil))
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("did not start")
	}
	require.NoError(t, proc.Stop(nil))
}

func TestStandaloneProbe(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, run([]string{"probe", "-spool", dir}))
	require.Error(t, run([]string{"probe", "-spool", dir, "-fault", "lost-reply"}))
	require.Error(t, run([]string{"pair", "-code", "secret"}))
}

func TestConsoleRejectsSecondInstance(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(key, home)
	}
	api, err := agent.NewClient("https://agent-test.invalid", id.New(), nil)
	require.NoError(t, err)
	defer api.Close()
	root, err := os.UserConfigDir()
	require.NoError(t, err)
	dir := filepath.Join(root, "metapus-agent", api.Account())
	require.NoError(t, os.MkdirAll(dir, 0700))
	first := flock.New(filepath.Join(dir, "instance.lock"))
	require.NoError(t, first.Lock())
	defer func() { require.NoError(t, first.Unlock()) }()
	require.EqualError(t, exclusive(t.Context(), api, "console", "", true), "экземпляр агента уже запущен")
}
