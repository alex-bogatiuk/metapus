package content

import (
	"context"
	"slices"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/billing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/bank_account"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bank_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/payment_invoice"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/open_items"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/retailcloud"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/billing_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/settlement_parties_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/settlements_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/operation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const _billing = "invoice_payments"

type billingDesk struct {
	invoices *registry.AutoDocument[payment_invoice.Invoice, *payment_invoice.Invoice]
	bank     *registry.AutoDocument[bank_receipt.BankReceipt, *bank_receipt.BankReceipt]
	orders   *registry.AutoDocument[customer_order.CustomerOrder, *customer_order.CustomerOrder]
	work     *registry.AutoDocument[work_order.WorkOrder, *work_order.WorkOrder]
	issues   *registry.AutoDocument[goods_issue.GoodsIssue, *goods_issue.GoodsIssue]
}

func registerBilling(reg *registry.Registry, d billingDesk) {
	d.invoices = registry.Document[payment_invoice.Invoice](registry.Presentation{
		Singular: "Счёт на оплату", Plural: "Счета на оплату", NewLabel: "Новый счёт на оплату", Genitive: "счёт на оплату", GenitivePlural: "счетов на оплату", Description: "Проведите счёт. Для оплаты и сверки откройте «Оплаты по счетам» в разделе «Деньги».",
	}).FixedWhenPosted().Print(printBill, printforms.PaymentInvoiceForm).Configure(func(s *domain.BaseDocumentService[*payment_invoice.Invoice]) {
		configureSettlementHooks(s, settlement_parties_repo.Reader{})
		guard := func(ctx context.Context, v *payment_invoice.Invoice) error {
			return billing_repo.Guard(ctx, v.ID, true)
		}
		s.GetHooks().OnBeforeCreate(validateInvoice)
		s.GetHooks().OnBeforeUpdate(guard)
		s.GetHooks().OnBeforeUpdate(validateInvoice)
		s.GetHooks().On(domain.TransactionPost, validateInvoice)
		s.GetHooks().On(domain.TransactionUnpost, guard)
		s.GetHooks().On(domain.TransactionSetDeletionMark, guard)
	})
	reg.RegisterDocument(d.invoices)
	reg.RegisterBasis(registry.Basis("Счёт на оплату", invoiceBasis("Аванс по заказу", notPaid(open_items.ForOrder[bank_receipt.BankReceipt](settlementReaders{})))))
	reg.RegisterBasis(registry.Basis("Счёт на оплату", invoiceBasis("Оплата по накладной", open_items.ForIssue[bank_receipt.BankReceipt](settlementReaders{}))))
	reg.RegisterBasis(registry.Basis("Счёт на оплату", invoiceBasis("Оплата по заказ-наряду", open_items.ForWorkOrder[bank_receipt.BankReceipt](settlementReaders{}, false))))
	reg.RegisterProcessing(registry.Processing[billParams]{Key: _billing, Label: "Оплаты по счетам", Subsystem: "Деньги", Description: "Ссылки СБП, поступления на счёт и сверка выписки.", Commands: []processing.Command[billParams]{
		{Key: "state", Label: "Проверить расчёты", Preview: d.view},
		{Key: "sbp", Label: "Запросить СБП", Restricted: true, Mode: operation.External, Background: d.dispatchSBP, Validate: func(_ context.Context, p billParams) error {
			if p.Version <= 0 || p.File != "" || p.Row != 0 || p.Manual {
				return billing.Conflict()
			}
			return nil
		}, QueueKey: func(_ context.Context, p billParams) string { return p.Invoice.String() }},
		{Key: "settle", Label: "Зачесть и сверить", Restricted: true, Preview: d.preview, Run: d.settle},
	}})
	for _, role := range []string{registry.RoleManager, registry.RoleAccountant} {
		grants := slices.Concat(allow(_full, payment_invoice.Definition), []string{"processing:invoice_payments:run", "processing:invoice_payments:sbp"})
		if role == registry.RoleAccountant {
			grants = append(grants, "processing:invoice_payments:settle")
		}
		registry.DeclareRole(reg, registry.Role{Code: role, Grants: grants})
	}
}
func invoiceBasis[S interface{ GetNumber() string }](label string, fill func(context.Context, S, *bank_receipt.BankReceipt) error) func(context.Context, S, *payment_invoice.Invoice) error {
	return func(ctx context.Context, s S, v *payment_invoice.Invoice) error {
		var p bank_receipt.BankReceipt
		if err := fill(ctx, s, &p); err != nil {
			return err
		}
		v.Fill(&p, label+" № "+s.GetNumber())
		return nil
	}
}
func protectMatched(s *domain.BaseDocumentService[*bank_receipt.BankReceipt]) {
	guard := func(ctx context.Context, b *bank_receipt.BankReceipt) error {
		return billing_repo.Guard(ctx, b.ID, false)
	}
	s.GetHooks().OnBeforeUpdate(guard)
	s.GetHooks().On(domain.TransactionUnpost, guard)
	s.GetHooks().On(domain.TransactionSetDeletionMark, guard)
}
func checkSBPAccount(ctx context.Context, b *bank_account.BankAccount) error {
	if b.SBPAccountID == nil {
		return nil
	}
	if !permitted(ctx, "catalog:integration_account:update") {
		return apperror.NewForbidden("Нет права настройки СБП")
	}
	return catalog_repo.RequireUsableAccount(ctx, *b.SBPAccountID, retailcloud.SBPProvider)
}
func validateInvoice(ctx context.Context, v *payment_invoice.Invoice) error {
	if _, err := billing_repo.Account(ctx, v, true); err != nil {
		return err
	}
	units, err := postgres.CurrencyUnits(ctx, []id.ID{v.CurrencyID})
	if err != nil {
		return err
	}
	if u := units[v.CurrencyID]; u.Code != "RUB" || u.DecimalPlaces != 2 {
		return apperror.NewValidation("Используйте рублёвый счёт с точностью до копеек")
	}
	if err := invoiceAccess(ctx, v); err != nil {
		return err
	}
	if v.Basis.IsZero() {
		return nil
	}
	docs, err := (settlements_repo.Reader{}).Documents(ctx, []entity.TypedRef{v.Basis})
	if err != nil {
		return err
	}
	b, ok := docs[v.Basis]
	if !ok || b.Supplies || v.OrganizationID == nil || *v.OrganizationID != b.OrganizationID || v.CounterpartyID != b.CounterpartyID || v.CurrencyID != b.CurrencyID || !sameID(v.ContractID, b.ContractID) {
		return billing.Conflict()
	}
	return nil
}
func sameID(a, b *id.ID) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
func invoiceAccess(ctx context.Context, v *payment_invoice.Invoice) error {
	reads, ok := readaccess.FromContext(ctx)
	if !ok || v.OrganizationID == nil {
		return billing.Conflict()
	}
	for k, uid := range map[string]id.ID{"organization": *v.OrganizationID, "bank_account": v.BankAccountID, "counterparty": v.CounterpartyID, "currency": v.CurrencyID} {
		if _, err := reads.ReadOne(ctx, k, uid); err != nil {
			return err
		}
	}
	if v.ContractID != nil {
		if _, err := reads.ReadOne(ctx, "contract", *v.ContractID); err != nil {
			return err
		}
	}
	if err := reads.RequireFields(ctx, "bank_account", "owner_id", "currency_id", "account_number"); err != nil {
		return err
	}
	if !v.Basis.IsZero() {
		k := map[string]string{settlements.GoodsIssue: "goods_issue", settlements.CustomerOrder: "customer_order", settlements.WorkOrder: "work_order"}[v.Basis.Type]
		if k == "" {
			return billing.Conflict()
		}
		if err := reads.RequireFields(ctx, k, "organization_id", "payer_id", "customer_id", "contract_id", "currency_id", "total_amount", "posted", "number"); err != nil {
			return err
		}
		if _, err := reads.ReadOne(ctx, k, v.Basis.ID); err != nil {
			return err
		}
	}
	return nil
}

func (d billingDesk) available(ctx context.Context, v *payment_invoice.Invoice, amount types.MinorUnits) error {
	if amount <= 0 {
		return billing.Conflict()
	}
	var p bank_receipt.BankReceipt
	var err error
	switch v.Basis.Type {
	case "":
		return nil
	case settlements.CustomerOrder:
		o, e := d.orders.ReadForProcessing(ctx, _billing, v.Basis.ID, true)
		if e != nil {
			return e
		}
		err = notPaid(open_items.ForOrder[bank_receipt.BankReceipt](settlementReaders{}))(ctx, o, &p)
	case settlements.WorkOrder:
		o, e := d.work.ReadForProcessing(ctx, _billing, v.Basis.ID, true)
		if e != nil {
			return e
		}
		err = open_items.ForWorkOrder[bank_receipt.BankReceipt](settlementReaders{}, false)(ctx, o, &p)
	case settlements.GoodsIssue:
		i, e := d.issues.ReadForProcessing(ctx, _billing, v.Basis.ID, true)
		if e != nil {
			return e
		}
		err = open_items.ForIssue[bank_receipt.BankReceipt](settlementReaders{})(ctx, i, &p)
	default:
		return billing.Conflict()
	}
	if err != nil {
		return err
	}
	if p.Amount < amount || p.CounterpartyID == nil || v.CounterpartyID != *p.CounterpartyID || !sameID(p.ContractID, v.ContractID) || p.CurrencyID != v.CurrencyID || p.OrganizationID == nil || *p.OrganizationID != *v.OrganizationID {
		return billing.Conflict()
	}
	return nil
}
