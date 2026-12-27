package v1

import (
	"context"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/application/attachment"
	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/application/tempfile"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts/spec"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/tempfile_repo"
)

// transferTimeout bounds one chunk of a file on the wire. The time limits of
// the server are for a whole request and are too short for a file.
const transferTimeout = 2 * time.Minute

// keepsFiles marks the registrations whose objects have files; the form offers
// them by EntityDef.Attachments.
type keepsFiles interface{ keepsFiles() bool }

func (r *AutoCatalog[T, PT]) keepsFiles() bool { return true }

// A read-only document has no update for the right to its files to follow.
func (r *AutoDocument[T, PT]) keepsFiles() bool { return !r.readOnly }

// objectFiles is the files of one entity, embedded in its handler.
type objectFiles struct{ files *attachment.Service }

func (o objectFiles) attachments() *attachment.Service { return o.files }

// newObjectFiles gives files the access of their object: get opens its card,
// change lets through whoever may update it.
func newObjectFiles[PT any](def entity.Definition, journal eventlog.Writer, get, change func(context.Context, id.ID) (PT, error), protect protectFiles[PT]) objectFiles {
	owner := attachment.Owner{
		Key: def.Key, Table: def.Table,
		Read: func(ctx context.Context, object id.ID) error {
			_, err := get(ctx, object)
			return err
		},
		Change: func(ctx context.Context, object id.ID) (any, error) { return change(ctx, object) },
	}
	if protect != nil {
		owner.Protect = func(ctx context.Context, object any, files []id.ID) (map[id.ID]string, error) {
			return protect(ctx, object.(PT), files)
		}
	}
	return objectFiles{attachment.NewService(owner, postgres.NewAttachmentRepo(), tempfile_repo.Store{}, journal)}
}

type protectFiles[PT any] func(ctx context.Context, doc PT, files []id.ID) (map[id.ID]string, error)

// ProtectFiles keeps files of a document from being removed: protect gets the
// stored document and names, with a reason for people, those of the files it
// must keep. It runs when a file is removed, under the lock of the document
// that its saving and posting take, and when the files are listed.
func (r *AutoDocument[T, PT]) ProtectFiles(protect func(ctx context.Context, doc PT, files []id.ID) (map[id.ID]string, error)) *AutoDocument[T, PT] {
	r.protect = protect
	return r
}

// Files reads the files of the document's objects for the user of ctx, with
// the rights the form of the document applies: a print form shows them, a hook
// of the document records them.
func (r *AutoDocument[T, PT]) Files(ctx context.Context) (attachment.Reader, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok || !r.keepsFiles() {
		return attachment.Reader{}, apperror.NewForbidden("Нет доступа к файлам документа")
	}
	def := r.EntityDefinition()
	service, _ := r.processingServices(reads, r.extensionSpecs())
	files := newObjectFiles(def, nil, service.GetByID, service.AuthorizeUpdate, r.protect)
	return attachment.NewReader(files.files, func(ctx context.Context) error {
		_, err := reads.Require(ctx, def.Key)
		return err
	}), nil
}

func attachmentContracts(bundle *spec.Bundle, def entity.Definition) {
	bundle.AddRoute(def, "GET", "/:id/files", "", "AttachmentListResponse")
	bundle.AddRoute(def, "POST", "/:id/files", "AttachFileRequest", "AttachmentResponse")
	bundle.AddRoute(def, "POST", "/:id/files/uploads", "CreateFileRequest", "FileUploadResponse")
	bundle.AddRoute(def, "PUT", "/:id/files/uploads/:fileId/chunks/:n", "PutFileChunkRequest", "")
	bundle.AddRoute(def, "GET", "/:id/files/:fileId/content", "", "")
	bundle.AddRoute(def, "DELETE", "/:id/files/:fileId", "", "AttachmentResponse")
	bundle.AddRoute(def, "POST", "/:id/files/:fileId/restore", "", "AttachmentResponse")
}

func mountAttachments(group *gin.RouterGroup, handler any, permission string) {
	provider, ok := handler.(interface{ attachments() *attachment.Service })
	if !ok || provider.attachments() == nil {
		return
	}
	h := attachmentHTTP{files: provider.attachments(), update: permission + ":update"}
	read, update := middleware.RequirePermission(permission+":read"), middleware.RequirePermission(h.update)
	files := group.Group("/:id/files")
	files.GET("", read, h.list)
	files.GET("/:fileId/content", read, h.content)
	files.POST("/uploads", update, h.beginUpload)
	files.PUT("/uploads/:fileId/chunks/:n", update, h.putChunk)
	files.POST("", update, h.attach)
	files.DELETE("/:fileId", update, h.change(h.files.Remove))
	files.POST("/:fileId/restore", update, h.change(h.files.Restore))
}

type attachmentHTTP struct {
	files  *attachment.Service
	update string // the permission to update the object
}

func pathID(c *gin.Context, name string) (id.ID, error) {
	value, err := id.Parse(c.Param(name))
	if err != nil {
		return value, apperror.NewValidation("invalid " + name + " format")
	}
	return value, nil
}

func (h attachmentHTTP) list(c *gin.Context) {
	object, err := pathID(c, "id")
	if err != nil {
		processingError(c, err)
		return
	}
	found, err := h.files.List(c.Request.Context(), object, middleware.HasPermission(c, h.update))
	if err != nil {
		processingError(c, err)
		return
	}
	c.JSON(http.StatusOK, dto.AttachmentListResponse{
		Items: attachmentsView(found.Files, found.Protected), Removed: attachmentsView(found.Removed, nil), CanChange: found.CanChange,
		MaxSize: attachment.MaxFileSize, MaxFiles: attachment.MaxFiles,
	})
}

func attachmentsView(files []attachment.File, protected map[id.ID]string) []dto.AttachmentResponse {
	view := make([]dto.AttachmentResponse, len(files))
	for i, file := range files {
		view[i] = attachmentView(file)
		view[i].Protected = protected[file.ID]
	}
	return view
}

func attachmentView(file attachment.File) dto.AttachmentResponse {
	return dto.AttachmentResponse{
		ID: file.ID, Name: file.Name, Size: file.Size, CreatedAt: file.CreatedAt, Author: file.Author,
		Preview: string(attachment.PreviewOf(file.MediaType)), RemovedAt: file.RemovedAt, RemovedBy: file.RemovedBy, KeptUntil: file.KeptUntil(),
	}
}

func (h attachmentHTTP) beginUpload(c *gin.Context) {
	object, err := pathID(c, "id")
	if err != nil {
		processingError(c, err)
		return
	}
	var request dto.CreateFileRequest
	if err := bindStrict(c, &request); err != nil {
		processingError(c, err)
		return
	}
	upload, err := h.files.BeginUpload(c.Request.Context(), object, request.FileName, request.Size, request.SHA256)
	if err != nil {
		processingError(c, err)
		return
	}
	c.JSON(http.StatusCreated, dto.FileUploadResponse{ID: upload.FileID, ChunkSize: tempfile.ChunkSize, Chunks: upload.Chunks})
}

func (h attachmentHTTP) putChunk(c *gin.Context) {
	upload, err := pathID(c, "fileId")
	if err == nil {
		err = putChunk(c, upload, h.files.PutChunk)
	}
	if err != nil {
		processingError(c, err)
	}
}

func (h attachmentHTTP) attach(c *gin.Context) {
	object, err := pathID(c, "id")
	if err != nil {
		processingError(c, err)
		return
	}
	var request dto.AttachFileRequest
	if err := bindStrict(c, &request); err != nil {
		processingError(c, err)
		return
	}
	file, err := h.files.Attach(c.Request.Context(), object, request.UploadID)
	if err != nil {
		processingError(c, err)
		return
	}
	c.JSON(http.StatusOK, attachmentView(file))
}

func (h attachmentHTTP) change(apply func(ctx context.Context, object, file id.ID) (attachment.File, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		object, err := pathID(c, "id")
		if err != nil {
			processingError(c, err)
			return
		}
		fileID, err := pathID(c, "fileId")
		if err != nil {
			processingError(c, err)
			return
		}
		file, err := apply(c.Request.Context(), object, fileID)
		if err != nil {
			processingError(c, err)
			return
		}
		c.JSON(http.StatusOK, attachmentView(file))
	}
}

// content sends a file for saving. A page shows a picture or a PDF from what
// it received, so nothing uploaded ever opens as a page of the application.
func (h attachmentHTTP) content(c *gin.Context) {
	object, err := pathID(c, "id")
	if err != nil {
		processingError(c, err)
		return
	}
	fileID, err := pathID(c, "fileId")
	if err != nil {
		processingError(c, err)
		return
	}
	file, content, err := h.files.Open(c.Request.Context(), object, fileID, middleware.HasPermission(c, h.update))
	if err != nil {
		processingError(c, err)
		return
	}
	mediaType := "application/octet-stream"
	if attachment.PreviewOf(file.MediaType) != attachment.PreviewNone {
		mediaType = file.MediaType
	}
	c.Header("Content-Type", mediaType)
	c.Header("Content-Length", strconv.FormatInt(file.Size, 10))
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Name}))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
	c.Header("Cache-Control", "private, no-store")
	c.Status(http.StatusOK)
	// After a failure the answer is shorter than its Content-Length, so the
	// browser does not take it for the whole file.
	if _, err := io.Copy(slowWriter{c}, content); err != nil {
		processingError(c, err)
	}
}

// slowWriter gives each piece of a file its own time to be sent.
type slowWriter struct{ c *gin.Context }

func (w slowWriter) Write(data []byte) (int, error) {
	allowSlowTransfer(w.c)
	return w.c.Writer.Write(data)
}

// allowSlowTransfer replaces the time limits of the server for this request.
// A writer without a connection, such as a test one, has none.
func allowSlowTransfer(c *gin.Context) {
	connection, deadline := http.NewResponseController(c.Writer), time.Now().Add(transferTimeout)
	_ = connection.SetReadDeadline(deadline)
	_ = connection.SetWriteDeadline(deadline)
}
