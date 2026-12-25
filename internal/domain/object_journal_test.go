package domain

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
)

type recordedEvents struct {
	eventlog.Writer
	events []eventlog.Event
}

func (r *recordedEvents) Write(_ context.Context, event eventlog.Event) error {
	r.events = append(r.events, event)
	return nil
}

type markingService struct {
	DocumentService[int]
	err error
}

func (s markingService) SetDeletionMark(context.Context, id.ID, bool) error { return s.err }

func TestFailureLogRecordsOnlyFailures(t *testing.T) {
	log, uid := &recordedEvents{}, id.New()
	require.NoError(t, WithFailureLog[int]("order", log)(markingService{}).SetDeletionMark(t.Context(), uid, true))
	require.Empty(t, log.events)

	refused := errors.New("refused")
	service := WithFailureLog[int]("order", log)(markingService{err: refused})
	require.ErrorIs(t, service.SetDeletionMark(t.Context(), uid, true), refused)
	require.ErrorIs(t, service.SetDeletionMark(t.Context(), uid, false), refused)
	require.Len(t, log.events, 2)
	require.Equal(t, eventlog.EventDocumentSetDeletionMark, log.events[0].EventType)
	require.Equal(t, eventlog.EventDocumentClearDeletionMark, log.events[1].EventType)
	require.Equal(t, eventlog.SeverityError, log.events[0].Severity)
	require.Equal(t, uid, *log.events[0].EntityID)
	require.Contains(t, log.events[0].Message, "refused")
}
