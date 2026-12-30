package equipment

import (
	"context"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

type Attempt struct {
	ID, AgentID       id.ID
	Generation        int64
	LeaseDigest       [32]byte
	Until             time.Time
	Closed            bool
	ResultFingerprint string
}

type Delivery interface {
	Enqueue(context.Context, Job, []byte) (id.ID, error)
	Apply(context.Context, Change) error
	NextProbe(ctx context.Context, place id.ID, busy []id.ID) (State, error)
	ProbePayload(ctx context.Context, job id.ID) ([]byte, error)
	Attempt(ctx context.Context, job, attempt id.ID) (Attempt, error)
	Renew(context.Context, Change) error
}

// A signal is only a hint. Durable work lives in the tenant database.
type Signals interface {
	Subscribe(tenant string, place id.ID) (<-chan struct{}, func())
	Publish(ctx context.Context, tenant string, place id.ID)
	Done() <-chan struct{}
}
