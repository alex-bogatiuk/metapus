package work_substitution

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func qty(n int64) types.Quantity { return types.Quantity(n * types.QuantityScale) }

func TestComputePlan(t *testing.T) {
	itemA, itemB := id.New(), id.New()
	coID, soID, rrID, supID := id.New(), id.New(), id.New(), id.New()

	tests := []struct {
		name    string
		give    PlanInput
		wantErr bool
		check   func(t *testing.T, p Plan)
	}{
		{
			name: "two works same part replaces only work 1 and leaves work 2 supply intact",
			give: PlanInput{
				Target: WorkOrderLine{
					Code: 1, Part: PartMaterials, WorkCode: 1, ItemID: itemA, Quantity: qty(1),
				},
				ReplaceQty: qty(1),
				NewItemID:  itemB,
				OtherSameItemLines: []WorkOrderLine{
					{Code: 2, Part: PartMaterials, WorkCode: 2, ItemID: itemA, Quantity: qty(1)},
				},
				SupplyOrder: &SupplyOrder{
					ID: coID, Number: "ЗП-1", Posted: true,
					Lines: []SupplyOrderLine{
						{Code: 10, WorkOrderLine: 1, ItemID: itemA, Quantity: qty(1), Awaited: qty(1)},
						{Code: 11, WorkOrderLine: 2, ItemID: itemA, Quantity: qty(1), Awaited: qty(1)},
					},
				},
				SupplierLines: []SupplierOrderLine{
					{SupplierOrderID: soID, Number: "ПОСТ-1", LineCode: 1, SupplierID: supID, Quantity: qty(2)},
				},
			},
			check: func(t *testing.T, p Plan) {
				require.False(t, p.Blocked)
				require.False(t, p.ToReturn.Required)
				require.Equal(t, []int{2}, p.ToReallocate.UntouchedSameItemLines)
				require.Equal(t, qty(1), p.ToReallocate.OtherLinesNeed)
				require.Equal(t, qty(1), p.ToReallocate.ReduceOldSupplyQty)
				require.Equal(t, qty(1), p.ToReallocate.NewSupplyQty)
				require.Equal(t, qty(1), p.ToReallocate.NewToOrder)
				require.Len(t, p.ToReallocate.SupplierRefusals, 1)
				require.Equal(t, qty(1), p.ToReallocate.SupplierRefusals[0].RefuseQty)
				require.Equal(t, qty(1), p.ToReallocate.SupplierRefusals[0].KeepQty)
				require.False(t, p.ToReagree.Required)
			},
		},
		{
			name: "issued to workshop blocks replacement for target line only",
			give: PlanInput{
				Target: WorkOrderLine{
					Code: 1, Part: PartGoods, ItemID: itemA, Quantity: qty(2), Price: 1000, Total: 2000,
				},
				ReplaceQty:          qty(1),
				NewItemID:           itemB,
				NewPrice:            1200,
				NewTotal:            1200,
				OldTotalForReplaced: 1000,
				IssuedToTarget:      qty(2),
			},
			check: func(t *testing.T, p Plan) {
				require.True(t, p.Blocked)
				require.True(t, p.ToReturn.Required)
				require.Equal(t, qty(1), p.ToReturn.ReturnQuantity)
				require.True(t, p.ToReagree.Required)
				require.Equal(t, types.MinorUnits(200), p.ToReagree.PriceDelta)
			},
		},
		{
			name: "reserve on replaced line transfers to sibling work 2 line before releasing",
			give: PlanInput{
				Target: WorkOrderLine{
					Code: 1, Part: PartGoods, ItemID: itemA, Quantity: qty(2), Price: 1000, Total: 2000,
				},
				ReplaceQty:          qty(2),
				NewItemID:           itemB,
				NewPrice:            1000,
				NewTotal:            2000,
				OldTotalForReplaced: 2000,
				NewFreeStock:        qty(1),
				OtherSameItemLines: []WorkOrderLine{
					{Code: 2, Part: PartGoods, ItemID: itemA, Quantity: qty(1)},
				},
				SupplyOrder: &SupplyOrder{
					ID: coID, Number: "ЗП-2", Posted: true, ReservedForItem: qty(2),
					Lines: []SupplyOrderLine{
						{Code: 10, WorkOrderLine: 1, ItemID: itemA, Quantity: qty(2), Reserve: qty(2), Awaited: qty(2)},
						{Code: 11, WorkOrderLine: 2, ItemID: itemA, Quantity: qty(1), Reserve: 0, Awaited: qty(1)},
					},
				},
			},
			check: func(t *testing.T, p Plan) {
				require.False(t, p.Blocked)
				require.Equal(t, qty(1), p.ToReallocate.ReassignedReserve)
				require.Equal(t, qty(1), p.ToReallocate.AutoReleasedReserve)
				require.Equal(t, types.Quantity(0), p.ToReallocate.ReceiptReserveExcess)
				require.Len(t, p.ToReallocate.ReserveTransfers, 1)
				require.Equal(t, 11, p.ToReallocate.ReserveTransfers[0].TargetSupplyLineCode)
				require.Equal(t, qty(1), p.ToReallocate.ReserveTransfers[0].TransferQty)
				require.Equal(t, qty(1), p.ToReallocate.NewReserveFromFree)
				require.Equal(t, qty(1), p.ToReallocate.NewToOrder)
			},
		},
		{
			name: "linked repair request always requires re-agreement on goods even if cheaper",
			give: PlanInput{
				Target: WorkOrderLine{
					Code: 1, Part: PartGoods, ItemID: itemA, Quantity: qty(1), Price: 1500, Total: 1500,
				},
				ReplaceQty:          qty(1),
				NewItemID:           itemB,
				NewPrice:            1200,
				NewTotal:            1200,
				OldTotalForReplaced: 1500,
				RepairRequest: &RepairRequestRef{
					ID: rrID, Number: "ЗР-1", Version: 2, ReasonCode: 1,
				},
			},
			check: func(t *testing.T, p Plan) {
				require.True(t, p.ToReagree.Required)
				require.Equal(t, types.MinorUnits(-300), p.ToReagree.PriceDelta)
				require.NotNil(t, p.ToReagree.RepairRequestID)
				require.Equal(t, rrID, *p.ToReagree.RepairRequestID)
			},
		},
		{
			name: "same item rejected",
			give: PlanInput{
				Target:    WorkOrderLine{Code: 1, Part: PartGoods, ItemID: itemA, Quantity: qty(1)},
				NewItemID: itemA,
			},
			wantErr: true,
		},
		{
			name: "quantity exceeding line rejected",
			give: PlanInput{
				Target:     WorkOrderLine{Code: 1, Part: PartGoods, ItemID: itemA, Quantity: qty(1)},
				ReplaceQty: qty(2),
				NewItemID:  itemB,
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ComputePlan(tt.give)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			tt.check(t, got)
		})
	}
}
