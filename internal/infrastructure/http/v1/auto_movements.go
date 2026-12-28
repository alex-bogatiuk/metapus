package v1

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts/spec"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// AddedMovements is an add-on's movement source for a declared document.
type AddedMovements[T entity.DefinitionProvider, PT documentModel[T]] struct {
	owner   string
	fn      func(context.Context, PT, *accumulation.Movements) error
	columns map[string]map[string][]string
}

// AddMovements declares a pure source of movements from the document T to
// the add-on's own registers. Read extension values with Read and ReadLine
// so generating movements never creates or changes slots on the document.
func AddMovements[T entity.DefinitionProvider, PT documentModel[T]](addOn string, fn func(context.Context, PT, *accumulation.Movements) error) *AddedMovements[T, PT] {
	return &AddedMovements[T, PT]{owner: addOn, fn: fn}
}

// Sources adds document field paths that disclose a register's columns
// when reading posted movements. Repeated calls accumulate dependencies.
// Use the JSON name of a table part (lowerCamelCase) before the dot, as in
// TableParts[part.Field]. The register must be registered before the source.
func (m *AddedMovements[T, PT]) Sources(registerKey string, columns map[string][]string) *AddedMovements[T, PT] {
	if m.columns == nil {
		m.columns = make(map[string]map[string][]string)
	}
	byColumn := m.columns[registerKey]
	if byColumn == nil {
		byColumn = make(map[string][]string, len(columns))
		m.columns[registerKey] = byColumn
	}
	for column, paths := range columns {
		byColumn[column] = append(byColumn[column], paths...)
	}
	return m
}

func (*AddedMovements[T, PT]) extension() *extensionSpec { return nil }

func (*AddedMovements[T, PT]) HTTPContracts() spec.Bundle { return spec.Bundle{} }

type movementDeclaration interface {
	movementSpec() movementSpec
}

type movementSpec struct {
	owner, target string
	model         reflect.Type
	generate      func(context.Context, posting.Postable, *accumulation.Movements) error
	columns       map[string]map[string][]string
}

func (m *AddedMovements[T, PT]) movementSpec() movementSpec {
	var zero T
	s := movementSpec{owner: m.owner, target: zero.EntityDefinition().Key, model: reflect.TypeFor[PT](), columns: m.columns}
	if m.fn != nil {
		s.generate = func(ctx context.Context, doc posting.Postable, out *accumulation.Movements) error {
			return m.fn(ctx, doc.(PT), out)
		}
	}
	return s
}

type registeredMovementSource struct {
	declaration movementDeclaration
	layer       RegistrationLayer
}

func (r *FactoryRegistry) addMovementSource(declaration movementDeclaration) {
	source := registeredMovementSource{declaration: declaration, layer: r.layer}
	r.validateMovementSource(source)
	r.movementSources = append(r.movementSources, source)
}

func (r *FactoryRegistry) validateMovementSource(source registeredMovementSource) movementSpec {
	s := source.declaration.movementSpec()
	check := func(ok bool, problem string) {
		if !ok {
			panic(fmt.Sprintf("movement source %q for %q: %s", s.owner, s.target, problem))
		}
	}
	check(s.owner != "" && source.layer == (RegistrationLayer{Kind: LayerAddOn, Name: s.owner}), "must be registered by its own add-on")
	check(s.generate != nil, "generator is nil")
	found := false
	for _, doc := range r.documents {
		if doc.EntityDefinition().Key != s.target {
			continue
		}
		declared, ok := doc.(interface{ documentModelType() reflect.Type })
		check(ok, "target is not declared with Document")
		check(declared.documentModelType() == s.model, "target is registered with a different Go type")
		found = true
		break
	}
	check(found, "target is not registered with Document")
	for key := range s.columns {
		check(r.registerOwners[key] == source.layer, fmt.Sprintf("register %q must be owned by this add-on", key))
	}
	return s
}

// InstallRegisters installs a registry's declarative register recorders,
// shared movement visitor and balance controller, and before them the locker of
// the sequences of documents (entity.SequenceRule), which locks before a posting
// reads anything. Its providers serve the
// document movements view. Post through the extended document service so
// the generators receive the document's add-on data. Install once per engine.
func InstallRegisters(engine *posting.Engine, reg *FactoryRegistry) []entity.MovementProvider {
	sources := make(map[reflect.Type][]accumulation.AddOnSource)
	for _, source := range reg.movementSources {
		s := reg.validateMovementSource(source)
		sources[s.model] = append(sources[s.model], accumulation.AddOnSource{Owner: s.owner, Generate: s.generate})
	}
	var visitor posting.RegisterVisitor
	hasInformationRecorder := slices.ContainsFunc(reg.information, func(register information.Declared) bool {
		return register.Schema().Mode == information.Recorder
	})
	if len(reg.accumulation) != 0 || hasInformationRecorder || len(sources) != 0 {
		owners := make(map[string]string, len(reg.registerOwners))
		for key, layer := range reg.registerOwners {
			if layer.Kind == LayerAddOn {
				owners[key] = layer.Name
			}
		}
		visitor = accumulation.NewVisitor(sources, owners)
	}
	posting.InstallRegistryPlanningVisitor(engine, visitor)
	engine.AddRecorder(postgres.NewSequenceLocker())
	acc := accumulation.InstallRecorders(engine, reg.accumulation...)
	return append(acc, information.InstallRecorders(engine, reg.information...)...)
}

func (r *FactoryRegistry) addOnMovementColumns(target string, documentSources map[string][]string) map[string]map[string][]string {
	columns := make(map[string]map[string][]string)
	for key, layer := range r.registerOwners {
		if layer.Kind == LayerAddOn && r.documentOwners[target] != layer {
			columns[key] = make(map[string][]string)
		}
	}
	for _, source := range r.movementSources {
		s := r.validateMovementSource(source)
		if s.target != target {
			continue
		}
		for key, byColumn := range s.columns {
			dependencies := columns[key]
			if dependencies == nil {
				// For its own register, keep the document's declared column
				// dependencies and add the explicit source's dependencies.
				dependencies = make(map[string][]string, len(documentSources)+len(byColumn))
				maps.Copy(dependencies, documentSources)
				columns[key] = dependencies
			}
			for column, paths := range byColumn {
				dependencies[column] = slices.Concat(dependencies[column], paths)
			}
		}
	}
	return columns
}
