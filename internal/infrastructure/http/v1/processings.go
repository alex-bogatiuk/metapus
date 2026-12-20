package v1

import (
	"context"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/application/command"
	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/processing"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/operation_repo"
)

// ProcessingQueues builds matching HTTP/worker queues from the same declarations.
func ProcessingQueues(r *FactoryRegistry, bind func(context.Context) (context.Context, error)) map[string]*processing.Queue {
	queues := make(map[string]*processing.Queue)
	for _, a := range r.processings.Actions() {
		if a.Background() {
			queues[a.Code()] = operation_repo.NewQueue(a.Operation(bind))
		}
	}
	return queues
}

type processingHTTP struct {
	registry *processing.Registry
	queues   map[string]*processing.Queue
	executor *command.Executor
}

func RegisterProcessingRoutes(group *gin.RouterGroup, r *FactoryRegistry, checker middleware.StepUpChecker, writer middleware.DirectEventWriter) {
	h := processingHTTP{registry: r.processings, queues: ProcessingQueues(r, r.FieldOptions().Rebind),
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
		case "cancel":
			if err := q.Cancel(ctx, uid); err != nil {
				processingError(c, err)
				return
			}
			c.Status(http.StatusNoContent)
		}
	}
}
