package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/demand"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/money_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/pos_cash_operation"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/retail_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_count"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/open_items"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/work_supply"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/customer_order_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/demand_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/payments_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/retail_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/settlement_parties_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/settlements_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/storage_bin_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/work_supply_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

func configureSettlementHooks[T any, PT interface {
	registry.DocumentModel[T]
	settlement_parties.DefaultOrganizationDocument
}](service *domain.BaseDocumentService[PT], reader settlement_parties.Reader) {
	service.GetHooks().OnBeforeCreate(func(ctx context.Context, doc PT) error {
		parties := doc.SettlementParties()
		if err := settlement_parties.ValidateOptionalReferences(parties.PayerID, parties.ContractID); err != nil {
			return err
		}
		if parties.OrganizationID == nil || id.IsNil(*parties.OrganizationID) {
			organization, err := settlement_parties.DefaultOrganization(ctx, reader)
			if err != nil {
				return err
			}
			doc.SetOrganizationID(*organization)
			return settlement_parties.CheckContract(ctx, reader, doc.SettlementParties())
		}
		return settlement_parties.Check(ctx, reader, parties)
	})
	service.GetHooks().OnBeforeUpdate(func(ctx context.Context, doc PT) error {
		return settlement_parties.Check(ctx, reader, doc.SettlementParties())
	})
}

// configureInvoice gives an invoice its day to pay by and the advances that
// pay it. It runs after the hooks that complete its parties and its total.
func configureInvoice[T any, PT interface {
	registry.DocumentModel[T]
	open_items.Invoice
}](s *domain.BaseDocumentService[PT]) {
	s.GetHooks().OnBeforeCreate(func(ctx context.Context, d PT) error {
		return open_items.SaveInvoice(ctx, settlements_repo.Reader{}, d, nil)
	})
	s.GetHooks().OnBeforeUpdate(func(ctx context.Context, d PT) error {
		stored, err := s.Repo.GetByID(ctx, d.GetID())
		if err != nil {
			return err
		}
		return open_items.SaveInvoice(ctx, settlements_repo.Reader{}, d, stored)
	})
}

type settlementPosting struct{}

func (settlementPosting) InstallPosting(engine *posting.Engine) []entity.MovementProvider {
	engine.AddRecorder(customerOrderLocks{})
	engine.AddRecorder(invoiceLocks{})
	engine.ValidateInTransaction(func(ctx context.Context, doc posting.Postable) error {
		if d, ok := doc.(payments.Document); ok {
			for _, line := range d.Payment().Allocation {
				if line.SettlementDocument.Type == settlements.WorkOrder {
					if err := (retail_repo.Reader{}).GuardWorkOrder(ctx, line.SettlementDocument.ID); err != nil {
						return err
					}
				}
			}
			if err := payments.Check(ctx, payments_repo.Reader{}, d); err != nil {
				return err
			}
		} else if d, ok := doc.(*money_transfer.MoneyTransfer); ok {
			if err := money_transfer.Check(ctx, payments_repo.Reader{}, d); err != nil {
				return err
			}
		} else if d, ok := doc.(settlement_parties.Document); ok {
			if err := settlement_parties.Check(ctx, settlement_parties_repo.Reader{}, d.SettlementParties()); err != nil {
				return err
			}
		}
		if d, ok := doc.(bins.Document); ok {
			if err := bins.Check(ctx, storage_bin_repo.Reader{}, d); err != nil {
				return err
			}
		}
		if count, ok := doc.(*stock_count.StockCount); ok {
			if err := count.Check(ctx); err != nil {
				return err
			}
		}
		if d, ok := doc.(stock_count.Taker); ok {
			if err := stock_count.CheckTaking(ctx, stockCounts, stockCountAccess{}, d); err != nil {
				return err
			}
		}
		if receipt, ok := doc.(*goods_receipt.GoodsReceipt); ok {
			if err := goods_receipt.CheckSupplierOrders(ctx, receipt); err != nil {
				return err
			}
		}
		if d, ok := doc.(demand.Supplier); ok {
			if err := demand.Check(ctx, demand_repo.Reader{}, customer_order_repo.Orders{}, demandAccess{}, d); err != nil {
				return err
			}
		}
		if order, ok := doc.(*customer_order.CustomerOrder); ok {
			if err := work_supply.CheckOrder(ctx, work_supply_repo.Reader{}, order); err != nil {
				return err
			}
		}
		if issue, ok := doc.(*goods_issue.GoodsIssue); ok {
			if err := customer_order.CheckNotSupplying(ctx, customer_order_repo.Orders{}, issue.CustomerOrderID); err != nil {
				return err
			}
		}
		if receipt, ok := doc.(*retail_receipt.RetailReceipt); ok {
			if err := guardFiscal(ctx, receipt); err != nil {
				return err
			}
			if err := retail_receipt.CheckOnPost(ctx, retail_repo.Reader{}, nil, receipt); err != nil {
				return err
			}
		}
		if cashOp, ok := doc.(*pos_cash_operation.PosCashOperation); ok {
			if err := pos_cash_operation.CheckOnPost(ctx, retail_repo.Reader{}, nil, cashOp); err != nil {
				return err
			}
		}
		return open_items.Check(ctx, settlements_repo.Reader{}, doc)
	})
	return nil
}
