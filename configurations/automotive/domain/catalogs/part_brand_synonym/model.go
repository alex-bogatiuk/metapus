// Package part_brand_synonym is the catalog of the other ways suppliers write
// a brand (Синонимы брендов): MANN and MANN HUMMEL for MANN-FILTER.
package part_brand_synonym

import (
	"context"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "part_brand_synonym", Name: "PartBrandSynonym", Route: "part-brand-synonyms", Table: "cat_part_brand_synonyms",
	Kind: entity.CatalogKind, Owner: part_brand.Definition.Key, Code: entity.CodeRule{Prefix: "BS"},
}

// PartBrandSynonym is one way to write its owner's name.
type PartBrandSynonym struct {
	entity.Catalog
	entity.Owned
	// Spelling is the name as brands are compared; the write hook keeps it.
	Spelling string `db:"spelling" json:"spelling" meta:"label:Написание для сравнения,readOnly:true"`
}

func (PartBrandSynonym) EntityDefinition() entity.Definition { return Definition }

func (s *PartBrandSynonym) Validate(ctx context.Context) error {
	if err := s.Catalog.Validate(ctx); err != nil {
		return err
	}
	return part_brand.CheckSpelling(s.Name)
}

// BeforeSave keeps the spelling of a synonym and refuses a taken one.
func BeforeSave(spellings part_brand.Spellings) func(context.Context, *PartBrandSynonym) error {
	return func(ctx context.Context, synonym *PartBrandSynonym) error {
		synonym.Name = strings.TrimSpace(synonym.Name)
		synonym.Spelling = part_brand.Spelling(synonym.Name)
		if synonym.DeletionMark {
			return nil
		}
		return part_brand.RequireFree(ctx, spellings, synonym.Name, synonym.ID, id.Nil())
	}
}
