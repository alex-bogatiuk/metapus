package postgres

import "github.com/alex-bogatiuk/metapus/internal/metadata"

// ImportCatalogLookup resolves the same entity keys and reference aliases
// as supplemental reads and deletion planning.
func ImportCatalogLookup(registry *metadata.Registry) func(string) (string, bool) {
	return func(key string) (string, bool) {
		def, ok := referenceMetadata(registry, key)
		return def.TableName, ok && def.Type == metadata.TypeCatalog && def.TableName != ""
	}
}

func referenceMetadata(registry *metadata.Registry, key string) (metadata.EntityDef, bool) {
	def, ok := registry.Get(key)
	if !ok {
		if name, mapped := registry.GetEntityByRefType(key); mapped {
			def, ok = registry.Get(name)
		}
	}
	return def, ok
}
