package v1

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"sync"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/application/objecthistory"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
	"github.com/alex-bogatiuk/metapus/internal/platform"
)

// ObjectHistoryHandler serves GET /:id/history: what each write changed in a
// catalog item or a document.
type ObjectHistoryHandler interface {
	ObjectHistory(c *gin.Context)
}

// objectHistory is the history route of one entity, embedded in its handler.
type objectHistory struct{ serve gin.HandlerFunc }

func (h objectHistory) ObjectHistory(c *gin.Context) { h.serve(c) }

// keepsHistory marks the registrations whose objects have a history; the form
// offers it by EntityDef.History.
type keepsHistory interface{ keepsHistory() }

func (r *AutoCatalog[T, PT]) keepsHistory()  {}
func (r *AutoDocument[T, PT]) keepsHistory() {}

func mountObjectHistory(group *gin.RouterGroup, handler any, permission string) {
	if history, ok := handler.(ObjectHistoryHandler); ok {
		group.GET("/:id/history", middleware.RequirePermission(permission+":read"), history.ObjectHistory)
	}
}

// newObjectHistory reads the object through get first, so its history opens to
// the people its card opens to and answers the others the same way.
func newObjectHistory[PT any](registration ReadMetadataRegistration, kind metadata.EntityType, factories *FactoryRegistry, get func(context.Context, id.ID) (PT, error)) objectHistory {
	// The labels come from every registration, so they are read once all are in.
	reader := sync.OnceValue(func() *objecthistory.Reader {
		return objecthistory.NewReader(postgres.NewEventLogRepo(), describeEntity(registration, kind, factories), factories.referenceName)
	})
	return objectHistory{serve: func(c *gin.Context) {
		page, err := readObjectHistory(c, reader(), get)
		if err != nil {
			_ = c.Error(err)
			c.Abort()
			return
		}
		c.JSON(http.StatusOK, page)
	}}
}

func readObjectHistory[PT any](c *gin.Context, reader *objecthistory.Reader, get func(context.Context, id.ID) (PT, error)) (objecthistory.Page, error) {
	objectID, err := id.Parse(c.Param("id"))
	if err != nil {
		return objecthistory.Page{}, apperror.NewValidation("invalid id format")
	}
	limit := objecthistory.DefaultLimit
	if text := c.Query("limit"); text != "" {
		if limit, err = strconv.Atoi(text); err != nil || limit < 1 || limit > objecthistory.MaxLimit {
			return objecthistory.Page{}, apperror.NewValidation("limit must be between 1 and " + strconv.Itoa(objecthistory.MaxLimit))
		}
	}
	object, err := get(c.Request.Context(), objectID)
	if err != nil {
		return objecthistory.Page{}, err
	}
	return reader.Read(c.Request.Context(), object, objectID, c.Query("cursor"), limit)
}

// referenceName is what an object of the type a reference names is called.
func (r *FactoryRegistry) referenceName(refType string) string {
	named := func(registration ReadMetadataRegistration) (string, bool) {
		shown, ok := registration.(platform.Presentable)
		if !ok {
			return "", false
		}
		known := []string{registration.EntityName()}
		if provider, ok := registration.(entity.DefinitionProvider); ok {
			known = append(known, provider.EntityDefinition().Key)
		}
		if provider, ok := registration.(platform.ReferenceProvider); ok {
			known = append(known, provider.ReferenceTypes()...)
		}
		return shown.EntityPresentation().Singular, slices.Contains(known, refType)
	}
	for _, document := range r.documents {
		if name, ok := named(document); ok {
			return name
		}
	}
	for _, document := range r.customDocuments {
		if name, ok := named(document); ok {
			return name
		}
	}
	return ""
}
