package v1

import (
	"fmt"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// _systemFieldOptionColumns lists platform-managed header columns that cannot
// be hidden by a functional option.
var _systemFieldOptionColumns = map[string]bool{
	"id":             true,
	"code":           true,
	"name":           true,
	"number":         true,
	"date":           true,
	"posted":         true,
	"posted_version": true,
	"deletion_mark":  true,
	"version":        true,
	"parent_id":      true,
	"is_folder":      true,
	"owner_id":       true,
	"basis":          true,
	"created_at":     true,
	"updated_at":     true,
	"created_by":     true,
	"updated_by":     true,
	"attributes":     true,
	"_txid":          true,
	"_deleted_at":    true,
}

func (r *FactoryRegistry) checkFieldOption(owner LayerKind, entity, name, key string) {
	declared := r.declaredOption(key)
	if declared.Option == nil || (owner != LayerAddOn && declared.Layer == options.LayerAddOn) {
		panic(fmt.Sprintf("%s.%s: option %q is not declared in an eligible layer", entity, name, key))
	}
}

func (r *FactoryRegistry) bindModelOptions(bindings []options.Field, key string, def metadata.EntityDef) []options.Field {
	owner, ok := r.catalogLayers[key]
	if !ok {
		owner = r.documentOwners[key]
	}
	rlsCols := make(map[string]bool, len(def.RLSDimensions))
	for _, col := range def.RLSDimensions {
		rlsCols[col] = true
	}
	bind := func(part string, added bool, fields []metadata.FieldDef) {
		for _, field := range fields {
			if field.Option == "" {
				continue
			}
			layer, column := owner.Kind, field.DBColumn
			if field.Extension != nil {
				column = field.Extension.Column
				layer = LayerAddOn
			}
			if added {
				layer = LayerAddOn
			}
			r.checkFieldOption(layer, key, field.Name, field.Option)
			if column == "" || column == "-" || security.IsTablePartEnvelopeField(column) || field.Required {
				panic(fmt.Sprintf("%s.%s: a field option requires an optional, stored business field", key, field.Name))
			}
			if part == "" && _systemFieldOptionColumns[column] {
				panic(fmt.Sprintf("%s.%s: a field option cannot hide a system field", key, field.Name))
			}
			if part == "" && rlsCols[column] {
				panic(fmt.Sprintf("%s.%s: a field option cannot hide an RLS dimension column", key, field.Name))
			}
			if (field.Type == metadata.TypeReference || field.Type == metadata.TypeID) && !field.Nullable {
				panic(fmt.Sprintf("%s.%s: a field option on a reference requires a nullable field", key, field.Name))
			}
			bindings = append(bindings, options.Field{Entity: key, Part: part, Name: field.Name, Column: column, Option: field.Option})
		}
	}
	bind("", false, def.Fields)
	for _, part := range def.TableParts {
		bind(part.Name, part.AddedModel != nil, part.Columns)
	}
	return bindings
}

func (r *FactoryRegistry) bindDimension(fields []options.Field, key, column, name, option string, isCurrency, isRLS bool) []options.Field {
	if option == "" {
		return fields
	}
	if isCurrency {
		panic(fmt.Sprintf("%s.%s: a field option cannot hide an amount currency dimension", key, name))
	}
	if isRLS {
		panic(fmt.Sprintf("%s.%s: a field option cannot hide an RLS dimension", key, name))
	}
	r.checkFieldOption(r.registerOwners[key].Kind, key, name, option)
	return append(fields, options.Field{Entity: key, Name: name, Column: column, Option: option})
}

// FieldOptions returns the tenant-scoped field option binder assembled for
// HTTP handlers, report compilers, and background workers.
func (r *FactoryRegistry) FieldOptions() *options.Fields { return r.fieldOptions }

func (r *FactoryRegistry) applyFieldOptions(c *gin.Context) {
	ctx, err := r.fieldOptions.Bind(c.Request.Context())
	if err != nil {
		_ = c.Error(err)
		c.Abort()
		return
	}
	c.Request = c.Request.WithContext(ctx)
}
