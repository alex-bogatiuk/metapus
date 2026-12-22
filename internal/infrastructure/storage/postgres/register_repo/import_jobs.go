package register_repo

import (
	"context"
	"fmt"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/domain/notifications"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/operation_repo"
)

// ImportNotifier writes in-app notifications in the caller's transaction.
type ImportNotifier interface {
	CreateBatch(context.Context, []*notifications.Notification) error
}

type ImportJobs struct {
	*operation_repo.Jobs[registerimport.Options, registerimport.Result]
	events  eventlog.Writer
	notices ImportNotifier
	labels  map[string]string
}

// Location is the tenant's time zone, in which a file's periods are.
func (*ImportJobs) Location(ctx context.Context) (*time.Location, error) {
	return postgres.TenantLocation(ctx)
}

// NewImportJobs stores import jobs. With notices, the author of a started
// import is notified of its outcome in the transaction that records it.
func NewImportJobs(events eventlog.Writer, notices ImportNotifier, registers ...information.Declared) *ImportJobs {
	labels := make(map[string]string, len(registers))
	for _, register := range registers {
		labels[register.Schema().Key] = register.Schema().Label
	}
	r := &ImportJobs{events: events, notices: notices, labels: labels}
	r.Jobs = &operation_repo.Jobs[registerimport.Options, registerimport.Result]{
		Kind: registerimport.Kind, FirstPhase: "reading", InterruptedCode: apperror.CodeImportInterrupted, InterruptedMessage: "Загрузка прерывалась трижды",
		Terminal: r.terminal,
	}
	return r
}

func (r *ImportJobs) Put(ctx context.Context, uid id.ID, n int, hash, data []byte) error {
	if err := r.Store.Put(ctx, uid, n, hash, data); err != nil {
		return err
	}
	return r.Touch(ctx, uid)
}

func ImportTransaction(ctx context.Context, run func(context.Context) error) error {
	return postgres.MustGetTxManager(ctx).RunInTransaction(ctx, run)
}

func (r *ImportJobs) terminal(ctx context.Context, job registerimport.Job, status registerimport.Status) error {
	if err := r.events.Write(ctx, eventlog.Event{
		Category: eventlog.CategoryBackground, Severity: eventlog.SeverityInfo, EventType: "register_import.finished",
		Source: "register-import", UserID: job.Author.String(), EntityType: "register", EntityID: &job.ID,
		Message: "Загрузка регистра завершена", Details: map[string]any{"register": job.Key, "status": status},
	}); err != nil {
		return err
	}
	return r.notify(ctx, job, status)
}

// notify tells the author how a started import ended. A cancelled import
// was cancelled by its author, and an expired one was never started.
func (r *ImportJobs) notify(ctx context.Context, job registerimport.Job, status registerimport.Status) error {
	if r.notices == nil {
		return nil
	}
	label := r.labels[job.Key]
	if label == "" {
		label = job.Key
	}
	notice := &notifications.Notification{UserID: job.Author, Link: new("/registers/imports/" + job.ID.String())}
	switch status {
	case registerimport.Completed:
		notice.Title, notice.Severity = "Загрузка завершена", notifications.SeveritySuccess
		notice.Message = fmt.Sprintf("«%s», %s: записано %d, удалено %d", label, job.Name, job.Result.Written, job.Result.Deleted)
	case registerimport.Checked:
		notice.Title, notice.Severity = "Проверка файла завершена", notifications.SeverityInfo
		notice.Message = fmt.Sprintf("«%s», %s: будет записано %d, удалено %d", label, job.Name, job.Result.WouldWrite, job.Result.WouldDelete)
	case registerimport.Failed:
		notice.Title, notice.Severity = "Загрузка не выполнена", notifications.SeverityError
		notice.Message = fmt.Sprintf("«%s», %s: %s", label, job.Name, job.ErrorMessage)
		if job.Progress.ErrorCount > 0 {
			notice.Message += fmt.Sprintf(", ошибок: %d", job.Progress.ErrorCount)
		}
	default:
		return nil
	}
	return r.notices.CreateBatch(ctx, []*notifications.Notification{notice})
}
