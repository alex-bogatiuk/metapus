package v1

import (
	"context"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/printing"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
)

// PrintDataBuilder fills a print form from the read projection of a document:
// fields the reader may not see are zero in doc, and policy tells them from a
// real zero. Referenced entities are read through readaccess, never directly.
type PrintDataBuilder[PT any] func(ctx context.Context, doc PT, policy *security.FieldPolicy) (*printing.PrintData, error)

type autoPrint[PT any] struct {
	forms []printing.PrintFormDef
	build PrintDataBuilder[PT]
}

// Print gives the document print forms: the first form is the default, build
// fills each of them. The document then has print routes, the print button
// on its form, and the forms take a tenant's own template.
func (r *AutoDocument[T, PT]) Print(build PrintDataBuilder[PT], forms ...printing.PrintFormDef) *AutoDocument[T, PT] {
	r.print = autoPrint[PT]{forms: forms, build: build}
	return r
}

// PrintForms declares the forms to the print registry (PrintFormsProvider).
func (r *AutoDocument[T, PT]) PrintForms() []printing.PrintFormDef { return r.print.forms }

type printRoutes interface {
	Print(*gin.Context)
	ListPrintForms(*gin.Context)
}

func (r *AutoDocument[T, PT]) printHandler(deps DocumentDeps, def entity.Definition, service domain.DocumentService[PT]) printRoutes {
	return handlers.NewDocumentPrintHandler(deps.BaseHandler, handlers.DocumentPrintHandlerConfig[PT]{
		Service: service, EntityName: def.Key, DocType: def.Key,
		Registry: deps.PrintRegistry, Renderer: deps.PrintRenderer, PDFRenderer: deps.PDFRenderer,
		BuildPrintData: r.print.build,
	})
}

func (h autoDocumentHandler[PT, C, U]) Print(c *gin.Context)          { h.print.Print(c) }
func (h autoDocumentHandler[PT, C, U]) ListPrintForms(c *gin.Context) { h.print.ListPrintForms(c) }
