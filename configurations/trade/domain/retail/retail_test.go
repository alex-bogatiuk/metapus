package retail_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/pos_cash_operation"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/retail_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/funds"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func pieces(n int64) types.Quantity {
	return types.NewQuantityFromInt64Scaled(n * types.QuantityScale)
}

func bindRetailRefs() {
	funds.Register.Schema().BindTypedRefs(func(_ string, _ []string) []string {
		return []string{payments.CashDesk, payments.BankAccount, payments.PosRegister}
	}, nil)
	sales.Register.Schema().BindTypedRefs(func(_ string, _ []string) []string {
		return []string{settlements.GoodsIssue, retail_receipt.Definition.Name}
	}, nil)
	customer_settlements.Register.Schema().BindTypedRefs(func(_ string, _ []string) []string {
		return []string{settlements.GoodsIssue, settlements.CustomerOrder, settlements.WorkOrder}
	}, nil)
}

func TestShiftTotalsReconcile(t *testing.T) {
	totals := retail.ShiftTotals{
		OpeningCash:         100000,
		SalesCash:           100000,
		SalesCard:           150000,
		SalesSBP:            50000,
		ReturnsCash:         30000,
		ReturnsCard:         20000,
		WorkOrderCash:       200000,
		WorkOrderCard:       300000,
		WorkOrderSBP:        100000,
		WorkOrderRefundCash: 50000,
		CashIn:              50000,
		CashOut:             220000,
	}
	require.NoError(t, totals.Reconcile())
	require.Equal(t, types.MinorUnits(220000), totals.TotalCash)
	require.Equal(t, types.MinorUnits(430000), totals.TotalCard)
	require.Equal(t, types.MinorUnits(150000), totals.TotalSBP)
	require.Equal(t, types.MinorUnits(800000), totals.TotalAmount)
	require.Equal(t, types.MinorUnits(150000), totals.ClosingCash)

	neg := retail.ShiftTotals{OpeningCash: 1000, CashOut: 2000}
	require.Error(t, neg.Reconcile())
}

func TestCheckReturnQuantities(t *testing.T) {
	itemA, itemB := id.New(), id.New()
	keyA := retail.ReturnKey{ItemID: itemA}
	keyB := retail.ReturnKey{ItemID: itemB}
	sold := map[retail.ReturnKey]types.Quantity{keyA: pieces(3)}
	already := map[retail.ReturnKey]types.Quantity{keyA: pieces(1)}

	require.NoError(t, retail.CheckReturnQuantities(sold, already, map[retail.ReturnKey]types.Quantity{keyA: pieces(2)}))
	require.Error(t, retail.CheckReturnQuantities(sold, already, map[retail.ReturnKey]types.Quantity{keyA: pieces(3)}))
	require.Error(t, retail.CheckReturnQuantities(sold, already, map[retail.ReturnKey]types.Quantity{keyB: pieces(1)}))

	// Batch / characteristic substitution is rejected even when another batch of the same item was sold.
	charA, series1, series2 := id.New(), id.New(), id.New()
	keyA1 := retail.ReturnKey{ItemID: itemA, CharacteristicID: charA, SeriesID: series1}
	keyA2 := retail.ReturnKey{ItemID: itemA, CharacteristicID: charA, SeriesID: series2}
	soldBatches := map[retail.ReturnKey]types.Quantity{keyA1: pieces(2)}
	require.NoError(t, retail.CheckReturnQuantities(soldBatches, nil, map[retail.ReturnKey]types.Quantity{keyA1: pieces(1)}))
	require.Error(t, retail.CheckReturnQuantities(soldBatches, nil, map[retail.ReturnKey]types.Quantity{keyA2: pieces(1)}))
}

func TestRetailReceiptMovementsSaleReturnAndWorkOrder(t *testing.T) {
	bindRetailRefs()
	org, wh, pos, cur, cust, it, shift, wo := id.New(), id.New(), id.New(), id.New(), id.New(), id.New(), id.New(), id.New()

	// 1. Mixed-payment sale: stock Expense, sales Turnover (+), funds Receipt for cash ONLY.
	saleDoc := &retail_receipt.RetailReceipt{
		Document:       entity.NewDocument(),
		Operation:      retail.OperationSale,
		ShiftID:        shift,
		PosRegisterID:  pos,
		OrganizationID: &org,
		WarehouseID:    &wh,
		CurrencyID:     cur,
		CustomerID:     cust,
		TotalAmount:    250000,
		Goods: []retail_receipt.GoodsLine{{
			LineID: id.New(), LineNo: 1, ItemID: it, ItemKind: item.Goods,
			Quantity: pieces(2), Price: 125000, Amount: 250000, VATAmount: 41667, Total: 250000,
		}},
		Payments: []retail_receipt.PaymentLine{
			{LineID: id.New(), LineNo: 1, Method: retail.PaymentCash, Amount: 100000},
			{LineID: id.New(), LineNo: 2, Method: retail.PaymentCard, Amount: 100000},
			{LineID: id.New(), LineNo: 3, Method: retail.PaymentSBP, Amount: 50000},
		},
	}
	require.NoError(t, saleDoc.CanPost(t.Context()))
	set := &posting.MovementSet{}
	require.NoError(t, (accumulation.Visitor{}).CollectMovements(t.Context(), saleDoc, set))

	rawStock, _ := set.Movements(stock.Register.Key())
	stockMoves := rawStock.([]stock.Movement)
	require.Len(t, stockMoves, 1)
	require.Equal(t, entity.RecordTypeExpense, stockMoves[0].RecordType)
	require.Equal(t, pieces(2), stockMoves[0].Quantity)

	rawBin, _ := set.Movements(bin_stock.Register.Key())
	binMoves := rawBin.([]bin_stock.Movement)
	require.Len(t, binMoves, 1)
	require.Equal(t, entity.RecordTypeExpense, binMoves[0].RecordType)

	rawSales, _ := set.Movements(sales.Register.Key())
	salesMoves := rawSales.([]sales.Movement)
	require.Len(t, salesMoves, 1)
	require.Equal(t, pieces(2), salesMoves[0].Quantity)
	require.Equal(t, types.MinorUnits(208333), salesMoves[0].Revenue)
	require.Equal(t, types.MinorUnits(41667), salesMoves[0].VATAmount)

	rawFunds, _ := set.Movements(funds.Register.Key())
	fundsMoves := rawFunds.([]funds.Movement)
	require.Len(t, fundsMoves, 1)
	require.Equal(t, entity.RecordTypeReceipt, fundsMoves[0].RecordType)
	require.Equal(t, types.MinorUnits(100000), fundsMoves[0].Amount) // cash only!
	require.Equal(t, retail.PosAccount(pos), fundsMoves[0].Account)

	// 2. Retail return: stock Receipt, negative sales Turnover, funds Expense for cash ONLY.
	origID := saleDoc.ID
	retDoc := &retail_receipt.RetailReceipt{
		Document:          entity.NewDocument(),
		Operation:         retail.OperationReturn,
		ShiftID:           shift,
		PosRegisterID:     pos,
		OrganizationID:    &org,
		WarehouseID:       &wh,
		CurrencyID:        cur,
		CustomerID:        cust,
		OriginalReceiptID: &origID,
		TotalAmount:       125000,
		Goods: []retail_receipt.GoodsLine{{
			LineID: id.New(), LineNo: 1, ItemID: it, ItemKind: item.Goods,
			Quantity: pieces(1), Price: 125000, Amount: 125000, VATAmount: 20833, Total: 125000,
		}},
		Payments: []retail_receipt.PaymentLine{
			{LineID: id.New(), LineNo: 1, Method: retail.PaymentCash, Amount: 75000},
			{LineID: id.New(), LineNo: 2, Method: retail.PaymentCard, Amount: 50000},
		},
	}
	require.NoError(t, retDoc.CanPost(t.Context()))
	set = &posting.MovementSet{}
	require.NoError(t, (accumulation.Visitor{}).CollectMovements(t.Context(), retDoc, set))

	rawStock, _ = set.Movements(stock.Register.Key())
	stockMoves = rawStock.([]stock.Movement)
	require.Len(t, stockMoves, 1)
	require.Equal(t, entity.RecordTypeReceipt, stockMoves[0].RecordType)

	rawSales, _ = set.Movements(sales.Register.Key())
	salesMoves = rawSales.([]sales.Movement)
	require.Len(t, salesMoves, 1)
	require.Equal(t, pieces(-1), salesMoves[0].Quantity)
	require.Equal(t, types.MinorUnits(-104167), salesMoves[0].Revenue)
	require.Equal(t, types.MinorUnits(-20833), salesMoves[0].VATAmount)

	rawFunds, _ = set.Movements(funds.Register.Key())
	fundsMoves = rawFunds.([]funds.Movement)
	require.Len(t, fundsMoves, 1)
	require.Equal(t, entity.RecordTypeExpense, fundsMoves[0].RecordType)
	require.Equal(t, types.MinorUnits(75000), fundsMoves[0].Amount)

	// 3. Work order payment: ZERO stock/bin_stock/sales movements, customer_settlements Expense for FULL total, funds Receipt for cash ONLY.
	woDoc := &retail_receipt.RetailReceipt{
		Document:       entity.NewDocument(),
		Operation:      retail.OperationWorkOrderPayment,
		ShiftID:        shift,
		PosRegisterID:  pos,
		OrganizationID: &org,
		CurrencyID:     cur,
		CustomerID:     cust,
		WorkOrderID:    &wo,
		SettlementKind: settlements.Debt,
		Payments: []retail_receipt.PaymentLine{
			{LineID: id.New(), LineNo: 1, Method: retail.PaymentCash, Amount: 300000},
			{LineID: id.New(), LineNo: 2, Method: retail.PaymentSBP, Amount: 500000},
		},
	}
	require.NoError(t, woDoc.CanPost(t.Context()))
	set = &posting.MovementSet{}
	require.NoError(t, (accumulation.Visitor{}).CollectMovements(t.Context(), woDoc, set))

	_, hasStock := set.Movements(stock.Register.Key())
	_, hasBin := set.Movements(bin_stock.Register.Key())
	_, hasSales := set.Movements(sales.Register.Key())
	require.False(t, hasStock, "work_order_payment must not move stock")
	require.False(t, hasBin, "work_order_payment must not move bin_stock")
	require.False(t, hasSales, "work_order_payment must not duplicate sales realization")

	rawCS, _ := set.Movements(customer_settlements.Register.Key())
	csMoves := rawCS.([]customer_settlements.Movement)
	require.Len(t, csMoves, 1)
	require.Equal(t, entity.RecordTypeExpense, csMoves[0].RecordType)
	require.Equal(t, settlements.Debt, csMoves[0].Kind)
	require.Equal(t, entity.NewTypedRef(settlements.WorkOrder, wo), csMoves[0].SettlementDocument)
	require.Equal(t, types.MinorUnits(800000), csMoves[0].Amount)

	rawFunds, _ = set.Movements(funds.Register.Key())
	fundsMoves = rawFunds.([]funds.Movement)
	require.Len(t, fundsMoves, 1)
	require.Equal(t, entity.RecordTypeReceipt, fundsMoves[0].RecordType)
	require.Equal(t, types.MinorUnits(300000), fundsMoves[0].Amount)

	// Adding goods to work_order_payment is forbidden.
	woDoc.Goods = []retail_receipt.GoodsLine{{LineID: id.New(), LineNo: 1, ItemID: it, Quantity: pieces(1), Price: 100}}
	require.Error(t, woDoc.Validate(t.Context()))
}

func TestPosCashOperationMovements(t *testing.T) {
	bindRetailRefs()
	org, pos, cd, cur, shift := id.New(), id.New(), id.New(), id.New(), id.New()

	dep := &pos_cash_operation.PosCashOperation{
		Document:       entity.NewDocument(),
		Operation:      retail.CashDeposit,
		ShiftID:        shift,
		PosRegisterID:  pos,
		OrganizationID: &org,
		CurrencyID:     cur,
		CashDeskID:     &cd,
		Amount:         50000,
	}
	require.NoError(t, dep.CanPost(t.Context()))
	set := &posting.MovementSet{}
	require.NoError(t, (accumulation.Visitor{}).CollectMovements(t.Context(), dep, set))
	rawFunds, _ := set.Movements(funds.Register.Key())
	moves := rawFunds.([]funds.Movement)
	require.Len(t, moves, 2)
	require.Equal(t, entity.RecordTypeReceipt, moves[0].RecordType)
	require.Equal(t, retail.PosAccount(pos), moves[0].Account)
	require.Equal(t, entity.RecordTypeExpense, moves[1].RecordType)
	require.Equal(t, retail.CashDeskAccount(cd), moves[1].Account)
}
