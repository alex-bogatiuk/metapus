package v1

import (
	"context"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

func TestDocumentRoutesBuildTheDefaultEngine(t *testing.T) {
	first := &movementProviderProbe{name: "first"}
	second := &movementProviderProbe{name: "second"}
	tests := []struct {
		name string
		give []entity.MovementProvider
	}{
		{name: "without posting modules"},
		{name: "with posting modules", give: []entity.MovementProvider{first, second}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := RouterConfig{}
			var moduleEngines []*posting.Engine
			for _, provider := range tt.give {
				cfg.PostingModules = append(cfg.PostingModules, documentPostingModule(func(engine *posting.Engine) []entity.MovementProvider {
					moduleEngines = append(moduleEngines, engine)
					return []entity.MovementProvider{provider}
				}))
			}

			registration := &documentDepsProbe{definitionDocument: definitionDocument{entity.Definition{
				Kind: entity.DocumentKind, Key: "posting_probe", Name: "PostingProbe", Route: "posting-probes", Table: "doc_posting_probes",
			}}}
			registry := NewFactoryRegistry()
			registry.RegisterDocument(registration)
			registerDocumentRoutes(gin.New().Group("/"), cfg, registry, BuildReadRegistry(registry), nil)

			require.NotNil(t, registration.deps.PostingEngine)
			require.Len(t, registration.deps.MovementProviders, len(tt.give))
			require.Len(t, moduleEngines, len(tt.give))
			for i, provider := range tt.give {
				require.Same(t, provider, registration.deps.MovementProviders[i])
				require.Same(t, registration.deps.PostingEngine, moduleEngines[i])
			}
		})
	}
}

func TestDocumentRoutesInstallRegistryBeforePostingModules(t *testing.T) {
	reg := NewFactoryRegistry()
	registration := &documentDepsProbe{definitionDocument: definitionDocument{entity.Definition{
		Kind: entity.DocumentKind, Key: "posting_probe", Name: "PostingProbe", Route: "posting-probes", Table: "doc_posting_probes",
	}}}
	reg.RegisterDocument(registration)
	info := newRegistrationInformation("route_info")
	reg.RegisterInformation(info)
	moduleProvider := &movementProviderProbe{name: "module"}
	cfg := RouterConfig{PostingModules: []posting.Module{documentPostingModule(func(engine *posting.Engine) []entity.MovementProvider {
		require.PanicsWithValue(t, "posting registers are already installed from a registry", func() {
			InstallRegisters(engine, NewFactoryRegistry())
		})
		return []entity.MovementProvider{moduleProvider}
	})}}
	registerDocumentRoutes(gin.New().Group("/"), cfg, reg, BuildReadRegistry(reg), nil)
	require.Equal(t, []entity.MovementProvider{moduleProvider, info}, registration.deps.MovementProviders)
}

type documentDepsProbe struct {
	definitionDocument
	deps DocumentDeps
}

func (p *documentDepsProbe) Build(deps DocumentDeps) DocumentRouteHandler {
	p.deps = deps
	return nil
}

func (*documentDepsProbe) DocumentCapabilities() metadata.DocumentCapabilities {
	return metadata.DocumentCapabilities{}
}

type documentPostingModule func(*posting.Engine) []entity.MovementProvider

func (m documentPostingModule) InstallPosting(engine *posting.Engine) []entity.MovementProvider {
	return m(engine)
}

type movementProviderProbe struct{ name string }

func (p *movementProviderProbe) RegisterName() string { return p.name }

func (*movementProviderProbe) GetDocumentMovements(context.Context, id.ID) ([]entity.DocumentMovement, error) {
	return nil, nil
}
