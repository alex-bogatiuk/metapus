package compiler_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/readpolicy"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

func TestReportProjectionRequiresSelectableFields(t *testing.T) {
	registry, dataset := securityFixture()
	filterOnly := schema.Field{Name: "filter_parameter", Type: schema.TypeString, FilterOnly: true}
	selectable := dataset.Fields[0]
	filterReference := *dataset.FindField("currency_id")
	filterReference.FilterOnly, filterReference.Type, filterReference.RefEntity = true, schema.TypeRef, "currency"
	ctx := fixturePrincipal(dataset.Key)

	tests := []struct {
		name       string
		giveFields []schema.Field
		giveSelect []string
		wantError  string
	}{
		{
			name: "filter-only dataset with an empty selection", giveFields: []schema.Field{filterOnly},
			wantError: "report has no selectable fields",
		},
		{
			name: "explicit selection of a filter parameter", giveFields: []schema.Field{filterOnly, selectable},
			giveSelect: []string{filterOnly.Name}, wantError: "invalid report field",
		},
		{
			name: "explicit selection through a filter-only reference", giveFields: []schema.Field{filterReference, selectable},
			giveSelect: []string{"currency_id.code"}, wantError: "invalid report field",
		},
		{
			name: "default selection excludes the filter parameter", giveFields: []schema.Field{filterOnly, selectable},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ds := dataset
			ds.Fields = tt.giveFields
			c := compiler.NewCompiler(registry, []*schema.Dataset{&ds}, postgres.NewAuthorizedReadService(registry, nil),
				map[string]readpolicy.DatasetExecutor{ds.ExecutorKey: securityUnionExecutor{}})
			req := compiler.QueryRequest{Dataset: ds.Key, Select: tt.giveSelect}
			if tt.wantError != "" {
				_, err := c.Execute(ctx, req)
				var appErr *apperror.AppError
				require.ErrorAs(t, err, &appErr)
				require.Equal(t, apperror.CodeValidation, appErr.Code)
				require.Equal(t, tt.wantError, appErr.Message)
				require.Equal(t, http.StatusBadRequest, apperror.GetHTTPStatus(err))
				return
			}

			query, err := c.BuildQuery(ctx, req)
			require.NoError(t, err)
			sql, _, err := query.ToSql()
			require.NoError(t, err)
			require.Contains(t, sql, `SELECT base.number AS "number" FROM base`)
			require.NotContains(t, sql, filterOnly.Name)
		})
	}
}
