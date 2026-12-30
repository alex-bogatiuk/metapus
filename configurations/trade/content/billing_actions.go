package content

import (
	"context"
	"encoding/base64"
	"strconv"
	"time"

	"github.com/skip2/go-qrcode"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/billing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/payment_invoice"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/clientbank"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/retailcloud"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/billing_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/audit"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/operation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type billParams struct {
	Version int    `json:"invoiceVersion,omitempty" meta:"label:Версия счёта" binding:"min=0"`
	Invoice id.ID  `json:"invoiceId" meta:"label:Счёт на оплату,ref:payment_invoice" binding:"required"`
	File    string `json:"statement,omitempty" meta:"label:Выписка" binding:"omitempty,max=700000"`
	Row     int    `json:"row,omitempty" meta:"label:Поручение" binding:"min=0,max=500"`
	Manual  bool   `json:"manual,omitempty" meta:"label:Сверено вручную"`
}
type matchView struct {
	Receipt    id.ID  `json:"receiptId"`
	Number     string `json:"number"`
	Amount     string `json:"amount"`
	Reconciled bool   `json:"reconciled"`
	Manual     bool   `json:"manual"`
}

func billAmount(n types.MinorUnits) string { return strconv.FormatInt(int64(n), 10) }

type billView struct {
	Version  int             `json:"invoiceVersion"`
	Number   string          `json:"number"`
	Basis    entity.TypedRef `json:"basis"`
	Amount   string          `json:"amount"`
	Paid     string          `json:"paid"`
	State    string          `json:"state"`
	Link     string          `json:"link"`
	QR       string          `json:"qr"`
	Notified bool            `json:"notified"`
	Matches  []matchView     `json:"matches"`
}

func billRead(ctx context.Context, v *payment_invoice.Invoice, lock bool) (billing.Snapshot, error) {
	var empty billing.Snapshot
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return empty, billing.Conflict()
	}
	if err := reads.RequireFields(ctx, "payment_invoice", "number", "date", "posted", "amount", "basis", "organization_id", "bank_account_id", "counterparty_id", "contract_id", "currency_id", "purpose"); err != nil {
		return empty, err
	}
	if err := invoiceAccess(ctx, v); err != nil {
		return empty, err
	}
	if !v.Posted || v.DeletionMark {
		return empty, apperror.NewValidation("Проведите счёт перед оплатой")
	}
	if allowed, err := (settlementReaders{}).MayReadSettlements(ctx, settlements.Customers, *v.OrganizationID); err != nil || !allowed {
		return empty, apperror.NewForbidden("Нет доступа к расчётам")
	}
	if err := reads.RequireFields(ctx, "bank_receipt", "number", "amount", "organization_id", "currency_id", "counterparty_id", "bank_account_id", "basis", "contract_id", "posted", "allocation.amount"); err != nil {
		return empty, err
	}
	s, err := billing_repo.Load(ctx, v.ID)
	if err != nil {
		return empty, err
	}
	if r := s.Request; r != nil && s.Paid() < v.Amount && r.State != billing.Expired && r.State != billing.Canceled {
		if err := reads.RequireFields(ctx, "bank_account", "sbp_account_id"); err != nil {
			return empty, err
		}
		account, err := billing_repo.Account(ctx, v, lock)
		if err != nil {
			return empty, err
		}
		if account == nil || *account != r.Account {
			return empty, billing.Conflict()
		}
		if err := retailcloud.CheckSBPBinding(ctx, *r, lock); err != nil {
			return empty, err
		}
	}
	for _, m := range s.Matches {
		if err := accessRecord(ctx, "bank_receipt", m.Receipt, "number", "amount"); err != nil {
			return empty, err
		}
	}
	return s, nil
}
func printBill(ctx context.Context, v *payment_invoice.Invoice, p *security.FieldPolicy) (*printing.PrintData, error) {
	if !permitted(ctx, "processing:invoice_payments:run") {
		return nil, apperror.NewForbidden("Нет доступа к оплатам")
	}
	s, err := billRead(ctx, v, false)
	if err != nil {
		return nil, err
	}
	return printforms.PaymentInvoice(ctx, v, p, s)
}
func (d billingDesk) load(ctx context.Context, p billParams, lock bool) (*payment_invoice.Invoice, billing.Snapshot, error) {
	v, err := d.invoices.ReadForProcessing(ctx, _billing, p.Invoice, lock)
	if err != nil {
		return nil, billing.Snapshot{}, err
	}
	if (lock || p.Version != 0) && v.Version != p.Version {
		return nil, billing.Snapshot{}, apperror.NewValidation("Редакция счёта изменилась. Обновите расчёты")
	}
	s, err := billRead(ctx, v, lock)
	return v, s, err
}
func (d billingDesk) view(ctx context.Context, p billParams) (processing.Result, error) {
	v, s, err := d.load(ctx, p, false)
	if err != nil {
		return processing.Result{}, err
	}
	out := billView{Version: v.Version, Number: v.Number, Basis: v.Basis, Amount: billAmount(v.Amount), Paid: billAmount(s.Paid()), State: "issued", Matches: make([]matchView, len(s.Matches))}
	for j, m := range s.Matches {
		out.Matches[j] = matchView{m.Receipt, m.Number, billAmount(m.Amount), m.Reconciled, m.Manual}
	}
	if r := s.Request; r != nil {
		out.State, out.Notified = r.State, r.Notified
		out.Link = r.Link(time.Now())
		if out.Link != "" {
			png, err := qrcode.Encode(out.Link, qrcode.Medium, 384)
			if err != nil {
				return processing.Result{}, err
			}
			out.QR = base64.StdEncoding.EncodeToString(png)
		} else if out.State == billing.Pending {
			out.State = "check"
		}
	}
	if out.Paid == out.Amount {
		out.State = "paid"
	}
	return processing.Output("Расчёты по счёту", out)
}

func (d billingDesk) dispatchSBP(ctx context.Context, run operation.Run[billParams]) (processing.Result, error) {
	p := run.Options
	tx := postgres.MustGetTxManager(ctx)
	var bank retailcloud.SBP
	var r billing.Request
	var create bool
	err := tx.RunInTransaction(ctx, func(ctx context.Context) error {
		if err := security.GetDataScope(ctx).CanMutate(); err != nil {
			return err
		}
		v, s, err := d.load(ctx, p, true)
		if err != nil {
			return err
		}
		reads, _ := readaccess.FromContext(ctx)
		if err = reads.RequireFields(ctx, "bank_account", "sbp_account_id"); err != nil {
			return err
		}
		account, err := billing_repo.Account(ctx, v, true)
		if err != nil {
			return err
		}
		if account == nil {
			return apperror.NewValidation("Выберите подключение СБП в банковском счёте")
		}
		bank, err = retailcloud.ConnectSBP(ctx, *account)
		if err != nil {
			return err
		}
		if s.Request != nil {
			r = *s.Request
			if r.Account != *account || r.Merchant != bank.Merchant() {
				return billing.Conflict()
			}
			return nil
		}
		due := v.Amount - s.Paid()
		if err = d.available(ctx, v, due); err != nil {
			return err
		}
		if due < 1000 {
			return apperror.NewValidation("Минимальная сумма СБП Т-Банка — 10 ₽")
		}
		create = true
		r = billing.Request{Invoice: v.ID, ID: id.New(), Account: *account, Merchant: bank.Merchant(), Amount: due, Expires: time.Now().UTC().Add(20 * time.Minute).Truncate(time.Second)}
		return billing_repo.Reserve(ctx, r)
	})
	if err != nil || r.Terminal() {
		return processing.Result{Message: "Проверка завершена"}, err
	}
	result, err := bank.Execute(ctx, r, create)
	if err != nil {
		return processing.Result{}, err
	}
	err = tx.RunInTransaction(ctx, func(ctx context.Context) error {
		v, s, err := d.load(ctx, p, true)
		if err != nil {
			return err
		}
		account, err := billing_repo.Account(ctx, v, true)
		if err != nil {
			return err
		}
		if account == nil || *account != r.Account || s.Request == nil || s.Request.ID != r.ID {
			return billing.Conflict()
		}
		if s.Request.Terminal() {
			return nil
		}
		return billing_repo.Complete(ctx, result)
	})
	return processing.Result{Message: "Статус СБП проверен"}, err
}

type statementRow struct {
	Number string `json:"number"`
	Date   string `json:"date"`
	Amount string `json:"amount"`
	Status string `json:"status"`
}
type statementView struct {
	Rows []statementRow `json:"rows"`
}
type statement struct {
	lines               []billing.Line
	account, org, payer string
	issued              time.Time
}

func readStatement(ctx context.Context, v *payment_invoice.Invoice, p billParams) (statement, error) {
	var b statement
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return b, err
	}
	date := v.Date.In(loc)
	b.issued = time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, loc)
	b.lines, err = clientbank.Parse(p.File, loc)
	if err != nil {
		return b, err
	}
	reads, _ := readaccess.FromContext(ctx)
	for _, key := range []string{"counterparty", "organization"} {
		if err := reads.RequireFields(ctx, key, "inn"); err != nil {
			return b, err
		}
	}
	for k, uid := range map[string]id.ID{"organization": *v.OrganizationID, "counterparty": v.CounterpartyID, "bank_account": v.BankAccountID} {
		row, err := reads.ReadOne(ctx, k, uid)
		if err != nil {
			return b, err
		}
		switch k {
		case "organization":
			b.org = stringField(row.Fields, "inn")
		case "counterparty":
			b.payer = stringField(row.Fields, "inn")
		case "bank_account":
			b.account = stringField(row.Fields, "accountNumber")
		}
	}
	for _, line := range b.lines {
		if line.Account != b.account || line.RecipientINN != b.org {
			return b, billing.Conflict()
		}
	}
	return b, nil
}
func (d billingDesk) preview(ctx context.Context, p billParams) (processing.Result, error) {
	v, s, err := d.load(ctx, p, false)
	if err != nil {
		return processing.Result{}, err
	}
	b, err := readStatement(ctx, v, p)
	if err != nil {
		return processing.Result{}, err
	}
	list := statementView{Rows: make([]statementRow, 0, len(b.lines))}
	for _, l := range b.lines {
		m, err := s.Resolve(&l, false, v.Number, b.account, b.org, b.payer)
		status := "match"
		if err != nil {
			status = "conflict"
			if paired, e := s.Resolve(&l, true, v.Number, b.account, b.org, b.payer); e == nil {
				m = paired
				status = "manual"
			}
		} else if m != nil && m.Reconciled {
			status = "done"
		}
		if l.Date.Before(b.issued) || m == nil && l.Amount > v.Amount-s.Paid() {
			status = "conflict"
		}
		list.Rows = append(list.Rows, statementRow{l.Number, l.Date.Format("02.01.2006"), billAmount(l.Amount), status})
	}
	return processing.Output("Сверьте поступления", list)
}
func (d billingDesk) settle(ctx context.Context, p billParams) (processing.Result, error) {
	var empty processing.Result
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return empty, err
	}
	if !permitted(ctx, "document:bank_receipt:create") || !permitted(ctx, "document:bank_receipt:post") {
		return empty, apperror.NewForbidden("Нет права проведения поступления")
	}
	v, s, err := d.load(ctx, p, true)
	if err != nil {
		return empty, err
	}
	var b statement
	var line *billing.Line
	if p.File != "" {
		b, err = readStatement(ctx, v, p)
		if err != nil {
			return empty, err
		}
		if p.Row < 1 || p.Row > len(b.lines) {
			return empty, billing.Conflict()
		}
		line = &b.lines[p.Row-1]
		if line.Date.Before(b.issued) {
			return empty, billing.Conflict()
		}
	} else if p.Row != 0 || p.Manual {
		return empty, billing.Conflict()
	}
	prior, err := s.Resolve(line, p.Manual, v.Number, b.account, b.org, b.payer)
	if err != nil {
		return empty, err
	}
	m := billing.Match{Manual: p.Manual}
	if line != nil {
		m.Key, m.Digest, m.Amount = line.Key, line.Digest, line.Amount
	}
	if prior != nil {
		if line == nil || prior.Reconciled {
			return processing.Result{Message: "Поступление уже учтено"}, nil
		}
		m.Receipt = prior.Receipt
		return processing.Result{Message: "Поступление сверено"}, billing_repo.Link(ctx, v.ID, m, true)
	}
	if s.Request != nil {
		m.Request = &s.Request.ID
		m.Amount = s.Request.Amount
	}
	if m.Amount > v.Amount-s.Paid() {
		return empty, apperror.NewValidation("Платёж превышает остаток счёта. Уточните назначение и сумму у банка")
	}
	if err := d.available(ctx, v, m.Amount); err != nil {
		return empty, err
	}
	doc := v.Receipt(m.Amount)
	if s.Request != nil {
		doc.Date = *s.Request.ConfirmedAt
	} else {
		doc.Date = line.Date
	}
	audit.EnrichCreatedByDirect(ctx, &doc.CreatedBy, &doc.UpdatedBy)
	if err = d.bank.CreateAndPostForProcessing(ctx, _billing, doc); err != nil {
		return empty, err
	}
	if err = accessRecord(ctx, "bank_receipt", doc.ID, "amount", "number"); err != nil {
		return empty, err
	}
	m.Receipt = doc.ID
	return processing.Result{Message: "Поступление проведено"}, billing_repo.Link(ctx, v.ID, m, false)
}
