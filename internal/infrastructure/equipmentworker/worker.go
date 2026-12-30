// Package equipmentworker runs the platform tenant's deadline and signal loop.
package equipmentworker

import (
	"context"
	"errors"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
)

type Store interface {
	Due(context.Context) ([]id.ID, error)
	Maintain(context.Context, id.ID) (bool, error)
}
type Publisher interface {
	Publish(context.Context, string, id.ID)
}

type Worker struct {
	Store   Store
	Signals Publisher
}

func (w Worker) Tick(ctx context.Context) error {
	places, err := w.Store.Due(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for _, place := range places {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var wake bool
		err := tenant.ContextTxManager{}.RunInTransaction(ctx, func(ctx context.Context) error {
			var err error
			wake, err = w.Store.Maintain(ctx, place)
			return err
		})
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if wake && w.Signals != nil {
			w.Signals.Publish(ctx, tenant.GetTenantID(ctx), place)
		}
	}
	return errors.Join(failures...)
}

func (w Worker) Run(ctx context.Context) error {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		if err := w.Tick(ctx); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
