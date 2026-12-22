package compiler

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/registerreport"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
)

func TestRegisterPeriod(t *testing.T) {
	moscow := time.FixedZone("MSK", 3*3600)
	at := func(text string) time.Time {
		v, err := time.Parse(time.RFC3339Nano, text)
		require.NoError(t, err)
		return v
	}
	cases := []struct {
		name     string
		params   map[string]any
		from, to string
	}{
		{"days in the tenant zone", map[string]any{schema.ParamFromDate: "2026-02-01", schema.ParamToDate: "2026-02-28"}, "2026-01-31T21:00:00Z", "2026-02-28T21:00:00Z"},
		{"moments: from inclusive, to exclusive", map[string]any{schema.ParamFromDate: "2026-02-01T10:00:00Z", schema.ParamToDate: "2026-02-02T00:00:00Z"}, "2026-02-01T10:00:00Z", "2026-02-02T00:00:00Z"},
		{"as of a day", map[string]any{schema.ParamAsOfDate: "2026-02-28"}, "", "2026-02-28T21:00:00Z"},
		{"as of a moment includes it", map[string]any{schema.ParamAsOfDate: "2026-02-28T12:00:00Z"}, "", "2026-02-28T12:00:00.000001Z"},
		{"as of the last nanosecond of a day", map[string]any{schema.ParamAsOfDate: "2026-02-28T20:59:59.999999999Z"}, "", "2026-02-28T21:00:00Z"},
		{"bounds between microseconds round up", map[string]any{schema.ParamFromDate: "2026-02-01T00:00:00.0000005Z", schema.ParamToDate: "2026-02-02T00:00:00.0000005Z"}, "2026-02-01T00:00:00.000001Z", "2026-02-02T00:00:00.000001Z"},
		{"open period", map[string]any{}, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			from, to, err := registerPeriod(c.params, moscow)
			require.NoError(t, err)
			if c.from == "" {
				require.True(t, from.IsZero())
			} else {
				require.True(t, at(c.from).Equal(from), "from %v", from)
			}
			if c.to == "" {
				require.True(t, to.IsZero())
			} else {
				require.True(t, at(c.to).Equal(to), "to %v", to)
			}
		})
	}
	_, _, err := registerPeriod(map[string]any{schema.ParamFromDate: "2026-03-01", schema.ParamToDate: "2026-02-01"}, moscow)
	app, ok := apperror.AsAppError(err)
	require.True(t, ok)
	require.Equal(t, 400, app.HTTPStatus)
	require.Equal(t, schema.ParamFromDate, app.Details["field"])
	for _, ok := range []map[string]any{
		{schema.ParamFromDate: "2026-02-01", schema.ParamToDate: "2026-02-01"},
		{schema.ParamFromDate: "2026-02-15T10:00:00+03:00", schema.ParamToDate: "2026-02-15"},
		{schema.ParamFromDate: "2026-02-15T10:00:00Z", schema.ParamToDate: "2026-02-15T10:00:00Z"},
	} {
		_, _, err = registerPeriod(ok, moscow)
		require.NoError(t, err, "%v", ok)
	}
	for _, bad := range []map[string]any{
		{schema.ParamFromDate: "2026-02-16", schema.ParamToDate: "2026-02-15"},
		{schema.ParamFromDate: "2026-02-16T00:00:00+03:00", schema.ParamToDate: "2026-02-15"},
		{schema.ParamFromDate: "2026-02-15T10:00:01Z", schema.ParamToDate: "2026-02-15T10:00:00Z"},
	} {
		_, _, err = registerPeriod(bad, moscow)
		require.Error(t, err, "%v", bad)
	}
}

// TestRegisterQueryReadsWhatTheReportUses: an empty list parameter filters
// nothing, so its dimension still folds into the sums.
func TestRegisterQueryReadsWhatTheReportUses(t *testing.T) {
	reg, debts := registerFixture(t)
	ds := BindDataset(reg, registerreport.Dataset("debts", "Долги", debts, schema.ViewBalances))
	c := NewCompiler(reg, []*schema.Dataset{ds}, nil)
	q, err := c.registerQuery(context.Background(), ds, QueryRequest{
		Filters:         map[string]any{"counterparty_id": []any{}, "currency_id": []any{"x"}},
		AdvancedFilters: []filter.Item{{Field: "basis_type", Operator: filter.Equal, Value: "Invoice"}},
		OrderBy:         "amount",
	}, []string{"counterparty_id.name"}, time.UTC)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"counterparty_id", "currency_id", "basis", "amount"}, q.Columns)
	q, err = c.registerQuery(context.Background(), ds, QueryRequest{Filters: map[string]any{"counterparty_id": []any{}}}, nil, time.UTC)
	require.NoError(t, err)
	require.Empty(t, q.Columns)
}
