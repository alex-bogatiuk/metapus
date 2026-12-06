package automationreport

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/automation"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	corectx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/automations"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/variants"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type rejectedReportPrincipal struct{ got id.ID }

func (p *rejectedReportPrincipal) ContextFor(_ context.Context, uid id.ID) (context.Context, error) {
	p.got = uid
	return nil, errors.New("permission lookup failed")
}

func TestReportGeneratorRequiresConfiguredExecutorBeforeQuery(t *testing.T) {
	principal := &rejectedReportPrincipal{}
	g := NewReportGenerator(nil, nil, nil, nil, principal)
	uid := id.New()
	_, err := g.GenerateAndStore(context.Background(), &automations.Rule{ReportConfig: &automations.ReportActionConfig{ExecutorUserID: uid}}, time.Now())
	require.ErrorContains(t, err, "permission lookup failed")
	require.Equal(t, uid, principal.got)
}

func TestScheduledReportPeriodUsesDeclaredParametersAndFullCalendarDays(t *testing.T) {
	c := compiler.NewCompiler(metadata.NewRegistry(), []*schema.Dataset{
		{Key: "range", Filters: []schema.FilterDef{{Key: "from_date"}, {Key: "to_date"}}},
		{Key: "balance", Filters: []schema.FilterDef{{Key: "as_of_date"}}},
	}, nil)
	g := NewReportGenerator(c, nil, nil, nil, nil)
	loc, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	day := time.Date(2026, 3, 29, 0, 0, 0, 0, loc) // DST day is 23 hours.
	period := automation.ResolvedPeriod{From: day, To: day}
	req, _, err := g.buildQueryRequest(context.Background(), &automations.ReportActionConfig{DatasetKey: "range", PeriodType: automations.PeriodToday}, period)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"from_date": "2026-03-29T00:00:00+01:00", "to_date": "2026-03-30T00:00:00+02:00"}, req.Filters)
	req, _, err = g.buildQueryRequest(context.Background(), &automations.ReportActionConfig{DatasetKey: "balance", PeriodType: automations.PeriodToday}, period)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"as_of_date": "2026-03-29T23:59:59.999999999+02:00"}, req.Filters)
}

type variantStore map[uuid.UUID]*variants.ReportVariant

func (s variantStore) GetByID(_ context.Context, variantID uuid.UUID) (*variants.ReportVariant, error) {
	if v, ok := s[variantID]; ok {
		return v, nil
	}
	return nil, apperror.NewNotFound("sys_report_variants", variantID)
}

func TestScheduledReportAppliesSavedVariant(t *testing.T) {
	c := compiler.NewCompiler(metadata.NewRegistry(), []*schema.Dataset{
		{Key: "range", Filters: []schema.FilterDef{{Key: "from_date"}, {Key: "to_date"}}},
	}, nil)
	executor, stranger := uuid.New(), uuid.New()
	sort := "amount"
	advanced := []filter.Item{{Field: "status", Operator: filter.Equal, Value: "open"}}
	shared := &variants.ReportVariant{
		ID: uuid.New(), DatasetKey: "range", Name: "По складам", Visibility: variants.VisibilityShared, AuthorID: &stranger,
		Config: variants.VariantConfig{
			SelectedFields: []string{"warehouse_id", "amount"}, VisibleColumns: []string{"amount"}, GroupBy: []string{"warehouse_id"},
			SortColumn: &sort, SortDirection: "desc",
			Filters:         map[string]any{"warehouse_id": []any{"w1"}, "from_date": "2020-01-01", _variantUIStateKey: map[string]any{"status": "open"}},
			AdvancedFilters: advanced,
		},
	}
	own := &variants.ReportVariant{ID: uuid.New(), DatasetKey: "range", Name: "Мой", Visibility: variants.VisibilityPersonal, AuthorID: &executor}
	foreign := &variants.ReportVariant{ID: uuid.New(), DatasetKey: "range", Name: "Чужой", Visibility: variants.VisibilityPersonal, AuthorID: &stranger}
	otherDataset := &variants.ReportVariant{ID: uuid.New(), DatasetKey: "balance", Name: "Другой", Visibility: variants.VisibilityShared}
	g := NewReportGenerator(c, variantStore{shared.ID: shared, own.ID: own, foreign.ID: foreign, otherDataset.ID: otherDataset}, nil, nil, nil)

	ctx := corectx.WithUser(context.Background(), &corectx.UserContext{UserID: executor.String()})
	day := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	period := automation.ResolvedPeriod{From: day, To: day}
	config := func(variantID uuid.UUID) *automations.ReportActionConfig {
		return &automations.ReportActionConfig{DatasetKey: "range", PeriodType: automations.PeriodToday, VariantID: &variantID, ExtraFilters: map[string]any{"currency_id": []any{"c1"}}}
	}

	req, name, err := g.buildQueryRequest(ctx, config(shared.ID), period)
	require.NoError(t, err)
	require.Equal(t, "По складам", name)
	require.Equal(t, []string{"warehouse_id", "amount"}, req.Select)
	require.Equal(t, []string{"warehouse_id"}, req.GroupBy)
	require.Equal(t, []string{"amount"}, req.ExportColumns)
	require.Equal(t, []string{"warehouse_id"}, req.ExportGroupBy)
	require.Equal(t, "amount", req.OrderBy)
	require.Equal(t, "desc", req.OrderDir)
	require.Equal(t, advanced, req.AdvancedFilters)
	require.Equal(t, map[string]any{
		"warehouse_id": []any{"w1"}, "currency_id": []any{"c1"},
		"from_date": "2026-03-02T00:00:00Z", "to_date": "2026-03-03T00:00:00Z",
	}, req.Filters)
	require.Contains(t, shared.Config.Filters, _variantUIStateKey, "the stored variant is not changed")

	_, name, err = g.buildQueryRequest(ctx, config(own.ID), period)
	require.NoError(t, err)
	require.Equal(t, "Мой", name)

	_, _, err = g.buildQueryRequest(ctx, config(foreign.ID), period)
	require.True(t, apperror.IsForbidden(err), "%v", err)

	_, _, err = g.buildQueryRequest(ctx, config(otherDataset.ID), period)
	require.ErrorContains(t, err, "another dataset")

	_, _, err = g.buildQueryRequest(ctx, config(uuid.New()), period)
	require.ErrorContains(t, err, "load variant")

	_, _, err = NewReportGenerator(c, nil, nil, nil, nil).buildQueryRequest(ctx, config(shared.ID), period)
	require.ErrorContains(t, err, "variant reader is unavailable")
}
