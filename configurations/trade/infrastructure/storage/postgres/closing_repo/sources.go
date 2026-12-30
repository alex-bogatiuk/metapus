package closing_repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// GoodsIssueData is the subset of doc_goods_issues needed to build a PrimarySnapshot.
type GoodsIssueData struct {
	ID             id.ID
	Number         string
	Date           time.Time
	Posted         bool
	DeletionMark   bool
	OrganizationID *id.ID
	CustomerID     id.ID
	PayerID        *id.ID
	ContractID     *id.ID
	CurrencyID     id.ID
	VATMode        vat.Mode
	Lines          []GoodsIssueRow
}

type GoodsIssueRow struct {
	LineNo    int
	ItemID    id.ID
	ItemKind  item.Kind
	Unit      string
	Quantity  types.Quantity
	Price     types.MinorUnits
	Amount    types.MinorUnits
	VATRateID *id.ID
	VATAmount types.MinorUnits
	Total     types.MinorUnits
}

// WorkOrderData is the subset of doc_work_orders needed to build a PrimarySnapshot.
type WorkOrderData struct {
	ID             id.ID
	Number         string
	Date           time.Time
	Posted         bool
	DeletionMark   bool
	Status         state.Status
	ClosedAt       *time.Time
	OrganizationID *id.ID
	CustomerID     id.ID
	PayerID        *id.ID
	ContractID     *id.ID
	CurrencyID     id.ID
	VATMode        vat.Mode
	Works          []GoodsIssueRow
	Goods          []GoodsIssueRow
	Materials      []IncludedMaterialRow
}

type IncludedMaterialRow struct {
	WorkCode int
	ItemID   id.ID
	Quantity types.Quantity
}

// SalesCorrectionData holds doc_sales_corrections with stored before/after rows.
type SalesCorrectionData struct {
	ID             id.ID
	Number         string
	Date           time.Time
	Posted         bool
	DeletionMark   bool
	GoodsIssueID   id.ID
	OrganizationID *id.ID
	CustomerID     id.ID
	PayerID        *id.ID
	ContractID     *id.ID
	CurrencyID     id.ID
	VATMode        vat.Mode
	Lines          []SalesCorrectionRow
}

type SalesCorrectionRow struct {
	LineNo       int
	SourceLine   *int
	ItemID       id.ID
	ItemKind     item.Kind
	Unit         string
	OldQuantity  types.Quantity
	Quantity     types.Quantity
	OldPrice     types.MinorUnits
	Price        types.MinorUnits
	OldAmount    types.MinorUnits
	Amount       types.MinorUnits
	OldVATRateID *id.ID
	VATRateID    *id.ID
	OldVATAmount types.MinorUnits
	VATAmount    types.MinorUnits
	OldTotal     types.MinorUnits
	Total        types.MinorUnits
}

// SalesReturnData holds doc_sales_returns rows.
type SalesReturnData struct {
	ID             id.ID
	Number         string
	Date           time.Time
	Posted         bool
	DeletionMark   bool
	GoodsIssueID   id.ID
	OrganizationID *id.ID
	CustomerID     id.ID
	PayerID        *id.ID
	ContractID     *id.ID
	CurrencyID     id.ID
	VATMode        vat.Mode
	Lines          []SalesReturnRow
}

type SalesReturnRow struct {
	LineNo     int
	SourceLine *int
	ItemID     id.ID
	Unit       string
	Quantity   types.Quantity
	Price      types.MinorUnits
	Amount     types.MinorUnits
	VATRateID  *id.ID
	VATAmount  types.MinorUnits
	Total      types.MinorUnits
}

// LoadGoodsIssue reads a GoodsIssue header and goods rows (caller must check readaccess first).
func LoadGoodsIssue(ctx context.Context, docID id.ID) (*GoodsIssueData, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var out GoodsIssueData
	err := q.QueryRow(ctx, `SELECT id, number, date, posted, deletion_mark, organization_id, customer_id, payer_id, contract_id, currency_id, vat_mode
		FROM doc_goods_issues WHERE id = $1`, docID).Scan(
		&out.ID, &out.Number, &out.Date, &out.Posted, &out.DeletionMark,
		&out.OrganizationID, &out.CustomerID, &out.PayerID, &out.ContractID, &out.CurrencyID, &out.VATMode,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperror.NewNotFound("GoodsIssue", docID.String())
	}
	if err != nil {
		return nil, fmt.Errorf("load goods issue for closing: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT line_no, item_id, item_kind, unit, quantity, price, amount, vat_rate_id, vat_amount, total
		FROM doc_goods_issues__goods WHERE document_id = $1 ORDER BY line_no`, docID)
	if err != nil {
		return nil, fmt.Errorf("load goods issue lines for closing: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var r GoodsIssueRow
		if err := rows.Scan(&r.LineNo, &r.ItemID, &r.ItemKind, &r.Unit, &r.Quantity, &r.Price, &r.Amount, &r.VATRateID, &r.VATAmount, &r.Total); err != nil {
			return nil, err
		}
		out.Lines = append(out.Lines, r)
	}
	return &out, rows.Err()
}

// LoadWorkOrder reads a WorkOrder header, works, goods and included materials (caller must check readaccess first).
func LoadWorkOrder(ctx context.Context, docID id.ID) (*WorkOrderData, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var out WorkOrderData
	err := q.QueryRow(ctx, `SELECT id, number, date, posted, deletion_mark, status, closed_at, organization_id, customer_id, payer_id, contract_id, currency_id, vat_mode
		FROM doc_work_orders WHERE id = $1`, docID).Scan(
		&out.ID, &out.Number, &out.Date, &out.Posted, &out.DeletionMark, &out.Status, &out.ClosedAt,
		&out.OrganizationID, &out.CustomerID, &out.PayerID, &out.ContractID, &out.CurrencyID, &out.VATMode,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperror.NewNotFound("WorkOrder", docID.String())
	}
	if err != nil {
		return nil, fmt.Errorf("load work order for closing: %w", err)
	}
	wRows, err := q.Query(ctx, `SELECT line_no, item_id, item_kind, unit, quantity, price, amount, vat_rate_id, vat_amount, total
		FROM doc_work_orders__works WHERE document_id = $1 ORDER BY line_no`, docID)
	if err != nil {
		return nil, fmt.Errorf("load work order works for closing: %w", err)
	}
	defer wRows.Close()
	for wRows.Next() {
		var r GoodsIssueRow
		if err := wRows.Scan(&r.LineNo, &r.ItemID, &r.ItemKind, &r.Unit, &r.Quantity, &r.Price, &r.Amount, &r.VATRateID, &r.VATAmount, &r.Total); err != nil {
			return nil, err
		}
		out.Works = append(out.Works, r)
	}
	if err := wRows.Err(); err != nil {
		return nil, err
	}

	gRows, err := q.Query(ctx, `SELECT line_no, item_id, unit, quantity, price, amount, vat_rate_id, vat_amount, total
		FROM doc_work_orders__goods WHERE document_id = $1 ORDER BY line_no`, docID)
	if err != nil {
		return nil, fmt.Errorf("load work order goods for closing: %w", err)
	}
	defer gRows.Close()
	for gRows.Next() {
		var r GoodsIssueRow
		r.ItemKind = item.Goods
		if err := gRows.Scan(&r.LineNo, &r.ItemID, &r.Unit, &r.Quantity, &r.Price, &r.Amount, &r.VATRateID, &r.VATAmount, &r.Total); err != nil {
			return nil, err
		}
		out.Goods = append(out.Goods, r)
	}
	if err := gRows.Err(); err != nil {
		return nil, err
	}

	mRows, err := q.Query(ctx, `SELECT work_code, item_id, quantity
		FROM doc_work_orders__materials WHERE document_id = $1 ORDER BY line_no`, docID)
	if err != nil {
		return nil, fmt.Errorf("load work order materials for closing: %w", err)
	}
	defer mRows.Close()
	for mRows.Next() {
		var m IncludedMaterialRow
		if err := mRows.Scan(&m.WorkCode, &m.ItemID, &m.Quantity); err != nil {
			return nil, err
		}
		out.Materials = append(out.Materials, m)
	}
	return &out, mRows.Err()
}

// LoadSalesCorrection reads doc_sales_corrections with its stored old/new line values.
func LoadSalesCorrection(ctx context.Context, docID id.ID) (*SalesCorrectionData, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var out SalesCorrectionData
	err := q.QueryRow(ctx, `SELECT id, number, date, posted, deletion_mark, goods_issue_id, organization_id, customer_id, payer_id, contract_id, currency_id, vat_mode
		FROM doc_sales_corrections WHERE id = $1`, docID).Scan(
		&out.ID, &out.Number, &out.Date, &out.Posted, &out.DeletionMark, &out.GoodsIssueID,
		&out.OrganizationID, &out.CustomerID, &out.PayerID, &out.ContractID, &out.CurrencyID, &out.VATMode,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperror.NewNotFound("SalesCorrection", docID.String())
	}
	if err != nil {
		return nil, fmt.Errorf("load sales correction for closing: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT line_no, source_line, item_id, item_kind, unit,
		old_quantity, quantity, old_price, price, old_amount, amount,
		old_vat_rate_id, vat_rate_id, old_vat_amount, vat_amount, old_total, total
		FROM doc_sales_corrections__goods WHERE document_id = $1 ORDER BY line_no`, docID)
	if err != nil {
		return nil, fmt.Errorf("load sales correction lines for closing: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var r SalesCorrectionRow
		if err := rows.Scan(&r.LineNo, &r.SourceLine, &r.ItemID, &r.ItemKind, &r.Unit,
			&r.OldQuantity, &r.Quantity, &r.OldPrice, &r.Price, &r.OldAmount, &r.Amount,
			&r.OldVATRateID, &r.VATRateID, &r.OldVATAmount, &r.VATAmount, &r.OldTotal, &r.Total); err != nil {
			return nil, err
		}
		out.Lines = append(out.Lines, r)
	}
	return &out, rows.Err()
}

// LoadSalesReturn reads doc_sales_returns header and return rows.
func LoadSalesReturn(ctx context.Context, docID id.ID) (*SalesReturnData, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var out SalesReturnData
	err := q.QueryRow(ctx, `SELECT id, number, date, posted, deletion_mark, goods_issue_id, organization_id, customer_id, payer_id, contract_id, currency_id, vat_mode
		FROM doc_sales_returns WHERE id = $1`, docID).Scan(
		&out.ID, &out.Number, &out.Date, &out.Posted, &out.DeletionMark, &out.GoodsIssueID,
		&out.OrganizationID, &out.CustomerID, &out.PayerID, &out.ContractID, &out.CurrencyID, &out.VATMode,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperror.NewNotFound("SalesReturn", docID.String())
	}
	if err != nil {
		return nil, fmt.Errorf("load sales return for closing: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT line_no, source_line, item_id, unit, quantity, price, amount, vat_rate_id, vat_amount, total
		FROM doc_sales_returns__goods WHERE document_id = $1 ORDER BY line_no`, docID)
	if err != nil {
		return nil, fmt.Errorf("load sales return lines for closing: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var r SalesReturnRow
		if err := rows.Scan(&r.LineNo, &r.SourceLine, &r.ItemID, &r.Unit, &r.Quantity, &r.Price, &r.Amount, &r.VATRateID, &r.VATAmount, &r.Total); err != nil {
			return nil, err
		}
		out.Lines = append(out.Lines, r)
	}
	return &out, rows.Err()
}
