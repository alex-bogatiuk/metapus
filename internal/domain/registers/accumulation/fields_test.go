package accumulation_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type fieldsOperation string

func init() {
	metadata.RegisterEnum[fieldsOperation]([]metadata.EnumValue{{Value: "payment", Label: "Оплата"}})
}

type fieldsMovement struct {
	entity.MovementBase
	CustomerID id.ID           `db:"customer_id" json:"customerId" meta:"label:Покупатель,ref:counterparty" register:"dimension"`
	Settlement entity.TypedRef `db:"settlement" json:"settlement" meta:"label:Документ расчётов,refs:order" register:"dimension,optional"`
	Due        types.Date      `db:"due" json:"due" meta:"label:Срок оплаты" register:"dimension,optional"`
	Quantity   types.Quantity  `db:"quantity" json:"quantity" register:"resource"`
	Operation  fieldsOperation `db:"operation" json:"operation" meta:"label:Операция" register:"attribute"`
	Source     entity.TypedRef `db:"source" json:"source" meta:"refs:order|invoice" register:"attribute"`
	Shipped    types.Date      `db:"shipped" json:"shipped" register:"attribute"`
}

var fieldsDefinition = accumulation.Definition{Key: "debts", Label: "Долги", Table: "reg_debts", Kind: accumulation.Balances}

func TestAttributesStayOutOfTheBalances(t *testing.T) {
	t.Parallel()
	schema, err := accumulation.NewSchema(fieldsDefinition, reflect.TypeFor[fieldsMovement]())
	require.NoError(t, err)
	require.Equal(t, []string{"customer_id", "settlement_type", "settlement_id", "due", "quantity"}, schema.FieldColumns())
	require.Equal(t, append(accumulation.HeaderColumns(), "customer_id", "settlement_type", "settlement_id", "due", "quantity",
		"operation", "source_type", "source_id", "shipped"), schema.MovementColumns())
	require.Equal(t, registers.FieldDate, schema.Dimensions[2].Type)
	require.Equal(t, "date", schema.PhysicalDimensions()[3].SQLType)
	require.False(t, schema.IsDimension("operation"))
	require.False(t, schema.Dimensions[0].Optional)
	require.True(t, schema.Dimensions[1].Optional)
	require.True(t, schema.Attributes[0].Optional)
	require.Equal(t, []metadata.EnumValue{{Value: "payment", Label: "Оплата"}}, schema.Attributes[0].EnumValues())
	require.True(t, schema.HasTypedRefs())
}

// Register columns are NOT NULL: an empty value is stored as one.
func TestEmptyFieldsAreStoredAsValues(t *testing.T) {
	t.Parallel()
	schema, err := accumulation.NewSchema(fieldsDefinition, reflect.TypeFor[fieldsMovement]())
	require.NoError(t, err)
	customer := id.New()
	values := schema.Values(&fieldsMovement{CustomerID: customer, Quantity: 5})
	require.Equal(t, []any{customer, "", id.Nil(), time.Time{}, types.Quantity(5), fieldsOperation(""), "", id.Nil(), time.Time{}},
		values[len(accumulation.HeaderColumns()):])

	day := types.NewDate(2026, time.March, 10)
	filled := accumulation.ExpandDimensions([]any{day})
	require.Equal(t, []any{day.Start(time.UTC)}, filled)
}

func TestMovementFillsEveryDimensionThatIsNotOptional(t *testing.T) {
	t.Parallel()
	register := accumulation.New[fieldsMovement](fieldsDefinition)
	add := func(m fieldsMovement) error {
		out := accumulation.NewMovements(id.New(), "order", 1, time.Now())
		register.Receipt(out, m)
		return out.Err()
	}
	require.NoError(t, add(fieldsMovement{CustomerID: id.New()}), "optional dimensions and attributes may be empty")

	err := add(fieldsMovement{Due: types.NewDate(2026, 1, 1)})
	var app *apperror.AppError
	require.ErrorAs(t, err, &app)
	require.Contains(t, app.Message, "«Долги»: не заполнено измерение «Покупатель»")
	require.Equal(t, "customer_id", app.Details["field"])

	require.ErrorContains(t, add(fieldsMovement{CustomerID: id.New(), Settlement: entity.NewTypedRef("invoice", id.New())}), "debts.settlement: недопустимая ссылка")
	require.ErrorContains(t, add(fieldsMovement{CustomerID: id.New(), Source: entity.NewTypedRef("other", id.New())}), "debts.source: недопустимая ссылка")
	require.ErrorContains(t, add(fieldsMovement{CustomerID: id.New(), Source: entity.TypedRef{Type: "order"}}), "debts.source: недопустимая ссылка")
}

// The posting locks the objects an attribute names as it does a dimension's,
// and has nothing to lock for an empty reference.
func TestPlannedReferencesIncludeAttributes(t *testing.T) {
	t.Parallel()
	register := accumulation.New[fieldsMovement](fieldsDefinition)
	source := entity.NewTypedRef("invoice", id.New())
	set := posting.NewMovementSet()
	set.SetMovements("debts", []fieldsMovement{{CustomerID: id.New(), Source: source}, {CustomerID: id.New()}})
	refs, err := register.PlannedTypedRefs(set)
	require.NoError(t, err)
	require.Len(t, refs, 1)
	require.Equal(t, source, refs[0].Ref)
	require.Equal(t, "debts.source", refs[0].Field)
}

func TestFieldDeclarationMistakes(t *testing.T) {
	t.Parallel()
	type movement struct {
		entity.MovementBase
		CurrencyID id.ID            `db:"currency_id" json:"currencyId" meta:"ref:currency" register:"dimension,optional"`
		Lot        string           `db:"lot" json:"lot" register:"dimension,nullable"`
		Moment     time.Time        `db:"moment" json:"moment" register:"dimension"`
		Amount     types.MinorUnits `db:"amount" json:"amount" register:"resource,currency=currency_id"`
		Order      id.ID            `db:"order_id" json:"order" register:"attribute"`
		Note       string           `db:"note" json:"note" register:"attribute,optional"`
		Price      types.Quantity   `db:"price" json:"price" register:"attribute"`
		Total      types.MinorUnits `db:"total" json:"total" register:"resource,currency=note"`
	}
	_, err := accumulation.NewSchema(fieldsDefinition, reflect.TypeFor[movement]())
	require.Error(t, err)
	for _, want := range []string{
		"currency currency_id of resource amount cannot be optional",
		"dimension Lot: option nullable is not known",
		"dimension Moment has type time.Time",
		"attribute Order refers to nothing",
		"attribute Note takes no options",
		"attribute Price has type types.Quantity",
		"currency note of resource total is not a dimension",
	} {
		require.ErrorContains(t, err, want)
	}
}

// A disabled functional option leaves nothing to fill its dimension with.
func TestDimensionOfAFunctionalOptionMayBeEmpty(t *testing.T) {
	t.Parallel()
	type movement struct {
		entity.MovementBase
		ItemID id.ID          `db:"item_id" json:"itemId" meta:"ref:item" register:"dimension"`
		Lot    string         `db:"lot" json:"lot" meta:"option:lots" register:"dimension"`
		Units  types.Quantity `db:"units" json:"units" register:"resource"`
	}
	schema, err := accumulation.NewSchema(fieldsDefinition, reflect.TypeFor[movement]())
	require.NoError(t, err)
	require.False(t, schema.Dimensions[0].Optional)
	require.True(t, schema.Dimensions[1].Optional)
}
