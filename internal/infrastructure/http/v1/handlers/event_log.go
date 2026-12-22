package handlers

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/cursor"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
)

// parseDateParam parses a date query parameter accepting both RFC3339 and plain date (YYYY-MM-DD).
// When endOfDay is true and only a date is provided, it returns 23:59:59.999999999 of that day.
func parseDateParam(raw string, endOfDay bool) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, nil
	}
	t, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return time.Time{}, err
	}
	if endOfDay {
		t = t.Add(24*time.Hour - time.Nanosecond)
	}
	return t, nil
}

// EventLogHandler provides HTTP handlers for the system event log.
type EventLogHandler struct {
	BaseHandler
	reader eventlog.Reader
}

// NewEventLogHandler creates a new event log handler.
func NewEventLogHandler(reader eventlog.Reader) *EventLogHandler {
	return &EventLogHandler{reader: reader}
}

// parseEventLogFilter reads the filter that the list and its statistics share.
func parseEventLogFilter(c *gin.Context) (eventlog.Filter, error) {
	f := eventlog.DefaultFilter()
	if v := c.Query("category"); v != "" {
		for cat := range strings.SplitSeq(v, ",") {
			f.Categories = append(f.Categories, eventlog.Category(strings.TrimSpace(cat)))
		}
	}
	if v := c.Query("severity"); v != "" {
		for sev := range strings.SplitSeq(v, ",") {
			f.Severities = append(f.Severities, eventlog.Severity(strings.TrimSpace(sev)))
		}
	}
	if v := c.Query("eventType"); v != "" {
		f.EventType = v
	}
	if v := c.Query("excludeEventType"); v != "" {
		for eventType := range strings.SplitSeq(v, ",") {
			f.ExcludeEventTypes = append(f.ExcludeEventTypes, eventlog.EventType(strings.TrimSpace(eventType)))
		}
	}
	if v := c.Query("userId"); v != "" {
		f.UserID = v
	}
	if v := c.Query("entityType"); v != "" {
		f.EntityType = v
	}
	if v := c.Query("entityId"); v != "" {
		parsed, err := id.Parse(v)
		if err != nil {
			return f, apperror.NewValidation("invalid entityId")
		}
		f.EntityID = &parsed
	}
	if v := c.Query("entityNumber"); v != "" {
		f.EntityNumber = v
	}
	if v := c.Query("source"); v != "" {
		f.Source = v
	}
	if v := c.Query("search"); v != "" {
		f.Search = v
	}
	if v := c.Query("traceId"); v != "" {
		f.TraceID = v
	}
	if v := c.Query("dateFrom"); v != "" {
		t, err := parseDateParam(v, false)
		if err != nil {
			return f, apperror.NewValidation("invalid dateFrom format, expected YYYY-MM-DD or RFC3339")
		}
		f.DateFrom = &t
	}
	if v := c.Query("dateTo"); v != "" {
		t, err := parseDateParam(v, true)
		if err != nil {
			return f, apperror.NewValidation("invalid dateTo format, expected YYYY-MM-DD or RFC3339")
		}
		f.DateTo = &t
	}
	return f, nil
}

// List handles GET /system/event-log — list events with cursor pagination.
func (h *EventLogHandler) List(c *gin.Context) {
	ctx := c.Request.Context()

	f, err := parseEventLogFilter(c)
	if err != nil {
		h.Error(c, err)
		return
	}
	if v := c.Query("orderBy"); v != "" {
		f.OrderBy = v
	}

	// Parse cursor pagination
	var cursorReq *cursor.Request
	if after := c.Query("after"); after != "" {
		cursorReq = &cursor.Request{Direction: cursor.DirAfter, Token: after}
	} else if before := c.Query("before"); before != "" {
		cursorReq = &cursor.Request{Direction: cursor.DirBefore, Token: before}
	}

	result, err := h.reader.List(ctx, f, cursorReq)
	if err != nil {
		h.Error(c, err)
		return
	}

	c.JSON(http.StatusOK, dto.CursorListResponse{
		Items:      dto.FromEventLogEntries(result.Items),
		NextCursor: result.NextCursor,
		PrevCursor: result.PrevCursor,
		HasMore:    result.HasMore,
		HasPrev:    result.HasPrev,
		TotalCount: &result.TotalCount,
	})
}

// Get handles GET /system/event-log/:id — get single event details.
func (h *EventLogHandler) Get(c *gin.Context) {
	ctx := c.Request.Context()

	eventID, err := id.Parse(c.Param("id"))
	if err != nil {
		h.Error(c, apperror.NewValidation("invalid event id"))
		return
	}

	event, err := h.reader.GetByID(ctx, eventID)
	if err != nil {
		h.Error(c, err)
		return
	}

	c.JSON(http.StatusOK, dto.FromEventLogEntry(event))
}

// Trace handles GET /system/event-log/trace/:traceId — get trace chain.
func (h *EventLogHandler) Trace(c *gin.Context) {
	ctx := c.Request.Context()

	traceID := c.Param("traceId")
	if traceID == "" {
		h.Error(c, apperror.NewValidation("traceId is required"))
		return
	}

	events, err := h.reader.GetByTraceID(ctx, traceID)
	if err != nil {
		h.Error(c, err)
		return
	}

	c.JSON(http.StatusOK, dto.EventLogTraceResponse{Items: dto.FromEventLogEntries(events)})
}

// Stats handles GET /system/event-log/stats — the count of each severity among
// the events of the list's filter.
func (h *EventLogHandler) Stats(c *gin.Context) {
	f, err := parseEventLogFilter(c)
	if err != nil {
		h.Error(c, err)
		return
	}
	stats, err := h.reader.GetStats(c.Request.Context(), f)
	if err != nil {
		h.Error(c, err)
		return
	}
	c.JSON(http.StatusOK, dto.FromEventLogStats(stats))
}
