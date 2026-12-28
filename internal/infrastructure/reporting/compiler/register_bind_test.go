package compiler

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/registerreport"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/registermeta"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type bindInvoice struct {
	ID     id.ID  `db:"id"`
	Number string `db:"number"`
}

type bindCurrency struct {
	ID            id.ID  `db:"id"`
	ISOCode       string `db:"iso_code"`
	DecimalPlaces int    `db:"decimal_places"`
}

type bindMovement struct {
	entity.MovementBase
	CounterpartyID id.ID            `db:"counterparty_id" json:"counterpartyId" meta:"label:Контрагент,ref:counterparty" register:"dimension"`
	Basis          entity.TypedRef  `db:"basis" json:"basis" meta:"label:Основание,refs:invoice" register:"dimension"`
	CurrencyID     id.ID            `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" register:"dimension"`
	Amount         types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма" register:"resource,currency=currency_id"`
}

type bindLotMovement struct {
	entity.MovementBase
	Lot      string         `db:"lot" json:"lot" register:"dimension"`
	Quantity types.Quantity `db:"quantity" json:"quantity" register:"resource"`
}

func registerFixture(t *testing.T) (*metadata.Registry, *accumulation.Register[bindMovement]) {
	t.Helper()
	debts := accumulation.New[bindMovement](accumulation.Definition{Key: "debts", Label: "Долги", Table: "reg_debts", Kind: accumulation.Balances})
	names := map[string]string{"invoice": "Invoice"}
	debts.Schema().BindTypedRefs(func(path string, keys []string) []string { return metadata.ResolveRefNames(path, keys, names) }, map[string]string{"Invoice": "Счёт"})
	reg := metadata.NewRegistry()
	reg.Register(metadata.EntityDef{Name: "Invoice", Key: "invoice", TableName: "doc_invoices", Type: metadata.TypeDocument, ReadPermission: "document:invoice:read", ReadModel: bindInvoice{},
		Fields: []metadata.FieldDef{{Name: "number", DBColumn: "number", Type: metadata.TypeString}}})
	reg.Register(metadata.EntityDef{Name: "Currency", Key: "currency", TableName: "cat_currencies", Type: metadata.TypeCatalog, ReadPermission: "catalog:currency:read", ReadModel: bindCurrency{}, Fields: []metadata.FieldDef{
		{Name: "isoCode", DBColumn: "iso_code", Type: metadata.TypeString}, {Name: "decimalPlaces", DBColumn: "decimal_places", Type: metadata.TypeInteger},
	}})
	reg.Register(metadata.EntityDef{Name: "Order", Key: "order", TableName: "doc_orders", Type: metadata.TypeDocument})
	reg.Register(metadata.EntityDef{Name: "Counterparty", Key: "counterparty", TableName: "cat_counterparties", Type: metadata.TypeCatalog})
	reg.Register(registermeta.Describe(debts.Schema(), []string{"Invoice", "Order"}))
	return reg, debts
}

func TestBindDatasetRegisterSource(t *testing.T) {
	reg, debts := registerFixture(t)
	valid := func() *schema.Dataset {
		return registerreport.Dataset("debts", "Долги", debts, schema.ViewMovements)
	}
	bound := BindDataset(reg, valid())
	recorder := bound.FindField("recorder")
	require.Equal(t, []string{"Invoice", "Order"}, schema.RefTypes(recorder), "the recorder may be any document")
	require.Equal(t, []string{"Invoice"}, schema.RefTypes(bound.FindField("basis")))
	for _, view := range []schema.RegisterView{schema.ViewBalances, schema.ViewTurnovers, schema.ViewBalancesAndTurnovers} {
		require.NotPanics(t, func() { BindDataset(reg, registerreport.Dataset("debts-"+string(view), "Долги", debts, view)) })
	}

	cases := map[string]func(*schema.Dataset){
		"unknown register": func(ds *schema.Dataset) { ds.Sources[0].Entity = "missing" },
		"catalog view":     func(ds *schema.Dataset) { ds.Sources[0].Entity = "counterparty" },
		"no view":          func(ds *schema.Dataset) { ds.Sources[0].View = "" },
		"unknown view":     func(ds *schema.Dataset) { ds.Sources[0].View = "totals" },
		"alias":            func(ds *schema.Dataset) { ds.Sources[0].Alias = "r" },
		"second source": func(ds *schema.Dataset) {
			ds.Sources = append(ds.Sources, schema.Source{Key: "other", Entity: "invoice", Alias: "o"})
		},
		"relation": func(ds *schema.Dataset) {
			ds.Sources[0].Relations = []schema.SourceRelation{{Entity: "currency", Alias: "c", Column: "currency_id"}}
		},
		"executor": func(ds *schema.Dataset) { ds.ExecutorKey = "custom" },
		"foreign column": func(ds *schema.Dataset) {
			ds.Fields = append(ds.Fields, schema.Field{Name: "amount_closing", Access: ds.Fields[0].Access})
		},
		"foreign access": func(ds *schema.Dataset) {
			ds.Fields[0].Access = []schema.FieldAccess{{Entity: "invoice", Fields: []string{"date"}}}
		},
		"no access":         func(ds *schema.Dataset) { ds.Fields[0].Access = nil },
		"physical recorder": func(ds *schema.Dataset) { ds.Fields[1].Name = "recorder_id" },
		"foreign parameter": func(ds *schema.Dataset) {
			ds.Filters = append(ds.Filters, schema.FilterDef{Key: schema.ParamAsOfDate, Type: schema.FilterDate})
		},
		"parameter type": func(ds *schema.Dataset) { ds.Filters[0].Type = schema.FilterString },
		"joined register": func(ds *schema.Dataset) {
			ds.Sources = []schema.Source{{Key: "base", Entity: "invoice", Alias: "base", Relations: []schema.SourceRelation{{Entity: "debts", Alias: "d", Column: "id"}}}}
		},
		"register by table": func(ds *schema.Dataset) { ds.Sources[0].Entity, ds.Sources[0].View = "reg_debts_movements", "" },
		"register table joined": func(ds *schema.Dataset) {
			ds.Sources = []schema.Source{{Key: "base", Entity: "invoice", Alias: "base", Relations: []schema.SourceRelation{{Entity: "reg_debts_movements", Alias: "d", Column: "id"}}}}
		},
		"receipt without record type": func(ds *schema.Dataset) {
			for i := range ds.Fields {
				if ds.Fields[i].Name == "amount_receipt" {
					ds.Fields[i].Access = []schema.FieldAccess{{Entity: "debts", Fields: []string{"amount", "currency_id"}}, {Entity: "currency", Fields: []string{"iso_code", "decimal_places"}}}
				}
			}
		},
		"amount without currency": func(ds *schema.Dataset) {
			for i := range ds.Fields {
				if ds.Fields[i].Name == "amount_receipt" {
					ds.Fields[i].Access = []schema.FieldAccess{{Entity: "debts", Fields: []string{"amount", "record_type", "currency_id"}}}
				}
			}
		},
		"amount under another field": func(ds *schema.Dataset) {
			for i := range ds.Fields {
				if ds.Fields[i].Name == "amount_receipt" {
					ds.Fields[i].Access = []schema.FieldAccess{{Entity: "debts", Fields: []string{"lot"}}}
				}
			}
		},
		"amount in another currency": func(ds *schema.Dataset) {
			for i := range ds.Fields {
				if ds.Fields[i].Name == "amount_receipt" {
					money := *ds.Fields[i].Money
					money.CurrencyID = "counterparty_id"
					ds.Fields[i].Money = &money
				}
			}
		},
		"parameter without period": func(ds *schema.Dataset) {
			ds.Filters[0].Access = []schema.FieldAccess{{Entity: "debts", Fields: []string{"lot"}}}
		},
		"register reference": func(ds *schema.Dataset) {
			ds.Fields = append(ds.Fields, schema.Field{Name: "counterparty_id", Type: schema.TypeRef, RefEntity: "debts", Access: ds.Fields[0].Access})
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			ds := valid()
			mutate(ds)
			require.Panics(t, func() { BindDataset(reg, ds) })
		})
	}

	t.Run("balances of turnovers", func(t *testing.T) {
		lots := accumulation.New[bindLotMovement](accumulation.Definition{Key: "lots", Label: "Партии", Table: "reg_lots", Kind: accumulation.Turnovers})
		reg.Register(registermeta.Describe(lots.Schema(), nil))
		ds := registerreport.Dataset("lots", "Партии", lots, schema.ViewTurnovers)
		ds.Sources[0].View = schema.ViewBalances
		require.Panics(t, func() { BindDataset(reg, ds) })
	})

	t.Run("currency without units", func(t *testing.T) {
		reg, debts := registerFixture(t)
		reg.Register(metadata.EntityDef{Name: "Currency", Key: "currency", TableName: "cat_currencies", Type: metadata.TypeCatalog})
		require.Panics(t, func() { BindDataset(reg, registerreport.Dataset("debts", "Долги", debts, schema.ViewBalances)) })
	})
}

func TestDocumentBalancesRequireCompleteAccess(t *testing.T) {
	reg, _ := registerFixture(t)
	ds := &schema.Dataset{Key: "journal", ExecutorKey: "journal", Sources: []schema.Source{{Key: "invoice", Entity: "invoice", Alias: "d"}, {Key: "debts", Entity: "debts", Alias: "debts", View: schema.ViewBalances}},
		ImplicitAccess: []schema.FieldAccess{{Entity: "currency", Fields: []string{"iso_code", "decimal_places"}}, {Entity: "debts", Fields: []string{"currency_id", "counterparty_id", "basis", "amount"}}}}
	validateRegisterSources(reg, ds)
	ds.ImplicitAccess[1].Fields = ds.ImplicitAccess[1].Fields[:3]
	require.Panics(t, func() { validateRegisterSources(reg, ds) })
}

// An executor that reads the movements of a register sees who recorded them,
// when and of which kind: the dataset asks for that too.
func TestDocumentMovementsRequireTheirHeader(t *testing.T) {
	reg, _ := registerFixture(t)
	complete := []string{"period", "recorder", "record_type", "currency_id", "counterparty_id", "basis", "amount"}
	dataset := func(fields []string) *schema.Dataset {
		return &schema.Dataset{Key: "journal", ExecutorKey: "journal", Sources: []schema.Source{{Key: "invoice", Entity: "invoice", Alias: "d"}, {Key: "debts", Entity: "debts", Alias: "debts", View: schema.ViewMovements}},
			ImplicitAccess: []schema.FieldAccess{{Entity: "currency", Fields: []string{"iso_code", "decimal_places"}}, {Entity: "debts", Fields: fields}}}
	}
	validateRegisterSources(reg, dataset(complete))
	for i, field := range complete {
		require.Panics(t, func() { validateRegisterSources(reg, dataset(slices.Delete(slices.Clone(complete), i, i+1))) }, field)
	}
}
