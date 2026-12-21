package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/application/printtemplates"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
)

// PrintTemplatesHandler serves the tenant's templates of print forms under
// /system/print-templates.
type PrintTemplatesHandler struct {
	service *printtemplates.Service
}

// NewPrintTemplatesHandler creates the handler.
func NewPrintTemplatesHandler(service *printtemplates.Service) *PrintTemplatesHandler {
	return &PrintTemplatesHandler{service: service}
}

// List handles GET /system/print-templates.
func (h *PrintTemplatesHandler) List(c *gin.Context) {
	forms, err := h.service.List(c.Request.Context())
	if err != nil {
		abortWith(c, err)
		return
	}
	items := make([]dto.PrintTemplateForm, len(forms))
	for i, f := range forms {
		items[i] = printTemplateForm(f)
	}
	c.JSON(http.StatusOK, dto.PrintTemplateListResponse{Items: items})
}

// Get handles GET /system/print-templates/:entityKey/:formName.
func (h *PrintTemplatesHandler) Get(c *gin.Context) {
	form, body, err := h.service.Get(c.Request.Context(), c.Param("entityKey"), c.Param("formName"))
	if err != nil {
		abortWith(c, err)
		return
	}
	c.JSON(http.StatusOK, dto.PrintTemplateResponse{Form: printTemplateForm(form), Body: body})
}

// Save handles PUT /system/print-templates/:entityKey/:formName.
func (h *PrintTemplatesHandler) Save(c *gin.Context) {
	var req dto.SavePrintTemplateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		abortWith(c, apperror.NewInvalidRequest(err))
		return
	}
	ctx := c.Request.Context()
	if _, err := h.service.Save(ctx, c.Param("entityKey"), c.Param("formName"), req.Body, req.Version, c.ClientIP()); err != nil {
		abortWith(c, err)
		return
	}
	h.Get(c)
}

// Reset handles POST /system/print-templates/:entityKey/:formName/reset.
func (h *PrintTemplatesHandler) Reset(c *gin.Context) {
	var req dto.ResetPrintTemplateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		abortWith(c, apperror.NewInvalidRequest(err))
		return
	}
	if err := h.service.Reset(c.Request.Context(), c.Param("entityKey"), c.Param("formName"), req.Version, c.ClientIP()); err != nil {
		abortWith(c, err)
		return
	}
	h.Get(c)
}

// Preview handles POST /system/print-templates/:entityKey/:formName/preview.
func (h *PrintTemplatesHandler) Preview(c *gin.Context) {
	var req dto.PreviewPrintTemplateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		abortWith(c, apperror.NewInvalidRequest(err))
		return
	}
	var documentID *id.ID
	if req.DocumentID != nil && *req.DocumentID != "" {
		parsed, err := id.Parse(*req.DocumentID)
		if err != nil {
			abortWith(c, apperror.NewValidation("Неверный идентификатор документа"))
			return
		}
		documentID = &parsed
	}
	page, err := h.service.Preview(c.Request.Context(), c.Param("entityKey"), c.Param("formName"), req.Body, documentID)
	if err != nil {
		abortWith(c, err)
		return
	}
	c.JSON(http.StatusOK, dto.PreviewPrintTemplateResponse{HTML: string(page)})
}

func printTemplateForm(f printtemplates.Form) dto.PrintTemplateForm {
	out := dto.PrintTemplateForm{
		EntityKey: f.EntityKey, EntityLabel: f.EntityLabel, FormName: f.Name, Label: f.Label, PaperSize: f.PaperSize,
		Customized: f.Customized, Version: f.Version, UpdatedAt: f.UpdatedAt,
	}
	if f.UpdatedBy != nil {
		s := f.UpdatedBy.String()
		out.UpdatedBy = &s
	}
	return out
}

func abortWith(c *gin.Context, err error) {
	_ = c.Error(err)
	c.Abort()
}
