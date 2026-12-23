package price_list

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand_synonym"
	core "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/price_list"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/part_brand_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// _maxSpellings bounds the unknown spellings kept in memory: more of them mean
// that the wrong column was taken for the brand.
const _maxSpellings = 20_000

// brands resolves the brand of a line and collects the unknown ones.
type brands struct {
	whole     *id.ID // the brand of the whole price list
	known     map[string]id.ID
	decisions map[string]*decision
	unknown   map[string]*core.UnknownBrand
	order     []string
}

type decision struct {
	core.BrandDecision
	id   id.ID
	used bool
}

func newBrands(ctx context.Context, p core.Params) (*brands, error) {
	b := &brands{whole: p.BrandID, decisions: map[string]*decision{}, unknown: map[string]*core.UnknownBrand{}}
	if b.whole != nil {
		return b, nil
	}
	known, err := part_brand_repo.Spellings{}.Known(ctx)
	if err != nil {
		return nil, err
	}
	b.known = known
	for _, d := range p.Brands {
		made := &decision{BrandDecision: d, id: id.New()}
		if d.BrandID != nil {
			made.id = *d.BrandID
		}
		b.decisions[part_brand.Spelling(d.Name)] = made
	}
	return b, nil
}

// resolve finds the brand of the line. A spelling that has become known since
// the user decided on it needs no decision.
func (b *brands) resolve(line core.Line) (id.ID, bool) {
	if b.whole != nil {
		return *b.whole, true
	}
	spelling := part_brand.Spelling(line.Brand)
	if brand, ok := b.known[spelling]; ok {
		return brand, true
	}
	if d := b.decisions[spelling]; d != nil {
		d.used = true
		return d.id, true
	}
	return id.Nil(), false
}

// miss counts a line whose brand nobody has decided on.
func (b *brands) miss(line core.Line) error {
	spelling := part_brand.Spelling(line.Brand)
	found := b.unknown[spelling]
	if found == nil {
		if len(b.unknown) == _maxSpellings {
			return apperror.NewValidation("В колонке бренда слишком много неизвестных значений. Проверьте сопоставление колонок")
		}
		found = &core.UnknownBrand{Name: line.Brand, Example: line.Name}
		if found.Example == "" {
			found.Example = line.Article
		}
		b.unknown[spelling] = found
		b.order = append(b.order, spelling)
	}
	found.Lines++
	return nil
}

// report lists the unknown brands, those with more lines first.
func (b *brands) report() []core.UnknownBrand {
	list := make([]core.UnknownBrand, 0, len(b.order))
	for _, spelling := range b.order {
		list = append(list, *b.unknown[spelling])
	}
	slices.SortStableFunc(list, func(x, y core.UnknownBrand) int { return y.Lines - x.Lines })
	return list[:min(len(list), core.MaxUnknownBrands)]
}

// save creates the brands and synonyms the file has used, as the user would in
// their catalogs.
func (b *brands) save(ctx context.Context, catalogs Services) error {
	brandCatalog, err := catalogs.Brands(ctx)
	if err != nil {
		return err
	}
	synonymCatalog, err := catalogs.Synonyms(ctx)
	if err != nil {
		return err
	}
	for _, spelling := range slices.Sorted(maps.Keys(b.decisions)) {
		d := b.decisions[spelling]
		if !d.used {
			continue
		}
		name := strings.TrimSpace(d.Name)
		if d.Create {
			brand := &part_brand.PartBrand{Catalog: entity.NewCatalog("", name)}
			brand.ID = d.id
			if err := brandCatalog.Create(ctx, brand); err != nil {
				return err
			}
			continue
		}
		synonym := &part_brand_synonym.PartBrandSynonym{Catalog: entity.NewCatalog("", name), Owned: entity.Owned{OwnerID: d.id}}
		if err := synonymCatalog.Create(ctx, synonym); err != nil {
			return err
		}
	}
	return nil
}
