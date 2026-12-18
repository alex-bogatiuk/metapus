package metadata

import (
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
)

// HierarchyRule tells forms how the items of a hierarchical catalog nest, as
// entity.Definition.Hierarchy declares it.
type HierarchyRule struct {
	// Type is "groups_and_items" (groups hold the items) or "items_only"
	// (any item may be a parent).
	Type entity.HierarchyType `json:"type"`
	// FolderParentOnly is true when only a group may be a parent.
	FolderParentOnly bool `json:"folderParentOnly"`
}

// BindHierarchy publishes the hierarchy of a catalog: def.Hierarchy for a
// hierarchical one. A flat catalog loses parentId and isFolder, which its
// API neither reads nor writes; so does isFolder of an items_only catalog,
// which has no groups.
func BindHierarchy(def *EntityDef, identity entity.Definition) {
	if identity.Kind != entity.CatalogKind {
		return
	}
	meta := identity.Hierarchy
	def.Hierarchy = nil
	if meta.Hierarchical {
		def.Hierarchy = &HierarchyRule{
			Type:             meta.HierarchyType,
			FolderParentOnly: meta.HierarchyType == entity.HierarchyGroupsAndItems && meta.FolderAsParentOnly,
		}
	}
	absent := absentHierarchyFields(def.Hierarchy)
	def.Fields = slices.DeleteFunc(def.Fields, func(field FieldDef) bool { return field.Extension == nil && absent[field.Name] })
}

// AbsentHierarchyFields are the standard fields of a catalog its hierarchy
// mode leaves out (see BindHierarchy); none for other entities. Vocabularies
// derived from the Go model, such as CEL's doc., drop them by this list.
func (d *EntityDef) AbsentHierarchyFields() map[string]bool {
	if d.Type != TypeCatalog {
		return nil
	}
	return absentHierarchyFields(d.Hierarchy)
}

func absentHierarchyFields(rule *HierarchyRule) map[string]bool {
	switch {
	case rule == nil:
		return map[string]bool{"parentId": true, "isFolder": true}
	case rule.Type != entity.HierarchyGroupsAndItems:
		return map[string]bool{"isFolder": true}
	default:
		return nil
	}
}
