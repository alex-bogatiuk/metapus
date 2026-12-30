// Package retail_repo provides PostgreSQL locking, aggregation and lookup
// queries for retail shifts, receipts, KKM cash operations and reports.
package retail_repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/funds"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Reader reads and locks retail records inside the transaction in context.
type Reader struct{}

// CanDisable refuses turning off the «Розничные продажи» option while any
// shift is open or any KKM cash register still holds cash.
func CanDisable(ctx context.Context) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var openShifts int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM doc_retail_shifts WHERE status = 'open' AND NOT deletion_mark`).Scan(&openShifts); err != nil {
		return fmt.Errorf("check open retail shifts: %w", err)
	}
	if openShifts > 0 {
		return apperror.NewBusinessRule(retail.CodeOptionInUse, "Нельзя отключить розничные продажи: есть открытые кассовые смены. Сначала закройте все смены")
	}
	var nonZeroPos int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM reg_funds_balances WHERE account_type = $1 AND amount <> 0`, payments.PosRegister).Scan(&nonZeroPos); err != nil {
		return fmt.Errorf("check pos register balances: %w", err)
	}
	if nonZeroPos > 0 {
		return apperror.NewBusinessRule(retail.CodeOptionInUse, "Нельзя отключить розничные продажи: в кассах ККМ есть остаток наличных. Сначала выполните выемку наличных")
	}
	return nil
}

func (Reader) LockPosRegister(ctx context.Context, posRegisterID id.ID) (*retail.PosRegisterInfo, error) {
	var info retail.PosRegisterInfo
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT id, owner_id, currency_id, warehouse_id, cash_desk_id, price_type_id, retail_customer_id, active
		FROM cat_pos_registers
		WHERE id = $1 AND NOT deletion_mark
		FOR UPDATE`, posRegisterID).Scan(
		&info.ID, &info.OwnerID, &info.CurrencyID, &info.WarehouseID,
		&info.CashDeskID, &info.PriceTypeID, &info.RetailCustomerID, &info.Active,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lock pos register: %w", err)
	}
	return &info, nil
}

func (Reader) HasOpenShift(ctx context.Context, posRegisterID id.ID, excludeShiftID *id.ID) (bool, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var exists bool
	var err error
	if excludeShiftID != nil {
		err = q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM doc_retail_shifts WHERE pos_register_id = $1 AND status = 'open' AND NOT deletion_mark AND id <> $2)`, posRegisterID, *excludeShiftID).Scan(&exists)
	} else {
		err = q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM doc_retail_shifts WHERE pos_register_id = $1 AND status = 'open' AND NOT deletion_mark)`, posRegisterID).Scan(&exists)
	}
	if err != nil {
		return false, fmt.Errorf("check open retail shift: %w", err)
	}
	return exists, nil
}

func (Reader) LockShift(ctx context.Context, shiftID id.ID) (*retail.ShiftInfo, error) {
	var info retail.ShiftInfo
	var status string
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT id, pos_register_id, organization_id, currency_id, status, opening_cash, deletion_mark
		FROM doc_retail_shifts
		WHERE id = $1
		FOR UPDATE`, shiftID).Scan(
		&info.ID, &info.PosRegisterID, &info.OrganizationID, &info.CurrencyID, &status, &info.OpeningCash, &info.DeletionMark,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lock retail shift: %w", err)
	}
	info.Status = retail.ShiftStatus(status)
	return &info, nil
}

func (Reader) CountDraftOperations(ctx context.Context, shiftID id.ID) (int, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var receipts, cashOps int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM doc_retail_receipts d WHERE shift_id = $1 AND NOT posted AND NOT deletion_mark
 AND NOT EXISTS (SELECT 1 FROM sys_retail_intents i WHERE i.receipt_id=d.id AND i.finished AND i.result->>'voided'='true')`, shiftID).Scan(&receipts); err != nil {
		return 0, fmt.Errorf("count draft retail receipts: %w", err)
	}
	if err := q.QueryRow(ctx, `SELECT count(*) FROM doc_pos_cash_operations WHERE shift_id = $1 AND NOT posted AND NOT deletion_mark`, shiftID).Scan(&cashOps); err != nil {
		return 0, fmt.Errorf("count draft pos cash operations: %w", err)
	}
	return receipts + cashOps, nil
}

func (Reader) HasAnyOperations(ctx context.Context, shiftID id.ID) (bool, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var exists bool
	err := q.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM doc_retail_receipts WHERE shift_id = $1 AND NOT deletion_mark)
		    OR EXISTS(SELECT 1 FROM doc_pos_cash_operations WHERE shift_id = $1 AND NOT deletion_mark)`, shiftID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check shift operations: %w", err)
	}
	return exists, nil
}

func (Reader) ComputeShiftTotals(ctx context.Context, shiftID id.ID, openingCash types.MinorUnits) (retail.ShiftTotals, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	totals := retail.ShiftTotals{OpeningCash: openingCash}
	err := q.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN operation = 'sale' THEN cash_amount ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN operation = 'sale' THEN card_amount ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN operation = 'sale' THEN sbp_amount ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN operation = 'return' THEN cash_amount ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN operation = 'return' THEN card_amount ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN operation = 'return' THEN sbp_amount ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN operation = 'work_order_payment' THEN cash_amount ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN operation = 'work_order_payment' THEN card_amount ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN operation = 'work_order_payment' THEN sbp_amount ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN operation = 'work_order_refund' THEN cash_amount ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN operation = 'work_order_refund' THEN card_amount ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN operation = 'work_order_refund' THEN sbp_amount ELSE 0 END), 0)::bigint,
			COUNT(*)::int
		FROM doc_retail_receipts
		WHERE shift_id = $1 AND posted AND NOT deletion_mark`, shiftID).Scan(
		&totals.SalesCash, &totals.SalesCard, &totals.SalesSBP,
		&totals.ReturnsCash, &totals.ReturnsCard, &totals.ReturnsSBP,
		&totals.WorkOrderCash, &totals.WorkOrderCard, &totals.WorkOrderSBP,
		&totals.WorkOrderRefundCash, &totals.WorkOrderRefundCard, &totals.WorkOrderRefundSBP,
		&totals.ReceiptCount,
	)
	if err != nil {
		return totals, fmt.Errorf("aggregate shift receipts: %w", err)
	}
	err = q.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN operation = 'deposit' THEN amount ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN operation = 'withdrawal' THEN amount ELSE 0 END), 0)::bigint
		FROM doc_pos_cash_operations
		WHERE shift_id = $1 AND posted AND NOT deletion_mark`, shiftID).Scan(&totals.CashIn, &totals.CashOut)
	if err != nil {
		return totals, fmt.Errorf("aggregate shift cash operations: %w", err)
	}
	if err := totals.Reconcile(); err != nil {
		return totals, err
	}
	return totals, nil
}

func (Reader) PosCashBalance(ctx context.Context, orgID, posRegisterID, currencyID id.ID) (types.MinorUnits, error) {
	rows, err := funds.Register.Balances(ctx, accumulation.Filter{
		"organization_id": orgID,
		"account":         retail.PosAccount(posRegisterID),
		"currency_id":     currencyID,
	})
	if err != nil {
		return 0, fmt.Errorf("read pos register balance: %w", err)
	}
	var sum types.MinorUnits
	for _, r := range rows {
		sum += r.Amount
	}
	return sum, nil
}

func (Reader) LockOriginalReceipt(ctx context.Context, receiptID, excludeReturnID id.ID) (*retail.OriginalReceiptInfo, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var info retail.OriginalReceiptInfo
	var op string
	err := q.QueryRow(ctx, `
		SELECT id, operation, posted, deletion_mark, organization_id, warehouse_id, currency_id, customer_id, total_amount
		FROM doc_retail_receipts
		WHERE id = $1
		FOR UPDATE`, receiptID).Scan(
		&info.ID, &op, &info.Posted, &info.DeletionMark,
		&info.OrganizationID, &info.WarehouseID, &info.CurrencyID, &info.CustomerID, &info.TotalAmount,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lock original receipt: %w", err)
	}
	info.Operation = retail.ReceiptOperation(op)
	info.SoldQty = map[retail.ReturnKey]types.Quantity{}
	info.AlreadyReturned = map[retail.ReturnKey]types.Quantity{}

	nilID := id.Nil()
	rows, err := q.Query(ctx, `
		SELECT item_id, COALESCE(characteristic_id, $2), COALESCE(series_id, $2), SUM(quantity)::bigint
		FROM doc_retail_receipts__goods
		WHERE document_id = $1
		GROUP BY 1, 2, 3`, receiptID, nilID)
	if err != nil {
		return nil, fmt.Errorf("read original receipt goods: %w", err)
	}
	var key retail.ReturnKey
	var qty types.Quantity
	if _, err := pgx.ForEachRow(rows, []any{&key.ItemID, &key.CharacteristicID, &key.SeriesID, &qty}, func() error {
		info.SoldQty[key] = qty
		return nil
	}); err != nil {
		return nil, fmt.Errorf("scan original receipt goods: %w", err)
	}

	retRows, err := q.Query(ctx, `
		SELECT g.item_id, COALESCE(g.characteristic_id, $3), COALESCE(g.series_id, $3), SUM(g.quantity)::bigint
		FROM doc_retail_receipts r
		JOIN doc_retail_receipts__goods g ON g.document_id = r.id
		WHERE r.original_receipt_id = $1 AND r.operation = 'return' AND r.posted AND NOT r.deletion_mark AND r.id <> $2
		GROUP BY 1, 2, 3`, receiptID, excludeReturnID, nilID)
	if err != nil {
		return nil, fmt.Errorf("read returned quantities: %w", err)
	}
	if _, err := pgx.ForEachRow(retRows, []any{&key.ItemID, &key.CharacteristicID, &key.SeriesID, &qty}, func() error {
		info.AlreadyReturned[key] = qty
		return nil
	}); err != nil {
		return nil, fmt.Errorf("scan returned quantities: %w", err)
	}

	if err := q.QueryRow(ctx, `
		SELECT COALESCE(SUM(total_amount), 0)::bigint
		FROM doc_retail_receipts
		WHERE original_receipt_id = $1 AND operation = 'return' AND posted AND NOT deletion_mark AND id <> $2`,
		receiptID, excludeReturnID).Scan(&info.ReturnedTotal); err != nil {
		return nil, fmt.Errorf("read returned total: %w", err)
	}
	return &info, nil
}

func (Reader) HasPostedReturns(ctx context.Context, receiptID id.ID) (bool, error) {
	var exists bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM doc_retail_receipts
			WHERE original_receipt_id = $1 AND operation = 'return' AND posted AND NOT deletion_mark
		)`, receiptID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check posted returns: %w", err)
	}
	return exists, nil
}

func (Reader) LockWorkOrder(ctx context.Context, workOrderID id.ID) (*retail.WorkOrderInfo, error) {
	var info retail.WorkOrderInfo
	var status string
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT id, organization_id, COALESCE(payer_id, customer_id), contract_id, currency_id, status, posted, deletion_mark, total_amount
		FROM doc_work_orders
		WHERE id = $1
		FOR UPDATE`, workOrderID).Scan(
		&info.ID, &info.OrganizationID, &info.PayerID, &info.ContractID, &info.CurrencyID,
		&status, &info.Posted, &info.DeletionMark, &info.TotalAmount,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lock work order for retail receipt: %w", err)
	}
	info.Status = work_order_state.Status(status)
	return &info, nil
}

func (Reader) LockCashDesk(ctx context.Context, cashDeskID id.ID) (*retail.CashDeskInfo, error) {
	var info retail.CashDeskInfo
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT owner_id, currency_id FROM cat_cash_desks WHERE id = $1 AND NOT deletion_mark FOR SHARE`, cashDeskID).Scan(&info.OwnerID, &info.CurrencyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lock cash desk: %w", err)
	}
	return &info, nil
}

func (Reader) ActiveWarehouse(ctx context.Context, warehouseID id.ID) (bool, error) {
	var ok bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM cat_warehouses WHERE id = $1 AND NOT deletion_mark)`, warehouseID).Scan(&ok)
	return ok, err
}

func (Reader) ActiveEmployee(ctx context.Context, employeeID id.ID) (bool, error) {
	var ok bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM cat_employees WHERE id = $1 AND NOT deletion_mark)`, employeeID).Scan(&ok)
	return ok, err
}

func (Reader) ActiveCustomer(ctx context.Context, customerID id.ID) (bool, error) {
	var ok bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM cat_counterparties WHERE id = $1 AND NOT deletion_mark)`, customerID).Scan(&ok)
	return ok, err
}

func (Reader) ActivePriceTypeCurrency(ctx context.Context, priceTypeID id.ID) (*id.ID, error) {
	var cur id.ID
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT currency_id FROM cat_price_types WHERE id = $1 AND NOT deletion_mark`, priceTypeID).Scan(&cur)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read price type currency: %w", err)
	}
	return &cur, nil
}

// FindSingleOpenShift returns the open shift ID for orgID if exactly one exists.
func (Reader) FindSingleOpenShift(ctx context.Context, orgID, currencyID id.ID) (*id.ID, *id.ID, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT id, pos_register_id FROM doc_retail_shifts
		WHERE organization_id = $1 AND currency_id = $2 AND status = 'open' AND NOT deletion_mark
		LIMIT 2`, orgID, currencyID)
	if err != nil {
		return nil, nil, fmt.Errorf("find open retail shift: %w", err)
	}
	defer rows.Close()
	var ids []id.ID
	var posIDs []id.ID
	for rows.Next() {
		var sID, pID id.ID
		if err := rows.Scan(&sID, &pID); err != nil {
			return nil, nil, err
		}
		ids = append(ids, sID)
		posIDs = append(posIDs, pID)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if len(ids) != 1 {
		return nil, nil, nil
	}
	return &ids[0], &posIDs[0], nil
}

// PosRegisterSummary is a row returned to the POS cashier workplace.
type PosRegisterSummary struct {
	ID                 id.ID  `json:"id"`
	Code               string `json:"code"`
	Name               string `json:"name"`
	OrganizationID     id.ID  `json:"organizationId"`
	CurrencyID         id.ID  `json:"currencyId"`
	CurrencyCode       string `json:"currencyCode"`
	CurrencyDecimals   int    `json:"currencyDecimalPlaces"`
	WarehouseID        id.ID  `json:"warehouseId"`
	WarehouseName      string `json:"warehouseName"`
	CashDeskID         *id.ID `json:"cashDeskId,omitempty"`
	PriceTypeID        *id.ID `json:"priceTypeId,omitempty"`
	RetailCustomerID   *id.ID `json:"retailCustomerId,omitempty"`
	RetailCustomerName string `json:"retailCustomerName,omitempty"`
	Active             bool   `json:"active"`
}

// OpenShiftSummary is the active shift snapshot returned to the POS screen.
type OpenShiftSummary struct {
	ID                    id.ID            `json:"id"`
	Number                string           `json:"number"`
	Version               int              `json:"version"`
	PosRegisterID         id.ID            `json:"posRegisterId"`
	OrganizationID        id.ID            `json:"organizationId"`
	CurrencyID            id.ID            `json:"currencyId"`
	CashierID             *id.ID           `json:"cashierId,omitempty"`
	CashierName           string           `json:"cashierName,omitempty"`
	Status                string           `json:"status"`
	OpenedAt              time.Time        `json:"openedAt"`
	OpeningCash           types.MinorUnits `json:"openingCash"`
	ClosingCash           types.MinorUnits `json:"closingCash"`
	LiveCashBalance       types.MinorUnits `json:"liveCashBalance"`
	SalesCash             types.MinorUnits `json:"salesCash"`
	SalesCard             types.MinorUnits `json:"salesCard"`
	SalesSBP              types.MinorUnits `json:"salesSbp"`
	ReturnsCash           types.MinorUnits `json:"returnsCash"`
	ReturnsCard           types.MinorUnits `json:"returnsCard"`
	ReturnsSBP            types.MinorUnits `json:"returnsSbp"`
	WorkOrderCash         types.MinorUnits `json:"workOrderCash"`
	WorkOrderCard         types.MinorUnits `json:"workOrderCard"`
	WorkOrderSBP          types.MinorUnits `json:"workOrderSbp"`
	WorkOrderRefundCash   types.MinorUnits `json:"workOrderRefundCash"`
	WorkOrderRefundCard   types.MinorUnits `json:"workOrderRefundCard"`
	WorkOrderRefundSBP    types.MinorUnits `json:"workOrderRefundSbp"`
	CashIn                types.MinorUnits `json:"cashIn"`
	CashOut               types.MinorUnits `json:"cashOut"`
	TotalCash             types.MinorUnits `json:"totalCash"`
	TotalCard             types.MinorUnits `json:"totalCard"`
	TotalSBP              types.MinorUnits `json:"totalSbp"`
	TotalAmount           types.MinorUnits `json:"totalAmount"`
	ReceiptCount          int              `json:"receiptCount"`
	DraftCount            int              `json:"draftCount"`
}

// ShiftReceiptRow is a compact receipt listing inside an open shift for POS.
type ShiftReceiptRow struct {
	ID                id.ID            `json:"id"`
	Number            string           `json:"number"`
	Date              time.Time        `json:"date"`
	Operation         string           `json:"operation"`
	Posted            bool             `json:"posted"`
	CustomerID        id.ID            `json:"customerId"`
	CustomerName      string           `json:"customerName"`
	WorkOrderID       *id.ID           `json:"workOrderId,omitempty"`
	WorkOrderNumber   string           `json:"workOrderNumber,omitempty"`
	OriginalReceiptID *id.ID           `json:"originalReceiptId,omitempty"`
	TotalAmount       types.MinorUnits `json:"totalAmount"`
	CashAmount        types.MinorUnits `json:"cashAmount"`
	CardAmount        types.MinorUnits `json:"cardAmount"`
	SBPAmount         types.MinorUnits `json:"sbpAmount"`
}

// ShiftCashOpRow is a compact cash operation listing inside an open shift for POS.
type ShiftCashOpRow struct {
	ID        id.ID            `json:"id"`
	Number    string           `json:"number"`
	Date      time.Time        `json:"date"`
	Operation string           `json:"operation"`
	Posted    bool             `json:"posted"`
	Amount    types.MinorUnits `json:"amount"`
}

// OpenShiftForRegister loads the open shift for posRegisterID (or nil if none).
func (r Reader) OpenShiftForRegister(ctx context.Context, posRegisterID id.ID) (*OpenShiftSummary, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var s OpenShiftSummary
	err := q.QueryRow(ctx, `
		SELECT s.id, s.number, s.version, s.pos_register_id, s.organization_id, s.currency_id,
		       s.cashier_id, COALESCE(e.name, ''), s.status, s.opened_at, s.opening_cash
		FROM doc_retail_shifts s
		LEFT JOIN cat_employees e ON e.id = s.cashier_id
		WHERE s.pos_register_id = $1 AND s.status = 'open' AND NOT s.deletion_mark
		LIMIT 1`, posRegisterID).Scan(
		&s.ID, &s.Number, &s.Version, &s.PosRegisterID, &s.OrganizationID, &s.CurrencyID,
		&s.CashierID, &s.CashierName, &s.Status, &s.OpenedAt, &s.OpeningCash,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read open shift for register: %w", err)
	}
	totals, err := r.ComputeShiftTotals(ctx, s.ID, s.OpeningCash)
	if err != nil {
		return nil, err
	}
	drafts, err := r.CountDraftOperations(ctx, s.ID)
	if err != nil {
		return nil, err
	}
	live, err := r.PosCashBalance(ctx, s.OrganizationID, s.PosRegisterID, s.CurrencyID)
	if err != nil {
		return nil, err
	}
	s.ClosingCash = totals.ClosingCash
	s.LiveCashBalance = live
	s.SalesCash, s.SalesCard, s.SalesSBP = totals.SalesCash, totals.SalesCard, totals.SalesSBP
	s.ReturnsCash, s.ReturnsCard, s.ReturnsSBP = totals.ReturnsCash, totals.ReturnsCard, totals.ReturnsSBP
	s.WorkOrderCash, s.WorkOrderCard, s.WorkOrderSBP = totals.WorkOrderCash, totals.WorkOrderCard, totals.WorkOrderSBP
	s.WorkOrderRefundCash, s.WorkOrderRefundCard, s.WorkOrderRefundSBP = totals.WorkOrderRefundCash, totals.WorkOrderRefundCard, totals.WorkOrderRefundSBP
	s.CashIn, s.CashOut = totals.CashIn, totals.CashOut
	s.TotalCash, s.TotalCard, s.TotalSBP = totals.TotalCash, totals.TotalCard, totals.TotalSBP
	s.TotalAmount = totals.TotalAmount
	s.ReceiptCount = totals.ReceiptCount
	s.DraftCount = drafts
	return &s, nil
}

// ShiftReceipts loads recent receipts of a shift for the POS screen.
func (Reader) ShiftReceipts(ctx context.Context, shiftID id.ID) ([]ShiftReceiptRow, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT r.id, r.number, r.date, r.operation, r.posted, r.customer_id, COALESCE(c.name, ''),
		       r.work_order_id, COALESCE(wo.number, ''), r.original_receipt_id,
		       r.total_amount, r.cash_amount, r.card_amount, r.sbp_amount
		FROM doc_retail_receipts r
		LEFT JOIN cat_counterparties c ON c.id = r.customer_id
		LEFT JOIN doc_work_orders wo ON wo.id = r.work_order_id
		WHERE r.shift_id = $1 AND NOT r.deletion_mark
		ORDER BY r.date DESC, r.created_at DESC
		LIMIT 200`, shiftID)
	if err != nil {
		return nil, fmt.Errorf("read shift receipts: %w", err)
	}
	defer rows.Close()
	var list []ShiftReceiptRow
	for rows.Next() {
		var row ShiftReceiptRow
		if err := rows.Scan(
			&row.ID, &row.Number, &row.Date, &row.Operation, &row.Posted, &row.CustomerID, &row.CustomerName,
			&row.WorkOrderID, &row.WorkOrderNumber, &row.OriginalReceiptID,
			&row.TotalAmount, &row.CashAmount, &row.CardAmount, &row.SBPAmount,
		); err != nil {
			return nil, fmt.Errorf("scan shift receipt: %w", err)
		}
		list = append(list, row)
	}
	return list, rows.Err()
}

// ShiftCashOperations loads cash operations of a shift for the POS screen.
func (Reader) ShiftCashOperations(ctx context.Context, shiftID id.ID) ([]ShiftCashOpRow, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT id, number, date, operation, posted, amount
		FROM doc_pos_cash_operations
		WHERE shift_id = $1 AND NOT deletion_mark
		ORDER BY date DESC, created_at DESC
		LIMIT 100`, shiftID)
	if err != nil {
		return nil, fmt.Errorf("read shift cash operations: %w", err)
	}
	defer rows.Close()
	var list []ShiftCashOpRow
	for rows.Next() {
		var row ShiftCashOpRow
		if err := rows.Scan(&row.ID, &row.Number, &row.Date, &row.Operation, &row.Posted, &row.Amount); err != nil {
			return nil, fmt.Errorf("scan shift cash operation: %w", err)
		}
		list = append(list, row)
	}
	return list, rows.Err()
}

// ReceiptReturnableLine returns one line of an original sale receipt with remaining returnable quantity.
type ReceiptReturnableLine struct {
	ItemID             id.ID            `json:"itemId"`
	ItemName           string           `json:"itemName"`
	CharacteristicID   *id.ID           `json:"characteristicId,omitempty"`
	CharacteristicName string           `json:"characteristicName,omitempty"`
	SeriesID           *id.ID           `json:"seriesId,omitempty"`
	SeriesName         string           `json:"seriesName,omitempty"`
	BinID              *id.ID           `json:"binId,omitempty"`
	BinName            string           `json:"binName,omitempty"`
	Unit               string           `json:"unit"`
	SoldQuantity       types.Quantity   `json:"soldQuantity"`
	RemainingQty       types.Quantity   `json:"remainingQuantity"`
	Price              types.MinorUnits `json:"price"`
	VATRateID          *id.ID           `json:"vatRateId,omitempty"`
}

func (Reader) ReturnableLines(ctx context.Context, receiptID id.ID) ([]ReceiptReturnableLine, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		WITH returned AS (
			SELECT g.item_id, g.characteristic_id, g.series_id, g.price, g.vat_rate_id, SUM(g.quantity)::bigint AS qty
			FROM doc_retail_receipts r
			JOIN doc_retail_receipts__goods g ON g.document_id = r.id
			WHERE r.original_receipt_id = $1 AND r.operation = 'return' AND r.posted AND NOT r.deletion_mark
			GROUP BY g.item_id, g.characteristic_id, g.series_id, g.price, g.vat_rate_id
		), sold AS (
			SELECT item_id, characteristic_id, series_id, unit, price, vat_rate_id,
			       CASE WHEN COUNT(DISTINCT bin_id) = 1 AND COUNT(*) = COUNT(bin_id)
			            THEN (ARRAY_AGG(bin_id))[1]
			       END AS bin_id,
			       SUM(quantity)::bigint AS quantity, MIN(line_no) AS line_no
			FROM doc_retail_receipts__goods
			WHERE document_id = $1
			GROUP BY item_id, characteristic_id, series_id, unit, price, vat_rate_id
		)
		SELECT g.item_id, COALESCE(i.name, ''),
		       g.characteristic_id, COALESCE(c.name, ''),
		       g.series_id, COALESCE(s.name, ''),
		       g.bin_id,
		       g.unit, g.quantity,
		       GREATEST(g.quantity - COALESCE(ret.qty, 0), 0)::bigint, g.price, g.vat_rate_id
		FROM sold g
		LEFT JOIN cat_items i ON i.id = g.item_id
		LEFT JOIN cat_item_characteristics c ON c.id = g.characteristic_id
		LEFT JOIN cat_item_series s ON s.id = g.series_id
		LEFT JOIN returned ret
		       ON ret.item_id = g.item_id
		      AND ret.characteristic_id IS NOT DISTINCT FROM g.characteristic_id
		      AND ret.series_id IS NOT DISTINCT FROM g.series_id
		      AND ret.price = g.price
		      AND ret.vat_rate_id IS NOT DISTINCT FROM g.vat_rate_id
		ORDER BY g.line_no`, receiptID)
	if err != nil {
		return nil, fmt.Errorf("read returnable receipt lines: %w", err)
	}
	defer rows.Close()
	var list []ReceiptReturnableLine
	for rows.Next() {
		var l ReceiptReturnableLine
		if err := rows.Scan(
			&l.ItemID, &l.ItemName,
			&l.CharacteristicID, &l.CharacteristicName,
			&l.SeriesID, &l.SeriesName,
			&l.BinID,
			&l.Unit, &l.SoldQuantity, &l.RemainingQty, &l.Price, &l.VATRateID,
		); err != nil {
			return nil, fmt.Errorf("scan returnable receipt line: %w", err)
		}
		list = append(list, l)
	}
	return list, rows.Err()
}

// ActivePosRegisterIDs returns IDs of all active non-deleted KKM cash registers.
// Callers pass these through readaccess.ReadIDs to enforce RLS and FLS.
func (Reader) ActivePosRegisterIDs(ctx context.Context) ([]id.ID, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT id FROM cat_pos_registers WHERE active AND NOT deletion_mark ORDER BY code, name`)
	if err != nil {
		return nil, fmt.Errorf("list active pos registers: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[id.ID])
}

var _ retail.Reader = Reader{}
