// Package checkout executes one authorized phase in the processing queue.
// Replaying a queue entry cannot acquire the same revision twice.
package checkout

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail/fiscal"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/tenant"
)

type Store interface {
	Load(context.Context, id.ID) (fiscal.Intent, error)
	Save(context.Context, fiscal.Intent, string, string) error
}
type Gateway interface {
	Invoke(context.Context, fiscal.Intent, fiscal.Step, string) fiscal.Evidence
}
type Service struct {
	Store     Store
	Authorize func(context.Context, fiscal.Intent) error
	Connect   func(context.Context, fiscal.Intent, fiscal.Step) (Gateway, error)
}

func (s Service) Run(ctx context.Context, receipt id.ID, revision int64, step fiscal.Step, ref string) error {
	tx, err := tenant.GetTxManager(ctx)
	if err != nil {
		return err
	}
	var i fiscal.Intent
	var client Gateway
	err = tx.RunInTransaction(ctx, func(ctx context.Context) error {
		var e error
		i, e = s.Store.Load(ctx, receipt)
		if e != nil {
			return e
		}
		if e = s.Authorize(ctx, i); e != nil {
			return e
		}
		if i.Revision != revision {
			return fiscal.Blocked()
		}
		if e = i.Begin(step, ref); e != nil {
			return e
		}
		client, e = s.Connect(ctx, i, step)
		if e != nil {
			return e
		}
		action := "start_" + string(step)
		if ref != "" {
			action = "manual_" + string(step)
		}
		return s.Store.Save(ctx, i, action, "")
	})
	if err != nil {
		return err
	}
	evidence := client.Invoke(ctx, i, step, ref)
	return tx.RunInTransaction(ctx, func(ctx context.Context) error {
		current, err := s.Store.Load(ctx, receipt)
		if err != nil {
			return err
		}
		if current.Attempt != i.Attempt {
			return nil
		}
		if current.Revision != revision+1 {
			// A lookup may overtake the original response. Accept only a matching
			// positive result while still uncertain, never replace a terminal decision.
			awaitingHold := step == fiscal.Pay && current.CancelRequested && current.BankDecision == ""
			if current.Finished() || evidence.State != fiscal.Confirmed && !awaitingHold {
				return nil
			}
			if step == fiscal.CheckReceipt || step == fiscal.Register {
				if current.Fiscal != fiscal.Unknown && current.Fiscal != fiscal.Pending {
					return nil
				}
			} else if current.Payment != fiscal.Unknown && current.Payment != fiscal.Pending {
				return nil
			}
		}
		current.Complete(step, evidence)
		return s.Store.Save(ctx, current, "result_"+string(step), "")
	})
}
