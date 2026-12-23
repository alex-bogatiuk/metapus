package v1

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/importing"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
)

// registerRegisterLoad adds the loading of information registers from a file
// to a stack with a register that is open for it.
func (r *FactoryRegistry) registerRegisterLoad() {
	registers := r.InformationRegisters()
	if slices.ContainsFunc(registers, func(register information.Declared) bool { return register.Schema().Import }) {
		r.processings.Register(r.RegisterLoader().Definition())
	}
}

// RegisterLoader builds the processing over the registers of the stack.
func (r *FactoryRegistry) RegisterLoader() *registerimport.Loader {
	// The metadata of the stack is complete only after its registration.
	catalogs := sync.OnceValue(func() registerimport.CatalogLookup {
		return postgres.ImportCatalogLookup(BuildReadRegistry(r))
	})
	return &registerimport.Loader{
		Registers: r.InformationRegisters(),
		Catalog:   func(key string) (string, bool) { return catalogs()(key) },
		Location:  postgres.TenantLocation,
		Sample:    importing.SampleTemporary,
		Open:      importing.OpenTemporary,
		Stage: func(ctx context.Context, plan registerimport.Plan) (registerimport.Stage, error) {
			reads, ok := readaccess.FromContext(ctx)
			if !ok {
				return nil, errors.New("loading a register requires authorized reads")
			}
			return register_repo.NewImportStage(ctx, plan, reads)
		},
		Rebind: func(ctx context.Context) (context.Context, error) { return r.fieldOptions.Rebind(ctx) },
	}
}
