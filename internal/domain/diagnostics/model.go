// Package diagnostics describes what runs for a tenant right now: the
// processes of its database, who waits for whose lock, and the HTTP requests
// the server is serving.
package diagnostics

import (
	"context"
	"time"
)

// DBProcess is a process of the tenant's database. QueryStart tells the query
// from the next ones of the same connection. DurationMs is how long the query
// runs, or how long the process has been in its state when none does.
// BlockingPIDs names processes of the same list; a process may wait for a lock
// and have none, as when another database holds it.
type DBProcess struct {
	PID             int32      `json:"pid"`
	State           string     `json:"state"`
	BackendType     string     `json:"backendType"`
	ApplicationName string     `json:"applicationName,omitempty"`
	WaitsForLock    bool       `json:"waitsForLock"`
	QueryStart      *time.Time `json:"queryStart,omitempty"`
	DurationMs      int64      `json:"durationMs"`
	TransactionMs   *int64     `json:"transactionMs,omitempty"`
	QueryPreview    string     `json:"queryPreview,omitempty"`
	BlockingPIDs    []int32    `json:"blockingPids"`
}

// LockChainNode is a process and those that wait behind it.
type LockChainNode struct {
	PID     int32           `json:"pid"`
	Blocked []LockChainNode `json:"blocked"`
}

// InFlightRequest is an HTTP request the server is serving.
type InFlightRequest struct {
	RequestID  string    `json:"requestId"`
	Method     string    `json:"method"`
	Route      string    `json:"route"`
	UserID     string    `json:"userId,omitempty"`
	UserEmail  string    `json:"userEmail,omitempty"`
	StartedAt  time.Time `json:"startedAt"`
	DurationMs int64     `json:"durationMs"`
}

// ProcessSnapshot is the processes of the tenant's database and the requests
// of one server instance, the one that answered: another instance has its own.
type ProcessSnapshot struct {
	CapturedAt time.Time         `json:"capturedAt"`
	Processes  []DBProcess       `json:"processes"`
	LockChains []LockChainNode   `json:"lockChains"`
	Instance   string            `json:"instance"`
	Requests   []InFlightRequest `json:"requests"`
}

// CancelQueryRequest names the query to cancel within its process.
type CancelQueryRequest struct {
	QueryStart time.Time `json:"queryStart" binding:"required"`
}

// CancelQueryResult tells whether the query was running and got the signal.
type CancelQueryResult struct {
	Cancelled bool `json:"cancelled"`
}

// ProcessStore reads and cancels the processes of the tenant's database. The
// process that asks is left out.
type ProcessStore interface {
	List(ctx context.Context) ([]DBProcess, error)
	// RunningQuery is the preview of the query of pid started at queryStart;
	// false when it no longer runs.
	RunningQuery(ctx context.Context, pid int32, queryStart time.Time) (string, bool, error)
	// CancelQuery signals the process to stop the same query; false when it no
	// longer runs.
	CancelQuery(ctx context.Context, pid int32, queryStart time.Time) (bool, error)
}

// InFlightProvider lists the requests of one tenant, the longest first.
type InFlightProvider interface {
	ListByTenant(tenantID string, now time.Time) []InFlightRequest
}
