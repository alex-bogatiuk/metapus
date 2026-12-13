package handlers

import (
	"context"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/application/command"
	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/jsoncodec"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

// Mask before resolving references so hidden fields cannot disclose related names.
func (h *BaseDocumentHandler[T, CreateDTO, UpdateDTO]) present(ctx context.Context, doc T) (any, error) {
	return h.projectResponse(ctx, doc, false)
}

func (h *BaseDocumentHandler[T, CreateDTO, UpdateDTO]) projectResponse(ctx context.Context, doc T, committed bool) (any, error) {
	projection := security.ProjectForRead(doc, security.GetFieldPolicy(ctx, h.entityName, "read"))
	var refs any
	if h.resolveRefs != nil {
		var err error
		refs, err = h.resolveRefs(ctx, projection)
		if err != nil {
			if !committed {
				return nil, err
			}
			logger.Warn(ctx, "document references unavailable after commit", "entity", h.entityName, "error", err)
			refs = nil
		}
	}
	response := h.ToDTO(projection, refs)
	if !committed && h.enrichReadResponse != nil {
		return h.enrichReadResponse(ctx, projection, response)
	}
	return response, nil
}

func (h *BaseDocumentHandler[T, CreateDTO, UpdateDTO]) respondMutation(c *gin.Context, status int, doc T) {
	ctx := c.Request.Context()
	manager, _ := tenant.GetTxManager(ctx)
	txm, _ := manager.(*postgres.TxManager)
	committed := txm == nil || txm.GetTx(ctx) == nil
	response, err := h.projectResponse(ctx, doc, committed)
	if err != nil {
		h.Error(c, err)
		return
	}
	if resource, ok := any(doc).(interface {
		GetID() id.ID
		GetVersion() int
	}); ok {
		middleware.SetCommandResource(c, resource.GetID().String(), resource.GetVersion())
	}
	c.JSON(status, response)
}

// ReplayPresenter returns a freshly authorized representation of the original
// resource. A durable command is never executed again to refresh its response.
func (h *BaseDocumentHandler[T, CreateDTO, UpdateDTO]) ReplayPresenter() middleware.ReplayPresenter {
	return func(ctx context.Context, result command.Result) (command.Result, error) {
		reads, ok := readaccess.FromContext(ctx)
		if !ok {
			return command.Result{}, apperror.NewForbidden("authorized reader is unavailable")
		}
		if _, err := reads.Require(ctx, h.entityName); err != nil {
			return command.Result{}, err
		}
		uid, err := id.Parse(result.ResourceID)
		if err != nil || id.IsNil(uid) {
			return command.Result{}, apperror.NewForbidden("command resource cannot be authorized")
		}
		err = postgres.ReadSnapshot(ctx, func(ctx context.Context) error {
			item, err := h.service.GetByID(ctx, uid)
			if err != nil {
				return err
			}
			response, err := h.present(ctx, item)
			if err != nil {
				return err
			}
			result.Payload, err = jsoncodec.Marshal(response)
			return err
		})
		return result, err
	}
}
