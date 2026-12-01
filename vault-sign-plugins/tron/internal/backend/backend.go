package backend

import (
	"context"
	"sync"
	"time"

	"github.com/hashicorp/vault/sdk/framework"
	"github.com/hashicorp/vault/sdk/logical"
)

// Factory returns a new backend as logical.Backend.
func Factory(ctx context.Context, conf *logical.BackendConfig) (logical.Backend, error) {
	b := backend()
	if err := b.Setup(ctx, conf); err != nil {
		return nil, err
	}
	return b, nil
}

type tronBackend struct {
	*framework.Backend
	signMu sync.Mutex
	clock  clock

	// tickMu guards the monotonic reading of the last periodic tick, which
	// lives only in memory: after a restart the first tick credits nothing.
	tickMu   sync.Mutex
	lastTick time.Duration
	ticked   bool

	// controlMu guards the per-process control state: whether a tenant was
	// armed by reconcile-and-unpause since start, its current control
	// nonce, and recent wallet derivations for rate limiting.
	controlMu    sync.Mutex
	armedTenants map[string]bool
	nonces       map[string]string
	derivations  map[string][]time.Time
}

// clock separates wall time from the process-monotonic time used to count
// plugin uptime, so tests can drive both and a wall-clock jump cannot
// shorten the policy activation wait.
type clock interface {
	Now() time.Time
	Monotonic() time.Duration
}

type systemClock struct{ start time.Time }

func (c systemClock) Now() time.Time           { return time.Now().UTC() }
func (c systemClock) Monotonic() time.Duration { return time.Since(c.start) }

func backend() *tronBackend {
	b := tronBackend{clock: systemClock{start: time.Now()}}
	b.Backend = &framework.Backend{
		PeriodicFunc: b.periodic,
		BackendType:  logical.TypeLogical,
		PathsSpecial: &logical.Paths{
			SealWrapStorage: []string{
				"tenants/",
			},
		},
		Paths: framework.PathAppend(
			pathConfig(&b), pathTransactionPolicy(&b), pathPolicyBundle(&b), pathControl(&b),
			pathSweepDestinations(&b), pathMerchantCustody(&b),
			pathWallets(&b),
			pathSign(&b),
		),
	}
	return &b
}
