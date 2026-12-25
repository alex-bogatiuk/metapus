//go:build integration

package register_repo_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type debtOperation string

func init() {
	metadata.RegisterEnum[debtOperation]([]metadata.EnumValue{{Value: "sale", Label: "Продажа"}, {Value: "payment", Label: "Оплата"}})
}

// debtMovement is a settlement: an advance has neither the document it
// settles nor a due date, and the operation does not split the balance.
type debtMovement struct {
	entity.MovementBase
	CustomerID id.ID           `db:"customer_id" json:"customerId" meta:"label:Покупатель,ref:counterparty" register:"dimension"`
	Document   entity.TypedRef `db:"document" json:"document" meta:"label:Документ расчётов,refs:DebtTest" register:"dimension,optional"`
	Due        types.Date      `db:"due" json:"due" meta:"label:Срок оплаты" register:"dimension,optional"`
	Units      types.Quantity  `db:"units" json:"units" meta:"label:Долг" register:"resource"`
	Operation  debtOperation   `db:"operation" json:"operation" meta:"label:Операция" register:"attribute"`
	Source     entity.TypedRef `db:"source" json:"source" meta:"label:Основание,refs:DebtTest" register:"attribute"`
	Shipped    types.Date      `db:"shipped" json:"shipped" meta:"label:Отгружено" register:"attribute"`
}

type debtDocument struct {
	entity.Document
	register *accumulation.Register[debtMovement]
	receipts []debtMovement
	expenses []debtMovement
}

func (*debtDocument) GetDocumentType() string { return "DebtTest" }

func (d *debtDocument) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	for _, m := range d.receipts {
		d.register.Receipt(out, m)
	}
	for _, m := range d.expenses {
		d.register.Expense(out, m)
	}
	return nil
}

func TestOptionalDimensionsDatesAndAttributes(t *testing.T) {
	tenant := testsupport.NewSecurityTenants(t)[0]
	ctx := tenant.Context(appctx.UserContext{UserID: id.New().String(), IsAdmin: true})
	register := accumulation.New[debtMovement](accumulation.Definition{
		Key: "test_debts", Label: "Долги (тест)", Table: "reg_test_debts", Kind: accumulation.Balances, NonNegative: true, MonthlyTotals: true,
	})
	store := register_repo.NewAccumulationStore()
	register.Bind(store)
	register.Schema().SetRefNames(map[string]string{"DebtTest": "DebtTest"})
	_, err := tenant.Pool.Exec(ctx, migration.AccumulationDDL(register.Schema()))
	require.NoError(t, err)
	db := stdlib.OpenDBFromPool(tenant.Pool)
	t.Cleanup(func() { _ = db.Close() })
	check := func() error {
		return migration.CheckAccumulationRegisters(ctx, db, []*accumulation.Schema{register.Schema()})
	}
	require.NoError(t, check())

	engine := posting.NewEngine(nil)
	accumulation.Install(engine, register)
	document := func(at time.Time) *debtDocument {
		doc := &debtDocument{Document: entity.NewDocument(), register: register}
		doc.Date = at
		return doc
	}
	post := func(doc *debtDocument) error {
		return tenant.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
			return engine.Post(ctx, doc, func(context.Context) (posting.Postable, error) { return doc, nil }, func(context.Context) error { return nil })
		})
	}
	type key struct {
		document entity.TypedRef
		due      types.Date
	}
	byKey := func(rows []debtMovement, err error) map[key]types.Quantity {
		t.Helper()
		require.NoError(t, err)
		result := map[key]types.Quantity{}
		for _, r := range rows {
			require.Empty(t, r.Operation, "a balance has no attribute")
			result[key{r.Document, r.Due}] = r.Units
		}
		return result
	}

	customer := id.New()
	january, february := time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC), time.Date(2026, 2, 10, 9, 0, 0, 0, time.UTC)
	due := types.NewDate(2026, 3, 10)
	sale := document(january)
	self := entity.NewTypedRef("DebtTest", sale.ID)
	sale.receipts = []debtMovement{
		{CustomerID: customer, Document: self, Due: due, Units: 70, Operation: "sale", Source: self, Shipped: types.NewDate(2026, 1, 9)},
		{CustomerID: customer, Units: 30, Operation: "sale"},
		{CustomerID: customer, Units: 5},
	}
	require.NoError(t, post(sale))
	want := map[key]types.Quantity{{self, due}: 70, {}: 35}
	require.Equal(t, want, byKey(register.Balances(ctx, nil)), "movements that differ in attributes alone keep one balance")

	t.Run("filters", func(t *testing.T) {
		for _, tt := range []struct {
			name   string
			filter accumulation.Filter
			want   map[key]types.Quantity
		}{
			{"day", accumulation.Filter{"due": due}, map[key]types.Quantity{{self, due}: 70}},
			{"no day", accumulation.Filter{"due": types.Date{}}, map[key]types.Quantity{{}: 35}},
			{"days", accumulation.Filter{"due": []types.Date{{}, due}}, want},
			{"no document", accumulation.Filter{"document": entity.TypedRef{}}, map[key]types.Quantity{{}: 35}},
			{"documents", accumulation.Filter{"document": []entity.TypedRef{{}, self}}, want},
		} {
			require.Equal(t, tt.want, byKey(register.Balances(ctx, tt.filter)), tt.name)
			require.Equal(t, tt.want, byKey(register.BalancesAt(ctx, february, tt.filter)), tt.name)
		}
		_, err := register.Balances(ctx, accumulation.Filter{"operation": "sale"})
		require.ErrorContains(t, err, "has no dimension operation")
	})

	t.Run("control", func(t *testing.T) {
		payment := document(february)
		payment.expenses = []debtMovement{{CustomerID: customer, Units: 36, Operation: "payment"}}
		err := post(payment)
		found := shortages(t, err)
		require.Len(t, found, 1)
		require.Equal(t, []accumulation.DimensionValue{
			{Label: "Покупатель", Value: customer.String()}, {Label: "Документ расчётов", Value: "—"}, {Label: "Срок оплаты", Value: "—"},
		}, found[0].Dimensions)

		payment = document(february)
		payment.expenses = []debtMovement{{CustomerID: customer, Units: 35, Operation: "payment"}}
		require.NoError(t, post(payment))
		require.Equal(t, map[key]types.Quantity{{self, due}: 70}, byKey(register.Balances(ctx, nil)))
	})

	t.Run("monthly totals", func(t *testing.T) {
		for {
			worked, err := store.AdvanceMonthlyTotals(ctx, register.Schema(), time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC))
			require.NoError(t, err)
			if !worked {
				break
			}
		}
		require.Equal(t, want, byKey(register.BalancesAt(ctx, february, nil)))
		require.Equal(t, map[key]types.Quantity{{self, due}: 70}, byKey(register.BalancesAt(ctx, time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC), nil)))
	})

	t.Run("rebuild", func(t *testing.T) {
		_, err := tenant.Pool.Exec(ctx, "UPDATE reg_test_debts_balances SET units = 1")
		require.NoError(t, err)
		require.NoError(t, tenant.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
			_, err := store.RebuildBalances(ctx, register.Schema())
			return err
		}))
		report, err := store.CheckBalances(ctx, register.Schema())
		require.NoError(t, err)
		require.Zero(t, report.Mismatches)
		require.Equal(t, map[key]types.Quantity{{self, due}: 70}, byKey(register.Balances(ctx, nil)))
	})

	t.Run("document movements", func(t *testing.T) {
		stored, err := register.Movements(ctx, sale.ID)
		require.NoError(t, err)
		require.Len(t, stored, 3)
		shown, err := register.GetDocumentMovements(ctx, sale.ID)
		require.NoError(t, err)
		require.Equal(t, []string{"customer_id", "document", "due", "operation", "source", "shipped", "units"}, movementKeys(shown[0].Columns))
		full, empty := 0, 0
		for i, m := range stored {
			switch m.Units {
			case 70:
				full++
				require.Equal(t, types.NewDate(2026, 1, 9), m.Shipped)
				require.Equal(t, self, m.Source)
				require.Equal(t, due, shown[i].Data["due"])
				require.Equal(t, "Продажа", shown[i].Data["operation"], "an enumeration value is shown by its label")
				require.Equal(t, self.ID.String(), shown[i].Data["source"].(entity.MovementRefValue).RefID)
			case 5:
				empty++
				require.Zero(t, m.Source)
				require.Zero(t, m.Shipped)
				for _, column := range []string{"document", "due", "operation", "source", "shipped"} {
					require.NotContains(t, shown[i].Data, column)
				}
			}
		}
		require.Equal(t, [2]int{1, 1}, [2]int{full, empty})
	})

	t.Run("a dimension that is not optional", func(t *testing.T) {
		doc := document(february)
		doc.receipts = []debtMovement{{Units: 1}}
		require.ErrorContains(t, post(doc), "не заполнено измерение «Покупатель»")
	})

	t.Run("drift", func(t *testing.T) {
		_, err := tenant.Pool.Exec(ctx, "ALTER TABLE reg_test_debts_movements DROP COLUMN operation, ALTER COLUMN shipped TYPE text")
		require.NoError(t, err)
		err = check()
		require.ErrorContains(t, err, "reg_test_debts_movements has no column operation")
		require.ErrorContains(t, err, "reg_test_debts_movements.shipped is text, not date")
	})
}

func movementKeys(columns []entity.MovementColumnDef) []string {
	keys := make([]string, len(columns))
	for i, c := range columns {
		keys[i] = c.Key
	}
	return keys
}

// lotRecord keeps when a lot expires; a lot without a supplier is allowed.
type lotRecord struct {
	information.RecordBase
	Lot      string          `db:"lot" json:"lot" meta:"label:Партия" register:"dimension"`
	Supplier id.ID           `db:"supplier_id" json:"supplierId" meta:"label:Поставщик,ref:counterparty" register:"dimension,optional"`
	Received types.Date      `db:"received" json:"received" meta:"label:Принята" register:"dimension,optional"`
	Expires  types.Date      `db:"expires" json:"expires" meta:"label:Годна до" register:"resource,index"`
	Basis    entity.TypedRef `db:"basis" json:"basis" meta:"label:Основание,refs:DebtTest" register:"resource,optional"`
}

func TestInformationRegisterDatesAndOptionalFields(t *testing.T) {
	tenant := testsupport.NewSecurityTenants(t)[0]
	ctx := tenant.Context(appctx.UserContext{UserID: id.New().String(), IsAdmin: true})
	register := information.New[lotRecord](information.Definition{
		Key: "test_lots", Label: "Партии (тест)", Table: "reg_test_lots", Periodicity: information.NonPeriodic, Mode: information.Independent,
	})
	register.Bind(register_repo.NewInformationStore())
	_, err := tenant.Pool.Exec(ctx, migration.InformationDDL(register.Schema()))
	require.NoError(t, err)
	db := stdlib.OpenDBFromPool(tenant.Pool)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, migration.CheckInformationRegisters(ctx, db, []*information.Schema{register.Schema()}))

	expires := types.NewDate(2026, 12, 31)
	plain := lotRecord{Lot: "L1", Expires: expires}
	dated := lotRecord{Lot: "L1", Supplier: id.New(), Received: types.NewDate(2026, 6, 1)}
	require.NoError(t, register.Set(ctx, plain))
	require.NoError(t, register.Set(ctx, dated))
	require.ErrorContains(t, register.Set(ctx, lotRecord{Expires: expires}), "не заполнено измерение «Партия»")

	for _, tt := range []struct {
		filter information.Filter
		want   []lotRecord
	}{
		{nil, []lotRecord{plain, dated}},
		{information.Filter{"expires": expires}, []lotRecord{plain}},
		{information.Filter{"expires": types.Date{}}, []lotRecord{dated}},
		{information.Filter{"received": types.Date{}}, []lotRecord{plain}},
	} {
		got, err := register.Records(ctx, tt.filter, time.Time{}, time.Time{})
		require.NoError(t, err)
		require.ElementsMatch(t, tt.want, got)
	}
	require.NoError(t, register.Delete(ctx, lotRecord{Lot: "L1"}))
	got, err := register.Records(ctx, nil, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.Equal(t, []lotRecord{dated}, got)
}
