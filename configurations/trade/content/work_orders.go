package content

import (
	"context"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/crew"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/employee"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bank_payment"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bank_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_payment"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/open_items"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_order_history"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/work_supply"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/workshop"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/analytics_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/contract_trade_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/item_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/line_code_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/retail_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/settlement_parties_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/vat_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/work_order_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/work_supply_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/workshop_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

var WorkOrders = registry.NewOption("work_orders", "Заказ-наряды", registry.OptionCanDisable(work_order_repo.CanDisable))

// Identify workshop quotes for both the form and the persisted calculation.
type workshopPrices struct{ pricing.LinePricer }

func (p workshopPrices) LinePrices(ctx context.Context, q pricing.Query) (map[id.ID]pricing.LinePrice, error) {
	q.Workshop = true
	return p.LinePricer.LinePrices(ctx, q)
}

func registerWorkOrders(reg *registry.Registry, prices price_type.Reader, next func() pricing.LinePricer, enabled bins.Enabled, analyticsOpts analyticsOptions, onClosed *func(context.Context, *work_order.WorkOrder) error) *registry.AutoDocument[work_order.WorkOrder, *work_order.WorkOrder] {
	pricer := func() pricing.LinePricer { return workshopPrices{next()} }
	registry.DeclareOption(reg, WorkOrders)
	hold := registry.HoldOption(reg, WorkOrders)
	registry.DeclareOption(reg, WorkshopStock)
	inWorkshop := registry.HoldOption(reg, WorkshopStock)
	var statuses []metadata.EnumValue
	for _, v := range state.Values {
		statuses = append(statuses, metadata.EnumValue{Value: v.Value, Label: v.Label})
	}
	metadata.RegisterEnum[state.Status](statuses)
	reg.RegisterCatalog(registry.Catalog[crew.Crew](registry.Presentation{
		Singular: "Бригада", Plural: "Бригады", NewLabel: "Новая бригада", Genitive: "бригаду", GenitivePlural: "бригад", Description: "Бригады исполнителей работ.",
	}).Option(WorkOrders))
	reg.RegisterCatalog(registry.Catalog[employee.Employee](registry.Presentation{
		Singular: "Сотрудник", Plural: "Сотрудники", NewLabel: "Новый сотрудник", Genitive: "сотрудника", GenitivePlural: "сотрудников", Description: "Ответственные за обращения и исполнители заказ-нарядов.",
	}))
	reg.RegisterCatalog(registry.Catalog[state.State](registry.Presentation{
		Singular: "Состояние заказ-наряда", Plural: "Состояния заказ-нарядов", NewLabel: "Новое состояние", Genitive: "состояние заказ-наряда", GenitivePlural: "состояний заказ-нарядов", Description: "Каждое состояние относится к одному этапу выполнения работ.",
	}).Option(WorkOrders))
	reg.RegisterInformation(work_order_history.Register)
	order := registry.Document[work_order.WorkOrder](registry.Presentation{
		Singular: "Заказ-наряд", Plural: "Заказ-наряды", NewLabel: "Новый заказ-наряд", Genitive: "заказ-наряд", GenitivePlural: "заказ-нарядов",
		Description: "Назначьте работам разные коды. У материалов и исполнителей укажите код соответствующей работы.",
	}).Option(WorkOrders).
		Print(printforms.WorkOrder, printforms.WorkOrderForm).
		Print(printforms.WorkAct, printforms.WorkActForm).
		PickColumns("works", item.Definition.Key, SalePickColumns(prices, pricer, work_order.Definition.Key, "works", (*work_order.WorkOrder).SaleHeader)).
		PickColumns("goods", item.Definition.Key, SalePickColumns(prices, pricer, work_order.Definition.Key, "goods", (*work_order.WorkOrder).SaleHeader)).
		PickColumns("materials", item.Definition.Key, SalePickColumns(prices, pricer, work_order.Definition.Key, "materials", (*work_order.WorkOrder).SaleHeader)).
		Configure(func(s *domain.BaseDocumentService[*work_order.WorkOrder]) {
			configureSettlementHooks(s, settlement_parties_repo.Reader{})
			sources := work_order.Sources{States: work_order_repo.Reader{}, Items: item_repo.Reader{}, Prices: prices, Contracts: contract_trade_repo.Reader{}, Taxes: vat_repo.Reader{}, Pricer: pricer(), Codes: line_code_repo.WorkOrders}
			prepare := func(ctx context.Context, doc, stored *work_order.WorkOrder) error {
				on, err := hold(ctx)
				if err != nil {
					return err
				}
				if !on {
					return apperror.NewValidation("Включите заказ-наряды в настройках")
				}
				if err := doc.Prepare(ctx, sources, stored, time.Now()); err != nil {
					return err
				}
				doc.CostCurrencyID = nil
				if doc.Status == state.Closed && len(doc.Materials) > 0 {
					currency, err := accountingCurrency(ctx)
					if err != nil {
						return err
					}
					doc.CostCurrencyID = &currency
				}
				if stored != nil {
					if err := guardExecution(ctx, doc, stored); err != nil {
						return err
					}
				}
				if err := open_items.PrepareWorkOrder(ctx, doc, stored); err != nil {
					return err
				}
				if err := workshop.SaveWorkOrder(ctx, workshop_repo.Reader{}, inWorkshop, doc, stored); err != nil {
					return err
				}
				return work_supply.SaveWorkOrder(ctx, work_supply_repo.Reader{}, doc)
			}
			s.GetHooks().OnBeforeCreate(func(ctx context.Context, doc *work_order.WorkOrder) error { return prepare(ctx, doc, nil) })
			s.GetHooks().OnBeforeUpdate(func(ctx context.Context, doc *work_order.WorkOrder) error {
				// Payments lock the same row before validating their allocation.
				stored, err := s.GetByIDForUpdate(ctx, doc.ID)
				if err != nil {
					return err
				}
				if err := (retail_repo.Reader{}).GuardWorkOrder(ctx, doc.ID); err != nil {
					return err
				}
				return prepare(ctx, doc, stored)
			})
			guardPending := func(ctx context.Context, doc *work_order.WorkOrder) error {
				return (retail_repo.Reader{}).GuardWorkOrder(ctx, doc.ID)
			}
			s.GetHooks().On(domain.TransactionUnpost, guardPending)
			s.GetHooks().On(domain.TransactionSetDeletionMark, guardPending)
			configureBins(s, work_order_repo.StoredBins, enabled)
			configureAnalytics(s, analytics_repo.StoredInTables("doc_work_orders__goods", "doc_work_orders__materials"), analyticsOpts)
			s.GetHooks().On(domain.TransactionUnpost, stopExecution)
			s.GetHooks().On(domain.TransactionSetDeletionMark, stopExecution)
			s.GetHooks().On(domain.TransactionCreate, work_order.RecordState)
			s.GetHooks().On(domain.TransactionUpdate, work_order.RecordState)
			s.GetHooks().On(domain.TransactionPost, func(ctx context.Context, doc *work_order.WorkOrder) error {
				if onClosed != nil && *onClosed != nil {
					return (*onClosed)(ctx, doc)
				}
				return nil
			})
			s.GetHooks().On(domain.TransactionSetDeletionMark, func(ctx context.Context, doc *work_order.WorkOrder) error {
				if err := workshop.CheckDeletion(ctx, workshop_repo.Reader{}, doc); err != nil {
					return err
				}
				return work_supply.CheckDeletion(ctx, work_supply_repo.Reader{}, doc)
			})
		})
	reg.RegisterDocument(workOrderRegistration{order})
	reg.RegisterBasis(registry.Basis("Заказ на обеспечение", work_supply.ForWorkOrder(work_supply_repo.Reader{}, workSupplyAccess{})))
	reg.RegisterBasis(registry.Basis("Оплата в кассу", open_items.ForWorkOrder[cash_receipt.CashReceipt](settlementReaders{}, false)))
	reg.RegisterBasis(registry.Basis("Оплата на счёт", open_items.ForWorkOrder[bank_receipt.BankReceipt](settlementReaders{}, false)))
	reg.RegisterBasis(registry.Basis("Возврат из кассы", open_items.ForWorkOrder[cash_payment.CashPayment](settlementReaders{}, true)))
	reg.RegisterBasis(registry.Basis("Возврат со счёта", open_items.ForWorkOrder[bank_payment.BankPayment](settlementReaders{}, true)))
	registerWorkshop(reg, inWorkshop, enabled, analyticsOpts)
	registerSupplyStatus(reg, inWorkshop)
	registry.DeclareRole(reg, registry.Role{Code: registry.RoleManager, Grants: slices.Concat(allow(_edit, employee.Definition, crew.Definition), allow(_read, state.Definition), allow(_full, work_order.Definition))})
	registry.DeclareRole(reg, registry.Role{Code: registry.RoleAccountant, Grants: allow(_read, employee.Definition, crew.Definition, state.Definition, work_order.Definition)})
	return order
}

// Restrict movements to fields the reader also sees in the order. The stock
// and bin movements can be generated by both goods and included materials.
type workOrderRegistration struct {
	*registry.AutoDocument[work_order.WorkOrder, *work_order.WorkOrder]
}

func (workOrderRegistration) MovementSources() map[string][]string {
	return map[string][]string{
		"organization_id": {"organization_id"}, "warehouse_id": {"warehouse_id"}, "to_warehouse_id": {},
		"amount": {"total_amount", "applied_advance"}, "counterparty_id": {"customer_id", "payer_id"}, "contract_id": {"contract_id"}, "settlement_document": {},
		"customer_id": {"customer_id"}, "customer_order_id": {"supply_order_id"}, "order_line": {"goods.order_line", "materials.order_line"}, "work_order_id": {},
		"work_code": {"works.work_code", "materials.work_code"},
		"item_id":   {"works.item_id", "goods.item_id", "materials.item_id"},
		"characteristic_id": {"goods.characteristic_id", "materials.characteristic_id"},
		"series_id": {"goods.series_id", "materials.series_id"},
		"quantity":  {"works.quantity", "goods.quantity", "goods.supplied", "goods.reserve", "materials.quantity", "materials.supplied", "materials.reserve"},
		"bin_id":    {"goods.bin_id", "materials.bin_id"}, "currency_id": {"currency_id", "cost_currency_id"},
		"revenue":    {"works.amount", "works.vat_amount", "works.total", "goods.amount", "goods.vat_amount", "goods.total", "total_amount"},
		"vat_amount": {"works.vat_amount", "goods.vat_amount"}, "line_code": {"goods.code", "materials.code"}, "kind": {}, "cost": {}, "source_document": {},
	}
}

var _ registry.MovementSourceProvider = workOrderRegistration{}
