package compiler

import (
	"fmt"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	reportcontract "github.com/alex-bogatiuk/metapus/internal/domain/reports/contract"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// JoinStep describes a single LEFT JOIN needed to resolve a reference field path.
type JoinStep struct {
	// Entity is the key of the entity whose table is joined; empty for the
	// table of an add-on's fields, one to one with its ParentAlias.
	Entity string
	// Alias is the unique alias for this join, e.g. "j1", "j2".
	Alias string
	// Table is the target table name, e.g. "cat_merchants".
	Table string
	// JoinKey is the FK column in the parent, e.g. "merchant_id".
	JoinKey string
	// ParentAlias is the alias of the parent table, e.g. "base" or "j1".
	ParentAlias string
}

// resolver tracks JOIN deduplication and field path validation.
// Created per-request — not safe for concurrent use.
type resolver struct {
	typedOutputs          map[string]bool
	moneyOutputs          map[string]bool
	quantityOutputs       map[string]bool
	enumOutputs           map[string][]metadata.EnumValue
	rawOutputs            map[string]bool
	filterFields          map[string]filter.FieldSpec
	authorizeField        func(entity, field string) error
	authorizeDatasetField func(*schema.Field) error
	registry              *metadata.Registry
	dataset               *schema.Dataset

	// Deduplicated joins in order of discovery.
	joins []JoinStep
	// joinIndex maps "parentAlias.joinKey" → alias for deduplication.
	joinIndex map[string]string
	// Counter for generating unique aliases.
	aliasCounter int
}

// newResolver creates a resolver for a single query compilation.
func newResolver(reg *metadata.Registry, ds *schema.Dataset) *resolver {
	return &resolver{typedOutputs: map[string]bool{},
		registry:        reg,
		moneyOutputs:    make(map[string]bool),
		quantityOutputs: make(map[string]bool),
		enumOutputs:     make(map[string][]metadata.EnumValue),
		rawOutputs:      make(map[string]bool),
		filterFields:    make(map[string]filter.FieldSpec),
		dataset:         ds,
		joins:           make([]JoinStep, 0),
		joinIndex:       make(map[string]string),
	}
}

// Joins returns all collected JoinSteps (deduplicated, in discovery order).
func (r *resolver) Joins() []JoinStep {
	return r.joins
}

// Resolve resolves a field path like "token_id.network_id.name" into a SQL expression.
//
// Returns the fully qualified SQL expression, e.g.:
//   - "base.total_amount"          (simple field)
//   - "base.merchant_id"          (ref field, no dereference)
//   - "j1.name"                   (dereferenced: merchant_id.name)
//   - "j2.name"                   (deeply dereferenced: token_id.network_id.name)
//
// Side effect: registers necessary JoinSteps for referenced tables.
func (r *resolver) Resolve(path string) (string, error) {
	expr, _, err := r.resolvePath(path, false)
	return expr, err
}

// ResolveForGroupBy resolves a field path for GROUP BY clause.
// Returns the raw column expression without alias.
func (r *resolver) ResolveForGroupBy(path string) (string, error) {
	expr, _, err := r.resolvePath(path, true)
	if f := r.dataset.FindField(path); err == nil && f != nil && f.Type == schema.TypeTypedRef {
		return expr + "_type, " + expr + "_id", nil
	}
	return expr, err
}

// ResolveForOrderBy resolves a field path for ORDER BY clause.
func (r *resolver) ResolveForOrderBy(path string) (string, error) {
	expr, _, err := r.resolvePath(path, true)
	return expr, err
}

// ResolveForWhere resolves a field path for WHERE clause.
// Returns the bare SQL expression (no alias) and registers necessary JOINs.
// Used by applyAdvancedFilters to compile FilterSidebar conditions into SQL.
func (r *resolver) ResolveForWhere(path string) (string, filter.FieldSpec, error) {
	if key, ok := strings.CutSuffix(path, "_type"); ok {
		if f := r.dataset.FindField(key); f != nil && f.Type == schema.TypeTypedRef {
			expr, _, err := r.resolvePath(key, true)
			return expr + "_type", filter.FieldSpec{Kind: filter.RefTypeValue, AllowedTypes: schema.RefTypes(f)}, err
		}
	}
	expr, _, err := r.resolvePath(path, true)
	return expr, r.filterFields[path], err
}

// ResolveForFilter is ResolveForWhere that also takes an amount behind a
// reference. It is compared in minor units, as in the filters of lists; only a
// column needs to know its currency.
func (r *resolver) ResolveForFilter(path string) (string, filter.FieldSpec, error) {
	if !strings.Contains(path, ".") {
		return r.ResolveForWhere(path)
	}
	expr, _, err := r.resolveReference(path, true, true)
	return expr, r.filterFields[path], err
}

// resolvePath does the actual path resolution.
// If bare=true, returns without AS alias (for GROUP BY / ORDER BY).
func (r *resolver) resolvePath(path string, bare bool) (string, string, error) {
	segments := strings.Split(path, ".")

	// Single-segment: direct field from dataset
	if len(segments) == 1 {
		field := r.dataset.FindField(segments[0])
		if field == nil {
			return "", "", fmt.Errorf("field %q not found in dataset %q", segments[0], r.dataset.Key)
		}
		if field.FilterOnly {
			return "", "", fmt.Errorf("filter parameter is not selectable")
		}
		if r.authorizeDatasetField != nil {
			if err := r.authorizeDatasetField(field); err != nil {
				return "", "", err
			}
		}
		expr := "base." + field.Name
		if !bare && field.Alias != "" {
			expr += " AS \"" + field.Alias + "\""
		}
		if field.Type == schema.TypeTypedRef {
			r.typedOutputs[field.OutputName()] = true
		}
		r.moneyOutputs[field.OutputName()] = field.Type == schema.TypeMoney
		r.quantityOutputs[field.OutputName()] = field.Type == schema.TypeQuantity
		if field.Type == schema.TypeEnum {
			values := make([]metadata.EnumValue, len(field.EnumValues))
			for i, v := range field.EnumValues {
				values[i] = metadata.EnumValue{Value: v.Value, Label: v.Label}
			}
			r.enumOutputs[field.OutputName()] = values
		}
		r.rawOutputs[field.OutputName()] = field.Type == schema.TypeMoney && field.Money != nil && field.Money.AmountType == reportcontract.AmountTypeRaw
		r.filterFields[path] = datasetFilterSpec(field)
		return expr, field.OutputName(), nil
	}

	return r.resolveReference(path, bare, false)
}

// resolveReference walks the references of a dotted path to its last field.
// Only a filter reads an amount there: a column has no currency for it.
func (r *resolver) resolveReference(path string, bare, filtering bool) (string, string, error) {
	segments := strings.Split(path, ".")
	if len(segments)-1 > metadata.MaxReferencePath {
		return "", "", fmt.Errorf("path %q follows more than %d references", path, metadata.MaxReferencePath)
	}

	currentAlias := "base"
	var currentEntityDef *metadata.EntityDef

	// Walk all segments except the last one (those are ref fields)
	for i := 0; i < len(segments)-1; i++ {
		segName := segments[i]

		// First segment: find in dataset fields
		if i == 0 {
			field := r.dataset.FindField(segName)
			if field == nil {
				return "", "", fmt.Errorf("field %q not found in dataset %q", segName, r.dataset.Key)
			}
			if field.Type != schema.TypeRef || field.RefEntity == "" {
				return "", "", fmt.Errorf("field %q is not a reference (type=%s)", segName, field.Type)
			}

			if r.authorizeDatasetField != nil {
				if err := r.authorizeDatasetField(field); err != nil {
					return "", "", err
				}
			}
			// Resolve the entity from registry
			entityName, ok := r.registry.GetEntityByRefType(field.RefEntity)
			if !ok {
				// Fallback: try direct entity lookup by RefEntity key
				def, found := r.registry.Get(field.RefEntity)
				if !found {
					return "", "", fmt.Errorf("entity %q not found in registry for field %q", field.RefEntity, segName)
				}
				currentEntityDef = &def
			} else {
				def, found := r.registry.Get(entityName)
				if !found {
					return "", "", fmt.Errorf("entity %q not found in registry", entityName)
				}
				currentEntityDef = &def
			}

			// Register JOIN
			joinAlias := r.ensureJoin(currentAlias, field.Name, r.entityTable(currentEntityDef), currentEntityDef.Key)
			currentAlias = joinAlias
		} else {
			// Subsequent segments: find in the resolved entity's fields
			if currentEntityDef == nil {
				return "", "", fmt.Errorf("cannot resolve segment %q: no entity context", segName)
			}

			var refField *metadata.FieldDef
			for j := range currentEntityDef.Fields {
				if currentEntityDef.Fields[j].Name == segName || currentEntityDef.Fields[j].DBColumn == segName {
					refField = &currentEntityDef.Fields[j]
					break
				}
			}
			if refField == nil {
				return "", "", fmt.Errorf("field %q not found in entity %q", segName, currentEntityDef.Name)
			}
			if refField.Type != metadata.TypeReference || refField.ReferenceType == "" {
				return "", "", fmt.Errorf("field %q in entity %q is not a reference", segName, currentEntityDef.Name)
			}

			if refField.WriteOnly || refField.DBColumn == "" && refField.Extension == nil {
				return "", "", apperror.NewForbidden("reference field is unavailable")
			}
			if r.authorizeField != nil {
				if err := r.authorizeField(currentEntityDef.Key, refField.PolicyKey); err != nil {
					return "", "", err
				}
			}
			// Resolve next entity
			entityName, ok := r.registry.GetEntityByRefType(refField.ReferenceType)
			if !ok {
				return "", "", fmt.Errorf("entity for ref type %q not found", refField.ReferenceType)
			}
			def, found := r.registry.Get(entityName)
			if !found {
				return "", "", fmt.Errorf("entity %q not found in registry", entityName)
			}
			currentEntityDef = &def

			source, colName := r.fieldSource(currentAlias, refField)
			joinAlias := r.ensureJoin(source, colName, r.entityTable(currentEntityDef), currentEntityDef.Key)
			currentAlias = joinAlias
		}
	}

	// Last segment: the actual attribute to select
	lastSeg := segments[len(segments)-1]
	if currentEntityDef == nil {
		return "", "", fmt.Errorf("cannot resolve final segment %q: no entity context", lastSeg)
	}

	// Validate the final field exists in the entity
	var finalField *metadata.FieldDef
	for i := range currentEntityDef.Fields {
		if currentEntityDef.Fields[i].Name == lastSeg || currentEntityDef.Fields[i].DBColumn == lastSeg {
			finalField = &currentEntityDef.Fields[i]
			break
		}
	}
	if finalField == nil {
		return "", "", fmt.Errorf("field %q not found in entity %q", lastSeg, currentEntityDef.Name)
	}
	// Reference metadata alone does not declare the currency of a money field.
	// Such a projection must be registered as a dataset field with MoneySources.
	if finalField.Type == metadata.TypeMoney && !filtering {
		return "", "", apperror.NewValidation("monetary reference requires registered currency sources")
	}

	if finalField.WriteOnly || finalField.DBColumn == "" && finalField.Extension == nil || finalField.Type == metadata.TypeJSON || finalField.Type == metadata.TypeTypedRef {
		return "", "", apperror.NewForbidden("reference field is unavailable")
	}
	if r.authorizeField != nil {
		if err := r.authorizeField(currentEntityDef.Key, finalField.PolicyKey); err != nil {
			return "", "", err
		}
	}
	// Build the output alias: "token_id__network_id__name"
	outputAlias := strings.Join(segments, "__")
	source, colName := r.fieldSource(currentAlias, finalField)
	expr := source + "." + colName
	if !bare {
		expr += " AS \"" + outputAlias + "\""
	}

	r.moneyOutputs[outputAlias] = finalField.Type == metadata.TypeMoney
	r.quantityOutputs[outputAlias] = finalField.Type == metadata.TypeNumber && finalField.ValueScale == int(types.QuantityScale)
	if len(finalField.EnumValues) > 0 {
		r.enumOutputs[outputAlias] = finalField.EnumValues
	}
	r.filterFields[path] = referenceFilterSpec(finalField)
	return expr, outputAlias, nil
}

func datasetFilterSpec(field *schema.Field) filter.FieldSpec {
	if field.Type == schema.TypeTypedRef {
		return filter.FieldSpec{Kind: filter.TypedRefValue, AllowedTypes: schema.RefTypes(field)}
	}
	kind := filter.NativeValue
	switch field.Type {
	case schema.TypeMoney:
		kind = filter.MoneyValue
		if field.Money != nil && field.Money.AmountType == reportcontract.AmountTypeRaw {
			kind = filter.RawAmountValue
		}
	case schema.TypeQuantity:
		kind = filter.QuantityValue
	case schema.TypeDate, schema.TypeDatetime:
		kind = filter.DateValue
	}
	return filter.FieldSpec{Kind: kind}
}

func referenceFilterSpec(field *metadata.FieldDef) filter.FieldSpec {
	kind := filter.NativeValue
	switch field.Type {
	case metadata.TypeMoney:
		kind = filter.MoneyValue
	case metadata.TypeNumber:
		if field.ValueScale == int(types.QuantityScale) {
			kind = filter.QuantityValue
		}
	case metadata.TypeDate, metadata.TypeDatetime:
		kind = filter.DateValue
	}
	return filter.FieldSpec{Kind: kind}
}

// ensureJoin registers a JOIN if not already present, returns the alias.
func (r *resolver) ensureJoin(parentAlias, joinKey, table, entity string) string {
	dedupKey := parentAlias + "." + joinKey + "." + table
	if alias, exists := r.joinIndex[dedupKey]; exists {
		return alias
	}

	r.aliasCounter++
	alias := fmt.Sprintf("j%d", r.aliasCounter)

	r.joins = append(r.joins, JoinStep{
		Alias:       alias,
		Entity:      entity,
		Table:       table,
		JoinKey:     joinKey,
		ParentAlias: parentAlias,
	})
	r.joinIndex[dedupKey] = alias
	return alias
}

// entityTable derives the SQL table name from EntityDef.
// Uses TableName if set, otherwise derives from entity key.
func (r *resolver) entityTable(def *metadata.EntityDef) string {
	if def.TableName != "" {
		return def.TableName
	}
	// Convention: catalog entities → "cat_{routePrefix}", documents → "doc_{routePrefix}"
	if def.RoutePrefix != "" {
		switch def.Type {
		case metadata.TypeCatalog:
			return "cat_" + def.RoutePrefix
		case metadata.TypeDocument:
			return "doc_" + def.RoutePrefix
		}
	}
	// Fallback: use key with prefix
	return "cat_" + def.Key
}

// fieldSource is where the entity joined as alias keeps f: a column of its own
// table or of the table of an add-on's fields, joined to it. The columns come
// from trusted metadata inspection, independently of the JSON name.
func (r *resolver) fieldSource(alias string, f *metadata.FieldDef) (source, column string) {
	if f.Extension == nil {
		return alias, f.DBColumn
	}
	return r.ensureJoin(alias, "id", f.Extension.Table, ""), f.Extension.Column
}
