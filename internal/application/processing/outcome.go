package processing

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/domain/notifications"
)

// EventFinished records how a background command ended.
const EventFinished eventlog.EventType = "processing.finished"

// Notifier writes in-app notifications in the caller's transaction.
type Notifier interface {
	CreateBatch(context.Context, []*notifications.Notification) error
}

// Outcomes logs every finished background command and tells its author how it
// ended, in the transaction that records the final state.
type Outcomes struct {
	Events  eventlog.Writer
	Notices Notifier
}

func (o Outcomes) record(ctx context.Context, a *Action, state operation.State[Result]) error {
	title := fmt.Sprintf("«%s» — %s", a.owner.Label, a.Info.Label)
	event := eventlog.Event{
		Category: eventlog.CategoryBackground, Severity: eventlog.SeverityInfo, EventType: EventFinished,
		Source: "processing", UserID: state.Author.String(), EntityType: "processing", EntityID: &state.ID,
		Message: title + ": выполнение закончено",
		Details: map[string]any{
			"processing": a.owner.Key, "command": a.Info.Key, "queue": state.Key, "status": state.Status,
			"applied": state.Progress.Applied, "errors": state.Progress.ErrorCount,
		},
	}
	if state.Status == operation.Failed {
		event.Severity = eventlog.SeverityWarning
		event.Details["errorCode"] = state.ErrorCode
	}
	if state.CancelledBy != nil {
		event.Details["cancelledBy"] = state.CancelledBy.String()
	}
	if err := o.Events.Write(ctx, event); err != nil {
		return err
	}
	return o.notify(ctx, a, title, state)
}

// notify skips a cancellation by the author, who already knows of it.
func (o Outcomes) notify(ctx context.Context, a *Action, title string, state operation.State[Result]) error {
	link := a.owner.URL + "?" + url.Values{"command": {a.Info.Key}, "job": {state.ID.String()}}.Encode()
	notice := &notifications.Notification{UserID: state.Author, Link: &link, Message: title}
	switch {
	case state.Status == operation.Completed:
		notice.Title, notice.Severity = "Обработка завершена", notifications.SeveritySuccess
		if state.Progress.ErrorCount > 0 {
			notice.Title, notice.Severity = "Обработка завершена с ошибками", notifications.SeverityWarning
		}
		if state.Result.Message != "" {
			notice.Message += ": " + state.Result.Message
		}
	case state.Status == operation.Failed:
		notice.Title, notice.Severity = "Обработка не выполнена", notifications.SeverityError
		notice.Message += ": " + state.ErrorMessage
	case state.Status == operation.Cancelled && state.CancelledBy != nil && *state.CancelledBy != state.Author:
		notice.Title, notice.Severity = "Обработку отменил администратор", notifications.SeverityWarning
	default:
		return nil
	}
	if state.Progress.ErrorCount > 0 {
		notice.Message += fmt.Sprintf(", ошибок: %d", state.Progress.ErrorCount)
	}
	return o.Notices.CreateBatch(ctx, []*notifications.Notification{notice})
}

// JobSummary is a line of the list of runs. Message is the result or the error.
type JobSummary struct {
	ID         id.ID              `json:"id"`
	Command    string             `json:"command"`
	AuthorID   id.ID              `json:"authorId"`
	AuthorName string             `json:"authorName"`
	Status     operation.Status   `json:"status"`
	FileName   string             `json:"fileName"`
	Progress   operation.Progress `json:"progress"`
	Message    string             `json:"message"`
	CreatedAt  time.Time          `json:"createdAt"`
	FinishedAt *time.Time         `json:"finishedAt,omitzero"`
}
