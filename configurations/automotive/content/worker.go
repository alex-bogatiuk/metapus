package content

import (
	"context"
	"os"
	"strconv"
	"time"

	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/logger"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/workerjob"
)

const (
	_reminderWorkerPollInterval = 15 * time.Second
	_reminderWorkerBatchSize    = 50
)

func automotiveWorker(_ context.Context, _ configuration.WorkerEnv) (configuration.Worker, error) {
	return configuration.Worker{
		Tenant: func(_ context.Context, tenantEnv configuration.TenantEnv) (configuration.TenantWorker, error) {
			return configuration.TenantWorker{
				Components: []configuration.Component{
					{
						Name:       "automotive_reminders",
						Supervised: true,
						Run: func(ctx context.Context, ready func(bool)) error {
							return runRemindersComponent(ctx, tenantEnv, ready)
						},
					},
				},
			}, nil
		},
	}, nil
}

func runRemindersComponent(ctx context.Context, env configuration.TenantEnv, ready func(bool)) error {
	poll := _reminderWorkerPollInterval
	if raw := os.Getenv("AUTOMOTIVE_REMINDERS_POLL_SECONDS"); raw != "" {
		if sec, err := strconv.Atoi(raw); err == nil && sec >= 1 && sec <= 3600 {
			poll = time.Duration(sec) * time.Second
		}
	}
	workerID := "automotive-reminders"
	if host, err := os.Hostname(); err == nil && host != "" {
		workerID += "-" + host
	}

	engine := NewReminderEngine(
		func(ctx context.Context) (bool, error) { return optionEnabledDB(ctx, AutoService.Key()) },
		func(ctx context.Context) (bool, error) { return optionEnabledDB(ctx, trade.ResourceScheduling.Key()) },
	)

	if ready != nil {
		ready(true)
	}

	runCycle := func() error {
		return workerjob.Protect(ctx, func(ctx context.Context) error {
			work := func(ctx context.Context) (int, error) {
				if _, err := engine.ReconcileAll(ctx, nil); err != nil {
					logger.Warn(ctx, "automotive reminders reconcile failed", "err", err)
				}
				return engine.ProcessDueBatch(ctx, workerID, _reminderWorkerBatchSize)
			}
			if env.Jobs != nil {
				env.Jobs.RecordIfWork(ctx, "automotive.reminders", "reminders", work)
				return nil
			}
			_, err := work(ctx)
			return err
		})
	}

	if err := runCycle(); err != nil && ctx.Err() != nil {
		return ctx.Err()
	}

	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err := runCycle(); err != nil && ctx.Err() != nil {
				return ctx.Err()
			}
		}
	}
}

func optionEnabledDB(ctx context.Context, key string) (bool, error) {
	var enabled bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx,
		`SELECT enabled FROM sys_functional_options WHERE key = $1`, key,
	).Scan(&enabled)
	if err != nil {
		return false, nil
	}
	return enabled, nil
}
