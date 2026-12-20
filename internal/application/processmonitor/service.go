// Package processmonitor shows what runs for the tenant and cancels a query
// that hangs.
package processmonitor

import (
	"context"
	"fmt"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain/diagnostics"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
)

// Service is the process monitor of one server instance.
type Service struct {
	processes diagnostics.ProcessStore
	requests  diagnostics.InFlightProvider
	events    eventlog.Writer
	instance  string
}

// New creates the monitor; instance names the server for people.
func New(processes diagnostics.ProcessStore, requests diagnostics.InFlightProvider, events eventlog.Writer, instance string) *Service {
	return &Service{processes: processes, requests: requests, events: events, instance: instance}
}

// Snapshot is what runs now, the request that asks included.
func (s *Service) Snapshot(ctx context.Context) (diagnostics.ProcessSnapshot, error) {
	processes, err := s.processes.List(ctx)
	if err != nil {
		return diagnostics.ProcessSnapshot{}, err
	}
	now := time.Now().UTC()
	return diagnostics.ProcessSnapshot{
		CapturedAt: now, Processes: processes, LockChains: diagnostics.BuildLockChains(processes),
		Instance: s.instance, Requests: s.requests.ListByTenant(tenant.GetTenantID(ctx), now),
	}, nil
}

// Cancel stops the query of the process pid started at queryStart. The signal
// cannot be taken back, so the event is stored first: without the record the
// query goes on.
func (s *Service) Cancel(ctx context.Context, pid int32, queryStart time.Time, clientIP string) (diagnostics.CancelQueryResult, error) {
	query, running, err := s.processes.RunningQuery(ctx, pid, queryStart)
	if err != nil || !running {
		return diagnostics.CancelQueryResult{}, err
	}
	if err := s.events.Write(ctx, eventlog.Event{
		Category: eventlog.CategorySystem, Severity: eventlog.SeverityWarning, EventType: eventlog.EventSystemQueryCancelled,
		ClientIP: clientIP, Message: fmt.Sprintf("Запрошена отмена запроса к базе, процесс %d", pid),
		Details: map[string]any{"pid": pid, "queryStart": queryStart, "query": query},
	}); err != nil {
		return diagnostics.CancelQueryResult{}, fmt.Errorf("record query cancellation: %w", err)
	}
	cancelled, err := s.processes.CancelQuery(ctx, pid, queryStart)
	return diagnostics.CancelQueryResult{Cancelled: cancelled}, err
}
