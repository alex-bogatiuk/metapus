//go:build integration

package automationreport

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/automations"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/variants"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/reporttest"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// TestScheduledRegisterReport: a scheduled report of a register gets the
// rule's period as the view's parameters, so last month in the rule's zone
// is the same month a reader asks for by dates, and it reads the register
// under its executor's profile: organization A only.
func TestScheduledRegisterReport(t *testing.T) {
	r := reporttest.NewRegisters(t)
	uid := id.New()
	ctx := r.DB.Context(reporttest.RegisterUser(uid))
	_, err := r.DB.Pool.Exec(ctx, "insert into auth_users(id,email,password_hash) values($1,'register-report@test','test')", uid)
	require.NoError(t, err)
	directory := &executorDirectory{permissions: reporttest.RegisterPermissions,
		profile: &security_profile.SecurityProfile{Dimensions: map[string][]string{"organization": {r.OrgA.String()}}}}
	files := postgres.NewAutomationFileRepo()
	store := postgres.NewReportVariantRepo()
	gen := NewReportGenerator(r.Compiler, store, files, nil, readaccess.NewPrincipalLoader(directory, directory))
	zone := "Europe/Moscow"

	run := func(dataset string, period automations.PeriodType, trigger time.Time, keys ...string) [][]string {
		t.Helper()
		variant := &variants.ReportVariant{ID: id.New(), DatasetKey: dataset, Name: "Вариант", Visibility: variants.VisibilityPersonal, AuthorID: &uid,
			Config: variants.VariantConfig{SelectedFields: keys, VisibleColumns: keys, GroupBy: keys[:1]}}
		require.NoError(t, store.Create(ctx, variant))
		rule := &automations.Rule{ID: id.New(), ReportConfig: &automations.ReportActionConfig{ExecutorUserID: uid, VariantID: &variant.ID, DatasetKey: dataset, PeriodType: period, Timezone: &zone}}
		_, err := r.DB.Pool.Exec(ctx, "insert into sys_automation_rules(id,name,event_type) values($1,'report','created')", rule.ID)
		require.NoError(t, err)
		ref, err := gen.GenerateAndStore(ctx, rule, trigger)
		require.NoError(t, err)
		require.NotNil(t, ref)
		file, err := files.GetByID(ctx, id.MustParse(ref.FileID))
		require.NoError(t, err)
		return reporttest.Cells(t, file.FileData)
	}

	march := time.Date(2026, 3, 5, 9, 0, 0, 0, reporttest.Moscow)
	month := run("debts-balances_and_turnovers", automations.PeriodLastMonth, march, "lot", "quantity_opening", "quantity_receipt", "quantity_expense", "quantity_closing")
	require.Contains(t, month, []string{"L1", "10", "5", "3", "12"}, "February in Moscow: its first minute in, March's first minute out, organization B's 7 out")
	require.Contains(t, month, []string{"L2", "1.25", "0", "1.25", "0"}, "the last microsecond of February is in it")

	lastMoment := time.Date(2026, 2, 28, 23, 59, 59, 999999000, reporttest.Moscow)
	balances := run("debts-balances", automations.PeriodAsOfNow, lastMoment, "lot", "quantity")
	require.Contains(t, balances, []string{"L1", "12"})
	for _, row := range balances {
		require.NotEqual(t, "L2", row[0], "a movement at the trigger moment is in the balance")
	}
	earlier := run("debts-balances", automations.PeriodAsOfNow, lastMoment.Add(-time.Microsecond), "lot", "quantity")
	require.Contains(t, earlier, []string{"L2", "1.25"})
}
