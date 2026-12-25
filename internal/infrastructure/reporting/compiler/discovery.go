package compiler

import (
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	reportcontract "github.com/alex-bogatiuk/metapus/internal/domain/reports/contract"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// BuildFieldTree builds the tree of available fields for a dataset.
// For each Ref-typed field, it recursively resolves child fields from the
// referenced entity via metadata.Registry, through up to
// metadata.MaxReferencePath references.
//
// Example output for DocumentJournal dataset:
//
//	merchant_id (Мерчант) [ref]
//	├── name (Наименование) [string]
//	├── code (Код) [string]
//	└── ...
//	token_id (Токен) [ref]
//	├── name (Наименование) [string]
//	├── symbol (Символ) [string]
//	└── network_id (Сеть) [ref]
//	    └── name (Наименование) [string]
//	total_amount (Сумма) [measure]
func BuildFieldTree(ds *schema.Dataset, reg *metadata.Registry) []reportcontract.FieldTreeNode {
	nodes := make([]reportcontract.FieldTreeNode, 0, len(ds.Fields))
	for _, f := range ds.Fields {
		if f.FilterOnly {
			continue
		}
		node := fieldToTreeNode(f, "", reg, 0)
		nodes = append(nodes, node)
	}
	return nodes
}

// fieldToTreeNode converts a schema.Field into a FieldTreeNode,
// recursively resolving children for ref-type fields.
func fieldToTreeNode(f schema.Field, prefix string, reg *metadata.Registry, passed int) reportcontract.FieldTreeNode {
	key := f.OutputName()
	if prefix != "" {
		key = prefix + "." + f.OutputName()
	}

	node := reportcontract.FieldTreeNode{
		AllowedRefTypes: reg.RefOptions(schema.RefTypes(&f)),
		Key:             key,
		Name:            f.OutputName(),
		Label:           f.Label,
		Type:            string(f.Type),
		Kind:            string(f.Kind),
		Sortable:        f.Sortable,
	}

	// Propagate enum options for dropdown rendering
	if f.Type == schema.TypeEnum && len(f.EnumValues) > 0 {
		node.EnumValues = make([]reportcontract.EnumValue, len(f.EnumValues))
		for i, ev := range f.EnumValues {
			node.EnumValues[i] = reportcontract.EnumValue{Value: ev.Value, Label: ev.Label}
		}
	}

	// Recursively resolve ref fields
	if f.Type == schema.TypeRef && f.RefEntity != "" {
		if passed < metadata.MaxReferencePath {
			children := resolveRefChildren(f.RefEntity, key, reg, passed+1)
			if len(children) > 0 {
				node.Children = children
			}
		}

		// The route opens the object, the hierarchy filters by a group of them.
		if target, ok := referencedEntity(reg, f.RefEntity); ok {
			node.RefRoute, node.RefHierarchy = target.RoutePrefix, target.FilterHierarchy()
		}
		// At any depth, so that a nested document opens and shows its number.
		node.RefCategory, node.RefPresentation = refTarget(reg, f.RefEntity)
	}

	return node
}

// refTarget names the kind of entity refEntity is and the field that
// presents it: a document by its number, a catalog by its name.
func refTarget(reg *metadata.Registry, refEntity string) (category, presentation string) {
	if def, ok := referencedEntity(reg, refEntity); ok && def.Type == metadata.TypeDocument {
		return string(metadata.TypeDocument), "number"
	}
	return string(metadata.TypeCatalog), "name"
}

// referencedEntity is the entity refEntity, a reference type or the name of an
// entity, names.
func referencedEntity(reg *metadata.Registry, refEntity string) (metadata.EntityDef, bool) {
	if reg == nil {
		return metadata.EntityDef{}, false
	}
	name, ok := reg.GetEntityByRefType(refEntity)
	if !ok {
		name = refEntity
	}
	return reg.Get(name)
}

// resolveRefChildren looks up a referenced entity in the registry and
// converts its fields into child FieldTreeNodes: the same fields lists are
// filtered by.
func resolveRefChildren(refEntity, parentKey string, reg *metadata.Registry, passed int) []reportcontract.FieldTreeNode {
	entityDef, ok := referencedEntity(reg, refEntity)
	if !ok {
		return nil
	}

	fields := entityDef.ReferencedFields()
	children := make([]reportcontract.FieldTreeNode, 0, len(fields))
	for _, ef := range fields {
		childField := metaFieldToSchemaField(ef)
		if target, ok := reg.ReferenceTarget(entityDef, ef); ok {
			childField.RefEntity = target.Key // the parent of an item is an item of the same catalog
		}
		child := fieldToTreeNode(childField, parentKey, reg, passed)
		child.FilterOnly = ef.Type == metadata.TypeMoney
		children = append(children, child)
	}
	return children
}

// metaFieldToSchemaField converts a metadata.FieldDef to a schema.Field
// for use in tree node generation.
func metaFieldToSchemaField(mf metadata.FieldDef) schema.Field {
	f := schema.Field{
		Name:     mf.Name,
		Label:    mf.Label,
		Kind:     schema.FieldAttribute,
		Sortable: true,
	}

	// Map metadata field type to schema field type
	switch mf.Type {
	case metadata.TypeString, metadata.TypeText:
		f.Type = schema.TypeString
	case metadata.TypeInteger:
		f.Type = schema.TypeInteger
	case metadata.TypeNumber, metadata.TypeDecimal:
		f.Type = schema.TypeNumber
		if mf.Type == metadata.TypeNumber && mf.ValueScale == int(types.QuantityScale) {
			f.Type = schema.TypeQuantity
		}
		f.Scale = mf.Scale
	case metadata.TypeMoney:
		f.Type = schema.TypeMoney
	case metadata.TypeBoolean:
		f.Type = schema.TypeBoolean
	case metadata.TypeDate:
		f.Type = schema.TypeDate
	case metadata.TypeDatetime:
		f.Type = schema.TypeDatetime
	case metadata.TypeReference:
		f.Type = schema.TypeRef
		f.RefEntity = mf.ReferenceType
	case metadata.TypeEnum:
		f.Type = schema.TypeEnum
		// Propagate enum options so the frontend can render a dropdown
		if len(mf.EnumValues) > 0 {
			f.EnumValues = make([]schema.EnumValue, len(mf.EnumValues))
			for i, ev := range mf.EnumValues {
				f.EnumValues[i] = schema.EnumValue{Value: ev.Value, Label: ev.Label}
			}
		}
	default:
		f.Type = schema.TypeString
	}

	return f
}
