package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/demand"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/open_items"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/workshop"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/demand_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/line_code_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/settlement_parties_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/supplier_order_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/vat_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/work_order_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/work_supply_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/workshop_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

// receiptSources are what a goods receipt of ordered goods is filled from.
var receiptSources = goods_receipt.Sources{
	Demand: demand_repo.Reader{}, Orders: supplier_order_repo.Orders{}, Access: supplierOrderAccess{},
	Taxes: vat_repo.Reader{}, Organizations: settlement_parties_repo.Reader{},
}

// registerSupplierOrders declares what is ordered from suppliers, for the
// stock or for the customer orders that lack it.
func registerSupplierOrders(reg *registry.Registry) {
	registerSupplierPrices(reg)
	reg.RegisterAccumulation(supplier_orders.Register)
	supplier_orders.Register.Control(supplier_order.ControlAwaited(supplier_order_repo.Orders{}))
	reader, access := demand_repo.Reader{}, demandAccess{}
	reg.RegisterDocument(supplierOrderRegistration{registry.Document[supplier_order.SupplierOrder](registry.Presentation{
		Singular: "Заказ поставщику", Plural: "Заказы поставщикам", NewLabel: "Новый заказ поставщику", Genitive: "заказ поставщику",
		GenitivePlural: "заказов поставщикам",
		Description:    "Что заказано у поставщиков и ещё не поступило. Строку можно купить под заказ покупателя: товар придёт в его резерв.",
	}).FillPart("goods", "Заполнить по потребности", supplier_order.FillDemand(reader, access, settlement_parties_repo.Reader{})).
		ListViews(supplierOrderListViews()...).
		Print(printforms.SupplierOrder, printforms.SupplierOrderForm).
		Configure(func(s *domain.BaseDocumentService[*supplier_order.SupplierOrder]) {
			configureStockItems(s, func(d *supplier_order.SupplierOrder) []supplier_order.GoodsLine { return d.Goods },
				func(l *supplier_order.GoodsLine) id.ID { return l.ItemID })
			configurePackages(s, "doc_supplier_orders__goods")
			configureSettlementHooks(s, settlement_parties_repo.Reader{})
			s.GetHooks().OnBeforeUpdate(func(ctx context.Context, order *supplier_order.SupplierOrder) error {
				stored, err := s.GetByID(ctx, order.ID)
				if err != nil {
					return err
				}
				if err := open_items.GuardOrder(ctx, settlements.Suppliers, order, stored); err != nil {
					return err
				}
				return priceSupplierOrder(ctx, order, stored)
			})
			s.GetHooks().OnBeforeCreate(func(ctx context.Context, order *supplier_order.SupplierOrder) error {
				return priceSupplierOrder(ctx, order, nil)
			})
			hook := supplier_order.BeforeSave(line_code_repo.SupplierOrders)
			s.GetHooks().OnBeforeCreate(hook)
			s.GetHooks().OnBeforeUpdate(hook)
		})})
	reg.RegisterBasis(registry.Basis("Приходная накладная", goods_receipt.FromSupplierOrder(receiptSources)))
}

// customerOrderLocks takes the rows of customer orders, and of the work order
// an order supplies, before a posting takes its register balances
// (posting.PostingResourceLocker). Under these locks a document of the workshop
// gets its plan, and a work order that is being closed what it consumes. It
// writes nothing.
type customerOrderLocks struct{}

func (customerOrderLocks) Name() string { return "customer order locks" }

func (customerOrderLocks) RecordFromSet(context.Context, *posting.MovementSet) error { return nil }

func (customerOrderLocks) ReverseMovements(context.Context, id.ID, int) error { return nil }

func (customerOrderLocks) LockPostingResources(ctx context.Context, doc posting.Postable) error {
	if p, ok := doc.(payments.Document); ok {
		var orders []id.ID
		for _, line := range p.Payment().Allocation {
			if line.SettlementDocument.Type == settlements.WorkOrder {
				orders = append(orders, line.SettlementDocument.ID)
			}
		}
		return work_order_repo.LockPayments(ctx, doc.GetID(), orders)
	}
	if d, ok := doc.(workshop.Document); ok {
		return workshop.Prepare(ctx, workshop_repo.Reader{}, d)
	}
	if order, ok := doc.(*work_order.WorkOrder); ok {
		if _, err := (work_supply_repo.Reader{}).LockWorkOrder(ctx, order.ID); err != nil {
			return err
		}
		return workshop.Consume(ctx, workshop_repo.Reader{}, order)
	}
	if d, ok := doc.(demand.Supplier); ok {
		return demand.Lock(ctx, demand_repo.Reader{}, d)
	}
	if order, ok := doc.(*customer_order.CustomerOrder); ok && order.WorkOrderID != nil {
		_, err := work_supply_repo.Reader{}.LockWorkOrder(ctx, *order.WorkOrderID)
		return err
	}
	return nil
}

// Reversals lock the original orders even if the payment allocation or the
// work order of a document of the workshop changed.
func (customerOrderLocks) LockReversalResources(ctx context.Context, document id.ID) error {
	if err := work_order_repo.LockPayments(ctx, document, nil); err != nil {
		return err
	}
	if err := (workshop_repo.Reader{}).LockFor(ctx, document, nil); err != nil {
		return err
	}
	return demand_repo.Reader{}.Lock(ctx, []id.ID{document})
}

var _ posting.PostingResourceLocker = customerOrderLocks{}

// supplierOrderListViews are the ready views of the orders' list: one for each status.
func supplierOrderListViews() []registry.ListView {
	byStatus := func(key, name string, status supplier_order.Status) registry.ListView {
		return registry.ListView{Key: key, Name: name, Filters: map[string]registry.ListViewFilter{"status": {Operator: "eq", Value: status}}}
	}
	return []registry.ListView{
		byStatus("in_progress", "В работе", supplier_order.InProgress),
		byStatus("completed", "Выполненные", supplier_order.Completed),
		byStatus("cancelled", "Отменённые", supplier_order.Cancelled),
	}
}

// demandAccess answers demand.Access by the request's read access. Code of the
// server itself, with no reader in its context, may read the balances.
type demandAccess struct{}

func (demandAccess) MayRead(ctx context.Context, organization id.ID) bool {
	reads, ok := readaccess.FromContext(ctx)
	return !ok ||
		mayReadBalances(ctx, reads, customer_orders.Register.Key(), organization, "customer_order_id", "item_id", "organization_id", "quantity") &&
			mayReadBalances(ctx, reads, stock.Register.Key(), organization, "customer_order_id", "item_id", "organization_id", "quantity") &&
			mayReadBalances(ctx, reads, supplier_orders.Register.Key(), organization, "customer_order_id", "item_id", "organization_id", "quantity")
}

func (demandAccess) Orders(ctx context.Context, orders []id.ID) ([]id.ID, error) {
	return readableWith(ctx, customer_order.Definition.Key, orders, "date", "organization_id", "warehouse_id", "goods.item_id", "goods.quantity")
}

func (demandAccess) Items(ctx context.Context, items []id.ID) (map[id.ID]string, error) {
	return readableNames(ctx, item.Definition.Key, items)
}

// supplierOrderAccess answers goods_receipt.SupplierOrderAccess by the
// request's read access. Code of the server itself, with no reader in its
// context, may read the lines.
type supplierOrderAccess struct{}

func (supplierOrderAccess) MayReadLines(ctx context.Context, order, organization id.ID) (bool, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return true, nil
	}
	if !mayReadAwaited(ctx, reads, organization) || reads.RequireFields(ctx, supplier_order.Definition.Key, "goods.code", "goods.item_id") != nil {
		return false, nil
	}
	rows, err := reads.ReadIDs(ctx, supplier_order.Definition.Key, []id.ID{order})
	if apperror.IsForbidden(err) {
		return false, nil
	}
	return len(rows) == 1, err
}

func (supplierOrderAccess) MayReadAwaited(ctx context.Context, organization id.ID) bool {
	reads, ok := readaccess.FromContext(ctx)
	return ok && mayReadAwaited(ctx, reads, organization)
}

func (supplierOrderAccess) Readable(ctx context.Context, orders []id.ID) ([]id.ID, error) {
	return readableWith(ctx, supplier_order.Definition.Key, orders, "organization_id", "supplier_id", "warehouse_id", "currency_id", "vat_mode",
		"goods.code", "goods.item_id", "goods.quantity", "goods.price", "goods.amount", "goods.vat_rate_id", "goods.customer_order_id")
}

func mayReadAwaited(ctx context.Context, reads *readaccess.Service, organization id.ID) bool {
	return mayReadBalances(ctx, reads, supplier_orders.Register.Key(), organization,
		"organization_id", "supplier_id", "warehouse_id", "supplier_order_id", "order_line", "item_id", "customer_order_id", "quantity")
}

// readableWith are those of the objects the user may read; it is refused to a
// user who may not see one of the fields.
func readableWith(ctx context.Context, key string, objects []id.ID, fields ...string) ([]id.ID, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, apperror.NewForbidden("Не удалось проверить права на чтение документов")
	}
	if err := reads.RequireFields(ctx, key, fields...); err != nil {
		return nil, err
	}
	rows, err := reads.ReadIDs(ctx, key, objects)
	if err != nil {
		return nil, err
	}
	readable := make([]id.ID, len(rows))
	for i, row := range rows {
		readable[i] = row.ID
	}
	return readable, nil
}

var (
	_ demand.Access                     = demandAccess{}
	_ goods_receipt.SupplierOrderAccess = supplierOrderAccess{}
)

// supplierOrderRegistration declares the fields behind the supplier order's
// movements; the order is its own supplier_order_id.
type supplierOrderRegistration struct {
	*registry.AutoDocument[supplier_order.SupplierOrder, *supplier_order.SupplierOrder]
}

func (supplierOrderRegistration) MovementSources() map[string][]string {
	return map[string][]string{
		"organization_id": {"organization_id"}, "supplier_id": {"supplier_id"}, "warehouse_id": {"warehouse_id"}, "order_line": {"goods.code"},
		"item_id": {"goods.item_id"}, "customer_order_id": {"goods.customer_order_id"}, "quantity": {"goods.quantity", "goods.refused", "goods.cancelled"},
	}
}

var _ registry.MovementSourceProvider = supplierOrderRegistration{}
