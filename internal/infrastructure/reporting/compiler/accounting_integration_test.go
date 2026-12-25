//go:build integration

package compiler_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/processing"
	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/application/tempfile"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/catalogs/currency"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accounting"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/exchange_rate"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/registerreport"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/importing"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/numerator"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/registermeta"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/tempfile_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

func TestAccountingRegisterAmounts(t *testing.T) {
	type movement struct {
		entity.MovementBase
		accounting.Unit
		CurrencyID id.ID            `db:"currency_id" json:"currencyId" register:"dimension" meta:"ref:currency"`
		Amount     types.MinorUnits `db:"amount" json:"amount" register:"resource,currency=currency_id"`
		Accounted  types.MinorUnits `db:"accounted" json:"accounted" register:"resource,currency=accounting"`
	}
	type price struct {
		information.RecordBase
		accounting.Unit
		Code string           `db:"code" json:"code" register:"dimension"`
		Cost types.MinorUnits `db:"cost" json:"cost" register:"resource,currency=accounting"`
	}
	reg := accumulation.New[movement](accumulation.Definition{Key: "valued", Label: "Оценка", Table: "reg_valued", Kind: accumulation.Balances})
	reg.Bind(register_repo.NewAccumulationStore())
	prices := information.New[price](information.Definition{Key: "rates_test", Label: "Цены", Table: "reg_rates_test", Mode: information.Independent, Periodicity: information.NonPeriodic})
	prices.Bind(register_repo.NewInformationStore())
	db := testsupport.NewSecurityTenants(t)[0]
	ctx := db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: []string{
		"register:valued:read", "currency:read", "report:values:read", "report:periods:read",
		"report:turnovers:read", "report:movements:read",
	}})
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := db.Pool.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}
	exec(migration.AccumulationDDL(reg.Schema()) + migration.InformationDDL(prices.Schema()))
	sqlDB := stdlib.OpenDBFromPool(db.Pool)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	checkBalances := func() error {
		return migration.CheckAccumulationRegisters(ctx, sqlDB, []*accumulation.Schema{reg.Schema()})
	}
	checkPrices := func() error {
		return migration.CheckInformationRegisters(ctx, sqlDB, []*information.Schema{prices.Schema()})
	}
	require.NoError(t, checkBalances())
	require.NoError(t, checkPrices())
	exec("UPDATE cat_currencies SET is_base=false WHERE is_base")
	_, err := catalog_repo.AccountingCurrency(ctx)
	require.Error(t, err)
	a, b, base := id.New(), id.New(), id.New()
	exec(`INSERT INTO cat_currencies(id,code,name,iso_code,symbol,decimal_places,is_base,version,deletion_mark,attributes)
 VALUES($1,'ZZA','A','ZZA','A',2,false,1,false,'{}'),($2,'ZZB','B','ZZB','B',0,false,1,false,'{}'),($3,'ZZC','C','ZZC','C',3,true,1,false,'{}')`, a, b, base)
	target, err := catalog_repo.AccountingCurrency(ctx)
	require.NoError(t, err)
	require.Equal(t, base, target.ID)
	require.Equal(t, 3, target.DecimalPlaces)
	unit := accounting.Unit{AccountingCurrencyID: target.ID}
	doc := id.New()
	makeRow := func(source exchange_rate.CurrencyRef, amount types.MinorUnits, rate string) movement {
		t.Helper()
		v, err := accounting.Convert(amount, source, target, &exchange_rate.Quote{Currency: source, BaseCurrency: target, Rate: decimal.RequireFromString(rate), Multiplier: 1})
		require.NoError(t, err)
		return movement{MovementBase: entity.NewMovementBase(doc, "Invoice", 1, time.Now().UTC(), entity.RecordTypeReceipt), Unit: unit, CurrencyID: source.ID, Amount: amount, Accounted: v}
	}
	set := posting.NewMovementSet()
	set.SetMovements(reg.Key(), []movement{makeRow(exchange_rate.CurrencyRef{ID: a, DecimalPlaces: 2}, 10000, "0.92"), makeRow(exchange_rate.CurrencyRef{ID: b}, 50, "1.17")})
	require.NoError(t, db.Tx.RunInTransaction(ctx, func(ctx context.Context) error { return reg.RecordFromSet(ctx, set) }))
	require.NoError(t, prices.Set(ctx, price{Unit: unit, Code: "one", Cost: 150500}))
	exec("UPDATE cat_currencies SET is_base=false WHERE is_base")
	exec("UPDATE cat_currencies SET is_base=true WHERE id=$1", a)
	now, err := catalog_repo.AccountingCurrency(ctx)
	require.NoError(t, err)
	require.Equal(t, a, now.ID)
	records, err := prices.Records(ctx, nil, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.Len(t, records, 1)
	require.Equal(t, unit, records[0].Unit)
	require.Equal(t, types.MinorUnits(150500), records[0].Cost)
	movements, err := reg.GetDocumentMovements(ctx, doc)
	require.NoError(t, err)
	require.Len(t, movements, 2)
	require.Equal(t, base.String(), movements[0].Data["accounting_currency_id"].(entity.MovementRefValue).ID)
	require.Equal(t, "accounting_currency_id", movements[0].Columns[len(movements[0].Columns)-1].CurrencyRef)
	balances, err := reg.Balances(ctx, nil)
	require.NoError(t, err)
	require.Len(t, balances, 2)
	require.Equal(t, unit, balances[0].Unit)
	meta := metadata.NewRegistry()
	c := metadata.Inspect(currency.Currency{}, "Currency", metadata.TypeCatalog)
	c.Key, c.TableName, c.ReadPermission, c.ReadModel = "currency", "cat_currencies", "currency:read", currency.Currency{}
	meta.Register(c)
	meta.Register(metadata.EntityDef{Name: "Invoice", Key: "invoice", Type: metadata.TypeDocument, TableName: "doc_invoice", ReadPermission: "invoice:read"})
	meta.Register(registermeta.Describe(reg.Schema(), []string{"Invoice"}))
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(engine.Stop)
	reports := compiler.NewCompiler(meta, []*schema.Dataset{
		registerreport.Dataset("values", "Оценка", reg, schema.ViewBalances),
		registerreport.Dataset("periods", "Обороты", reg, schema.ViewBalancesAndTurnovers),
		registerreport.Dataset("turnovers", "Чистые обороты", reg, schema.ViewTurnovers),
		registerreport.Dataset("movements", "Движения", reg, schema.ViewMovements),
	}, postgres.NewAuthorizedReadService(meta, engine))
	ctx = reports.WithReader(ctx)
	// Dimension-only query (no resources) exercises plan.split = true without currency joins.
	dimOnly, err := reports.Execute(ctx, compiler.QueryRequest{Dataset: "values", Select: []string{"currency_id"}})
	require.NoError(t, err)
	require.Len(t, dimOnly.Items, 2)
	// ViewTurnovers and ViewMovements with accounting amounts.
	turnRes, err := reports.Execute(ctx, compiler.QueryRequest{Dataset: "turnovers", Select: []string{"accounted_turnover"}})
	require.NoError(t, err)
	require.Len(t, turnRes.Items, 1)
	require.Equal(t, "150500", turnRes.Items[0]["accounted_turnover"])
	require.Equal(t, "ZZC", turnRes.Items[0]["accounting_currency_code"])
	moveRes, err := reports.Execute(ctx, compiler.QueryRequest{Dataset: "movements", Select: []string{"currency_id", "amount", "accounted"}})
	require.NoError(t, err)
	require.Len(t, moveRes.Items, 2)
	for _, mrow := range moveRes.Items {
		require.Equal(t, "ZZC", mrow["accounting_currency_code"])
	}
	query := compiler.QueryRequest{Dataset: "values", Select: []string{"accounted"}}
	result, err := reports.Execute(ctx, query)
	require.NoError(t, err)
	require.Len(t, result.Items, 1)
	row := result.Items[0]
	require.Equal(t, "150500", row["accounted"])
	require.Equal(t, base.String(), row["accounting_currency_id"])
	require.Equal(t, "ZZC", row["accounting_currency_code"])
	require.EqualValues(t, 3, row["accounting_currency_decimal_places"])
	require.NotContains(t, row, "currency_id")
	both := compiler.QueryRequest{Dataset: "values", Select: []string{"amount", "accounted"}}
	result, err = reports.Execute(ctx, both)
	require.NoError(t, err)
	require.Len(t, result.Items, 2)
	for _, item := range result.Items {
		require.Equal(t, "ZZC", item["accounting_currency_code"])
		require.Contains(t, []string{"ZZA", "ZZB"}, item["currency_code"])
	}
	result, err = reports.Execute(ctx, compiler.QueryRequest{Dataset: "periods", Select: []string{"accounted_receipt", "accounted_closing"}})
	require.NoError(t, err)
	require.Len(t, result.Items, 1)
	require.Equal(t, "150500", result.Items[0]["accounted_closing"])
	reconcile := func(cells int) {
		t.Helper()
		for _, q := range []compiler.QueryRequest{
			query, both,
			{Dataset: "values", Select: []string{"amount"}},
			{Dataset: "periods", Select: []string{"accounted_receipt", "accounted_closing"}},
			{Dataset: "periods", Select: []string{"amount_closing", "accounted_closing"}},
			{Dataset: "turnovers", Select: []string{"accounted_turnover"}},
		} {
			require.GreaterOrEqual(t, requireReconciled(t, reports, ctx, q), cells)
		}
	}
	reconcile(1)
	restricted := security.WithFieldPolicies(ctx, map[string]*security.FieldPolicy{"valued:read": {AllowedFields: []string{"*", "-accounting_currency_id"}}})
	_, err = reports.Execute(restricted, query)
	requireCode(t, err, 403)
	_, err = reports.Execute(restricted, compiler.QueryRequest{Dataset: "values", Select: []string{"amount"}})
	require.NoError(t, err)
	hidden := security.WithPolicyRules(ctx, []security.PolicyRule{readRule("currency", "doc.isoCode == 'ZZC'", "deny")})
	result, err = reports.Execute(hidden, query)
	require.NoError(t, err)
	require.Empty(t, result.Items)

	// Same transaction currency, new accounting currency. The two
	// accounting balances remain separate even if no currency was requested.
	second := posting.NewMovementSet()
	second.SetMovements(reg.Key(), []movement{{
		MovementBase: entity.NewMovementBase(id.New(), "Invoice", 1, time.Now().UTC(), entity.RecordTypeReceipt),
		Unit:         accounting.Unit{AccountingCurrencyID: now.ID}, CurrencyID: a, Amount: 123, Accounted: 123,
	}})
	require.NoError(t, reg.RecordFromSet(ctx, second))
	result, err = reports.Execute(ctx, query)
	require.NoError(t, err)
	require.Len(t, result.Items, 2)
	totals := map[string]any{}
	for _, row := range result.Items {
		totals[row["accounting_currency_code"].(string)] = row["accounted"]
	}
	require.Equal(t, map[string]any{"ZZC": "150500", "ZZA": "123"}, totals)
	reconcile(2)
	require.NoError(t, reg.ReverseMovements(ctx, doc, 2))
	result, err = reports.Execute(ctx, query)
	require.NoError(t, err)
	require.Len(t, result.Items, 1)
	require.Equal(t, "123", result.Items[0]["accounted"])
	exec("ALTER TABLE reg_valued_balances DROP CONSTRAINT reg_valued_balances_accounting_currency_id_fkey")
	require.ErrorContains(t, checkBalances(), "foreign key to cat_currencies")
	exec("ALTER TABLE reg_valued_balances ADD CONSTRAINT reg_valued_balances_accounting_currency_id_fkey FOREIGN KEY (accounting_currency_id) REFERENCES cat_currencies(id)")
	require.NoError(t, checkBalances())
	exec("ALTER TABLE reg_valued_movements DROP CONSTRAINT reg_valued_movements_accounting_currency_id_fkey")
	require.ErrorContains(t, checkBalances(), "foreign key to cat_currencies")
	exec("ALTER TABLE reg_rates_test DROP CONSTRAINT reg_rates_test_accounting_currency_id_fkey")
	require.ErrorContains(t, checkPrices(), "foreign key to cat_currencies")
}

type accountingPostingDoc struct {
	entity.Document
	accReg   *accumulation.Register[accountingNonNegMove]
	infoReg  *information.Register[accountingRecorderPrice]
	unit     accounting.Unit
	currency id.ID
	amount   types.MinorUnits
	cost     types.MinorUnits
	expense  bool
}

func (*accountingPostingDoc) GetDocumentType() string { return "AccountingDoc" }

type accountingNonNegMove struct {
	entity.MovementBase
	accounting.Unit
	CurrencyID id.ID            `db:"currency_id" json:"currencyId" register:"dimension" meta:"label:Валюта,ref:currency"`
	Amount     types.MinorUnits `db:"amount" json:"amount" register:"resource,currency=currency_id" meta:"label:Сумма"`
	Accounted  types.MinorUnits `db:"accounted" json:"accounted" register:"resource,currency=accounting" meta:"label:Сумма учёта"`
}

type accountingRecorderPrice struct {
	information.RecordBase
	accounting.Unit
	Code string           `db:"code" json:"code" register:"dimension" meta:"label:Код"`
	Cost types.MinorUnits `db:"cost" json:"cost" register:"resource,currency=accounting" meta:"label:Себестоимость"`
}

func (d *accountingPostingDoc) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	if d.accReg != nil {
		row := accountingNonNegMove{Unit: d.unit, CurrencyID: d.currency, Amount: d.amount, Accounted: d.cost}
		if d.expense {
			d.accReg.Expense(out, row)
		} else {
			d.accReg.Receipt(out, row)
		}
	}
	if d.infoReg != nil && !d.expense {
		d.infoReg.Record(out, accountingRecorderPrice{Unit: d.unit, Code: d.Number, Cost: d.cost})
	}
	return nil
}

func TestAccountingCurrencyGuardsPostingReadAndImport(t *testing.T) {
	accReg := accumulation.New[accountingNonNegMove](accumulation.Definition{
		Key: "acc_valued_ctrl", Label: "Оценка с контролем", Table: "reg_acc_valued_ctrl",
		Kind: accumulation.Balances, NonNegative: true,
	})
	recInfo := information.New[accountingRecorderPrice](information.Definition{
		Key: "acc_rec_prices", Label: "Учётные цены", Table: "reg_acc_rec_prices",
		Mode: information.Recorder, Periodicity: information.NonPeriodic,
	})
	impInfo := information.New[accountingRecorderPrice](information.Definition{
		Key: "acc_imp_prices", Label: "Импорт цен", Table: "reg_acc_imp_prices",
		Mode: information.Independent, Periodicity: information.NonPeriodic, Import: true,
	})
	accReg.Bind(register_repo.NewAccumulationStore())
	recInfo.Bind(register_repo.NewInformationStore())
	impInfo.Bind(register_repo.NewInformationStore())

	db := testsupport.NewSecurityTenants(t)[0]
	userID := id.New()
	baseCtx := db.Context(appctx.UserContext{
		UserID:  userID.String(),
		IsAdmin: true,
		Permissions: []string{
			"catalog:currency:read", "currency:read",
			"register:acc_valued_ctrl:read", "register:acc_rec_prices:read", "register:acc_imp_prices:read",
			"document:accounting_doc:read",
		},
	})
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := db.Pool.Exec(baseCtx, sql, args...)
		require.NoError(t, err)
	}
	exec(migration.AccumulationDDL(accReg.Schema()) + migration.InformationDDL(recInfo.Schema()) + migration.InformationDDL(impInfo.Schema()))
	exec(`INSERT INTO auth_users(id,email,password_hash,is_admin,first_name,last_name)
		VALUES ($1,'acc-test@example.test','fixture',true,'Учёт','Тест')`, userID)

	// 1. The database refuses a currency without an ISO code; AccountingCurrency
	// refuses a group.
	exec("UPDATE cat_currencies SET is_base=false WHERE is_base")
	const insertBase = `INSERT INTO cat_currencies(id,code,name,iso_code,symbol,decimal_places,is_base,is_folder,version,deletion_mark,attributes)
		VALUES($1,'BAD1','Негодная база',$2,'-',2,true,true,1,false,'{}')`
	group := id.New()
	_, err := db.Pool.Exec(baseCtx, insertBase, group, "")
	require.ErrorContains(t, err, "chk_iso_code")
	exec(insertBase, group, "BAD")
	_, err = catalog_repo.AccountingCurrency(baseCtx)
	require.ErrorContains(t, err, "Проверьте базовую валюту")
	exec("DELETE FROM cat_currencies WHERE id=$1", group)

	// Insert clean transaction & accounting currencies.
	txCur, accCur := id.New(), id.New()
	exec(`INSERT INTO cat_currencies(id,code,name,iso_code,symbol,decimal_places,is_base,is_folder,version,deletion_mark,attributes)
		VALUES($1,'ZZX','Валюта X','ZZX','X',2,false,false,1,false,'{}'),
		      ($2,'ZZY','Валюта Y','ZZY','Y',3,true,false,1,false,'{}')`, txCur, accCur)

	// 2. #11 Currency DecimalPlaces immutability via currency.Service.Update against PostgreSQL.
	currSvc := currency.NewService(catalog_repo.NewCurrencyRepo(), numerator.New())
	loaded, err := currSvc.GetByID(baseCtx, accCur)
	require.NoError(t, err)
	require.Equal(t, 3, loaded.DecimalPlaces)
	loaded.DecimalPlaces = 2
	err = currSvc.Update(baseCtx, loaded)
	appErr, ok := apperror.AsAppError(err)
	require.True(t, ok, "expected validation AppError, got %v", err)
	require.Equal(t, 400, appErr.HTTPStatus)
	require.Equal(t, "decimalPlaces", appErr.Details["field"])
	reloaded, err := currSvc.GetByID(baseCtx, accCur)
	require.NoError(t, err)
	require.Equal(t, 3, reloaded.DecimalPlaces)

	// 3. posting.Engine.Post with NonNegative: true + accounting.Unit + shortageError + Recorder info register.
	meta := metadata.NewRegistry()
	c := metadata.Inspect(currency.Currency{}, "Currency", metadata.TypeCatalog)
	c.Key, c.TableName, c.ReadPermission, c.ReadModel = "currency", "cat_currencies", "currency:read", currency.Currency{}
	meta.Register(c)
	meta.Register(registermeta.Describe(accReg.Schema(), nil))
	meta.Register(metadata.EntityDef{
		Name: "AccountingDoc", Key: "accounting_doc", Type: metadata.TypeDocument,
		TableName: "doc_accounting_stub", ReadPermission: "document:accounting_doc:read", ReadModel: accountingPostingDoc{},
	})
	accReg.BindNames(postgres.NewRefResolverRepo(meta))

	engine := posting.NewEngine(postgres.NewDocLocker())
	accumulation.Install(engine, accReg)
	information.Install(engine, recInfo)

	unit := accounting.Unit{AccountingCurrencyID: accCur}
	receipt := &accountingPostingDoc{
		Document: entity.NewDocument(),
		accReg:   accReg,
		infoReg:  recInfo,
		unit:     unit,
		currency: txCur,
		amount:   10000,
		cost:     150500,
	}
	receipt.Number = "ACC-1"
	receipt.Date = time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)
	require.NoError(t, engine.Post(baseCtx, receipt,
		func(context.Context) (posting.Postable, error) { return receipt, nil },
		func(context.Context) error { return nil },
	))
	recRows, err := recInfo.RecordsOf(baseCtx, receipt.ID)
	require.NoError(t, err)
	require.Len(t, recRows, 1)
	require.Equal(t, unit, recRows[0].Unit)
	require.Equal(t, types.MinorUnits(150500), recRows[0].Cost)

	policies, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(policies.Stop)
	reads := postgres.NewAuthorizedReadService(meta, policies)

	// Excess expense triggers NonNegative shortageError formatted in accounting
	// currency: its name and units are read under the user's rights.
	excess := &accountingPostingDoc{
		Document: entity.NewDocument(),
		accReg:   accReg,
		unit:     unit,
		currency: txCur,
		amount:   5000,
		cost:     200500,
		expense:  true,
	}
	excess.Number = "ACC-2"
	excess.Date = receipt.Date.Add(time.Hour)
	postErr := engine.Post(readaccess.WithService(baseCtx, reads), excess,
		func(context.Context) (posting.Postable, error) { return excess, nil },
		func(context.Context) error { return nil },
	)
	shortErr, ok := apperror.AsAppError(postErr)
	require.True(t, ok, "expected INSUFFICIENT_BALANCE, got %v", postErr)
	require.Equal(t, "INSUFFICIENT_BALANCE", shortErr.Code)
	require.Contains(t, shortErr.Message, "150.500 ZZY")
	require.Contains(t, shortErr.Message, "200.500 ZZY")

	// 4. readaccess.ReadMovements names 2 currencies under FLS and CEL.
	resolver := postgres.NewRefResolverRepo(meta)

	readUser := appctx.UserContext{
		UserID:      userID.String(),
		Permissions: []string{"currency:read", "register:acc_valued_ctrl:read", "register:acc_rec_prices:read", "document:accounting_doc:read"},
	}
	readCtx := readaccess.WithService(db.Context(readUser), reads)
	movs, err := reads.ReadMovements(readCtx, "accounting_doc", receipt.ID, postgres.ReadSnapshot, func(context.Context, id.ID) error { return nil },
		[]entity.MovementProvider{accReg, recInfo}, resolver)
	require.NoError(t, err)
	require.Len(t, movs, 2)
	accMov := movs[0]
	require.Equal(t, "Валюта X (ZZX)", accMov.Data["currency_id"].(entity.MovementRefValue).Name)
	require.Equal(t, "Валюта Y (ZZY)", accMov.Data["accounting_currency_id"].(entity.MovementRefValue).Name)
	require.Contains(t, accMov.Data, "accounted")

	flsCtx := security.WithFieldPolicies(readCtx, map[string]*security.FieldPolicy{
		"acc_valued_ctrl:read": {AllowedFields: []string{"*", "-accounting_currency_id"}},
	})
	flsMovs, err := reads.ReadMovements(flsCtx, "accounting_doc", receipt.ID, postgres.ReadSnapshot, func(context.Context, id.ID) error { return nil },
		[]entity.MovementProvider{accReg}, resolver)
	require.NoError(t, err)
	require.Len(t, flsMovs, 1)
	require.NotContains(t, flsMovs[0].Data, "accounting_currency_id")
	require.NotContains(t, flsMovs[0].Data, "accounted")

	celCtx := security.WithPolicyRules(readCtx, []security.PolicyRule{readRule("currency", "doc.isoCode == 'ZZY'", "deny")})
	celMovs, err := reads.ReadMovements(celCtx, "accounting_doc", receipt.ID, postgres.ReadSnapshot, func(context.Context, id.ID) error { return nil },
		[]entity.MovementProvider{accReg}, resolver)
	require.NoError(t, err)
	require.Len(t, celMovs, 1)
	require.Equal(t, "Валюта X (ZZX)", celMovs[0].Data["currency_id"].(entity.MovementRefValue).Name)
	require.NotContains(t, celMovs[0].Data, "accounting_currency_id")
	require.NotContains(t, celMovs[0].Data, "accounted", "an amount is not shown without its currency")

	// Unpost clears both accumulation and recorder information rows.
	require.NoError(t, engine.Unpost(baseCtx, receipt, func(context.Context) error { return nil }))
	recRows, err = recInfo.RecordsOf(baseCtx, receipt.ID)
	require.NoError(t, err)
	require.Empty(t, recRows)

	// 5. A file loaded into an independent information register with accounting.Unit.
	files := tempfile.New(tempfile_repo.Store{})
	csvData := []byte("Код;Валюта учёта;Себестоимость\nIMP-1;ZZY;150500\n")
	sum := sha256.Sum256(csvData)
	sha := hex.EncodeToString(sum[:])
	upload, err := files.Create(baseCtx, "prices.csv", int64(len(csvData)), sha)
	require.NoError(t, err)
	require.NoError(t, files.Put(baseCtx, upload.FileID, 0, csvData, sha))
	loader := registerimport.Loader{
		Registers: []information.Declared{impInfo}, Catalog: postgres.ImportCatalogLookup(meta),
		Location: postgres.TenantLocation, Open: importing.OpenTemporary,
		Stage: func(ctx context.Context, plan registerimport.Plan) (registerimport.Stage, error) {
			return register_repo.NewImportStage(ctx, plan, reads)
		},
		Rebind: func(ctx context.Context) (context.Context, error) { return ctx, nil },
	}
	definition := loader.Definition()
	load := definition.Commands[slices.IndexFunc(definition.Commands, func(c processing.Command[registerimport.Params]) bool { return c.Key == "load" })]
	require.NoError(t, tenant.ContextTxManager{}.RunInTransaction(baseCtx, func(ctx context.Context) error {
		result, err := load.Background(ctx, operation.Run[registerimport.Params]{
			Options: registerimport.Params{Register: "acc_imp_prices", File: upload.FileID, Mode: registerimport.Upsert, Columns: []registerimport.FileColumn{
				{Header: "Код", Column: "code"}, {Header: "Валюта учёта", Column: "accounting_currency_id"}, {Header: "Себестоимость", Column: "cost"},
			}},
			File:    bytes.NewReader(csvData),
			Advance: func(func(*operation.Progress)) {},
		})
		require.Contains(t, result.Message, "записано 1, удалено 0")
		return err
	}))

	imported, err := impInfo.Records(baseCtx, nil, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.Len(t, imported, 1)
	require.Equal(t, "IMP-1", imported[0].Code)
	require.Equal(t, unit, imported[0].Unit)
	require.Equal(t, types.MinorUnits(150500), imported[0].Cost)
}
