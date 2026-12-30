package retail_repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/pos_register"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/retail_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail/fiscal"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/secretbox"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func (Reader) Connection(ctx context.Context, register id.ID) (fiscal.Connection, error) {
	var c fiscal.Connection
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT fiscal_account_id,acquiring_account_id,fiscal_drive,fiscal_inn,tax_system FROM cat_pos_registers WHERE id=$1 AND active AND NOT deletion_mark`, register).Scan(&c.Account, &c.Bank, &c.Drive, &c.INN, &c.Tax)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, apperror.NewValidation("Касса недоступна")
	}
	return c, err
}

func (r Reader) ProtectRegister(ctx context.Context, p *pos_register.PosRegister) error {
	var busy bool
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM doc_retail_shifts WHERE pos_register_id=p.id AND NOT deletion_mark AND status='open') OR
 (fiscal_drive<>'' AND (fiscal_drive,fiscal_account_id,acquiring_account_id,fiscal_inn,tax_system) IS DISTINCT FROM ($2::text,$3::uuid,$4::uuid,$5::text,$6::text))
 FROM cat_pos_registers p WHERE id=$1 FOR UPDATE`, p.ID, p.FiscalDrive, p.FiscalAccountID, p.AcquiringAccountID, p.FiscalINN, p.TaxSystem).Scan(&busy); err != nil {
		return err
	}
	if busy {
		return apperror.NewValidation("Закройте смену перед изменением кассы. Для замены фискального подключения создайте отдельную кассу")
	}
	return nil
}

func (Reader) Existing(ctx context.Context, key id.ID, hash string) (*id.ID, error) {
	var receipt id.ID
	var prev string
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT receipt_id,fingerprint FROM sys_retail_intents WHERE intent_id=$1`, key).Scan(&receipt, &prev)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if prev != hash {
		return nil, fiscal.Blocked()
	}
	return &receipt, nil
}
func (Reader) Load(ctx context.Context, uid id.ID) (fiscal.Intent, error) {
	var i fiscal.Intent
	var req, res []byte
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT request,result,revision FROM sys_retail_intents WHERE receipt_id=$1 FOR UPDATE`, uid).Scan(&req, &res, &i.Revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return i, fiscal.Blocked()
	}
	if err != nil {
		return i, err
	}
	req, err = secretbox.Open(req)
	if err != nil {
		return i, err
	}
	if err = json.Unmarshal(req, &i.Request); err != nil {
		return i, err
	}
	return i, json.Unmarshal(res, &i.Result)
}

func (Reader) Save(ctx context.Context, i fiscal.Intent, action, hash string) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var redirect []byte
	if i.Redirect != "" {
		sealed, err := secretbox.Seal([]byte(i.Redirect))
		if err != nil {
			return err
		}
		redirect = sealed
		i.Redirect = ""
	}
	result, err := json.Marshal(i.Result)
	if err != nil {
		return err
	}
	number := ""
	if i.Document != nil {
		number = i.Document.Number
	}
	if i.Revision == 0 {
		raw, err := json.Marshal(i.Request)
		if err != nil {
			return err
		}
		raw, err = secretbox.Seal(raw)
		if err != nil {
			return err
		}
		tag, err := q.Exec(ctx, `INSERT INTO sys_retail_intents(receipt_id,intent_id,pos_register_id,fingerprint,request,result,fiscal_drive,document_number,bank_ref)
 VALUES($1,$2,$3,$4,$5,$6,$7,NULLIF($8,''),NULLIF($9,'')) ON CONFLICT DO NOTHING`, i.Receipt, i.Intent, i.Register, hash, raw, result, i.Drive, number, i.BankRef)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fiscal.Blocked()
		}
	} else {
		tag, err := q.Exec(ctx, `UPDATE sys_retail_intents SET result=$3, revision=revision+1,finished=$4,document_number=NULLIF($5,''),bank_ref=NULLIF($6,''),redirect_enc=$7 WHERE receipt_id=$1 AND revision=$2 AND NOT finished`, i.Receipt, i.Revision, result, i.Finished(), number, i.BankRef, redirect)
		if err != nil {
			return fmt.Errorf("save retail result: %w", err)
		}
		if tag.RowsAffected() != 1 {
			return fiscal.Blocked()
		}
	}
	_, err = q.Exec(ctx, `INSERT INTO sys_retail_evidence(receipt_id,revision,actor,action,result) VALUES($1,$2,$3,$4,$5)`, i.Receipt, i.Revision+1, appctx.GetUserID(ctx), action, result)
	return err
}

type Entry struct {
	fiscal.Result
	ReceiptID id.ID     `json:"receiptId"`
	Revision  int64     `json:"revision"`
	Action    string    `json:"action"`
	Actor     string    `json:"actor"`
	At        time.Time `json:"at"`
}

func (Reader) Entries(ctx context.Context, shift, receipt id.ID) ([]Entry, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
 SELECT d.id,e.revision,e.action,e.actor,e.recorded_at,CASE WHEN $2::uuid IS NULL THEN i.result ELSE e.result END, CASE WHEN $2::uuid IS NULL THEN i.redirect_enc END
 FROM doc_retail_receipts d JOIN sys_retail_intents i ON i.receipt_id=d.id JOIN sys_retail_evidence e ON e.receipt_id=d.id
 WHERE ($1::uuid IS NULL OR d.shift_id=$1) AND (($2::uuid IS NULL AND e.revision=i.revision) OR d.id=$2) ORDER BY e.recorded_at DESC`, nullableID(shift), nullableID(receipt))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := make([]Entry, 0, 16)
	for rows.Next() {
		var e Entry
		var raw, redirect []byte
		if err := rows.Scan(&e.ReceiptID, &e.Revision, &e.Action, &e.Actor, &e.At, &raw, &redirect); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &e.Result); err != nil {
			return nil, err
		}
		if len(redirect) > 0 {
			data, err := secretbox.Open(redirect)
			if err != nil {
				return nil, err
			}
			e.Redirect = string(data)
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}
func nullableID(v id.ID) *id.ID {
	if id.IsNil(v) {
		return nil
	}
	return &v
}

func (Reader) Snapshot(ctx context.Context, d *retail_receipt.RetailReceipt, req *fiscal.Request) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var cashier string
	if err := q.QueryRow(ctx, `SELECT COALESCE(e.name,'') FROM doc_retail_shifts s LEFT JOIN cat_employees e ON e.id=s.cashier_id AND NOT e.deletion_mark WHERE s.id=$1 AND s.posted AND NOT s.deletion_mark`, d.ShiftID).Scan(&cashier); err != nil {
		return err
	}
	if cashier == "" {
		return apperror.NewValidation("Укажите кассира при открытии смены")
	}
	req.Cashier = cashier
	req.Warehouse = d.WarehouseID
	req.WorkOrder = d.WorkOrderID
	if d.Operation.IsWorkOrder() {
		var allowed bool
		var number string
		err := q.QueryRow(ctx, `SELECT w.number,NOT EXISTS (SELECT 1 FROM cat_items it WHERE (NOT it.unmarked_retail OR it.marking_group<>'') AND it.id IN (
 SELECT item_id FROM doc_work_orders__goods WHERE document_id=w.id UNION ALL SELECT item_id FROM doc_work_orders__materials WHERE document_id=w.id))
 AND NOT EXISTS (SELECT 1 FROM doc_retail_receipts x JOIN sys_retail_intents i ON i.receipt_id=x.id WHERE x.work_order_id=w.id AND NOT i.finished)
 FROM doc_work_orders w WHERE w.id=$1`, d.WorkOrderID).Scan(&number, &allowed)
		if err != nil {
			return err
		}
		if !allowed {
			return apperror.NewValidation("Проверьте маркировку деталей и незавершённые расчёты по наряду")
		}
		method := 7
		if d.SettlementKind == settlements.Advance {
			method = 3
		}
		req.Lines = []fiscal.Line{{Label: "Расчёт по заказ-наряду " + number, Quantity: types.Quantity(types.QuantityScale), Price: d.TotalAmount, Amount: d.TotalAmount, Method: method, Object: 10, Unit: "шт"}}
	} else {
		rows, err := q.Query(ctx, `SELECT it.name,(it.unmarked_retail AND it.marking_group=''),v.percent,v.exempt FROM doc_retail_receipts__goods g JOIN cat_items it ON it.id=g.item_id LEFT JOIN cat_vat_rates v ON v.id=g.vat_rate_id WHERE g.document_id=$1 ORDER BY g.line_no`, d.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		req.Lines = make([]fiscal.Line, 0, len(d.Goods))
		for rows.Next() {
			var name string
			var unmarked bool
			var rate *int
			var exempt *bool
			if err := rows.Scan(&name, &unmarked, &rate, &exempt); err != nil {
				return err
			}
			g := d.Goods[len(req.Lines)]
			if g.ItemKind == "goods" && !unmarked {
				return apperror.NewValidation("Разрешены только товары, проверенные на отсутствие обязательной маркировки")
			}
			l := fiscal.Line{Label: name, Unit: g.Unit, Price: g.Price, Amount: g.Total, Quantity: g.Quantity, Method: 4, Object: 1}
			switch g.ItemKind {
			case "work":
				l.Object = 3
			case "service":
				l.Object = 4
			}
			if rate != nil && exempt != nil && !*exempt && d.VATMode != "none" {
				if *rate%10000 != 0 {
					return apperror.NewValidation("Неподдерживаемая ставка НДС")
				}
				l.VAT = new(*rate / 10000)
			}
			if g.Total <= 0 || g.Total != g.Amount {
				return apperror.NewValidation("Касса поддерживает положительные цены с включённым НДС или без НДС")
			}
			req.Lines = append(req.Lines, l)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(req.Lines) != len(d.Goods) || len(req.Lines) > 100 {
			return apperror.NewValidation("Проверьте состав чека. Допускается не более 100 позиций")
		}
	}
	if !d.Operation.IsRefund() {
		return nil
	}
	if d.OriginalReceiptID == nil {
		return apperror.NewValidation("Укажите чек исходной оплаты")
	}
	var bank string
	var allowed bool
	err := q.QueryRow(ctx, `SELECT COALESCE(i.bank_ref,''),o.posted AND NOT o.deletion_mark AND i.finished AND o.pos_register_id=$2 AND o.customer_id=$3 AND o.operation=$4 AND o.work_order_id IS NOT DISTINCT FROM $5::uuid
 AND o.cash_amount >= $6 + COALESCE(prev.cash,0) AND o.card_amount >= $7 + COALESCE(prev.card,0)
 AND NOT EXISTS (
 SELECT 1 FROM doc_retail_receipts__goods g WHERE g.document_id=$8 GROUP BY g.item_id,g.characteristic_id,g.series_id,g.price,g.vat_rate_id HAVING SUM(g.quantity)>
 COALESCE((SELECT SUM(s.quantity) FROM doc_retail_receipts__goods s WHERE s.document_id=o.id AND s.item_id=g.item_id AND s.characteristic_id IS NOT DISTINCT FROM g.characteristic_id AND s.series_id IS NOT DISTINCT FROM g.series_id AND s.price=g.price AND s.vat_rate_id IS NOT DISTINCT FROM g.vat_rate_id),0)-
 COALESCE((SELECT SUM(s.quantity) FROM doc_retail_receipts__goods s JOIN doc_retail_receipts x ON x.id=s.document_id WHERE x.original_receipt_id=o.id AND x.posted AND s.item_id=g.item_id AND s.characteristic_id IS NOT DISTINCT FROM g.characteristic_id AND s.series_id IS NOT DISTINCT FROM g.series_id AND s.price=g.price AND s.vat_rate_id IS NOT DISTINCT FROM g.vat_rate_id),0))
 FROM doc_retail_receipts o JOIN sys_retail_intents i ON i.receipt_id=o.id
 CROSS JOIN LATERAL (SELECT SUM(x.cash_amount) cash,SUM(x.card_amount) card FROM doc_retail_receipts x WHERE x.original_receipt_id=o.id AND x.posted) prev WHERE o.id=$1 FOR UPDATE OF o`, d.OriginalReceiptID, d.PosRegisterID, d.CustomerID, originalOperation(d.Operation), d.WorkOrderID, d.CashAmount, d.CardAmount, d.ID).Scan(&bank, &allowed)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (!allowed || d.CardAmount > 0 && bank == "") {
		return apperror.NewValidation("Проверьте исходный чек, цены и доступный остаток по каждому способу оплаты")
	}
	req.OriginalPayment = bank
	return err
}
func originalOperation(op retail.ReceiptOperation) retail.ReceiptOperation {
	if op == retail.OperationWorkOrderRefund {
		return retail.OperationWorkOrderPayment
	}
	return retail.OperationSale
}

// GuardLocal also protects a connected sale against refund through a different,
// accounting-only register, including the direct document posting route.
func (Reader) GuardLocal(ctx context.Context, d *retail_receipt.RetailReceipt) error {
	var blocked bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT
 EXISTS(SELECT FROM cat_items it WHERE it.marking_group<>'' AND it.id IN (
 SELECT item_id FROM doc_work_orders__goods WHERE document_id=$4 UNION ALL SELECT item_id FROM doc_work_orders__materials WHERE document_id=$4)) OR
 EXISTS(SELECT 1 FROM cat_pos_registers WHERE id=$1 AND fiscal_drive<>'') OR
 EXISTS(SELECT 1 FROM sys_retail_intents WHERE receipt_id=$2 OR receipt_id=$3) OR
 EXISTS(SELECT 1 FROM sys_retail_intents i JOIN doc_retail_receipts x ON x.id=i.receipt_id WHERE x.work_order_id=$4 AND (NOT i.finished OR $5 AND x.posted))`, d.PosRegisterID, d.ID, d.OriginalReceiptID, d.WorkOrderID, d.Operation.IsRefund()).Scan(&blocked)
	if err != nil {
		return err
	}
	if blocked || d.Operation == retail.OperationWorkOrderRefund && d.OriginalReceiptID != nil {
		return fiscal.Blocked()
	}
	return nil
}
func (Reader) GuardShift(ctx context.Context, shift id.ID) error {
	var blocked bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sys_retail_intents i JOIN doc_retail_receipts d ON d.id=i.receipt_id WHERE d.shift_id=$1 AND (NOT i.finished OR d.posted IS DISTINCT FROM (i.result->>'applied')::boolean))`, shift).Scan(&blocked)
	if err != nil {
		return err
	}
	if blocked {
		return fiscal.Blocked()
	}
	return nil
}

// GuardWorkOrder shares the order row lock with checkout. Read pending intents
// in a new statement after waiting, so a concurrent checkout is visible.
func (r Reader) GuardWorkOrder(ctx context.Context, uid id.ID) error {
	if _, err := r.LockWorkOrder(ctx, uid); err != nil {
		return err
	}
	var busy bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT EXISTS (
 SELECT 1 FROM doc_retail_receipts d JOIN sys_retail_intents i ON i.receipt_id=d.id
 WHERE d.work_order_id=$1 AND NOT i.finished)`, uid).Scan(&busy)
	if err != nil {
		return err
	}
	if busy {
		return fiscal.Blocked()
	}
	return nil
}
