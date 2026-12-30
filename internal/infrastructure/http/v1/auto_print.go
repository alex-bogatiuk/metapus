package v1

import (
	"context"
	"fmt"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/domain/printing"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// PrintDataBuilder fills a print form from the read projection of a document:
// fields the reader may not see are zero in doc, and policy tells them from a
// real zero. Referenced entities are read through readaccess, never directly.
type PrintDataBuilder[PT any] func(ctx context.Context, doc PT, policy *security.FieldPolicy) (*printing.PrintData, error)

type autoPrint[PT any] struct {
	forms    []printing.PrintFormDef
	options  map[string]string
	builders map[string]func(context.Context, PT, *security.FieldPolicy) (*printing.PrintData, error)
}

// Print appends forms sharing a builder. The first registered form is the
// default. Print routes, the print button and tenant templates use the same
// form names.
func (r *AutoDocument[T, PT]) Print(build PrintDataBuilder[PT], forms ...printing.PrintFormDef) *AutoDocument[T, PT] {
	if r.print.builders == nil {
		r.print.builders = make(map[string]func(context.Context, PT, *security.FieldPolicy) (*printing.PrintData, error))
	}
	for _, form := range forms {
		r.print.builders[form.Name] = build
	}
	r.print.forms = append(r.print.forms, forms...)
	return r
}

// PrintForms declares the forms to the print registry (PrintFormsProvider).
func (r *AutoDocument[T, PT]) PrintForms() []printing.PrintFormDef { return r.print.forms }

type printRoutes interface {
	Print(*gin.Context)
	ListPrintForms(*gin.Context)
}

func (r *AutoDocument[T, PT]) printHandler(deps DocumentDeps, def entity.Definition, service domain.DocumentService[PT]) printRoutes {
	builders := make(map[string]func(context.Context, PT, *security.FieldPolicy) (*printing.PrintData, error), len(r.print.builders))
	for name, build := range r.print.builders {
		builders[name] = func(ctx context.Context, doc PT, policy *security.FieldPolicy) (*printing.PrintData, error) {
			rawTxm, err := tenant.GetTxManager(ctx)
			if err != nil {
				return build(ctx, doc, policy)
			}
			pgTxm, ok := rawTxm.(*postgres.TxManager)
			if !ok || pgTxm.GetTx(ctx) != nil {
				return build(ctx, doc, policy)
			}
			var data *printing.PrintData
			err = postgres.ReadSnapshot(ctx, func(txCtx context.Context) error {
				var buildErr error
				data, buildErr = build(txCtx, doc, policy)
				return buildErr
			})
			return data, err
		}
	}
	return handlers.NewDocumentPrintHandler(deps.BaseHandler, handlers.DocumentPrintHandlerConfig[PT]{
		Service: service, EntityName: def.Key, DocType: def.Key,
		Registry: deps.PrintRegistry, Renderer: deps.PrintRenderer, PDFRenderer: deps.PDFRenderer,
		FormBuilders: builders,
		FormOptions:  r.print.options,
		EnabledOptions: func(ctx context.Context) (map[string]bool, error) {
			return options.NewService(r.registry.options, postgres.NewOptionsRepo(), nil).EnabledKeys(ctx)
		},
		MaskExtensions: func(ctx context.Context, doc PT) { maskExtensions(ctx, def.Key, r.extensionSpecs(), []PT{doc}) },
	})
}

func (h autoDocumentHandler[PT, C, U]) Print(c *gin.Context)          { h.print.Print(c) }
func (h autoDocumentHandler[PT, C, U]) ListPrintForms(c *gin.Context) { h.print.ListPrintForms(c) }

// DocumentOutput exposes forms, projected reads, authorized draft creation and
// changes to an add-on. The base registration and its posting hooks remain private.
type DocumentOutput[T entity.DefinitionProvider, PT documentModel[T]] struct {
	doc    *AutoDocument[T, PT]
	option *options.Option
}

func (r *AutoDocument[T, PT]) outputDocument() *AutoDocument[T, PT] { return r }

func DocumentOutputs[T entity.DefinitionProvider, PT documentModel[T]](reg *FactoryRegistry, opt *options.Option) DocumentOutput[T, PT] {
	var model T
	name := model.EntityDefinition().Key
	if reg.layer.Kind != LayerAddOn || reg.documentOwners[name].Kind != LayerBase || opt != nil && reg.declaredOption(opt.Key()).Option != opt {
		panic(fmt.Sprintf("document output %s requires a base document and, if given, a declared option", name))
	}
	for _, registration := range reg.documents {
		if typed, ok := registration.(interface{ outputDocument() *AutoDocument[T, PT] }); ok {
			if opt == nil && entityOption(registration) != nil {
				panic("optional document requires an option")
			}
			return DocumentOutput[T, PT]{doc: typed.outputDocument(), option: opt}
		}
	}
	panic(fmt.Sprintf("document output %s requires a declarative document", name))
}

func (o DocumentOutput[T, PT]) Print(build PrintDataBuilder[PT], form printing.PrintFormDef) {
	r := o.doc
	for _, existing := range r.print.forms {
		if existing.Name == form.Name {
			panic("duplicate print form " + form.Name)
		}
	}
	if r.print.options == nil {
		r.print.options = map[string]string{}
	}
	if o.option != nil {
		r.print.options[form.Name] = o.option.Key()
	}
	r.Print(build, form)
}
