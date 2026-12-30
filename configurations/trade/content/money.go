package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/billing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/bank_account"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/cash_desk"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bank_payment"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bank_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_payment"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/money_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/open_items"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/funds"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/billing_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/payments_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/settlements_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

func registerMoney(reg *registry.Registry) *registry.AutoDocument[bank_receipt.BankReceipt, *bank_receipt.BankReceipt] {
	metadata.RegisterEnum[payments.ReceiptOperation]([]metadata.EnumValue{
		{Value: payments.CustomerPayment, Label: "Оплата от покупателя"},
		{Value: payments.SupplierRefund, Label: "Возврат от поставщика"},
		{Value: payments.Other, Label: "Прочее поступление"},
	})
	metadata.RegisterEnum[payments.PaymentOperation]([]metadata.EnumValue{
		{Value: payments.SupplierPayment, Label: "Оплата поставщику"},
		{Value: payments.CustomerRefund, Label: "Возврат покупателю"},
		{Value: payments.Other, Label: "Прочее списание"},
	})
	reg.RegisterAccumulation(funds.Register)
	reg.RegisterCatalog(registry.Catalog[cash_desk.CashDesk](registry.Presentation{
		Singular: "Касса", Plural: "Кассы", NewLabel: "Новая касса", Genitive: "кассу",
		GenitivePlural: "касс",
		Description:    "Кассы ваших организаций. У каждой своя валюта и свой остаток наличных.",
	}).
		Configure(func(s *domain.CatalogService[*cash_desk.CashDesk]) {
			s.Hooks().OnBeforeUpdate(payments.BeforeUpdate(s.GetByID))
		}))
	reg.RegisterDocument(paymentDocument[cash_receipt.CashReceipt](registry.Presentation{
		Singular: "Приходный кассовый ордер", Plural: "Приходные кассовые ордера", NewLabel: "Новый приходный кассовый ордер", Genitive: "приходный кассовый ордер",
		GenitivePlural: "приходных кассовых ордеров",
		Description:    "Поступления наличных в кассу: оплаты от покупателей, возвраты от поставщиков и прочие.",
	}, "cash_desk_id"))
	reg.RegisterDocument(paymentDocument[cash_payment.CashPayment](registry.Presentation{
		Singular: "Расходный кассовый ордер", Plural: "Расходные кассовые ордера", NewLabel: "Новый расходный кассовый ордер", Genitive: "расходный кассовый ордер",
		GenitivePlural: "расходных кассовых ордеров",
		Description:    "Выдачи наличных из кассы: оплаты поставщикам, возвраты покупателям и прочие.",
	}, "cash_desk_id"))
	reg.RegisterCatalog(registry.Catalog[bank_account.BankAccount](registry.Presentation{
		Singular: "Банковский счёт", Plural: "Банковские счета", NewLabel: "Новый банковский счёт", Genitive: "банковский счёт",
		GenitivePlural: "банковских счетов",
		Description:    "Счета ваших организаций в банках. У каждого своя валюта и свой остаток денег.",
	}).
		Configure(func(s *domain.CatalogService[*bank_account.BankAccount]) {
			s.Hooks().OnBeforeCreate(checkSBPAccount)
			s.Hooks().OnBeforeUpdate(func(ctx context.Context, b *bank_account.BankAccount) error {
				stored, err := s.GetByID(ctx, b.ID)
				if err != nil {
					return err
				}
				if sameID(stored.SBPAccountID, b.SBPAccountID) {
					return nil
				}
				if !permitted(ctx, "catalog:integration_account:update") {
					return billing.Locked()
				}
				if err = billing_repo.CheckRebind(ctx, b.ID); err != nil {
					return err
				}
				return checkSBPAccount(ctx, b)
			})
			s.Hooks().OnBeforeUpdate(payments.BeforeUpdate(s.GetByID))
		}))
	receipts := paymentDocument[bank_receipt.BankReceipt](registry.Presentation{
		Singular: "Поступление на счёт", Plural: "Поступления на счёт", NewLabel: "Новое поступление на счёт", Genitive: "поступление на счёт",
		GenitivePlural: "поступлений на счёт",
		Description:    "Безналичные поступления: оплаты от покупателей, возвраты от поставщиков и прочие.",
	}, "bank_account_id")
	receipts.Configure(protectMatched)
	reg.RegisterDocument(receipts)
	reg.RegisterDocument(paymentDocument[bank_payment.BankPayment](registry.Presentation{
		Singular: "Списание со счёта", Plural: "Списания со счёта", NewLabel: "Новое списание со счёта", Genitive: "списание со счёта",
		GenitivePlural: "списаний со счёта",
		Description:    "Безналичные списания: оплаты поставщикам, возвраты покупателям и прочие.",
	}, "bank_account_id"))
	reg.RegisterDocument(moneyTransferRegistration{registry.Document[money_transfer.MoneyTransfer](registry.Presentation{
		Singular: "Перемещение денег", Plural: "Перемещения денег", NewLabel: "Новое перемещение денег", Genitive: "перемещение денег",
		GenitivePlural: "перемещений денег",
		Description:    "Перевод денег между кассами и банковскими счетами одной организации в одной валюте.",
	}).Configure(func(s *domain.BaseDocumentService[*money_transfer.MoneyTransfer]) {
		check := func(ctx context.Context, d *money_transfer.MoneyTransfer) error {
			return money_transfer.Check(ctx, payments_repo.Reader{}, d)
		}
		s.GetHooks().OnBeforeCreate(check)
		s.GetHooks().OnBeforeUpdate(check)
	})})
	return receipts.AutoDocument
}

type moneyTransferRegistration struct {
	*registry.AutoDocument[money_transfer.MoneyTransfer, *money_transfer.MoneyTransfer]
}

func (moneyTransferRegistration) MovementSources() map[string][]string {
	return map[string][]string{
		"organization_id": {"organization_id"},
		"account":         {"from_account", "to_account"},
		"currency_id":     {"currency_id"},
		"amount":          {"amount"},
	}
}

var _ registry.MovementSourceProvider = moneyTransferRegistration{}

type paymentRegistration[T entity.DefinitionProvider, PT registry.DocumentModel[T]] struct {
	*registry.AutoDocument[T, PT]
	account string
}

func (r paymentRegistration[T, PT]) MovementSources() map[string][]string {
	return map[string][]string{
		"organization_id": {"organization_id"}, "account": {r.account}, "currency_id": {"currency_id"},
		"counterparty_id": {"counterparty_id"}, "contract_id": {"contract_id"}, "amount": {"amount", "allocation.amount"},
		"kind": {"allocation.kind"}, "settlement_document": {"allocation.settlement_document"},
	}
}

func paymentDocument[T entity.DefinitionProvider, PT interface {
	registry.DocumentModel[T]
	open_items.Payment
}](presentation registry.Presentation, account string) paymentRegistration[T, PT] {
	return paymentRegistration[T, PT]{registry.Document[T, PT](presentation).Configure(configurePayment[T, PT]), account}
}

func configurePayment[T entity.DefinitionProvider, PT interface {
	registry.DocumentModel[T]
	open_items.Payment
}](s *domain.BaseDocumentService[PT]) {
	// Check gives the payment the organization of its account, then the
	// allocation looks for that organization's settlements.
	check := func(ctx context.Context, d PT) error { return payments.Check(ctx, payments_repo.Reader{}, d) }
	s.GetHooks().OnBeforeCreate(check)
	s.GetHooks().OnBeforeUpdate(check)
	s.GetHooks().OnBeforeCreate(func(ctx context.Context, d PT) error {
		return open_items.SpreadPayment(ctx, settlements_repo.Reader{}, d, nil)
	})
	s.GetHooks().OnBeforeUpdate(func(ctx context.Context, d PT) error {
		stored, err := s.Repo.GetByID(ctx, d.GetID())
		if err != nil {
			return err
		}
		return open_items.SpreadPayment(ctx, settlements_repo.Reader{}, d, stored)
	})
}
