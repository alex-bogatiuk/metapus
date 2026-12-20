package compiler

import (
	"context"
	"fmt"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// BindDataset validates the SQL source and resolves keys on a private copy.
func BindDataset(reg *metadata.Registry, ds *schema.Dataset) *schema.Dataset {
	validatePhysicalFields(reg, ds)
	validateRegisterSources(reg, ds)
	var bound *schema.Dataset
	for j, field := range ds.Fields {
		if field.Type != schema.TypeTypedRef {
			continue
		}
		if bound == nil {
			copyDS := *ds
			copyDS.Fields = slices.Clone(ds.Fields)
			bound = &copyDS
		}
		path := ds.Key + "." + field.Name
		fail := func(reason string) { panic(path + ": " + reason) }
		if field.Sortable || field.Kind == schema.FieldMeasure || field.Money != nil || field.Agg != "" || ds.ExecutorKey != "" {
			fail("invalid typed reference declaration")
		}
		out := field.OutputName()
		if out == field.Name+"_id" || out == field.Name+"_type" {
			fail("physical alias")
		}
		reserved := []string{out, out + "_type", out + "_id", out + "Display", field.Name + "_id", field.Name + "_type"}
		if ds.DefaultSort != nil && (slices.Contains(reserved, ds.DefaultSort.Column) || ds.DefaultSort.Column == field.Name) {
			fail("invalid default sort")
		}
		for k, other := range ds.Fields {
			if k != j && (slices.Contains(reserved, other.OutputName()) || slices.Contains(reserved, other.Name)) {
				fail("field collision")
			}
		}
		for _, param := range ds.Filters {
			if slices.Contains(reserved, param.Key) || param.Key == field.Name {
				fail("parameter collision")
			}
		}
		names := map[string]string{}
		for _, def := range reg.List() {
			if def.Type == metadata.TypeDocument || def.Type == metadata.TypeCatalog {
				names[def.Key] = def.Name
			}
		}
		var refs []string
		if recorder, ok := registerRecorder(reg, ds, field); ok {
			// The recorder of a register view may be any document.
			refs = recorder
		} else {
			refs = metadata.ResolveRefNames(path, field.RefEntities, names)
		}
		schema.BindRefTypes(&bound.Fields[j], refs)
		found := false
		for _, source := range ds.Sources {
			if source.Key != "base" || source.Alias != "base" {
				continue
			}
			def, ok := reg.Get(source.Entity)
			if !ok {
				fail("missing source")
			}
			for _, column := range def.Fields {
				if column.DBColumn != field.Name || column.Type != metadata.TypeTypedRef {
					continue
				}
				for _, name := range refs {
					if !slices.Contains(column.AllowedRefTypes, name) {
						fail("target outside source declaration")
					}
				}
				for _, access := range field.Access {
					if access.Entity == source.Entity && slices.Contains(access.Fields, field.Name) {
						found = true
					}
				}
			}
		}
		if !found {
			fail("missing typed source field or logical access")
		}
	}
	if ds.Movements != nil {
		if bound == nil {
			copyDS := *ds
			bound = &copyDS
		}
		bound.Movements = BindDataset(reg, ds.Movements)
	}
	if bound != nil {
		return bound
	}
	return ds
}

// Even datasets omitting the logical field cannot expose its storage columns.
func validatePhysicalFields(reg *metadata.Registry, ds *schema.Dataset) {
	if reg == nil {
		return
	}
	for _, source := range ds.Sources {
		def, ok := reg.Get(source.Entity)
		if !ok {
			continue
		}
		physical := map[string]bool{}
		for _, field := range def.Fields {
			if field.Type == metadata.TypeTypedRef {
				physical[field.DBColumn+"_type"] = true
				physical[field.DBColumn+"_id"] = true
			}
		}
		if len(physical) == 0 {
			continue
		}
		check := func(key string) {
			if physical[key] {
				panic(ds.Key + "." + key + ": physical typed reference column")
			}
		}
		checkAccess := func(access []schema.FieldAccess) {
			for _, item := range access {
				if item.Entity == source.Entity {
					for _, key := range item.Fields {
						check(key)
					}
				}
			}
		}
		checkAccess(ds.ImplicitAccess)
		for _, field := range ds.Fields {
			if source.Key == "base" {
				check(field.Name)
				check(field.OutputName())
			}
			checkAccess(field.Access)
		}
		for _, param := range ds.Filters {
			if source.Key == "base" {
				check(param.Key)
			}
			checkAccess(param.Access)
		}
	}
}

func (c *Compiler) WithReader(ctx context.Context) context.Context {
	return readaccess.WithService(ctx, c.reads)
}

func resolveReportRefs(ctx context.Context, reg *metadata.Registry, resolver domain.RefResolver, ds *schema.Dataset, rows []map[string]any, outputs map[string]bool) error {
	if len(outputs) == 0 {
		return nil
	}
	groups := map[string][]domain.RefResolveRequest{}
	displays := map[entity.TypedRef]postgres.RefDisplay{}
	for _, field := range ds.Fields {
		key := field.OutputName()
		if _, selected := outputs[key]; !selected || field.Type != schema.TypeTypedRef {
			continue
		}
		if _, ok := readaccess.FromContext(ctx); !ok {
			return apperror.NewInternal(fmt.Errorf("report reader missing"))
		}
		for _, row := range rows {
			typ, raw := row[key+"_type"], row[key+"_id"]
			delete(row, key+"_type")
			delete(row, key+"_id")
			row[key] = nil
			if typ == nil && raw == nil {
				continue
			}
			name, _ := typ.(string)
			text, _ := raw.(string)
			uid, err := id.Parse(text)
			if err != nil || id.IsNil(uid) || !slices.Contains(schema.RefTypes(&field), name) {
				return apperror.NewInternal(fmt.Errorf("invalid report reference %s.%s", ds.Key, key))
			}
			pair := entity.NewTypedRef(name, uid)
			row[key] = pair
			if _, seen := displays[pair]; seen {
				continue
			}
			def, ok := reg.Get(name)
			if !ok {
				return apperror.NewInternal(fmt.Errorf("unknown report target %s.%s", ds.Key, key))
			}
			label := def.Presentation.Singular
			if label == "" {
				label = def.Name
			}
			displays[pair] = postgres.RefDisplay{ID: text, TypeLabel: label, Name: "объект типа «" + label + "»"}
			groups[name] = append(groups[name], domain.RefResolveRequest{RefType: name, RefID: uid})
		}
	}
	for _, refs := range groups {
		for batch := range slices.Chunk(refs, readaccess.IDBatchSize) {
			results, err := resolver.ResolveRefs(ctx, batch)
			if err != nil {
				return err
			}
			for _, result := range results {
				pair := entity.NewTypedRef(result.RefType, result.RefID)
				display := displays[pair]
				if result.Presentation != "" {
					display.Name = result.Presentation
				}
				displays[pair] = display
			}
		}
	}
	for _, field := range ds.Fields {
		if field.Type != schema.TypeTypedRef {
			continue
		}
		key := field.OutputName()
		for _, row := range rows {
			if pair, ok := row[key].(entity.TypedRef); ok {
				row[key+"Display"] = displays[pair]
			}
		}
	}
	return nil
}
