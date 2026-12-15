package v1

import (
	"fmt"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/registermeta"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// KeyedRegisterRoute is a register route that names its register: the key
// of its permissions register:<key>:…, when it differs from the route prefix
// (exchange-rates checks register:exchange_rate:read).
type KeyedRegisterRoute interface {
	RegisterKey() string
}

// registerAccumulationMetadata adds every declarative accumulation register
// to the read registry. The HTTP router and BuildReadRegistry both call it,
// so the server, the worker and the tests read the same registers. A key
// that already names an entity is a mistake of the description.
func registerAccumulationMetadata(factories *FactoryRegistry, registry *metadata.Registry) {
	documents := factories.documentNames()
	for _, reg := range factories.accumulation {
		def := registermeta.Describe(reg.Schema(), documents)
		for _, route := range factories.registers {
			// The permission register:<key>:… of a register route would be
			// shared: its key is the one it names, or its prefix in snake case.
			keys := []string{strings.ReplaceAll(route.RoutePrefix(), "-", "_")}
			if keyed, ok := route.(KeyedRegisterRoute); ok {
				keys = append(keys, keyed.RegisterKey())
			}
			if slices.Contains(keys, def.Key) {
				panic(fmt.Sprintf("accumulation register %q conflicts with register route %q", def.Key, route.RoutePrefix()))
			}
		}
		if existing, ok := registry.Get(def.Key); ok {
			panic(fmt.Sprintf("accumulation register %q conflicts with %s %q", def.Key, existing.Type, existing.Name))
		}
		registry.Register(def)
	}
}

// documentNames are the entity names of every registered document: the
// types a register's recorder may hold.
func (r *FactoryRegistry) documentNames() []string {
	names := make([]string, 0, len(r.documents)+len(r.customDocuments))
	for _, f := range r.documents {
		names = append(names, f.EntityName())
	}
	for _, f := range r.customDocuments {
		names = append(names, f.EntityName())
	}
	slices.Sort(names)
	return slices.Compact(names)
}
