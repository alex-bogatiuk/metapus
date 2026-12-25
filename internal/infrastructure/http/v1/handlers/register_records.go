package handlers

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/application/registeredit"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
)

// RegisterRecordReader reads the records of any register the user may read.
type RegisterRecordReader interface {
	Page(ctx context.Context, key string, f domain.ListFilter) (domain.CursorListResult[map[string]any], error)
	Count(ctx context.Context, key string, items []filter.Item) (int64, error)
}

// RegisterRecordsHandler serves the page of a register: its records, their
// number and, for a register open to it, a change made by hand.
type RegisterRecordsHandler struct {
	*BaseHandler
	reader RegisterRecordReader
	editor *registeredit.Editor
}

// NewRegisterRecordsHandler creates the handler.
func NewRegisterRecordsHandler(base *BaseHandler, reader RegisterRecordReader, editor *registeredit.Editor) *RegisterRecordsHandler {
	return &RegisterRecordsHandler{BaseHandler: base, reader: reader, editor: editor}
}

// List returns a page of records.
// GET /registers/:key/records
func (h *RegisterRecordsHandler) List(c *gin.Context) {
	f, ok := h.filter(c)
	if !ok {
		return
	}
	page, err := h.reader.Page(c.Request.Context(), c.Param("key"), f)
	if err != nil {
		h.Error(c, err)
		return
	}
	c.JSON(http.StatusOK, dto.RegisterRecordsResponse{
		Items: page.Items, NextCursor: page.NextCursor, PrevCursor: page.PrevCursor, HasMore: page.HasMore, HasPrev: page.HasPrev,
	})
}

// Count returns the number of the records the filter selects.
// GET /registers/:key/records/count
func (h *RegisterRecordsHandler) Count(c *gin.Context) {
	f, ok := h.filter(c)
	if !ok {
		return
	}
	if f.CursorReq != nil {
		h.Error(c, apperror.NewValidation("count does not accept a cursor"))
		return
	}
	total, err := h.reader.Count(c.Request.Context(), c.Param("key"), f.AdvancedFilters)
	if err != nil {
		h.Error(c, err)
		return
	}
	c.JSON(http.StatusOK, dto.ListCountResponse{TotalCount: &total})
}

func (h *RegisterRecordsHandler) filter(c *gin.Context) (domain.ListFilter, bool) {
	f, err := h.ParseListFilter(c, "")
	if err == nil && f.Search != "" {
		err = apperror.NewValidation("Поиск по регистру не поддерживается, используйте отбор")
	}
	if err != nil {
		h.Error(c, err)
		return f, false
	}
	return f, true
}

// Change adds, changes or deletes one record.
// POST /registers/:key/records/changes
func (h *RegisterRecordsHandler) Change(c *gin.Context) {
	var request dto.ChangeRegisterRecordRequest
	if !h.BindJSON(c, &request) {
		return
	}
	err := h.editor.Apply(c.Request.Context(), c.Param("key"), registeredit.Change{
		Original: request.Original, Record: request.Record, ClientIP: c.ClientIP(),
	})
	if err != nil {
		h.Error(c, err)
		return
	}
	h.NoContent(c)
}
