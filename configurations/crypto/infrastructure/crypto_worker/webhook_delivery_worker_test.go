package crypto_worker

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/workerjob"
)

type panickingWebhookJobs struct {
	crypto.MerchantWebhookRepository
}

func (panickingWebhookJobs) ClaimDueJobs(context.Context, time.Time, int) ([]crypto.WebhookDeliveryJob, error) {
	panic("claim defect")
}

func TestWebhookDeliveryReturnsPanicOfItsExecutor(t *testing.T) {
	worker := NewWebhookDeliveryWorker(panickingWebhookJobs{}, nil, &workerjob.Recorder{})
	done := make(chan error, 1)
	go func() { done <- worker.Start(t.Context()) }()
	select {
	case err := <-done:
		require.ErrorContains(t, err, "panic: ")
	case <-time.After(5 * time.Second):
		t.Fatal("the worker keeps running without its executors")
	}
}
