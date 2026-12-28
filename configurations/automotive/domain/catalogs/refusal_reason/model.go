// Package refusal_reason lists why clients refuse the work they are offered.
package refusal_reason

import "github.com/alex-bogatiuk/metapus/pkg/sdk/entity"

var Definition = entity.Definition{
	Key: "refusal_reason", Name: "RefusalReason", Route: "refusal-reasons", Table: "cat_refusal_reasons",
	Kind: entity.CatalogKind, Code: entity.CodeRule{Prefix: "RF"},
}

type RefusalReason struct {
	entity.Catalog
}

func (RefusalReason) EntityDefinition() entity.Definition { return Definition }
