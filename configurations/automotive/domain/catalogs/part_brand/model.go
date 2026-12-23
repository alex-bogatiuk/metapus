// Package part_brand is the catalog of part brands (Бренды запчастей). An
// article means a part only together with its brand, and suppliers write one
// brand differently, so brands are compared by their spelling: letters and
// digits only. Other ways to write a brand are its synonyms
// (part_brand_synonym); a spelling belongs to one brand.
package part_brand

import (
	"context"
	"strings"
	"unicode"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "part_brand", Name: "PartBrand", Route: "part-brands", Table: "cat_part_brands",
	Kind: entity.CatalogKind, Code: entity.CodeRule{Prefix: "BR"},
}

// CodeSpellingTaken: another brand is already written this way.
const CodeSpellingTaken = "AUTOMOTIVE_BRAND_SPELLING_TAKEN"

// Quality is the market segment of a brand's parts.
type Quality string

const (
	Premium  Quality = "premium"
	Standard Quality = "standard"
	Economy  Quality = "economy"
)

// PartBrand is a manufacturer's trade mark of parts.
type PartBrand struct {
	entity.Catalog
	Country string `db:"country" json:"country" meta:"label:Страна"`
	// Original: the car maker's own brand (VAG, Toyota), not a substitute's.
	Original bool    `db:"original" json:"original" meta:"label:Оригинальный"`
	Quality  Quality `db:"quality" json:"quality" meta:"label:Класс качества" binding:"omitempty,oneof=premium standard economy"`
	// Spelling is the name as brands are compared; the write hook keeps it.
	Spelling string `db:"spelling" json:"spelling" meta:"label:Написание для сравнения,readOnly:true"`
}

func (PartBrand) EntityDefinition() entity.Definition { return Definition }

func (b *PartBrand) Validate(ctx context.Context) error {
	if err := b.Catalog.Validate(ctx); err != nil {
		return err
	}
	return CheckSpelling(b.Name)
}

// CheckSpelling refuses a name that brands cannot be compared by.
func CheckSpelling(name string) error {
	if Spelling(name) == "" {
		return apperror.NewValidation("В названии бренда нужны буквы или цифры").WithDetail("field", "name")
	}
	return nil
}

// Spelling is a brand's name as brands are compared: upper case, letters and
// digits only, so MANN-FILTER, "Mann Filter" and MANNFILTER are one.
func Spelling(name string) string {
	return strings.ToUpper(strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, name))
}

// Spellings finds whose a spelling is.
type Spellings interface {
	// Lock serializes the writes of brands and synonyms until the transaction ends.
	Lock(ctx context.Context) error
	// Holder names the unmarked brand written as spelling, itself or by a
	// synonym. The object except is left out, and so are the synonyms of owner.
	Holder(ctx context.Context, spelling string, except, owner id.ID) (name string, found bool, err error)
}

// BeforeSave keeps the spelling of a brand and refuses a taken one.
func BeforeSave(spellings Spellings) func(context.Context, *PartBrand) error {
	return func(ctx context.Context, brand *PartBrand) error {
		brand.Name = strings.TrimSpace(brand.Name)
		brand.Spelling = Spelling(brand.Name)
		if brand.DeletionMark {
			return nil
		}
		return RequireFree(ctx, spellings, brand.Name, brand.ID, brand.ID)
	}
}

// RequireFree refuses a name whose spelling another brand has.
func RequireFree(ctx context.Context, spellings Spellings, name string, except, owner id.ID) error {
	if err := spellings.Lock(ctx); err != nil {
		return err
	}
	holder, found, err := spellings.Holder(ctx, Spelling(name), except, owner)
	if err != nil {
		return err
	}
	if found {
		return apperror.NewBusinessRule(CodeSpellingTaken, "Написание «"+name+"» уже есть у бренда «"+holder+"»").WithDetail("field", "name")
	}
	return nil
}
