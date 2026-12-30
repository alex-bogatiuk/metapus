// Package billing_repo stores only binding and reconciliation evidence.
// The bank receipt remains the single source of the amount received.
package billing_repo

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/billing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/payment_invoice"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

func Guard(ctx context.Context, uid id.ID, invoice bool) error {
	sql := "SELECT EXISTS(SELECT FROM sys_trade_invoice_matches WHERE receipt_id=$1)"
	if invoice {
		sql = "SELECT EXISTS(SELECT FROM sys_trade_invoice_matches WHERE invoice_id=$1) OR EXISTS(SELECT FROM sys_trade_sbp WHERE invoice_id=$1)"
	}
	var linked bool
	if err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, sql, uid).Scan(&linked); err != nil {
		return err
	}
	if linked {
		return billing.Locked()
	}
	return nil
}
func Account(ctx context.Context, d *payment_invoice.Invoice, lock bool) (*id.ID, error) {
	var account *id.ID
	sql := "SELECT sbp_account_id FROM cat_bank_accounts WHERE id=$1 AND owner_id=$2 AND currency_id=$3 AND NOT deletion_mark"
	if lock {
		sql += " FOR SHARE"
	}
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, sql, d.BankAccountID, d.OrganizationID, d.CurrencyID).Scan(&account)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, billing.Conflict()
	}
	return account, err
}
func Request(ctx context.Context, uid id.ID, byRequest bool) (*billing.Request, error) {
	sql := "SELECT invoice_id,request_id,account_id,merchant,amount,coalesce(payment_id,''),payload,state,notified,expires_at,confirmed_at FROM sys_trade_sbp WHERE "
	if byRequest {
		sql += "request_id=$1"
	} else {
		sql += "invoice_id=$1"
	}
	var r billing.Request
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, sql, uid).Scan(&r.Invoice, &r.ID, &r.Account, &r.Merchant, &r.Amount, &r.Payment, &r.Payload, &r.State, &r.Notified, &r.Expires, &r.ConfirmedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &r, err
}
func Load(ctx context.Context, uid id.ID) (billing.Snapshot, error) {
	var snap billing.Snapshot
	r, err := Request(ctx, uid, false)
	if err != nil {
		return snap, err
	}
	snap.Request = r
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `SELECT m.receipt_id,b.amount,b.number,m.request_id,coalesce(m.bank_key,''),coalesce(m.bank_digest,''),m.manual
 FROM sys_trade_invoice_matches m JOIN doc_bank_receipts b ON b.id=m.receipt_id WHERE m.invoice_id=$1 ORDER BY b.date,b.id`, uid)
	if err != nil {
		return snap, err
	}
	defer rows.Close()
	snap.Matches = []billing.Match{}
	for rows.Next() {
		var m billing.Match
		if err = rows.Scan(&m.Receipt, &m.Amount, &m.Number, &m.Request, &m.Key, &m.Digest, &m.Manual); err != nil {
			return snap, err
		}
		m.Reconciled = m.Key != ""
		snap.Matches = append(snap.Matches, m)
	}
	return snap, rows.Err()
}
func Reserve(ctx context.Context, r billing.Request) error {
	_, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, `INSERT INTO sys_trade_sbp(invoice_id,request_id,account_id,merchant,amount,expires_at,state) VALUES($1,$2,$3,$4,$5,$6,'unknown')`, r.Invoice, r.ID, r.Account, r.Merchant, r.Amount, r.Expires)
	return err
}
func Complete(ctx context.Context, r billing.Request) error {
	tag, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, `UPDATE sys_trade_sbp SET payment_id=$2,payload=$3,state=$4,
 confirmed_at=CASE WHEN $4='confirmed' THEN now() END
 WHERE request_id=$1 AND (payment_id IS NULL OR payment_id=$2) AND (payload='' OR payload=$3) AND state IN ('unknown','pending')`, r.ID, r.Payment, r.Payload, r.State)
	if err != nil || tag.RowsAffected() != 1 {
		return billing.Conflict()
	}
	return nil
}
func Notify(ctx context.Context, uid id.ID) error {
	_, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, "UPDATE sys_trade_sbp SET notified=true WHERE request_id=$1 AND NOT notified", uid)
	return err
}
func Link(ctx context.Context, invoice id.ID, m billing.Match, existing bool) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	user := appctx.GetUserID(ctx)
	if existing {
		tag, err := q.Exec(ctx, `UPDATE sys_trade_invoice_matches SET bank_key=$3,bank_digest=$4,manual=$5,matched_by=$6,matched_at=now() WHERE invoice_id=$1 AND receipt_id=$2 AND bank_key IS NULL`, invoice, m.Receipt, m.Key, m.Digest, m.Manual, user)
		if err != nil || tag.RowsAffected() != 1 {
			return billing.Conflict()
		}
		return nil
	}
	_, err := q.Exec(ctx, `INSERT INTO sys_trade_invoice_matches(invoice_id,receipt_id,bank_key,bank_digest,manual,matched_by,request_id) VALUES($1,$2,nullif($3,''),nullif($4,''),$5,$6,$7)`, invoice, m.Receipt, m.Key, m.Digest, m.Manual, user, m.Request)
	if err != nil {
		return billing.Conflict()
	}
	return nil
}

// CheckRebind protects the mapping used to verify an outstanding QR.
func CheckRebind(ctx context.Context, bank id.ID) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	if _, err := q.Exec(ctx, "SELECT id FROM cat_bank_accounts WHERE id=$1 FOR UPDATE", bank); err != nil {
		return err
	}
	var pending bool
	err := q.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sys_trade_sbp s
		JOIN doc_payment_invoices i ON i.id=s.invoice_id
		WHERE i.bank_account_id=$1 AND s.state NOT IN ('expired','canceled')
		AND NOT EXISTS (SELECT FROM sys_trade_invoice_matches m WHERE m.request_id=s.request_id))`, bank).Scan(&pending)
	if err != nil {
		return err
	}
	if pending {
		return billing.Locked()
	}
	return nil
}
