package parts

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

func TestDirectedMatches(t *testing.T) {
	a, b, c := Part{id.New(), "A"}, Part{id.New(), "A"}, Part{id.New(), "C"}
	edge := func(from, to Part, source string, both bool) Cross {
		return Cross{BrandID: from.BrandID, Article: from.Article, TargetBrandID: to.BrandID, TargetArticle: to.Article, Kind: "Оригинал", Source: source, Bilateral: both, Priority: _unit}
	}
	for _, tt := range []struct {
		give    []Cross
		want    string
		reverse bool
	}{
		{[]Cross{edge(a, b, "A", false)}, "", false},
		{[]Cross{edge(a, b, "A", true)}, "A", true},
		{[]Cross{edge(a, b, "A", false), edge(b, a, "B", false)}, "B", false},
		{[]Cross{edge(a, b, "A", true), edge(b, a, "A", false)}, "A", false},
		{[]Cross{edge(b, a, "Z", false), edge(b, a, "A", false)}, "A", false},
	} {
		got := Matches(b, tt.give)
		if tt.want == "" {
			require.Empty(t, got)
			continue
		}
		require.Len(t, got, 1)
		require.Equal(t, tt.want, got[0].Source)
		require.Equal(t, tt.reverse, got[0].Reverse)
		require.Equal(t, a, got[0].Part)
	}
	require.Len(t, Matches(a, []Cross{edge(a, b, "A", false), edge(b, c, "B", false)}), 1)
}

func TestModelAndTrim(t *testing.T) {
	model, diesel, petrol := id.New(), id.New(), id.New()
	p := Part{id.New(), "X"}
	all := Fitment{BrandID: p.BrandID, Article: p.Article, ModelID: model, Fits: true}
	exception := all
	exception.TrimID, exception.Fits = diesel, false
	for _, tt := range []struct {
		give []Fitment
		trim id.ID
		want string
	}{
		{nil, diesel, Check}, {[]Fitment{exception}, petrol, Check},
		{[]Fitment{all, exception}, diesel, Excluded}, {[]Fitment{exception, all}, petrol, Fits},
		{[]Fitment{all, exception}, id.Nil(), Check}, {[]Fitment{all}, id.Nil(), Fits},
	} {
		require.Equal(t, tt.want, Assess(p, model, tt.trim, tt.give).Status)
	}
	require.Equal(t, Check, Assess(p, id.New(), petrol, []Fitment{all}).Status)
}

func TestCrossValidation(t *testing.T) {
	brand := id.New()
	valid := Cross{BrandID: brand, TargetBrandID: brand, Article: " w-1 /2. ", TargetArticle: "A", Source: " Завод ", Kind: "эконом", Priority: _unit}
	require.NoError(t, valid.Normalize())
	require.Equal(t, "W12", valid.Article)
	require.Equal(t, "Завод", valid.Source)
	for _, tt := range []struct{ give func(*Cross) }{
		{func(c *Cross) { c.Priority++ }}, {func(c *Cross) { c.Kind = "неизвестный" }},
		{func(c *Cross) { c.TargetArticle = "w 12" }}, {func(c *Cross) { c.Source = " " }},
		{func(c *Cross) { c.Article = " - / . " }},
	} {
		v := valid
		tt.give(&v)
		require.Error(t, v.Normalize())
	}
}
