package price_list_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/price_list"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func TestParseNumber(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"1234.5": "1234.5", "1 234,50": "1234.5", "1\u00a0234,50": "1234.5", "1,234.50": "1234.5", "1.234,50": "1234.5",
		"1.234.567": "1234567", "1,234,567": "1234567", "12,5": "12.5", "0": "0", "-3": "-3", ".5": "0.5", "1'200.10": "1200.1",
	} {
		value, ok := price_list.ParseNumber(text)
		require.True(t, ok, text)
		require.Equal(t, want, value.String(), text)
	}
	for _, text := range []string{"", "-", "10 руб", "звоните", "1e5", "1-2", "12345678901234567890123456789012345678901"} {
		_, ok := price_list.ParseNumber(text)
		require.False(t, ok, text)
	}
}

func units(n int64) types.Quantity { return types.Quantity(n * types.QuantityScale) }

func params() price_list.Params {
	return price_list.Params{
		File: id.New(), SupplierID: id.New(), CurrencyID: id.New(),
		ArticleColumn: "Артикул", BrandColumn: "Бренд", NameColumn: "Название", PriceColumn: "Цена",
		StockColumn: "Остаток", MultiplicityColumn: "Кратность", ProbabilityColumn: "Вероятность", DeliveryDays: 3,
	}
}

func TestReadLine(t *testing.T) {
	t.Parallel()
	headers := []string{"Цена", "Артикул", "Бренд", "Название", "Остаток", "Кратность", "Вероятность"}
	reader, err := price_list.NewReader(params(), headers, 2)
	require.NoError(t, err)

	line, problem := reader.Read(2, []string{"1 234,565", "w 712/75", " MANN ", "Фильтр", ">10", "", "95%"})
	require.Nil(t, problem)
	require.Equal(t, price_list.Line{
		Number: 2, Article: "W71275", Brand: "MANN", Name: "Фильтр", Price: 123457,
		Stock: units(10), StockKnown: true, DeliveryDays: units(3),
		Multiplicity: units(1), Probability: units(95),
	}, line)

	line, problem = reader.Read(3, []string{"5", "A1", "MANN", "", "", "2", ""})
	require.Nil(t, problem)
	require.False(t, line.StockKnown, "an empty stock is unknown, not zero")
	line, problem = reader.Read(4, []string{"5", "A1", "MANN", "", "10+", "", ""})
	require.Nil(t, problem)
	require.Equal(t, units(10), line.Stock)

	for name, tc := range map[string]struct {
		cells  []string
		column string
	}{
		"no article":       {[]string{"5", " - ", "MANN", "", "", "", ""}, "Артикул"},
		"no brand":         {[]string{"5", "A1", "", "", "", "", ""}, "Бренд"},
		"text price":       {[]string{"по запросу", "A1", "MANN", "", "", "", ""}, "Цена"},
		"zero price":       {[]string{"0", "A1", "MANN", "", "", "", ""}, "Цена"},
		"rounds to zero":   {[]string{"0.001", "A1", "MANN", "", "", "", ""}, "Цена"},
		"too large":        {[]string{"99999999999999999999", "A1", "MANN", "", "", "", ""}, "Цена"},
		"text stock":       {[]string{"5", "A1", "MANN", "", "много", "", ""}, "Остаток"},
		"zero multiple":    {[]string{"5", "A1", "MANN", "", "", "0", ""}, "Кратность"},
		"over 100 percent": {[]string{"5", "A1", "MANN", "", "", "", "120"}, "Вероятность"},
	} {
		_, problem := reader.Read(9, tc.cells)
		require.NotNil(t, problem, name)
		require.Equal(t, tc.column, problem.Column, name)
	}

	missing := params()
	missing.PriceColumn = "Опт"
	_, err = price_list.NewReader(missing, headers, 2)
	require.ErrorContains(t, err, "«Опт»")
}

func TestCheckLoad(t *testing.T) {
	t.Parallel()
	require.NoError(t, params().CheckLoad(t.Context()))
	brand := id.New()
	for message, change := range map[string]func(*price_list.Params){
		"поставщика":       func(p *price_list.Params) { p.SupplierID = id.Nil() },
		"валюту":           func(p *price_list.Params) { p.CurrencyID = id.Nil() },
		"колонку артикула": func(p *price_list.Params) { p.ArticleColumn = "" },
		"колонку цены":     func(p *price_list.Params) { p.PriceColumn = "" },
		"колонку бренда":   func(p *price_list.Params) { p.BrandColumn = "" },
		"один бренд":       func(p *price_list.Params) { p.BrandID = &brand },
		"дважды":           func(p *price_list.Params) { p.NameColumn = p.PriceColumn },
		"одно решение": func(p *price_list.Params) {
			p.Brands = []price_list.BrandDecision{{Name: "MANN", Create: true}, {Name: "mann", BrandID: &brand}}
		},
		"существующий бренд": func(p *price_list.Params) { p.Brands = []price_list.BrandDecision{{Name: "MANN"}} },
	} {
		p := params()
		change(&p)
		require.ErrorContains(t, p.CheckLoad(t.Context()), message)
	}
}
