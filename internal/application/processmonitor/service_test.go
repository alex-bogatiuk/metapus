package processmonitor

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/domain/diagnostics"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
)

// fake is the store, the requests and the event log of one test; done lists
// what was done, in order.
type fake struct {
	eventlog.Writer
	running bool
	logErr  error
	done    []string
}

func (f *fake) List(context.Context) ([]diagnostics.DBProcess, error) {
	return nil, nil
}

func (f *fake) RunningQuery(context.Context, int32, time.Time) (string, bool, error) {
	return "SELECT ?", f.running, nil
}

func (f *fake) CancelQuery(context.Context, int32, time.Time) (bool, error) {
	f.done = append(f.done, "cancel")
	return true, nil
}

func (f *fake) Write(_ context.Context, event eventlog.Event) error {
	if f.logErr == nil {
		f.done = append(f.done, "event "+event.Details["query"].(string))
	}
	return f.logErr
}

func (f *fake) ListByTenant(string, time.Time) []diagnostics.InFlightRequest {
	return nil
}

func TestCancelRecordsFirst(t *testing.T) {
	t.Parallel()
	down := errors.New("event log is down")
	for _, tt := range []struct {
		name string
		give fake
		want []string
		err  error
	}{
		{"a running query", fake{running: true}, []string{"event SELECT ?", "cancel"}, nil},
		{"a query that has ended", fake{}, nil, nil},
		{"no record, no cancellation", fake{running: true, logErr: down}, nil, down},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := &tt.give
			result, err := New(f, f, f, "").Cancel(t.Context(), 42, time.Now(), "")
			require.ErrorIs(t, err, tt.err)
			require.Equal(t, tt.want, f.done)
			require.Equal(t, len(tt.want) == 2, result.Cancelled)
		})
	}
}
