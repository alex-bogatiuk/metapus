package v1

import (
	"fmt"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/registermeta"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// registerAccumulationMetadata adds every declarative accumulation register
// to the read registry. A key that already names an entity, a register with
// routes of its own included, is a mistake of the description: both would
// share their permissions.
func registerAccumulationMetadata(factories *FactoryRegistry, registry *metadata.Registry) {
	documents := factories.documentNames()
	for _, reg := range factories.accumulation {
		def := registermeta.Describe(reg.Schema(), documents)
		if existing, ok := registry.Get(def.Key); ok {
			panic(fmt.Sprintf("accumulation register %q conflicts with %s %q", def.Key, existing.Type, existing.Name))
		}
		registry.Register(def)
	}
}

// registerInformationMetadata adds every declarative information register to
// the read registry. A register read with another object takes the permission
// of that object, which must be a registered catalog or document.
func registerInformationMetadata(factories *FactoryRegistry, registry *metadata.Registry) {
	documents := factories.documentNames()
	for _, reg := range factories.information {
		schema := reg.Schema()
		permission := registermeta.ReadPermission(schema.Key)
		if schema.ReadWith != "" {
			owner, ok := registry.ByKey(schema.ReadWith)
			if !ok || owner.Type == metadata.TypeRegister {
				panic(fmt.Sprintf("information register %q is read with %q, which is no catalog or document", schema.Key, schema.ReadWith))
			}
			permission = owner.ReadPermission
		}
		if existing, ok := registry.Get(schema.Key); ok {
			panic(fmt.Sprintf("information register %q conflicts with %s %q", schema.Key, existing.Type, existing.Name))
		}
		def := registermeta.DescribeInformation(schema, permission, documents)
		if schema.ReadWith != "" {
			// A page of records shows only those of the objects the user may read.
			owner, _ := registry.ByKey(schema.ReadWith)
			if def.ReadWithColumn == "" || (def.ReadWithColumn == "recorder_id" && owner.Type != metadata.TypeDocument) {
				panic(fmt.Sprintf("information register %q is read with %q, but neither a dimension nor the recorder of a record is one", schema.Key, schema.ReadWith))
			}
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
