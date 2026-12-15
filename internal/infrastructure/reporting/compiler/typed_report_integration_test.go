//go:build integration

package compiler_test

import (
	"bytes"
	"encoding/csv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/reporttest"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

func TestTypedRefReport(t *testing.T) {
	for _, alias := range []string{"", "settlementDoc"} {
		t.Run("target"+alias, func(t *testing.T) {
			j := reporttest.New(t, alias)
			key := alias
			if key == "" {
				key = "target"
			}
			q := compiler.QueryRequest{Dataset: "journal", Select: []string{key, "units"}}
			comp := j.Compiler
			meta := comp.DatasetMeta("journal")
			require.Equal(t, key, meta.AvailableFields[0].Key)
			require.Len(t, meta.AvailableFields[0].AllowedRefTypes, 2)
			require.Equal(t, "typed_ref", meta.Columns[0].Type)
			result, err := comp.Execute(j.Context, q)
			require.NoError(t, err)
			require.Len(t, result.Items, 5)
			const label = "Счёт N1 от 03.01.2026"
			for _, row := range result.Items {
				require.NotContains(t, row, key+"_id")
				require.NotContains(t, row, key+"_type")
				if row[key] == nil {
					require.Equal(t, int64(8), row["units"])
					continue
				}
				pair := row[key].(entity.TypedRef)
				if pair.Type == "Invoice" {
					require.Equal(t, label, row[key+"Display"].(postgres.RefDisplay).Name)
				}
			}
			groups, err := compiler.BuildDisplayRows(result.Items, []string{key}, meta.Totals)
			require.NoError(t, err)
			sums := make([]float64, 0, 4)
			for _, row := range groups {
				if row.Kind == "group" {
					sums = append(sums, row.Totals["units"].(float64))
				}
			}
			var total float64
			require.NoError(t, j.DB.Pool.QueryRow(j.Context, "select sum(units) from report_payments").Scan(&total))
			require.Equal(t, total, groups[len(groups)-1].Totals["units"])
			require.ElementsMatch(t, []float64{17, 2, 4, 8}, sums)
			q.GroupBy = []string{key}
			grouped, err := comp.Execute(j.Context, q)
			require.NoError(t, err)
			require.Len(t, grouped.Items, 4)
			q.GroupBy = nil
			tests := []struct {
				field string
				op    filter.ComparisonType
				give  any
				want  []int64
			}{
				{key, "eq", j.Pair, []int64{1, 16}},
				{key, "in", []entity.TypedRef{j.Pair, entity.NewTypedRef("Order", j.Pair.ID)}, []int64{1, 2, 16}},
				{key + "_type", "eq", "Invoice", []int64{1, 4, 16}},
				{key, "null", nil, []int64{8}},
				{key, "not_null", nil, []int64{1, 2, 4, 16}},
			}
			for _, tt := range tests {
				req := q
				req.AdvancedFilters = []filter.Item{{Field: tt.field, Operator: tt.op, Value: tt.give}}
				var result struct {
					Items []map[string]any `json:"items"`
				}
				require.NoError(t, json.Unmarshal(j.HTTP(t, "/query", req, 200), &result))
				var units []int64
				for _, item := range result.Items {
					units = append(units, int64(item["units"].(float64)))
					require.NotContains(t, item, key+"_type")
					require.NotContains(t, item, key+"_id")
					if tt.op == "eq" && tt.field == key {
						require.Equal(t, map[string]any{"refType": "Invoice", "refId": j.Pair.ID.String()}, item[key])
						require.Equal(t, label, item[key+"Display"].(map[string]any)["name"])
					}
				}
				require.ElementsMatch(t, tt.want, units)
			}
			for _, params := range []map[string]any{{key: j.Pair}, {key: nil}, {key: []any{}}, {key + "_type": "Invoice"}} {
				req := q
				req.Filters = params
				j.HTTP(t, "/query", req, 400)
			}
			j.HTTP(t, "/grouped?sortBy="+key, q, 400)
			q.OrderBy = key
			j.HTTP(t, "/query", q, 400)
			q.OrderBy = ""
			q.ExportGroupBy = []string{key}
			q.ExportColumns = q.Select
			j.HTTP(t, "/query", q, 400)
			records, err := csv.NewReader(bytes.NewReader(j.HTTP(t, "/export?format=csv", q, 200))).ReadAll()
			require.NoError(t, err)
			require.Len(t, records, 6)
			require.Equal(t, label, records[1][0])
			require.ElementsMatch(t, []string{"1", "16"}, []string{records[1][1], records[2][1]})
			rows := reporttest.Cells(t, j.HTTP(t, "/export", q, 200))
			var totals []string
			equalGroups := 0
			for _, row := range rows {
				if len(row) == 1 && row[0] == label {
					equalGroups++
				}
				if len(row) > 1 && row[0] == "Итого по группе" {
					totals = append(totals, row[1])
				}
			}
			require.Equal(t, 2, equalGroups)
			require.ElementsMatch(t, []string{"17", "2", "4", "8"}, totals)
		})
	}
}

func TestTypedRefReportAccess(t *testing.T) {
	j := reporttest.New(t, "settlementDoc")
	q := compiler.QueryRequest{Dataset: "journal"}
	user := j.User
	user.Permissions = user.Permissions[:3]
	ctx := j.Compiler.WithReader(j.DB.Context(user))
	result, err := j.Compiler.Execute(ctx, q)
	require.NoError(t, err)
	groups, err := compiler.BuildDisplayRows(result.Items, []string{"settlementDoc"}, nil)
	require.NoError(t, err)
	labels := make([]string, 0, 4)
	for _, row := range groups {
		if row.Kind == "group" {
			labels = append(labels, row.Label)
		}
	}
	require.Len(t, labels, 4)
	require.Contains(t, labels, "Счёт N2 от 03.01.2026")
	hidden := 0
	for _, label := range labels {
		if label == "объект типа «Счёт»" {
			hidden++
		}
	}
	require.Equal(t, 2, hidden)
	denied := security.WithFieldPolicies(ctx, map[string]*security.FieldPolicy{"payment:read": {AllowedFields: []string{"*", "-target"}}})
	// The default report leaves the hidden reference out; naming it is refused.
	visible, err := j.Compiler.Execute(denied, q)
	require.NoError(t, err)
	for _, item := range visible.Items {
		require.NotContains(t, item, "settlementDoc")
	}
	named := q
	named.Select = []string{"settlementDoc", "units"}
	_, err = j.Compiler.Execute(denied, named)
	require.Equal(t, 403, apperror.GetHTTPStatus(err))
	q.Select = []string{"units"}
	q.AdvancedFilters = []filter.Item{{Field: "settlementDoc_type", Operator: "eq", Value: "Order"}}
	_, err = j.Compiler.Execute(denied, q)
	require.Equal(t, 403, apperror.GetHTTPStatus(err))
	for _, key := range []string{"target", "target_type", "target_id", "settlementDoc_id", "settlementDoc_type"} {
		j.HTTP(t, "/query", compiler.QueryRequest{Select: []string{key}}, 400)
	}
}
