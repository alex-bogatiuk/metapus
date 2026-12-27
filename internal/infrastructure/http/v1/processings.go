package v1

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/application/command"
	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/processing"
	"github.com/alex-bogatiuk/metapus/internal/application/tempfile"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/operation_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/tempfile_repo"
)

// ProcessingQueues builds matching HTTP/worker queues from the same declarations.
func ProcessingQueues(r *FactoryRegistry, bind func(context.Context) (context.Context, error)) map[string]*processing.Queue {
	outcomes := processing.Outcomes{Events: postgres.NewEventLogRepo(), Notices: postgres.NewNotificationRepo()}
	queues := make(map[string]*processing.Queue)
	for _, a := range r.processings.Actions() {
		if a.Background() {
			queues[a.Code()] = operation_repo.NewQueue(a.Operation(bind, outcomes))
		}
	}
	return queues
}

// parameterViolation checks the binding rules of processing parameters.
func parameterViolation(params any) *processing.Violation {
	err := binding.Validator.ValidateStruct(params)
	if err == nil {
		return nil
	}
	var broken validator.ValidationErrors
	if !errors.As(err, &broken) || len(broken) == 0 {
		return &processing.Violation{}
	}
	path := strings.TrimPrefix(broken[0].StructNamespace(), reflect.Indirect(reflect.ValueOf(params)).Type().Name()+".")
	return &processing.Violation{Path: path, Missing: strings.HasPrefix(broken[0].Tag(), "required")}
}

type processingHTTP struct {
	registry *processing.Registry
	files    *tempfile.Service
	queues   map[string]*processing.Queue
	executor *command.Executor
}

func RegisterProcessingRoutes(group *gin.RouterGroup, r *FactoryRegistry, checker middleware.StepUpChecker, writer middleware.DirectEventWriter) {
	h := processingHTTP{registry: r.processings, files: tempfile.New(tempfile_repo.Store{}), queues: ProcessingQueues(r, r.FieldOptions().Rebind),
		executor: command.NewExecutor(tenant.ContextTxManager{}, postgres.NewCommandRepository())}
	group.GET("/meta/processings", func(c *gin.Context) { c.JSON(http.StatusOK, h.registry.Tree(c.Request.Context())) })
	root := group.Group("/processings")
	root.GET("", func(c *gin.Context) { c.JSON(http.StatusOK, h.registry.List(c.Request.Context())) })
	root.GET("/:key", func(c *gin.Context) {
		meta, err := h.registry.Metadata(c.Request.Context(), c.Param("key"))
		if err != nil {
			processingError(c, err)
			return
		}
		c.JSON(http.StatusOK, meta)
	})
	root.GET("/:key/jobs", h.runs)
	root.POST("/:key/files", h.createFile)
	root.PUT("/:key/files/:id/chunks/:n", h.putFileChunk)
	actions := root.Group("/:key/commands/:command")
	actions.POST("/preview", h.handle(true))
	actions.POST("/run", func(c *gin.Context) {
		a, err := h.lookup(c)
		if err != nil {
			processingError(c, err)
			return
		}
		if a.Info.Sensitive {
			middleware.SensitiveActionGuard(checker, a.Code(), writer)(c)
			return
		}
		c.Next()
	}, h.handle(false))
	jobs := actions.Group("/jobs/:id")
	jobs.GET("", h.job("get"))
	jobs.GET("/errors", h.job("errors"))
	jobs.GET("/parameters", h.job("parameters"))
	jobs.POST("/cancel", h.job("cancel"))
}

func processingError(c *gin.Context, err error) {
	_ = c.Error(err)
	c.Abort()
}

func (h processingHTTP) lookup(c *gin.Context) (*processing.Action, error) {
	return h.registry.Lookup(c.Request.Context(), c.Param("key"), c.Param("command"))
}

func (h processingHTTP) handle(preview bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		a, err := h.lookup(c)
		if err != nil {
			processingError(c, err)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20))
		if err != nil {
			processingError(c, apperror.NewInvalidRequest(err))
			return
		}
		ctx := c.Request.Context()
		if preview {
			var result processing.Result
			opts := postgres.DefaultTxOptions()
			opts.AccessMode = pgx.ReadOnly
			err = postgres.MustGetTxManager(ctx).RunInTransactionWithOptions(ctx, opts, func(tx context.Context) error {
				var e error
				result, e = a.Preview(tx, body)
				return e
			})
			if err != nil {
				processingError(c, err)
				return
			}
			c.JSON(http.StatusOK, result)
			return
		}
		out, err := a.Invoke(ctx, body, c.GetHeader("Idempotency-Key"), h.executor, h.queues[a.Code()])
		if err != nil {
			processingError(c, err)
			return
		}
		status := http.StatusOK
		if out.JobID != nil {
			status = http.StatusAccepted
		}
		c.JSON(status, out)
	}
}

// runs lists the user's own background runs, or everyone's to an administrator.
func (h processingHTTP) runs(c *gin.Context) {
	ctx := c.Request.Context()
	actions, err := h.registry.BackgroundActions(ctx, c.Param("key"))
	if err != nil {
		processingError(c, err)
		return
	}
	offset, limit, err := operationPage(c, "offset", 1_000_000)
	if err != nil {
		processingError(c, err)
		return
	}
	jobs, err := processingRuns(ctx, actions, offset, limit)
	if err != nil {
		processingError(c, err)
		return
	}
	c.JSON(http.StatusOK, jobs)
}

func processingRuns(ctx context.Context, actions []*processing.Action, offset, limit int) ([]processing.JobSummary, error) {
	user, err := tempfile.Owner(ctx)
	if err != nil {
		return nil, err
	}
	everyone := appctx.GetUser(ctx).IsAdmin
	author := &user
	if everyone {
		author = nil
	}
	commands := make(map[string]string, len(actions))
	for _, a := range actions {
		commands[a.Code()] = a.Info.Key
	}
	rows, err := operation_repo.Recent(ctx, slices.Sorted(maps.Keys(commands)), author, offset, limit)
	if err != nil {
		return nil, err
	}
	var names map[id.ID]postgres.UserCard
	if everyone {
		authors := make([]id.ID, len(rows))
		for i, row := range rows {
			authors[i] = row.Author
		}
		if names, err = postgres.UserCards(ctx, authors); err != nil {
			return nil, err
		}
	}
	jobs := make([]processing.JobSummary, len(rows))
	for i, row := range rows {
		jobs[i] = processing.JobSummary{ID: row.ID, Command: commands[row.Kind], AuthorID: row.Author, AuthorName: names[row.Author].DisplayName,
			Status: row.Status, FileName: row.FileName, Progress: row.Progress, Message: row.Message, CreatedAt: row.CreatedAt, FinishedAt: row.FinishedAt}
	}
	return jobs, nil
}

func (h processingHTTP) job(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		a, err := h.lookup(c)
		if err != nil {
			processingError(c, err)
			return
		}
		q := h.queues[a.Code()]
		if q == nil {
			processingError(c, apperror.NewNotFound("operation", a.Info.Key))
			return
		}
		uid, err := id.Parse(c.Param("id"))
		if err != nil {
			processingError(c, apperror.NewValidation("Некорректный номер задания"))
			return
		}
		ctx := c.Request.Context()
		switch action {
		case "get":
			state, err := q.Get(ctx, uid)
			if err != nil {
				processingError(c, err)
				return
			}
			c.JSON(http.StatusOK, processing.JobView(state))
		case "errors":
			after, limit, err := operationPage(c, "after", operation.MaxErrors)
			if err != nil {
				processingError(c, err)
				return
			}
			rows, err := q.Errors(ctx, uid, after, limit)
			if err != nil {
				processingError(c, err)
				return
			}
			c.JSON(http.StatusOK, rows)
		case "parameters":
			params, err := q.Options(ctx, uid)
			if err != nil {
				processingError(c, err)
				return
			}
			c.JSON(http.StatusOK, params)
		case "cancel":
			if err := q.Cancel(ctx, uid); err != nil {
				processingError(c, err)
				return
			}
			c.Status(http.StatusNoContent)
		}
	}
}

// createFile starts the upload of a file for a parameter of the processing.
func (h processingHTTP) createFile(c *gin.Context) {
	ctx := c.Request.Context()
	if err := h.registry.AcceptsFile(ctx, c.Param("key")); err != nil {
		processingError(c, err)
		return
	}
	var request dto.CreateFileRequest
	if err := bindStrict(c, &request); err != nil {
		processingError(c, err)
		return
	}
	file, err := h.files.Create(ctx, request.FileName, request.Size, request.SHA256)
	if err != nil {
		processingError(c, err)
		return
	}
	c.JSON(http.StatusCreated, dto.FileUploadResponse{ID: file.FileID, ChunkSize: tempfile.ChunkSize, Chunks: file.Chunks})
}

func (h processingHTTP) putFileChunk(c *gin.Context) {
	if err := h.registry.AcceptsFile(c.Request.Context(), c.Param("key")); err != nil {
		processingError(c, err)
		return
	}
	uid, err := id.Parse(c.Param("id"))
	if err != nil {
		processingError(c, apperror.NewValidation("Некорректный ID файла"))
		return
	}
	if err := putChunk(c, uid, h.files.Put); err != nil {
		processingError(c, err)
	}
}

// putChunk stores one part of an upload.
func putChunk(c *gin.Context, uid id.ID, put func(ctx context.Context, uid id.ID, n int, data []byte, sha string) error) error {
	n, err := strconv.Atoi(c.Param("n"))
	if err != nil {
		return apperror.NewBusinessRule(apperror.CodeValidation, "Некорректный номер части")
	}
	allowSlowTransfer(c)
	var request dto.PutFileChunkRequest
	if err := bindStrict(c, &request); err != nil {
		return err
	}
	if len(request.Content) > base64.StdEncoding.EncodedLen(tempfile.ChunkSize) {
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

// bindStrict accepts one JSON value without unknown fields.
func bindStrict(c *gin.Context, dst any) error {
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

func operationPage(c *gin.Context, cursor string, maximum int) (int, int, error) {
	offset, offsetErr := strconv.Atoi(c.DefaultQuery(cursor, "0"))
	limit, limitErr := strconv.Atoi(c.DefaultQuery("limit", "100"))
	if offsetErr != nil || limitErr != nil || offset < 0 || offset > maximum || limit < 1 || limit > 100 {
		return 0, 0, apperror.NewValidation("Некорректные параметры страницы")
	}
	return offset, limit, nil
}
