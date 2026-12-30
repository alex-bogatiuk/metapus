package emulator

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/agent"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
)

func TestDispatchByPhysicalKey(t *testing.T) {
	for _, limit := range []int{1, 2} {
		synctest.Test(t, func(t *testing.T) {
			bench := New(t.TempDir(), "machine", Mode{Delay: time.Second})
			devices, err := agent.Discover(t.Context(), []agent.Adapter{bench})
			require.NoError(t, err)
			require.Len(t, devices, 2)
			dispatcher := agent.NewDispatcher(limit)
			done := make(chan error, 4)
			check := func(ctx context.Context, index int) {
				_, err := dispatcher.Check(ctx, devices[index])
				done <- err
			}
			start := time.Now()
			go check(t.Context(), 0)
			synctest.Wait()
			ctx, cancel := context.WithCancel(t.Context())
			go check(ctx, 0)
			synctest.Wait()
			go check(t.Context(), 0)
			go check(t.Context(), 1)
			synctest.Wait()
			cancel()
			require.ErrorIs(t, <-done, context.Canceled)
			for range 3 {
				require.NoError(t, <-done)
			}
			want := 2 * time.Second
			if limit == 1 {
				want = 3 * time.Second
			}
			require.Equal(t, want, time.Since(start))
		})
	}
}

func TestEmulatorCounterAndIdentity(t *testing.T) {
	dir := t.TempDir()
	dispatcher := agent.NewDispatcher(2)
	for _, tc := range []struct {
		mode    Mode
		want    error
		entries int
	}{
		{Mode{Refuse: true}, agent.ErrRefused, 0},
		{Mode{Disconnect: true}, agent.ErrNetwork, 0},
		{Mode{LostReply: true}, agent.ErrLostReply, 1},
		{Mode{}, nil, 2},
	} {
		bench := New(dir, "store", tc.mode)
		targets, err := agent.Discover(t.Context(), []agent.Adapter{bench})
		require.NoError(t, err)
		for _, target := range targets {
			if target.Discovery().Adapter != p.EmulatedPrinter {
				continue
			}
			_, err = dispatcher.Print(t.Context(), target, p.Label{Template: "test", Caption: "Касса № 1"})
			require.ErrorIs(t, err, tc.want)
			bench.Replace(PrinterPort, agent.Identity{HardwareID: "replacement", Adapter: p.EmulatedPrinter, Version: 1})
			_, err = dispatcher.Print(t.Context(), target, p.Label{})
			require.ErrorIs(t, err, agent.ErrChanged)
		}
		count, err := bench.Entries()
		require.NoError(t, err)
		require.Equal(t, tc.entries, count)
	}
}

func TestEmulatorStatusStatesAndDynamicPorts(t *testing.T) {
	bench := New(t.TempDir(), "bench-states", Mode{})
	dispatcher := agent.NewDispatcher(2)
	for _, wantState := range []string{"ready", "busy", "offline"} {
		bench.SetMode(Mode{StatusState: wantState})
		targets, err := agent.Discover(t.Context(), []agent.Adapter{bench})
		require.NoError(t, err)
		require.Len(t, targets, 2)
		status, err := dispatcher.Check(t.Context(), targets[0])
		require.NoError(t, err)
		require.Equal(t, wantState, status.State)
	}

	bench.SetPorts(map[string]agent.Identity{})
	empty, err := agent.Discover(t.Context(), []agent.Adapter{bench})
	require.NoError(t, err)
	require.Empty(t, empty)
}
