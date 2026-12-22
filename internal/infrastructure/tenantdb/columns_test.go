package tenantdb

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestColumnsColdLoadAndCancellation(t *testing.T) {
	var cache Columns
	started, release := make(chan struct{}), make(chan struct{})
	var loads atomic.Int32
	expected := Column{Type: "text", Nullable: true}
	load := func() (Column, error) {
		if loads.Add(1) == 1 {
			close(started)
		}
		<-release
		return expected, nil
	}
	var wg sync.WaitGroup
	for range 24 {
		wg.Go(func() {
			col, err := cache.Lookup(t.Context(), "a.rows", "key", load)
			if err != nil || col != expected {
				t.Errorf("lookup: %v %v", col, err)
			}
		})
	}
	<-started
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := cache.Lookup(ctx, "a.rows", "key", load)
	close(release)
	wg.Wait()
	require.ErrorIs(t, err, context.Canceled)
	require.EqualValues(t, 1, loads.Load())
	failure := errors.New("schema unavailable")
	_, err = cache.Lookup(t.Context(), "b.rows", "key", func() (Column, error) { return Column{}, failure })
	require.ErrorIs(t, err, failure)
	ctx, cancel = context.WithCancel(t.Context())
	_, err = cache.Lookup(ctx, "b.rows", "key", func() (Column, error) { cancel(); return Column{}, nil })
	require.ErrorIs(t, err, context.Canceled)
	col, err := cache.Lookup(t.Context(), "b.rows", "key", load)
	require.NoError(t, err)
	require.Equal(t, expected, col)
	require.EqualValues(t, 2, loads.Load())
}
