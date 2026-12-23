package vat_test

import (
	"context"
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

var standard, reduced, exempt = id.New(), id.New(), id.New()

func percent(n int64) types.Quantity { return types.Quantity(n * types.QuantityScale) }

// policy is a tenant whose items take the standard rate unless own says so.
type policy struct {
	payer  bool
	own    map[id.ID]id.ID
	noMain bool
}

func (p policy) Payer(context.Context, id.ID) (bool, error) { return p.payer, nil }

func (p policy) ItemRates(_ context.Context, items []id.ID) (map[id.ID]id.ID, error) {
	rates := map[id.ID]id.ID{}
	for _, item := range items {
		if rate, ok := p.own[item]; ok {
			rates[item] = rate
		} else if !p.noMain {
			rates[item] = standard
		}
	}
	return rates, nil
}

func (policy) Percents(context.Context, []id.ID) (map[id.ID]types.Quantity, error) {
	return map[id.ID]types.Quantity{standard: percent(22), reduced: percent(10), exempt: 0}, nil
}

type line struct {
	item       id.ID
	amount     types.MinorUnits
	rate       *id.ID
	tax, total types.MinorUnits
}

type document struct {
	mode  vat.Mode
	input vat.Input
	total types.MinorUnits
	lines []line
}

func (d *document) terms() vat.Terms {
	terms := vat.Terms{Organization: new(id.New()), Mode: &d.mode, Input: &d.input, DocumentTotal: &d.total}
	for i := range d.lines {
		l := &d.lines[i]
		terms.Lines = append(terms.Lines, vat.Line{ItemID: l.item, Amount: l.amount, RateID: &l.rate, VATAmount: &l.tax, Total: &l.total})
	}
	return terms
}

func TestApplyTakesTheOrganizationsPolicy(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name          string
		payer         bool
		pricesWithout bool
		wantMode      vat.Mode
		wantInput     vat.Input
		wantTax       types.MinorUnits
		wantTotal     types.MinorUnits
		wantRate      *id.ID
	}{
		{"payer", true, false, vat.Included, vat.Deduct, 2200, 12200, &standard},
		{"payer with prices without the tax", true, true, vat.OnTop, vat.Deduct, 2684, 14884, &standard},
		{"not a payer", false, false, vat.None, vat.Cost, 0, 12200, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			doc := &document{lines: []line{{item: id.New(), amount: 12200}}}
			terms := doc.terms()
			terms.PricesWithoutVAT = tt.pricesWithout
			require.NoError(t, vat.Apply(t.Context(), policy{payer: tt.payer}, terms))
			require.Equal(t, tt.wantMode, doc.mode)
			require.Equal(t, tt.wantInput, doc.input)
			require.Equal(t, tt.wantTotal, doc.total)
			require.Equal(t, line{item: doc.lines[0].item, amount: 12200, rate: tt.wantRate, tax: tt.wantTax, total: tt.wantTotal}, doc.lines[0])
		})
	}
}

// What the user chose stays, whatever the organization's policy is now.
func TestApplyKeepsTheDocumentsTerms(t *testing.T) {
	t.Parallel()
	food := id.New()
	doc := &document{mode: vat.OnTop, input: vat.Cost, lines: []line{
		{item: food, amount: 999},
		{item: food, amount: 1000, rate: &standard},
		{item: id.New(), amount: 1000, rate: &exempt},
	}}
	reader := policy{own: map[id.ID]id.ID{food: reduced}}
	require.NoError(t, vat.Apply(t.Context(), reader, doc.terms()))
	require.Equal(t, vat.OnTop, doc.mode)
	require.Equal(t, vat.Cost, doc.input)
	require.Equal(t, &reduced, doc.lines[0].rate, "the item's own rate")
	require.Equal(t, []types.MinorUnits{100, 220, 0}, []types.MinorUnits{doc.lines[0].tax, doc.lines[1].tax, doc.lines[2].tax})
	require.Equal(t, []types.MinorUnits{1099, 1220, 1000}, []types.MinorUnits{doc.lines[0].total, doc.lines[1].total, doc.lines[2].total})
	require.Equal(t, types.MinorUnits(3319), doc.total)

	// Saved again without the tax, the lines lose their rates and taxes.
	doc.mode = vat.None
	require.NoError(t, vat.Apply(t.Context(), reader, doc.terms()))
	require.Nil(t, doc.lines[1].rate)
	require.Zero(t, doc.lines[1].tax)
	require.Equal(t, types.MinorUnits(1000), doc.lines[1].total)
	require.Equal(t, types.MinorUnits(2999), doc.total)

	doc.lines = nil
	require.NoError(t, vat.Apply(t.Context(), reader, doc.terms()))
	require.Zero(t, doc.total, "a document without lines")
}

func TestApplyRefuses(t *testing.T) {
	t.Parallel()
	refused := func(reader vat.Reader, doc *document) string {
		appErr, ok := apperror.AsAppError(vat.Apply(t.Context(), reader, doc.terms()))
		require.True(t, ok)
		return appErr.Code
	}
	one := func(l line) []line { return []line{l} }
	require.Equal(t, vat.CodeNoRate, refused(policy{payer: true, noMain: true}, &document{lines: one(line{item: id.New(), amount: 1})}))
	require.Equal(t, vat.CodeNoRate, refused(policy{payer: true}, &document{lines: one(line{item: id.New(), amount: 1, rate: new(id.New())})}), "an unknown rate")
	require.Equal(t, apperror.CodeValidation, refused(policy{}, &document{mode: "half"}))
	require.Equal(t, apperror.CodeValidation, refused(policy{}, &document{mode: vat.Included, input: "half"}))
	require.Equal(t, apperror.CodeValidation, refused(policy{}, &document{mode: vat.OnTop, lines: one(line{item: id.New(), amount: math.MaxInt64})}), "the total does not fit")
	require.Equal(t, apperror.CodeValidation, refused(policy{}, &document{lines: []line{
		{item: id.New(), amount: math.MaxInt64}, {item: id.New(), amount: 1},
	}}), "the document's total does not fit")
}

// A purchase keeps the supplier's tax when it is the calculated one rounded
// another way, and forgets it once the line it was entered for changes.
func TestSupplierTax(t *testing.T) {
	t.Parallel()
	const refused = types.MinorUnits(-1)
	const one = types.Quantity(types.QuantityScale)
	lineID := id.New()
	saved := func(mode vat.Mode, rate id.ID, amount, tax types.MinorUnits) *vat.StoredLine {
		return &vat.StoredLine{Mode: mode, RateID: &rate, Amount: amount, VATAmount: tax}
	}
	for _, tt := range []struct {
		name          string
		mode          vat.Mode
		quantity      types.Quantity
		rate          *id.ID
		amount, given types.MinorUnits
		stored        *vat.StoredLine
		want, total   types.MinorUnits
	}{
		{"none given is calculated", vat.Included, one, nil, 3000, 0, nil, 541, 3000},
		{"a kopeck less", vat.Included, 3 * one, nil, 3000, 540, nil, 540, 3000},
		{"on top it changes what is owed", vat.OnTop, 3 * one, nil, 3006, 660, nil, 660, 3666},
		{"a kopeck a piece", vat.Included, 3 * one, nil, 3000, 544, nil, 544, 3000},
		{"a started piece counts", vat.Included, one + one/2, nil, 3000, 543, nil, 543, 3000},
		{"more than that", vat.Included, 3 * one, nil, 3000, 545, nil, refused, 0},
		{"negative", vat.Included, 1000 * one, nil, 3000, -1, nil, refused, 0},
		{"more than the amount", vat.Included, 1000 * one, nil, 10, 11, nil, refused, 0},
		{"a rate without a tax", vat.Included, 3 * one, &exempt, 3000, 1, nil, refused, 0},
		{"a document without the tax", vat.None, 3 * one, nil, 3000, 540, nil, refused, 0},
		{"saved again it stays", vat.Included, 3 * one, &standard, 3000, 540, saved(vat.Included, standard, 3000, 540), 540, 3000},
		{"entered anew for a new amount", vat.Included, 3 * one, &standard, 6000, 1081, saved(vat.Included, standard, 3000, 540), 1081, 6000},
		{"a new amount", vat.Included, 3 * one, &standard, 3003, 540, saved(vat.Included, standard, 3000, 540), 542, 3003},
		{"a new rate", vat.Included, 3 * one, &reduced, 3000, 540, saved(vat.Included, standard, 3000, 540), 273, 3000},
		{"a new mode", vat.OnTop, 3 * one, &standard, 3000, 540, saved(vat.Included, standard, 3000, 540), 660, 3660},
		{"the tax given up", vat.None, 3 * one, &standard, 3000, 540, saved(vat.Included, standard, 3000, 540), 0, 3000},
		{"fewer pieces for the same amount", vat.Included, one, &standard, 3000, 538, saved(vat.Included, standard, 3000, 538), 541, 3000},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			doc := &document{mode: tt.mode, lines: []line{{item: id.New(), amount: tt.amount, rate: tt.rate, tax: tt.given}}}
			terms := doc.terms()
			terms.SupplierTax = true
			terms.Lines[0].LineID, terms.Lines[0].Quantity = lineID, tt.quantity
			if tt.stored != nil {
				terms.Stored = map[id.ID]vat.StoredLine{lineID: *tt.stored}
			}
			err := vat.Apply(t.Context(), policy{payer: true}, terms)
			if tt.want == refused {
				appErr, ok := apperror.AsAppError(err)
				require.True(t, ok)
				require.Equal(t, apperror.CodeValidation, appErr.Code)
				require.Contains(t, appErr.Message, "Строка 1")
				return
			}
			require.NoError(t, err)
			require.Equal(t, []types.MinorUnits{tt.want, tt.total, tt.total}, []types.MinorUnits{doc.lines[0].tax, doc.lines[0].total, doc.total})
		})
	}

	// A sale has only the calculated tax.
	doc := &document{mode: vat.Included, lines: []line{{item: id.New(), amount: 3000, tax: 540}}}
	require.NoError(t, vat.Apply(t.Context(), policy{payer: true}, doc.terms()))
	require.Equal(t, types.MinorUnits(541), doc.lines[0].tax)
}
