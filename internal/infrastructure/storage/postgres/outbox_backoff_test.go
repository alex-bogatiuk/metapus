package postgres

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestWebhookBackoffCoversTenAttemptsAcrossSeventyTwoHours(t *testing.T) {
	backoff := webhookBackoff()
	require.Equal(t, 30*time.Second, backoff.NextDelay(0))
	require.Equal(t, 90*time.Second, backoff.NextDelay(1))
	require.Equal(t, 8*time.Minute, backoff.NextDelay(2))
	require.Equal(t, 24*time.Hour, backoff.NextDelay(8))
	require.Equal(t, 24*time.Hour, backoff.NextDelay(99))

	var elapsed time.Duration
	for retry := 0; retry < 9; retry++ {
		elapsed += backoff.NextDelay(retry)
	}
	require.Equal(t, 72*time.Hour, elapsed)
}

type retryPolicyHandler struct {
	OutboxHandler
	policy RetryPolicy
}

func (h retryPolicyHandler) RetryPolicyFor(*OutboxMessage) RetryPolicy { return h.policy }

func TestOutboxRelayRetryPolicy(t *testing.T) {
	msg := &OutboxMessage{CreatedAt: time.Unix(100, 0)}
	defaults := NewOutboxRelay(nil, 1, nil).retryPolicy(msg)
	require.Equal(t, 5, defaults.MaxAttempts)
	require.Equal(t, 3*time.Minute, defaults.Backoff.NextDelay(2))

	deadline := msg.CreatedAt.Add(time.Hour)
	partial := retryPolicyHandler{policy: RetryPolicy{Deadline: deadline}}
	got := NewOutboxRelay(nil, 1, partial).retryPolicy(msg)
	require.Equal(t, deadline, got.Deadline)
	require.Equal(t, defaults.MaxAttempts, got.MaxAttempts)
	require.Equal(t, defaults.Backoff, got.Backoff)

	webhook := retryPolicyHandler{policy: WebhookRetryPolicy(msg)}
	require.Equal(t, webhook.policy, NewOutboxRelay(nil, 1, webhook).retryPolicy(msg))
}
