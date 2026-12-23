package v1

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/importing"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

func RegisterInformationImportRoutes(group *gin.RouterGroup, factories *FactoryRegistry, registry *metadata.Registry) {
	jobs := register_repo.NewImportJobs(postgres.NewEventLogRepo(), postgres.NewNotificationRepo(), factories.InformationRegisters()...)
	service := registerimport.NewService(jobs, register_repo.ImportTransaction, importing.OpenRegisterPreview,
		postgres.ImportCatalogLookup(registry), factories.InformationRegisters())
	h := registerImportHandler{service: service}
	group.GET("/registers/information", h.registers)
	registers := group.Group("/registers/information/:key")
	registers.GET("/import/fields", h.fields)
	registers.POST("/imports", h.create)
	registers.GET("/imports", h.list)

	imports := group.Group("/register-imports/:id")
	imports.PUT("/chunks/:n", h.byID(h.put))
	imports.POST("/preview", h.byID(h.preview))
	imports.POST("/start", h.byID(h.start))
	imports.GET("", h.byID(h.status))
	imports.GET("/errors", h.byID(h.errors))
	imports.POST("/cancel", h.byID(h.cancel))
}

type registerImportHandler struct{ service *registerimport.Service }

func (h registerImportHandler) byID(run func(*gin.Context, id.ID) error) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid, err := id.Parse(c.Param("id"))
		if err != nil {
			failRegisterImport(c, apperror.NewValidation("Некорректный ID загрузки"))
			return
		}
		if err := run(c, uid); err != nil {
			failRegisterImport(c, err)
		}
	}
}

func failRegisterImport(c *gin.Context, err error) {
	_ = c.Error(err)
	c.Abort()
}

func bindRegisterImport(c *gin.Context, dst any) error {
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return apperror.NewInvalidRequest(err)
	}
	var trailing json.RawMessage
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return apperror.NewInvalidRequest(err)
	}
	return nil
}

func (h registerImportHandler) registers(c *gin.Context) {
	c.JSON(http.StatusOK, h.service.Registers(c.Request.Context()))
}

func (h registerImportHandler) fields(c *gin.Context) {
	fields, err := h.service.Fields(c.Request.Context(), c.Param("key"))
	if err != nil {
		failRegisterImport(c, err)
		return
	}
	c.JSON(http.StatusOK, fields)
}

func (h registerImportHandler) create(c *gin.Context) {
	var request dto.CreateFileRequest
	if err := bindRegisterImport(c, &request); err != nil {
		failRegisterImport(c, err)
		return
	}
	job, err := h.service.Create(c.Request.Context(), c.Param("key"), request.FileName, request.Size, request.SHA256)
	if err != nil {
		failRegisterImport(c, err)
		return
	}
	c.JSON(http.StatusCreated, dto.FileUploadResponse{ID: job.ID, ChunkSize: registerimport.ChunkSize, Chunks: job.Chunks})
}

func (h registerImportHandler) put(c *gin.Context, uid id.ID) error {
	return putChunk(c, uid, h.service.Put)
}

// putChunk stores one part of an upload.
func putChunk(c *gin.Context, uid id.ID, put func(ctx context.Context, uid id.ID, n int, data []byte, sha string) error) error {
	n, err := strconv.Atoi(c.Param("n"))
	if err != nil {
		return apperror.NewBusinessRule(apperror.CodeValidation, "Некорректный номер части")
	}
	var request dto.PutFileChunkRequest
	if err := bindRegisterImport(c, &request); err != nil {
		return err
	}
	if len(request.Content) > base64.StdEncoding.EncodedLen(registerimport.ChunkSize) {
		return apperror.NewBusinessRule(apperror.CodeValidation, "Часть превышает допустимый размер")
	}
	data, err := base64.StdEncoding.Strict().DecodeString(request.Content)
	if err != nil {
		return apperror.NewBusinessRule(apperror.CodeValidation, "Часть должна быть закодирована в base64")
	}
	if err := put(c.Request.Context(), uid, n, data, request.SHA256); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}

func (h registerImportHandler) preview(c *gin.Context, uid id.ID) error {
	preview, err := h.service.Preview(c.Request.Context(), uid)
	if err == nil {
		c.JSON(http.StatusOK, preview)
	}
	return err
}

func (h registerImportHandler) start(c *gin.Context, uid id.ID) error {
	var options registerimport.Options
	if err := bindRegisterImport(c, &options); err != nil {
		return err
	}
	if err := h.service.Start(c.Request.Context(), uid, options); err != nil {
		return err
	}
	c.Status(http.StatusAccepted)
	return nil
}

func (h registerImportHandler) cancel(c *gin.Context, uid id.ID) error {
	if err := h.service.Cancel(c.Request.Context(), uid); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}

func (h registerImportHandler) status(c *gin.Context, uid id.ID) error {
	ctx := c.Request.Context()
	job, err := h.service.Get(ctx, uid)
	if err == nil {
		c.JSON(http.StatusOK, dto.RegisterImportView(job, registerimport.CanSeeDetails(ctx, job)))
	}
	return err
}

func (h registerImportHandler) list(c *gin.Context) {
	offset, limit, err := operationPage(c, "offset", 1_000_000)
	if err != nil {
		failRegisterImport(c, err)
		return
	}
	ctx := c.Request.Context()
	jobs, err := h.service.List(ctx, c.Param("key"), uint64(offset), uint64(limit))
	if err != nil {
		failRegisterImport(c, err)
		return
	}
	views := make([]dto.RegisterImportResponse, 0, len(jobs))
	for _, job := range jobs {
		views = append(views, dto.RegisterImportView(job, registerimport.CanSeeDetails(ctx, job)))
	}
	c.JSON(http.StatusOK, views)
}

func (h registerImportHandler) errors(c *gin.Context, uid id.ID) error {
	after, limit, err := operationPage(c, "after", registerimport.MaxErrors)
	if err != nil {
		return err
	}
	rows, err := h.service.Errors(c.Request.Context(), uid, after, limit)
	if err == nil {
		c.JSON(http.StatusOK, rows)
	}
	return err
}

func operationPage(c *gin.Context, cursor string, maximum int) (int, int, error) {
	offset, offsetErr := strconv.Atoi(c.DefaultQuery(cursor, "0"))
	limit, limitErr := strconv.Atoi(c.DefaultQuery("limit", "100"))
	if offsetErr != nil || limitErr != nil || offset < 0 || offset > maximum || limit < 1 || limit > 100 {
		return 0, 0, apperror.NewValidation("Некорректные параметры страницы")
	}
	return offset, limit, nil
}
