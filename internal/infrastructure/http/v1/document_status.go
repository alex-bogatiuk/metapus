package v1

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// DocumentStatusHistoryHandler serves GET /:id/status-history of a document
// with a status model (entity.StatusModel); nil when it declares none.
type DocumentStatusHistoryHandler interface {
	StatusHistory() gin.HandlerFunc
}

// statusHistoryHandler answers with the status history of a document of
// def. The document is read first through get, so a user sees the history
// of only the documents the record policies let them read, and only when
// the read field policy shows them the status.
func statusHistoryHandler[PT any](def entity.Definition, get func(context.Context, id.ID) (PT, error)) gin.HandlerFunc {
	model := def.Statuses
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		docID, err := id.Parse(c.Param("id"))
		if err != nil {
			_ = c.Error(apperror.NewValidation("invalid id format"))
			c.Abort()
			return
		}
		if _, err := get(ctx, docID); err != nil {
			_ = c.Error(err)
			c.Abort()
			return
		}
		if policy := security.GetFieldPolicy(ctx, def.Key, "read"); policy != nil && !policy.IsFieldAllowed(model.Column) {
			c.JSON(http.StatusOK, dto.DocumentStatusHistoryResponse{
				Items:   []dto.DocumentStatusChange{},
				Summary: []dto.DocumentStatusDuration{},
			})
			return
		}
		history, err := postgres.DocumentStatusHistory(ctx, def.Key, docID)
		if err != nil {
			_ = c.Error(err)
			c.Abort()
			return
		}
		var authors []id.ID
		for _, change := range history {
			if change.ChangedBy != nil {
				authors = append(authors, *change.ChangedBy)
			}
		}
		cards, err := postgres.UserCards(ctx, authors)
		if err != nil {
			_ = c.Error(err)
			c.Abort()
			return
		}
		items := make([]dto.DocumentStatusChange, len(history))
		for i, change := range history {
			item := dto.DocumentStatusChange{
				Status: change.Status, StatusLabel: model.Label(change.Status),
				PreviousStatus: change.PreviousStatus, ChangedAt: change.ChangedAt,
			}
			if change.PreviousStatus != "" {
				item.PreviousStatusLabel = model.Label(change.PreviousStatus)
			}
			if change.ChangedBy != nil {
				item.ChangedBy = change.ChangedBy.String()
				item.ChangedByName = cards[*change.ChangedBy].DisplayName
			}
			items[i] = item
		}
		summary, work := statusDurations(model, items, time.Now())
		c.JSON(http.StatusOK, dto.DocumentStatusHistoryResponse{Items: items, Summary: summary, WorkSeconds: work})
	}
}

// statusDurations sets how long the document stayed in the status of each of
// items (oldest first) and returns the time in each status and the time in
// the statuses that are not closed. The current status counts until now
// unless it is closed.
func statusDurations(model entity.StatusModel, items []dto.DocumentStatusChange, now time.Time) ([]dto.DocumentStatusDuration, int64) {
	summary := []dto.DocumentStatusDuration{}
	var work int64
	for i := range items {
		item := &items[i]
		closed, current := model.Closed(item.Status), i == len(items)-1
		at := slices.IndexFunc(summary, func(s dto.DocumentStatusDuration) bool { return s.Status == item.Status })
		if at < 0 {
			at = len(summary)
			summary = append(summary, dto.DocumentStatusDuration{Status: item.Status, StatusLabel: item.StatusLabel})
		}
		summary[at].Visits++
		if current && closed {
			continue
		}
		until := now
		if !current {
			until = items[i+1].ChangedAt
		}
		seconds := max(int64(until.Sub(item.ChangedAt)/time.Second), 0)
		item.DurationSeconds = &seconds
		summary[at].TotalSeconds += seconds
		summary[at].Ongoing = current
		if !closed {
			work += seconds
		}
	}
	return summary, work
}

// DocumentSequenceHandler serves GET /:id/sequence of a document that
// restores a sequence (entity.SequenceRule.Restores); nil for the others.
type DocumentSequenceHandler interface {
	SequenceState() gin.HandlerFunc
}

// sequenceStateHandler answers with how far the sequence a closing of def
// restores is restored, seen from the closing read through get.
func sequenceStateHandler[PT any](def entity.Definition, get func(context.Context, id.ID) (PT, error)) gin.HandlerFunc {
	key := def.Sequence.Restores
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		docID, err := id.Parse(c.Param("id"))
		if err != nil {
			_ = c.Error(apperror.NewValidation("invalid id format"))
			c.Abort()
			return
		}
		doc, err := get(ctx, docID)
		if err != nil {
			_ = c.Error(err)
			c.Abort()
			return
		}
		closing, ok := any(doc).(entity.SequencePeriod)
		if !ok {
			_ = c.Error(apperror.NewInternal(fmt.Errorf("document %s restores sequence %s but has no period", def.Name, key)))
			c.Abort()
			return
		}
		partition, err := postgres.SequencePartition(def.Sequence, postgres.StructToMap(doc))
		if err != nil {
			_ = c.Error(apperror.NewInternal(err))
			c.Abort()
			return
		}
		boundary, restored, err := postgres.SequenceBoundary(ctx, key, partition)
		if err != nil {
			_ = c.Error(err)
			c.Abort()
			return
		}
		loc, err := postgres.TenantLocation(ctx)
		if err != nil {
			_ = c.Error(err)
			c.Abort()
			return
		}
		from, to := closing.SequencePeriod(loc)
		response := dto.SequenceStateResponse{Sequence: key, PeriodFrom: from, PeriodTo: to}
		if restored {
			posted := false
			if postable, ok := any(doc).(interface{ IsPosted() bool }); ok {
				posted = postable.IsPosted()
			}
			response.Boundary = &boundary
			day := types.DateOf(boundary, loc)
			response.BoundaryDate = &day
			response.Outdated = posted && boundary.Before(to)
			response.EarlierBroken = boundary.Before(from)
		}
		c.JSON(http.StatusOK, response)
	}
}
