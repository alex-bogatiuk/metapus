package dossier_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/dossier"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func date(y int, m time.Month, d int) *types.Date {
	v := types.DateOf(time.Date(y, m, d, 0, 0, 0, 0, time.UTC), time.UTC)
	return &v
}

func TestTrusteeValidation(t *testing.T) {
	t.Parallel()
	owner := id.New()
	tests := []struct {
		name    string
		give    dossier.Trustee
		wantErr bool
	}{
		{
			name: "valid trustee with dates",
			give: dossier.Trustee{CounterpartyID: owner, FullName: "Иванов Пётр", Phone: "+79001112233", Email: "petr@example.com", ValidFrom: date(2026, 1, 1), ValidUntil: date(2026, 12, 31), Active: true},
		},
		{
			name:    "missing counterparty",
			give:    dossier.Trustee{FullName: "Иванов Пётр"},
			wantErr: true,
		},
		{
			name:    "empty name",
			give:    dossier.Trustee{CounterpartyID: owner, FullName: "   "},
			wantErr: true,
		},
		{
			name:    "bad email",
			give:    dossier.Trustee{CounterpartyID: owner, FullName: "Иванов", Email: "not-an-email"},
			wantErr: true,
		},
		{
			name:    "validUntil before validFrom",
			give:    dossier.Trustee{CounterpartyID: owner, FullName: "Иванов", ValidFrom: date(2026, 6, 1), ValidUntil: date(2026, 5, 1)},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.give.Validate()
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestVehicleDocumentScopingAndValidation(t *testing.T) {
	t.Parallel()
	car, ownerA, ownerB := id.New(), id.New(), id.New()

	pts := dossier.VehicleDocument{VehicleID: car, CounterpartyID: &ownerA, Kind: dossier.DocPTS, Number: "77 УЕ 123456"}
	require.NoError(t, pts.Validate())
	require.Nil(t, pts.CounterpartyID, "vehicle-level PTS must not stay tied to one owner")
	require.True(t, pts.VisibleToOwner(&ownerB))
	require.True(t, pts.VisibleToOwner(nil))

	osago := dossier.VehicleDocument{VehicleID: car, CounterpartyID: &ownerA, Kind: dossier.DocOSAGO, Number: "ХХХ 0123456789", IssuedAt: date(2026, 1, 1), ValidUntil: date(2027, 1, 1)}
	require.NoError(t, osago.Validate())
	require.Equal(t, &ownerA, osago.CounterpartyID)
	require.True(t, osago.VisibleToOwner(&ownerA))
	require.False(t, osago.VisibleToOwner(&ownerB))
	require.False(t, osago.VisibleToOwner(nil))

	badDates := dossier.VehicleDocument{VehicleID: car, Kind: dossier.DocSTS, Number: "99 01 123456", IssuedAt: date(2026, 5, 1), ValidUntil: date(2026, 4, 1)}
	require.Error(t, badDates.Validate())
}

func TestInstalledEquipmentValidation(t *testing.T) {
	t.Parallel()
	car := id.New()
	valid := dossier.InstalledEquipment{VehicleID: car, Name: "StarLine S96", Category: "Охрана", InstalledAt: date(2026, 2, 1), WarrantyUntil: date(2028, 2, 1), Active: true}
	require.NoError(t, valid.Validate())

	badWarranty := dossier.InstalledEquipment{VehicleID: car, Name: "Webasto", InstalledAt: date(2026, 5, 1), WarrantyUntil: date(2026, 4, 1)}
	require.Error(t, badWarranty.Validate())

	missingName := dossier.InstalledEquipment{VehicleID: car, Name: "  "}
	require.Error(t, missingName.Validate())
}

func TestMaskVisitForOwnerProtectsPreviousOwner(t *testing.T) {
	t.Parallel()
	ownerA, ownerB, orderID, carID, workID, partID := id.New(), id.New(), id.New(), id.New(), id.New(), id.New()
	visit := dossier.WorkVisit{
		OrderID: &orderID, Number: "ЗН-0001", Date: time.Date(2026, 3, 10, 10, 0, 0, 0, time.UTC),
		VehicleID: carID, VehicleName: "Golf VII", Mileage: 45000, RepairKind: "ТО", State: "Закрыт", Status: "closed",
		CustomerID: &ownerA, Customer: "Иванов Иван", Payer: "Иванов Иван", Contract: "Договор № 1",
		TotalAmount: "1500000", Currency: "RUB",
		Works: []dossier.VisitLine{{Role: "work", ItemID: workID, ItemName: "Замена масла", Quantity: types.NewQuantityFromInt64Scaled(types.QuantityScale), Unit: "ч", Price: "500000", Total: "500000"}},
		Parts: []dossier.VisitLine{{Role: "goods", ItemID: partID, ItemName: "Фильтр масляный", Quantity: types.NewQuantityFromInt64Scaled(types.QuantityScale), Unit: "шт", Price: "1000000", Total: "1000000"}},
	}

	// Owner A sees full visit details.
	own := dossier.MaskVisitForOwner(visit, &ownerA)
	require.False(t, own.PreviousOwner)
	require.Equal(t, &orderID, own.OrderID)
	require.Equal(t, "ЗН-0001", own.Number)
	require.Equal(t, "Иванов Иван", own.Customer)
	require.Equal(t, "1500000", own.TotalAmount)
	require.Equal(t, "500000", own.Works[0].Price)

	// New owner B sees full technical history, zero contacts or financials of owner A.
	masked := dossier.MaskVisitForOwner(visit, &ownerB)
	require.True(t, masked.PreviousOwner)
	require.Nil(t, masked.OrderID)
	require.Empty(t, masked.Number)
	require.Nil(t, masked.CustomerID)
	require.Empty(t, masked.Customer)
	require.Empty(t, masked.Payer)
	require.Empty(t, masked.Contract)
	require.Empty(t, masked.TotalAmount)
	require.Empty(t, masked.Currency)
	require.Equal(t, 45000, masked.Mileage)
	require.Equal(t, "ТО", masked.RepairKind)
	require.Len(t, masked.Works, 1)
	require.Equal(t, "Замена масла", masked.Works[0].ItemName)
	require.Empty(t, masked.Works[0].Price)
	require.Empty(t, masked.Works[0].Total)
	require.Len(t, masked.Parts, 1)
	require.Equal(t, "Фильтр масляный", masked.Parts[0].ItemName)
	require.Empty(t, masked.Parts[0].Price)
	require.Empty(t, masked.Parts[0].Total)
	// Original slice must not be mutated (defensive copy).
	require.Equal(t, "500000", visit.Works[0].Price)
}

func TestMaskHistoryForOwner(t *testing.T) {
	t.Parallel()
	ownerA, ownerB := id.New(), id.New()
	rows := []dossier.HistoryMilestone{
		{Period: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), Plate: "А111АА77", Mileage: 30000, ProprietorID: &ownerA, Proprietor: "Иванов"},
		{Period: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), Plate: "В222ВВ77", Mileage: 45000, ProprietorID: &ownerB, Proprietor: "Петров"},
	}
	masked := dossier.MaskHistoryForOwner(rows, &ownerB)
	require.Len(t, masked, 2)
	require.True(t, masked[0].PreviousOwner)
	require.Nil(t, masked[0].ProprietorID)
	require.Empty(t, masked[0].Proprietor)
	require.Equal(t, "А111АА77", masked[0].Plate)
	require.Equal(t, 30000, masked[0].Mileage)

	require.False(t, masked[1].PreviousOwner)
	require.Equal(t, &ownerB, masked[1].ProprietorID)
	require.Equal(t, "Петров", masked[1].Proprietor)
}
