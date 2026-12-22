package crypto_worker

import (
	"context"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/workerjob"
)

// WebhookDeliveryWorker owns HTTP delivery independently of chain ingestion.
// Each executor claims one job, so no acquired lease waits in a local queue.
type WebhookDeliveryWorker struct {
	repo     crypto.MerchantWebhookRepository
	handler  *MerchantWebhookHandler
	recorder *workerjob.Recorder
}

func NewWebhookDeliveryWorker(repo crypto.MerchantWebhookRepository, handler *MerchantWebhookHandler, recorder *workerjob.Recorder) *WebhookDeliveryWorker {
	return &WebhookDeliveryWorker{repo: repo, handler: handler, recorder: recorder}
}

// Start runs until ctx ends or one of the goroutines panics, and returns
// after all of them.
func (w *WebhookDeliveryWorker) Start(ctx context.Context) error {
	group, ctx := errgroup.WithContext(ctx)
	for range 8 {
		group.Go(func() error { return workerjob.Protect(ctx, w.deliver) })
	}
	group.Go(func() error { return workerjob.Protect(ctx, w.recoverExpired) })
	return group.Wait()
}

func (w *WebhookDeliveryWorker) deliver(ctx context.Context) error {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for ctx.Err() == nil {
		claimed := false
		w.recorder.RecordIfWork(ctx, "webhook.deliver", "outbox", func(ctx context.Context) (int, error) {
			jobs, err := w.repo.ClaimDueJobs(ctx, time.Now().UTC(), 1)
			if err != nil || len(jobs) == 0 {
				return 0, err
			}
			claimed = true
			return 1, w.handler.DeliverJob(ctx, jobs[0])
		})
		if claimed {
			continue
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
	return nil
}

func (w *WebhookDeliveryWorker) recoverExpired(ctx context.Context) error {
	ticker := time.NewTicker(merchantWebhookRecoveryPeriod)
	defer ticker.Stop()
	for {
		w.recorder.RecordIfWork(ctx, "webhook.recover", "outbox", func(ctx context.Context) (int, error) {
			return 0, RecoverMerchantWebhookWork(ctx)
		})
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
