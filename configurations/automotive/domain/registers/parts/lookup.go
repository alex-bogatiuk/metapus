package parts

import (
	"cmp"
	"slices"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// Match is a single direct substitution. Only an explicit bilateral rule can be reversed.
type Match struct {
	Part
	Kind      string
	Source    string
	Priority  int
	Bilateral bool
	Reverse   bool
}

func compare(a, b Match) int {
	return cmp.Or(cmp.Compare(a.Priority, b.Priority), cmp.Compare(a.Source, b.Source),
		cmp.Compare(a.Article, b.Article), slices.Compare(a.BrandID[:], b.BrandID[:]))
}

func Matches(from Part, rules []Cross) []Match {
	best := make(map[Part]Match, len(rules))
	for _, c := range rules {
		a, b := Part{c.BrandID, c.Article}, Part{c.TargetBrandID, c.TargetArticle}
		reverse := a != from
		if reverse {
			if !c.Bilateral || b != from {
				continue
			}
			b = a
		}
		m := Match{Part: b, Kind: c.Kind, Source: c.Source, Priority: int(c.Priority / _unit), Bilateral: c.Bilateral, Reverse: reverse}
		old, exists := best[b]
		if !exists || compare(m, old) < 0 || (compare(m, old) == 0 && old.Reverse) {
			best[b] = m
		}
	}
	out := make([]Match, 0, len(best))
	for _, m := range best {
		out = append(out, m)
	}
	slices.SortFunc(out, compare)
	return out
}

type Assessment struct {
	Status string `json:"status"`
	Note   string `json:"note"`
}

const (
	Check    = "check"
	Fits     = "fits"
	Excluded = "excluded"
)

// Assess applies a trim exception before a model rule. Without a trim a
// conflicting exception prevents a blanket assertion for the model.
func Assess(part Part, model, trim id.ID, rules []Fitment) Assessment {
	var general *Fitment
	var includes, excludes bool
	verdict := func(f Fitment) Assessment {
		if f.Fits {
			return Assessment{Fits, f.Note}
		}
		return Assessment{Excluded, f.Note}
	}
	for i, f := range rules {
		if f.BrandID != part.BrandID || f.Article != part.Article || f.ModelID != model || id.IsNil(model) {
			continue
		}
		switch {
		case id.IsNil(f.TrimID):
			general = &rules[i]
		case f.TrimID == trim:
			return verdict(f)
		case id.IsNil(trim):
			includes = includes || f.Fits
			excludes = excludes || !f.Fits
		}
	}
	if general != nil {
		if (general.Fits && excludes) || (!general.Fits && includes) {
			return Assessment{Check, "Уточните комплектацию"}
		}
		return verdict(*general)
	}
	return Assessment{Status: Check}
}
