package registerreport_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	reportcontract "github.com/alex-bogatiuk/metapus/internal/domain/reports/contract"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/registerreport"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
)

type debtMovement struct {
	entity.MovementBase
	CounterpartyID id.ID            `db:"counterparty_id" json:"counterpartyId" meta:"label:Контрагент,ref:counterparty" register:"dimension"`
	Basis          entity.TypedRef  `db:"basis" json:"basis" meta:"label:Основание,refs:goods_issue" register:"dimension"`
	CurrencyID     id.ID            `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" register:"dimension"`
	Quantity       types.Quantity   `db:"quantity" json:"quantity" meta:"label:Количество" register:"resource"`
	Amount         types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма" register:"resource,currency=currency_id"`
}

var debts = accumulation.New[debtMovement](accumulation.Definition{Key: "debts", Label: "Долги", Table: "reg_debts", Kind: accumulation.Balances})

var sold = accumulation.New[debtMovement](accumulation.Definition{Key: "sold", Label: "Продано", Table: "reg_sold", Kind: accumulation.Turnovers})

type want struct {
	kind   schema.FieldKind
	typ    schema.FieldType
	agg    schema.AggFunc
	access []string
}

func fieldsByName(fields []schema.Field) map[string]schema.Field {
	byName := make(map[string]schema.Field, len(fields))
	for _, f := range fields {
		byName[f.Name] = f
	}
	return byName
}

func names(fields []schema.Field) []string {
	out := make([]string, len(fields))
	for i, f := range fields {
		out[i] = f.Name
	}
	return out
}

func TestFields(t *testing.T) {
	t.Parallel()
	dims := []string{"counterparty_id", "basis", "currency_id"}
	units := []string{"currency_code", "currency_decimal_places"}
	money := &reportcontract.MoneySources{CurrencyID: "currency_id", CurrencyCode: "currency_code", DecimalPlaces: "currency_decimal_places"}
	cases := []struct {
		view   schema.RegisterView
		header []string
		res    []string
		fields map[string]want
	}{
		{schema.ViewBalances, nil, []string{"quantity", "amount"}, map[string]want{
			"quantity": {schema.FieldMeasure, schema.TypeQuantity, schema.AggSum, []string{"quantity"}},
			"amount":   {schema.FieldMeasure, schema.TypeMoney, schema.AggSum, []string{"amount", "currency_id"}},
		}},
		{schema.ViewTurnovers, nil, []string{"quantity_turnover", "quantity_receipt", "quantity_expense", "amount_turnover", "amount_receipt", "amount_expense"}, map[string]want{
			"quantity_turnover": {schema.FieldMeasure, schema.TypeQuantity, schema.AggSum, []string{"quantity", "record_type"}},
			"amount_receipt":    {schema.FieldMeasure, schema.TypeMoney, schema.AggSum, []string{"amount", "record_type", "currency_id"}},
		}},
		{schema.ViewBalancesAndTurnovers, nil, []string{"quantity_opening", "quantity_receipt", "quantity_expense", "quantity_closing", "amount_opening", "amount_receipt", "amount_expense", "amount_closing"}, map[string]want{
			"quantity_opening": {schema.FieldMeasure, schema.TypeQuantity, schema.AggSum, []string{"quantity"}},
			"quantity_expense": {schema.FieldMeasure, schema.TypeQuantity, schema.AggSum, []string{"quantity", "record_type"}},
			"amount_closing":   {schema.FieldMeasure, schema.TypeMoney, schema.AggSum, []string{"amount", "currency_id"}},
		}},
		{schema.ViewMovements, []string{"period", "recorder", "record_type"}, []string{"quantity", "quantity_receipt", "quantity_expense", "amount", "amount_receipt", "amount_expense"}, map[string]want{
			"quantity":         {schema.FieldAttribute, schema.TypeQuantity, "", []string{"quantity"}},
			"quantity_receipt": {schema.FieldMeasure, schema.TypeQuantity, schema.AggSum, []string{"quantity", "record_type"}},
			"period":           {schema.FieldDimension, schema.TypeDatetime, "", []string{"period"}},
			"recorder":         {schema.FieldDimension, schema.TypeTypedRef, "", []string{"recorder"}},
			"record_type":      {schema.FieldDimension, schema.TypeEnum, "", []string{"record_type"}},
		}},
	}
	for _, c := range cases {
		t.Run(string(c.view), func(t *testing.T) {
			t.Parallel()
			fields := registerreport.Fields(debts.Schema(), c.view)
			expected := append(append(append(append([]string{}, c.header...), dims...), c.res...), units...)
			require.Equal(t, expected, names(fields))
			byName := fieldsByName(fields)
			for name, w := range c.fields {
				f := byName[name]
				require.Equal(t, w.kind, f.Kind, name)
				require.Equal(t, w.typ, f.Type, name)
				require.Equal(t, w.agg, f.Agg, name)
				want := []schema.FieldAccess{{Entity: "debts", Fields: w.access}}
				if f.Type == schema.TypeMoney {
					require.Equal(t, money, f.Money, name)
					want = append(want, schema.FieldAccess{Entity: "currency", Fields: []string{"iso_code", "decimal_places"}})
				}
				require.Equal(t, want, f.Access, name)
			}
			require.Equal(t, schema.TypeRef, byName["counterparty_id"].Type)
			require.Equal(t, "counterparty", byName["counterparty_id"].RefEntity)
			require.Equal(t, schema.TypeTypedRef, byName["basis"].Type)
			require.Equal(t, []string{"goods_issue"}, byName["basis"].RefEntities)
			require.True(t, byName["currency_code"].Hidden)
			require.Equal(t, []schema.FieldAccess{{Entity: "debts", Fields: []string{"currency_id"}}, {Entity: "currency", Fields: []string{"iso_code", "decimal_places"}}}, byName["currency_code"].Access)
			require.Empty(t, byName["recorder"].RefEntities, "the platform binds the recorder to every document")
		})
	}

	t.Run("filters", func(t *testing.T) {
		t.Parallel()
		at := registerreport.Filters(debts.Schema(), schema.ViewBalances)
		require.Len(t, at, 1)
		require.Equal(t, schema.ParamAsOfDate, at[0].Key)
		require.Equal(t, schema.FilterDate, at[0].Type)
		require.Equal(t, []schema.FieldAccess{{Entity: "debts", Fields: []string{"period"}}}, at[0].Access)
		period := registerreport.Filters(debts.Schema(), schema.ViewBalancesAndTurnovers)
		require.Equal(t, []string{schema.ParamFromDate, schema.ParamToDate}, []string{period[0].Key, period[1].Key})
	})

	t.Run("turnovers register", func(t *testing.T) {
		t.Parallel()
		require.Panics(t, func() { registerreport.Fields(sold.Schema(), schema.ViewBalances) })
		require.Panics(t, func() { registerreport.Fields(sold.Schema(), schema.ViewBalancesAndTurnovers) })
		turnovers := fieldsByName(registerreport.Fields(sold.Schema(), schema.ViewTurnovers))
		require.Contains(t, turnovers, "quantity_turnover")
		require.NotContains(t, turnovers, "quantity_receipt", "a register of turnovers has no receipts")
		require.Equal(t, []schema.FieldAccess{{Entity: "sold", Fields: []string{"quantity"}}}, turnovers["quantity_turnover"].Access)
		movements := fieldsByName(registerreport.Fields(sold.Schema(), schema.ViewMovements))
		require.NotContains(t, movements, "record_type")
		require.Equal(t, schema.FieldMeasure, movements["quantity"].Kind, "a turnover movement sums")
	})

	t.Run("dataset", func(t *testing.T) {
		t.Parallel()
		ds := registerreport.Dataset("debts-report", "Долги", debts, schema.ViewMovements)
		require.Equal(t, "report:debts-report:read", ds.Permission)
		require.Equal(t, []schema.Source{{Key: "base", Entity: "debts", Alias: "base", View: schema.ViewMovements}}, ds.Sources)
		require.Equal(t, &schema.SortDef{Column: "period", Direction: "desc"}, ds.DefaultSort)
	})
}
