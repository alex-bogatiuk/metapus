//go:build integration

package reporttest

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/registerreport"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/registermeta"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type debtMovement struct {
	entity.MovementBase
	OrganizationID id.ID            `db:"organization_id" json:"organizationId" meta:"label:Организация,ref:organization" register:"dimension"`
	Lot            string           `db:"lot" json:"lot" meta:"label:Партия" register:"dimension"`
	Basis          entity.TypedRef  `db:"basis" json:"basis" meta:"label:Основание,refs:invoice" register:"dimension"`
	CurrencyID     id.ID            `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" register:"dimension"`
	Quantity       types.Quantity   `db:"quantity" json:"quantity" meta:"label:Количество" register:"resource"`
	Amount         types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма" register:"resource,currency=currency_id"`
}

type soldMovement struct {
	entity.MovementBase
	Lot      string         `db:"lot" json:"lot" meta:"label:Партия" register:"dimension"`
	Quantity types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество" register:"resource"`
}

type reportOrganization struct {
	ID   id.ID  `db:"id"`
	Name string `db:"name"`
}

type reportCurrency struct {
	ID            id.ID  `db:"id" json:"id" meta:"type:id"`
	ISOCode       string `db:"iso_code" json:"isoCode"`
	DecimalPlaces int    `db:"decimal_places" json:"decimalPlaces"`
	Name          string `db:"name" json:"name"`
}

type reportInvoice struct {
	ID     id.ID     `db:"id" json:"id" meta:"type:id"`
	Number string    `db:"number" json:"number"`
	Date   time.Time `db:"date" json:"date"`
}

func (r *reportInvoice) GetID() id.ID { return r.ID }

var (
	soldRegister = accumulation.New[soldMovement](accumulation.Definition{Key: "sold", Label: "Продано", Table: "reg_report_sold", Kind: accumulation.Turnovers})
)

// Registers is a tenant with two registers, their movements around
// February 2026 in Moscow time, and a compiler with their datasets.
type Registers struct {
	Compiler   *compiler.Compiler
	DB         *testsupport.SecurityTenant
	OrgA, OrgB id.ID
	Invoice    id.ID
	USD        id.ID
	Debts      *accumulation.Schema
}

// Moscow is the tenant zone of Registers: a date parameter is a Moscow day.
var Moscow = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Moscow")
	if err != nil {
		panic(err)
	}
	return loc
}()

// NewRegisters builds the tenant, the registers' tables and movements, and
// a compiler with datasets debts-<view> of every view, sold-turnovers and
// sold-movements.
func NewRegisters(t *testing.T) Registers {
	t.Helper()
	return newRegisters(t, false)
}

// NewMonthlyRegisters enables checkpoints on the balance register.
func NewMonthlyRegisters(t *testing.T) Registers {
	t.Helper()
	return newRegisters(t, true)
}

func newRegisters(t *testing.T, monthly bool) Registers {
	t.Helper()
	debtsRegister := accumulation.New[debtMovement](accumulation.Definition{Key: "debts", Label: "Долги", Table: "reg_report_debts", Kind: accumulation.Balances, MonthlyTotals: monthly,
		RLSDimensions: map[string]string{"organization": "organization_id"}})
	db := testsupport.NewSecurityTenants(t)[0]
	names := map[string]string{"invoice": "Invoice"}
	debtsRegister.Schema().BindTypedRefs(func(path string, keys []string) []string { return metadata.ResolveRefNames(path, keys, names) }, map[string]string{"Invoice": "Счёт"})
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := db.Pool.Exec(ctx, sql, args...)
		require.NoError(t, err, sql)
	}
	exec(migration.AccumulationDDL(debtsRegister.Schema()))
	exec(migration.AccumulationDDL(soldRegister.Schema()))
	exec(`CREATE TABLE report_currency(id uuid PRIMARY KEY, iso_code text, decimal_places int, name text NOT NULL DEFAULT 'Валюта');
CREATE TABLE report_invoice(id uuid PRIMARY KEY, number text, date timestamptz);
CREATE TABLE report_organization(id uuid PRIMARY KEY, name text)`)
	r := Registers{DB: db, OrgA: id.New(), OrgB: id.New(), Invoice: id.New(), USD: id.New(), Debts: debtsRegister.Schema()}
	exec(`INSERT INTO report_currency VALUES($1,'USD',2)`, r.USD)
	exec(`INSERT INTO report_invoice VALUES($1,'N-1','2026-01-05')`, r.Invoice)
	exec(`INSERT INTO report_organization VALUES($1,'Организация A'),($2,'Организация B')`, r.OrgA, r.OrgB)

	at := func(text string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04:05.999999", text, Moscow)
		require.NoError(t, err)
		return v
	}
	debt := func(period, kind string, org id.ID, lot string, quantity, amount int64) {
		exec(`INSERT INTO reg_report_debts_movements(line_id, recorder_id, recorder_type, recorder_version, period, record_type, created_at,
			organization_id, lot, basis_type, basis_id, currency_id, quantity, amount) VALUES($1,$2,'Invoice',1,$3,$4,now(),$5,$6,'Invoice',$2,$7,$8,$9)`,
			id.New(), r.Invoice, at(period), kind, org, lot, r.USD, quantity, amount)
	}
	// L1: 10 before February, 5 on its first minute (still January in UTC),
	// 7 of organization B, 3 out, 100 on the first minute of March.
	debt("2026-01-10 12:00:00", "receipt", r.OrgA, "L1", 100000, 1000)
	debt("2026-02-01 00:30:00", "receipt", r.OrgA, "L1", 50000, 500)
	debt("2026-02-15 12:00:00", "receipt", r.OrgB, "L1", 70000, 700)
	debt("2026-02-20 12:00:00", "expense", r.OrgA, "L1", 30000, 300)
	debt("2026-03-01 00:00:00", "receipt", r.OrgA, "L1", 1000000, 10000)
	// L2: 1.25 in January, all of it out on the last microsecond of February.
	debt("2026-01-05 12:00:00", "receipt", r.OrgA, "L2", 12500, 125)
	debt("2026-02-28 23:59:59.999999", "expense", r.OrgA, "L2", 12500, 125)
	// L3: in and out within February; L4: in and out in January.
	debt("2026-02-05 12:00:00", "receipt", r.OrgA, "L3", 100000, 1000)
	debt("2026-02-06 12:00:00", "expense", r.OrgA, "L3", 100000, 1000)
	debt("2026-01-02 12:00:00", "receipt", r.OrgA, "L4", 20000, 200)
	debt("2026-01-03 12:00:00", "expense", r.OrgA, "L4", 20000, 200)
	// L5: no quantity, an amount only.
	debt("2026-01-15 12:00:00", "receipt", r.OrgA, "L5", 0, 500)
	for _, lot := range []string{"S1", "S1", "S2"} {
		exec(`INSERT INTO reg_report_sold_movements VALUES($1,$2,'Invoice',1,$3,'receipt',now(),$4,10000)`, id.New(), r.Invoice, at("2026-02-10 12:00:00"), lot)
	}

	reg := metadata.NewRegistry()
	reg.Register(metadata.EntityDef{Name: "Currency", Key: "currency", Type: metadata.TypeCatalog, TableName: "report_currency", ReadPermission: "currency:read", ReadModel: reportCurrency{},
		Fields: []metadata.FieldDef{{Name: "isoCode", DBColumn: "iso_code", Type: metadata.TypeString}, {Name: "decimalPlaces", DBColumn: "decimal_places", Type: metadata.TypeInteger}, {Name: "name", DBColumn: "name", Type: metadata.TypeString}}})
	reg.Register(metadata.EntityDef{Name: "Organization", Key: "organization", Type: metadata.TypeCatalog, TableName: "report_organization", ReadPermission: "organization:read", ReadModel: reportOrganization{},
		Fields: []metadata.FieldDef{{Name: "name", DBColumn: "name", Type: metadata.TypeString}}})
	invoice := metadata.Inspect(reportInvoice{}, "Invoice", metadata.TypeDocument)
	invoice.Key, invoice.TableName, invoice.ReadPermission, invoice.RoutePrefix = "invoice", "report_invoice", "invoice:read", "invoices"
	invoice.Presentation.Singular = "Счёт"
	reg.Register(invoice)
	reg.Register(registermeta.Describe(debtsRegister.Schema(), []string{"Invoice"}))
	reg.Register(registermeta.Describe(soldRegister.Schema(), []string{"Invoice"}))

	var datasets []*schema.Dataset
	for _, view := range []schema.RegisterView{schema.ViewMovements, schema.ViewBalances, schema.ViewTurnovers, schema.ViewBalancesAndTurnovers} {
		datasets = append(datasets, registerreport.Dataset("debts-"+string(view), "Долги", debtsRegister, view))
	}
	datasets = append(datasets,
		registerreport.Dataset("sold-turnovers", "Продано", soldRegister, schema.ViewTurnovers),
		registerreport.Dataset("sold-movements", "Продано", soldRegister, schema.ViewMovements))
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(engine.Stop)
	r.Compiler = compiler.NewCompiler(reg, datasets, postgres.NewAuthorizedReadService(reg, engine))
	r.Compiler.SetLocation(func(context.Context) *time.Location { return Moscow })
	return r
}

// RegisterPermissions are every right the Registers reports need.
var RegisterPermissions = []string{
	"report:debts-movements:read", "report:debts-balances:read", "report:debts-turnovers:read", "report:debts-balances_and_turnovers:read",
	"report:sold-turnovers:read", "report:sold-movements:read",
	"register:debts:read", "register:sold:read", "currency:read", "invoice:read", "organization:read",
}

// RegisterUser is a reader with every right of RegisterPermissions.
func RegisterUser(uid id.ID) appctx.UserContext {
	return appctx.UserContext{UserID: uid.String(), Permissions: RegisterPermissions}
}

// Context is a reader with the permissions, RegisterPermissions by default.
func (r Registers) Context(permissions ...string) context.Context {
	if len(permissions) == 0 {
		permissions = RegisterPermissions
	}
	ctx := r.DB.Context(appctx.UserContext{UserID: id.New().String(), Permissions: permissions})
	return r.Compiler.WithReader(ctx)
}
