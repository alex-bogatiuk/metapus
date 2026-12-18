package metadata

import (
	"fmt"
	"regexp"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
)

var _typedColumn = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// ResolveTypedRefs binds declaration keys once all layers are registered.
func (d *EntityDef) ResolveTypedRefs(names map[string]string) {
	resolve := func(fields []FieldDef, part string, table string) {
		used := map[string]bool{}
		if part != "" {
			used["document_id"] = true
		}
		for _, f := range fields {
			used[policyKey(f)] = true
		}
		for i, f := range fields {
			if f.Type != TypeTypedRef {
				continue
			}
			path := d.Name + "." + part + f.Name
			if table == "" || d.Type == TypeRegister || !_typedColumn.MatchString(policyKey(f)) {
				panic(path + ": unsupported TypedRef")
			}
			for _, column := range []string{policyKey(f) + "_type", policyKey(f) + "_id"} {
				if len(column) > entity.MaxIdentifierBytes || used[column] {
					panic(path + ": duplicate or invalid column " + column)
				}
				used[column] = true
			}
			fields[i].AllowedRefTypes = ResolveRefNames(path, f.AllowedRefTypes, names)
		}
	}
	resolve(d.Fields, "", d.TableName)
	for _, p := range d.TableParts {
		resolve(p.Columns, p.Name+".", p.SQLTable)
	}
}

func ResolveRefNames(path string, keys []string, names map[string]string) []string {
	if len(keys) == 0 {
		panic(path + ": empty reference list")
	}
	result := make([]string, len(keys))
	for i, key := range keys {
		if key == "" || names[key] == "" {
			panic(fmt.Sprintf("%s: unknown reference key %q", path, key))
		}
		result[i] = names[key]
	}
	return result
}
