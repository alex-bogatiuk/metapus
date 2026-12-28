// Package qualification defines resource skills and specializations (T10).
package qualification

import (
	"context"
	"strings"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
)

// Option is the functional option key governing resource scheduling.
const Option = "resource_scheduling"

var Definition = entity.Definition{
	Key: "qualification", Name: "Qualification", Route: "qualifications", Table: "cat_qualifications",
	Kind:      entity.CatalogKind, Code: entity.CodeRule{Prefix: "QLF"},
	Hierarchy: entity.CatalogMeta{Hierarchical: true, HierarchyType: entity.HierarchyGroupsAndItems, FolderAsParentOnly: true},
}

type Qualification struct {
	entity.Catalog
	Description string `db:"description" json:"description" meta:"label:Описание" binding:"omitempty,max=500"`
}

func (Qualification) EntityDefinition() entity.Definition { return Definition }

func (q *Qualification) Validate(ctx context.Context) error {
	q.Description = strings.TrimSpace(q.Description)
	return q.Catalog.Validate(ctx)
}
