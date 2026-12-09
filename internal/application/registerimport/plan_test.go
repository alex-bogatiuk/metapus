package registerimport

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
)

type importReferenceRow struct {
	information.RecordBase
	Target id.ID  `db:"target_id" meta:"ref:target" register:"dimension"`
	Value  string `db:"value" register:"resource"`
}

func TestPlanRequiresCatalogReference(t *testing.T) {
	register := information.New[importReferenceRow](information.Definition{
		Key: "probe", Table: "reg_probe", Label: "Проверка", Mode: information.Independent, Periodicity: information.NonPeriodic, Import: true,
	})
	tests := []struct {
		name    string
		give    string
		catalog bool
		want    int
	}{
		{name: "catalog", give: "cat_targets", catalog: true},
		{name: "document", give: "doc_targets", want: 422},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := NewService(nil, nil, nil, func(string) (string, bool) { return tt.give, tt.catalog }, []information.Declared{register})
			job := Job{Key: register.Key(), Options: Options{
				Mode: Upsert, Mapping: map[string]string{"Цель": "target_id"},
			}}
			plan, err := service.plan(job)
			if tt.want != 0 {
				require.Equal(t, tt.want, apperror.GetHTTPStatus(err))
				return
			}
			require.NoError(t, err)
			require.Equal(t, "cat_targets", plan.Fields[0].RefTable)
		})
	}
}
