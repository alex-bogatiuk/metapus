package registerimport

import (
	"context"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
)

const (
	AfterResolve = "after_resolve"
	AfterBatch   = "after_batch"
	BeforeApply  = "before_apply"
	BeforeFinish = "before_finish"
	AfterFinish  = "after_finish"
)

type rollbackData struct{}

func (rollbackData) Error() string { return "roll back register import data" }

type Worker struct {
	Service            *Service
	Attempts           Attempts
	Open               OpenUpload
	Stage              OpenStage
	Principal          func(context.Context, id.ID) (context.Context, error)
	FieldOptions       *options.Fields
	ClassifyApplyError func(error) error
	// Barrier observes a milestone inside the attempt. Production leaves it nil.
	Barrier      func(context.Context, Job, string) error
	MonitorTicks operation.AttemptTicks
	AttemptClock operation.AttemptClock
}

func (w *Worker) barrier(ctx context.Context, job Job, point string) error {
	if w.Barrier != nil {
		if err := w.Barrier(ctx, job, point); err != nil {
			return err
		}
	}
	return ctx.Err()
}

type progress = operation.Attempt[Options, Result]

func (w *Worker) runner() *operation.Worker[Options, Result] {
	return &operation.Worker[Options, Result]{
		Attempts: w.Attempts, Transaction: w.Service.transaction, Execute: w.runData,
		MonitorTicks: w.MonitorTicks, AttemptClock: w.AttemptClock,
		InitialPhase: "reading", FailureMessage: "Не удалось выполнить загрузку",
	}
}

func (w *Worker) Run(ctx context.Context, ready func(bool)) error {
	return w.runner().Run(ctx, ready)
}

func (w *Worker) RunOne(ctx context.Context) (bool, error) {
	return w.runner().RunOne(ctx)
}
