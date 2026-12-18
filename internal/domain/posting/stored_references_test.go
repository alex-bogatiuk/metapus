package posting

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

type storedRefEmbedded struct {
	EmbeddedRefID id.ID `db:"embedded_ref_id" meta:"label:Договор,ref:contract"`
}

type storedRefLine struct {
	LineID       id.ID           `db:"line_id"`
	OrderID      *id.ID          `db:"order_id" meta:"ref:customer_order"`
	LineTypedRef entity.TypedRef `db:"line_typed" meta:"refs:customer_order"`
	IgnoredID    id.ID           `db:"-" meta:"ref:counterparty"`
}

type storedRefExtHeader struct {
	VehicleID *id.ID          `db:"vehicle_id" meta:"ref:vehicle"`
	ExtTyped  entity.TypedRef `db:"ext_typed" meta:"refs:vehicle"`
}

type storedRefExtLine struct {
	MechanicID id.ID `db:"mechanic_id" meta:"ref:employee"`
}

type storedRefAddPartLine struct {
	WorkOrderID *id.ID `db:"work_order_id" meta:"ref:work_order"`
}

type storedRefDoc struct {
	entity.Document
	entity.Extensions
	storedRefEmbedded
	CounterpartyID id.ID            `db:"counterparty_id" meta:"label:Поставщик,ref:supplier"`
	OptionalID     *id.ID           `db:"optional_id" meta:"ref:contract"`
	ZeroID         id.ID            `db:"zero_id" meta:"ref:contract"`
	UnmappedID     id.ID            `db:"unmapped_id" meta:"ref:unknown"`
	TransientID    id.ID            `db:"-" meta:"ref:supplier"`
	Basis          entity.TypedRef  `db:"basis" meta:"refs:customer_order"`
	EmptyTyped     entity.TypedRef  `db:"empty_typed" meta:"refs:customer_order"`
	Lines          []storedRefLine  `db:"-"`
	PtrLines       []*storedRefLine `db:"-"`
}

func (*storedRefDoc) GetDocumentType() string { return "GoodsReceipt" }

func TestStoredReferences(t *testing.T) {
	t.Parallel()

	refNames := map[string]string{
		"counterparty":   "Counterparty",
		"supplier":       "Counterparty",
		"contract":       "Contract",
		"customer_order": "CustomerOrder",
		"vehicle":        "Vehicle",
		"employee":       "Employee",
		"work_order":     "WorkOrder",
	}

	embeddedContract := id.New()
	supplierID := id.New()
	unmappedID := id.New()
	transientID := id.New()
	basisID := id.New()
	lineOrderID := id.New()
	lineTypedID := id.New()
	lineIgnoredID := id.New()
	ptrLineOrderID := id.New()
	vehicleID := id.New()
	extTypedID := id.New()
	mechanicID := id.New()
	workOrderID := id.New()

	doc := &storedRefDoc{
		Document:          entity.NewDocument(),
		storedRefEmbedded: storedRefEmbedded{EmbeddedRefID: embeddedContract},
		CounterpartyID:    supplierID,
		OptionalID:        nil,
		ZeroID:            id.Nil(),
		UnmappedID:        unmappedID,
		TransientID:       transientID,
		Basis:             entity.NewTypedRef("CustomerOrder", basisID),
		Lines: []storedRefLine{
			{
				LineID:       id.New(),
				OrderID:      &lineOrderID,
				LineTypedRef: entity.NewTypedRef("CustomerOrder", lineTypedID),
				IgnoredID:    lineIgnoredID,
			},
		},
		PtrLines: []*storedRefLine{
			nil,
			{LineID: id.New(), OrderID: &ptrLineOrderID},
		},
	}
	*doc.ExtensionValues() = entity.Extensions{
		&storedRefExtHeader{
			VehicleID: &vehicleID,
			ExtTyped:  entity.NewTypedRef("Vehicle", extTypedID),
		},
		map[id.ID]*storedRefExtLine{
			doc.Lines[0].LineID: {MechanicID: mechanicID},
		},
		[]storedRefAddPartLine{
			{WorkOrderID: &workOrderID},
			{WorkOrderID: nil},
		},
	}

	got := StoredReferences(doc, refNames)

	wantPresent := []entity.TypedRef{
		entity.NewTypedRef("GoodsReceipt", doc.ID),
		entity.NewTypedRef("Contract", embeddedContract),
		entity.NewTypedRef("Counterparty", supplierID),
		entity.NewTypedRef("CustomerOrder", basisID),
		entity.NewTypedRef("CustomerOrder", lineOrderID),
		entity.NewTypedRef("CustomerOrder", lineTypedID),
		entity.NewTypedRef("CustomerOrder", ptrLineOrderID),
		entity.NewTypedRef("Vehicle", vehicleID),
		entity.NewTypedRef("Vehicle", extTypedID),
		entity.NewTypedRef("Employee", mechanicID),
		entity.NewTypedRef("WorkOrder", workOrderID),
	}
	for _, ref := range wantPresent {
		require.True(t, got[ref], "expected reference %+v to be allowed", ref)
	}
	require.Len(t, got, len(wantPresent))

	require.False(t, got[entity.TypedRef{}])
	require.False(t, got[entity.NewTypedRef("Counterparty", transientID)])
	require.False(t, got[entity.NewTypedRef("Counterparty", lineIgnoredID)])
	require.False(t, got[entity.NewTypedRef("Contract", id.Nil())])

	t.Run("nil refNames keeps recorder and TypedRef only", func(t *testing.T) {
		t.Parallel()
		onlyTyped := StoredReferences(doc, nil)
		require.True(t, onlyTyped[entity.NewTypedRef("GoodsReceipt", doc.ID)])
		require.True(t, onlyTyped[entity.NewTypedRef("CustomerOrder", basisID)])
		require.True(t, onlyTyped[entity.NewTypedRef("CustomerOrder", lineTypedID)])
		require.True(t, onlyTyped[entity.NewTypedRef("Vehicle", extTypedID)])
		require.False(t, onlyTyped[entity.NewTypedRef("Counterparty", supplierID)])
	})
}
