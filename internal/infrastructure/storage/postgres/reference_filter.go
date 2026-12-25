package postgres

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/readpolicy"
	pgfilter "github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/filter"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// FilterConditions selects the rows of a catalog's or document's table by the
// filters its panel offers: its fields and the fields behind its references.
// It is for a list whose query a configuration writes itself; rows is the name
// of the table in that query. A field the profile hides is refused.
func FilterConditions(ctx context.Context, table, rows string, items []filter.Item) ([]squirrel.Sqlizer, error) {
	if len(items) == 0 {
		return nil, nil
	}
	_, _, def, err := listedEntity(ctx, table)
	if err != nil {
		return nil, err
	}
	if def.ReadModel == nil {
		return nil, apperror.NewInternal(fmt.Errorf("%s has no model to filter by", table))
	}
	b, policy := ListFilterBuilder(ctx), security.GetFieldPolicy(ctx, def.Key, "read")
	fields := ExtractFilterFieldsOf(reflect.TypeOf(def.ReadModel))
	conditions := make([]squirrel.Sqlizer, 0, len(items))
	for _, item := range items {
		if ByReference(item) {
			condition, err := ReferenceCondition(ctx, b, table, rows, item)
			if err != nil {
				return nil, err
			}
			conditions = append(conditions, condition)
			continue
		}
		field, ok := metadata.NamedField(def.Fields, item.Field)
		spec, stored := fields[field.DBColumn]
		if !ok || !stored || field.WriteOnly {
			return nil, apperror.NewValidation("invalid filter column: "+item.Field).WithDetail("field", item.Field)
		}
		if policy != nil && !policy.IsFieldAllowed(field.PolicyKey) {
			return nil, restrictedFilter(item)
		}
		resolved, err := filter.Resolve(item, spec)
		if err != nil {
			return nil, err
		}
		condition, err := b.BuildSingleCondition(resolved, rows+"."+field.DBColumn)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, condition)
	}
	return conditions, nil
}

// ByReference reports whether ReferenceCondition filters by item: its field lies
// behind a reference, or a reference is compared with a group.
func ByReference(item filter.Item) bool {
	return item.Operator.Hierarchical() || strings.Contains(item.Field, ".")
}

// ReferenceCondition selects the rows of a catalog's or document's table by a
// field of an object their references lead to: "currency_id.code" of a header,
// "goods.item_id.name" of a table part, "contract_id.counterparty_id.inn"
// through metadata.MaxReferencePath references at most. A reference to a
// hierarchical catalog, one of the row itself too, is also compared with a group
// of it, and so is the "id" of an object of such a catalog. The metadata gives the
// references, their targets and the fields, the same ones it offers to the
// filter panel (EntityDef.ToFilterMeta), so a repository registers nothing.
// rows is the name of the table in the query.
func ReferenceCondition(ctx context.Context, b pgfilter.Builder, table, rows string, item filter.Item) (squirrel.Sqlizer, error) {
	reads, registry, def, err := listedEntity(ctx, table)
	if err != nil {
		return nil, err
	}
	return referenceCondition(ctx, b, reads, registry, def, rows, item)
}

// listedEntity finds the entity stored in table among the ones the reader's
// tenant has switched on.
func listedEntity(ctx context.Context, table string) (*readaccess.Service, *metadata.Registry, metadata.EntityDef, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, nil, metadata.EntityDef{}, apperror.NewForbidden("authorized reader is unavailable")
	}
	adapter, ok := reads.Definitions().(*authorizedReadAdapter)
	if !ok {
		return nil, nil, metadata.EntityDef{}, apperror.NewForbidden("metadata of the referenced objects is unavailable")
	}
	registry := adapter.registry.VisibleFields(options.HiddenFields(ctx))
	for _, def := range registry.List() {
		if def.TableName == table {
			return reads, registry, def, nil
		}
	}
	return nil, nil, metadata.EntityDef{}, apperror.NewInternal(fmt.Errorf("table %s belongs to no registered entity", table))
}

func restrictedFilter(item filter.Item) error {
	return apperror.NewForbidden(fmt.Sprintf("filtering by restricted field '%s' is not allowed", item.Field)).WithDetail("field", item.Field)
}

func invalidReferenceFilter(item filter.Item) error {
	return apperror.NewValidation("invalid related filter field").WithDetail("field", item.Field)
}

// referenceCondition is ReferenceCondition for the rows of def under the name
// rows. It needs the right to read every object on the way and every field it
// passes: the ones the reader may not see neither match nor show that they exist.
func referenceCondition(ctx context.Context, b pgfilter.Builder, reads *readaccess.Service, registry *metadata.Registry, def metadata.EntityDef, rows string, item filter.Item) (squirrel.Sqlizer, error) {
	grouped := item.Operator.Hierarchical()
	if grouped && item.Field == "id" {
		tree, err := ReferenceTree(ctx, reads, def, item)
		if err != nil {
			return nil, err
		}
		return b.Within(tree).BuildReferenceCondition(item, rows, pgfilter.Reference{Column: "id", Spec: groupSpec})
	}
	part, steps, ok := registry.FieldPath(def, item.Field)
	if !ok || len(steps) == 1 && !grouped {
		return nil, invalidReferenceFilter(item)
	}
	first, policy := steps[0].Field, security.GetFieldPolicy(ctx, def.Key, "read")
	ref, allowed := pgfilter.Reference{Column: first.DBColumn, Spec: groupSpec}, policy == nil
	if part != nil {
		if part.SQLTable == "" || first.DBColumn == "" {
			return nil, invalidReferenceFilter(item)
		}
		ref.Table, ref.Link, ref.Lines = part.SQLTable, "document_id", true
		allowed = allowed || policy.IsTablePartFieldAllowed(part.Name, first.PolicyKey)
	} else {
		if ext := first.Extension; ext != nil {
			ref.Column, ref.Table, ref.Link = ext.Column, ext.Table, "id"
		}
		allowed = allowed || policy.IsFieldAllowed(first.PolicyKey)
	}
	if !allowed {
		return nil, restrictedFilter(item)
	}
	for i, step := range steps[1:] {
		target, field := step.Owner, step.Field
		if target.TableName == "" || target.ReadModel == nil {
			return nil, invalidReferenceFilter(item)
		}
		if policy := security.GetFieldPolicy(ctx, target.Key, "read"); policy != nil && !policy.IsFieldAllowed(field.PolicyKey) {
			return nil, restrictedFilter(item)
		}
		object, model := pgfilter.ReferencedObject{Table: target.TableName, Column: field.DBColumn}, reflect.TypeOf(target.ReadModel)
		if ext := field.Extension; ext != nil {
			object.Column, object.Extension, model = ext.Column, ext.Table, ext.Model
		}
		if ref.Spec, ok = ExtractFilterFieldsOf(model)[object.Column]; !ok {
			return nil, invalidReferenceFilter(item)
		}
		var err error
		if object.Visible, err = readpolicy.SQLVisible(ctx, reads, target.Key, pgfilter.ReferenceAlias(i)); err != nil {
			return nil, err
		}
		ref.Path = append(ref.Path, object)
	}
	if grouped {
		last := steps[len(steps)-1]
		target, ok := registry.ReferenceTarget(last.Owner, last.Field)
		if !ok {
			return nil, invalidReferenceFilter(item)
		}
		tree, err := ReferenceTree(ctx, reads, target, item)
		if err != nil {
			return nil, err
		}
		b = b.Within(tree)
	}
	return b.BuildReferenceCondition(item, rows, ref)
}

// groupSpec is the reference a group is compared with.
var groupSpec = filter.FieldSpec{Kind: filter.NativeValue}

// ReferenceTree is the hierarchy of target, the catalog a reference names, for
// the filter item "in a group". It needs the right to read the catalog and the
// parent of its items: a group tells what they hold.
func ReferenceTree(ctx context.Context, reads *readaccess.Service, target metadata.EntityDef, item filter.Item) (pgfilter.Tree, error) {
	parent, ok := target.ParentField()
	if !ok || target.TableName == "" {
		return pgfilter.Tree{}, invalidReferenceFilter(item)
	}
	if policy := security.GetFieldPolicy(ctx, target.Key, "read"); policy != nil && !policy.IsFieldAllowed(parent.PolicyKey) {
		return pgfilter.Tree{}, restrictedFilter(item)
	}
	visible, err := readpolicy.SQLVisible(ctx, reads, target.Key, pgfilter.TreeAlias)
	if err != nil {
		return pgfilter.Tree{}, err
	}
	return pgfilter.Tree{Table: target.TableName, Visible: visible}, nil
}
