package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bin_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/purchase_correction"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/purchase_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/retail_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_correction"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_surplus"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_write_off"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/marking"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/marking_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

func valueOrZero[T any](v *T) T {
	if v != nil {
		return *v
	}
	var zero T
	return zero
}

func configureMarking[T any, D registry.DocumentModel[T]](s *domain.BaseDocumentService[D]) {
	s.GetHooks().OnBeforeUpdate(func(ctx context.Context, d D) error {
		if d.GetDocumentType() == goods_receipt.Definition.Name {
			return marking_repo.CheckReceiptUpdate(ctx, d.GetID())
		}
		return nil
	})
	s.GetHooks().On(domain.TransactionPost, func(ctx context.Context, d D) error {
		doc, lines, ok := markingLines(d)
		if !ok {
			return nil
		}
		return marking_repo.Post(ctx, doc, lines)
	})
	s.GetHooks().On(domain.TransactionUnpost, func(ctx context.Context, d D) error {
		return marking_repo.Undo(ctx, marking_repo.Document{ID: d.GetID(), Kind: d.GetDocumentType()})
	})
}

// Only documents that move physical stock or consume work in progress
// change package identity. A reservation and a payment move neither.
func markingLines(d posting.Postable) (marking_repo.Document, []marking.Line, bool) {
	doc := marking_repo.Document{ID: d.GetID(), Kind: d.GetDocumentType()}
	lines := make([]marking.Line, 0)
	switch v := d.(type) {
	case *goods_receipt.GoodsReceipt:
		doc.Key, doc.Date = v.EntityDefinition().Key, v.Date
		for _, l := range v.Goods {
			lines = append(lines, marking.Line{
				Product: marking.Product{Organization: valueOrZero(v.OrganizationID), Item: l.ItemID, Characteristic: valueOrZero(l.CharacteristicID), Series: valueOrZero(l.SeriesID)},
				From:    marking.Location{Warehouse: v.WarehouseID, Bin: valueOrZero(l.BinID)},
				Number:  l.LineNo, Action: marking.Receive, Quantity: l.Quantity, Codes: l.MarkingCodes,
			})
		}
	case *goods_issue.GoodsIssue:
		doc.Key, doc.Date = v.EntityDefinition().Key, v.Date
		for _, l := range v.Goods {
			lines = append(lines, marking.Line{
				Product: marking.Product{Organization: valueOrZero(v.OrganizationID), Item: l.ItemID, Characteristic: valueOrZero(l.CharacteristicID), Series: valueOrZero(l.SeriesID)},
				From:    marking.Location{Warehouse: valueOrZero(v.WarehouseID), Bin: valueOrZero(l.BinID)},
				Number:  l.LineNo, Action: marking.Ship, Quantity: l.Quantity, Codes: l.MarkingCodes,
			})
		}
	case *stock_transfer.StockTransfer:
		doc.Key, doc.Date = v.EntityDefinition().Key, v.Date
		for _, l := range v.Goods {
			lines = append(lines, marking.Line{
				Product: marking.Product{Organization: valueOrZero(v.OrganizationID), Item: l.ItemID, Characteristic: valueOrZero(l.CharacteristicID), Series: valueOrZero(l.SeriesID)},
				From:    marking.Location{Warehouse: v.FromWarehouseID, Bin: valueOrZero(l.FromBinID)},
				Number:  l.LineNo, Action: marking.Transfer, Quantity: l.Quantity, Codes: l.MarkingCodes,
				To: marking.Location{Warehouse: v.ToWarehouseID, Bin: valueOrZero(l.ToBinID)},
			})
		}
	case *bin_transfer.BinTransfer:
		doc.Key, doc.Date = v.EntityDefinition().Key, v.Date
		for _, l := range v.Goods {
			lines = append(lines, marking.Line{
				Product: marking.Product{Organization: valueOrZero(v.OrganizationID), Item: l.ItemID, Characteristic: valueOrZero(l.CharacteristicID), Series: valueOrZero(l.SeriesID)},
				From:    marking.Location{Warehouse: v.WarehouseID, Bin: valueOrZero(l.FromBinID)},
				Number:  l.LineNo, Action: marking.Transfer, Quantity: l.Quantity, Codes: l.MarkingCodes,
				To: marking.Location{Warehouse: v.WarehouseID, Bin: valueOrZero(l.ToBinID)},
			})
		}
	case *stock_write_off.StockWriteOff:
		doc.Key, doc.Date = v.EntityDefinition().Key, v.Date
		for _, l := range v.Goods {
			lines = append(lines, marking.Line{
				Product: marking.Product{Organization: valueOrZero(v.OrganizationID), Item: l.ItemID, Characteristic: valueOrZero(l.CharacteristicID), Series: valueOrZero(l.SeriesID)},
				From:    marking.Location{Warehouse: v.WarehouseID, Bin: valueOrZero(l.BinID)},
				Number:  l.LineNo, Action: marking.WriteOff, Quantity: l.Quantity, Codes: l.MarkingCodes,
			})
		}
	case *stock_surplus.StockSurplus:
		doc.Key, doc.Date = v.EntityDefinition().Key, v.Date
		for _, l := range v.Goods {
			lines = append(lines, marking.Line{
				Product: marking.Product{Organization: valueOrZero(v.OrganizationID), Item: l.ItemID, Characteristic: valueOrZero(l.CharacteristicID), Series: valueOrZero(l.SeriesID)},
				From:    marking.Location{Warehouse: v.WarehouseID, Bin: valueOrZero(l.BinID)},
				Number:  l.LineNo, Action: marking.Receive, Quantity: l.Quantity, Codes: l.MarkingCodes,
			})
		}
	case *retail_receipt.RetailReceipt:
		doc.Key, doc.Date = v.EntityDefinition().Key, v.Date
		if !v.Operation.IsSaleOrReturn() {
			break
		}
		for _, l := range v.Goods {
			lines = append(lines, marking.Line{
				Product: marking.Product{Organization: valueOrZero(v.OrganizationID), Item: l.ItemID, Characteristic: valueOrZero(l.CharacteristicID), Series: valueOrZero(l.SeriesID)},
				From:    marking.Location{Warehouse: valueOrZero(v.WarehouseID), Bin: valueOrZero(l.BinID)},
				Number:  l.LineNo, Action: marking.Retail, Quantity: l.Quantity, Codes: l.MarkingCodes,
			})
		}
	case *workshop_issue.WorkshopIssue:
		doc.Key, doc.Date = v.EntityDefinition().Key, v.Date
		for _, l := range v.Goods {
			lines = append(lines, marking.Line{
				Product: marking.Product{Organization: valueOrZero(v.OrganizationID), Item: l.ItemID, Characteristic: valueOrZero(l.CharacteristicID), Series: valueOrZero(l.SeriesID)},
				From:    marking.Location{Warehouse: v.WarehouseID, Bin: valueOrZero(l.BinID)},
				Number:  l.LineNo, Action: marking.WorkshopIssue, Quantity: l.Quantity, Codes: l.MarkingCodes,
				WorkOrder: valueOrZero(v.WorkOrderID), WorkLine: valueOrZero(l.WorkOrderLine),
			})
		}
	case *workshop_return.WorkshopReturn:
		doc.Key, doc.Date = v.EntityDefinition().Key, v.Date
		for _, l := range v.Goods {
			lines = append(lines, marking.Line{
				Product: marking.Product{Organization: valueOrZero(v.OrganizationID), Item: l.ItemID, Characteristic: valueOrZero(l.CharacteristicID), Series: valueOrZero(l.SeriesID)},
				From:    marking.Location{Warehouse: v.WarehouseID, Bin: valueOrZero(l.BinID)},
				Number:  l.LineNo, Action: marking.WorkshopReturn, Quantity: l.Quantity, Codes: l.MarkingCodes,
				WorkOrder: valueOrZero(v.WorkOrderID), WorkLine: valueOrZero(l.WorkOrderLine),
			})
		}
	case *sales_return.SalesReturn:
		doc.Key, doc.Date = v.EntityDefinition().Key, v.Date
		for _, l := range v.Goods {
			lines = append(lines, marking.Line{
				Product: marking.Product{Organization: valueOrZero(v.OrganizationID), Item: l.ItemID, Characteristic: valueOrZero(l.CharacteristicID), Series: valueOrZero(l.SeriesID)},
				From:    marking.Location{Warehouse: valueOrZero(v.WarehouseID), Bin: valueOrZero(l.BinID)},
				Number:  l.LineNo, Action: marking.Return, Quantity: l.Quantity, Codes: l.MarkingCodes,
				Basis: valueOrZero(v.GoodsIssueID), BasisLine: valueOrZero(l.SourceLine),
			})
		}
	case *purchase_return.PurchaseReturn:
		doc.Key, doc.Date = v.EntityDefinition().Key, v.Date
		for _, l := range v.Goods {
			lines = append(lines, marking.Line{
				Product: marking.Product{Organization: valueOrZero(v.OrganizationID), Item: l.ItemID, Characteristic: valueOrZero(l.CharacteristicID), Series: valueOrZero(l.SeriesID)},
				From:    marking.Location{Warehouse: valueOrZero(v.WarehouseID), Bin: valueOrZero(l.BinID)},
				Number:  l.LineNo, Action: marking.SupplierReturn, Quantity: l.Quantity, Codes: l.MarkingCodes,
				Basis: valueOrZero(v.GoodsReceiptID), BasisLine: valueOrZero(l.SourceLine),
			})
		}
	case *sales_correction.SalesCorrection:
		doc.Key, doc.Date = v.EntityDefinition().Key, v.Date
		for _, l := range v.Goods {
			lines = append(lines, marking.Line{
				Product: marking.Product{Organization: valueOrZero(v.OrganizationID), Item: l.ItemID, Characteristic: valueOrZero(l.CharacteristicID), Series: valueOrZero(l.SeriesID)},
				From:    marking.Location{Warehouse: valueOrZero(v.WarehouseID), Bin: valueOrZero(l.BinID)},
				Number:  l.LineNo, Action: marking.Return, Quantity: l.OldQuantity - l.Quantity, Codes: l.MarkingCodes,
				Basis: valueOrZero(v.GoodsIssueID), BasisLine: valueOrZero(l.SourceLine),
			})
		}
	case *purchase_correction.PurchaseCorrection:
		doc.Key, doc.Date = v.EntityDefinition().Key, v.Date
		for _, l := range v.Goods {
			lines = append(lines, marking.Line{
				Product: marking.Product{Organization: valueOrZero(v.OrganizationID), Item: l.ItemID, Characteristic: valueOrZero(l.CharacteristicID), Series: valueOrZero(l.SeriesID)},
				From:    marking.Location{Warehouse: valueOrZero(v.WarehouseID), Bin: valueOrZero(l.BinID)},
				Number:  l.LineNo, Action: marking.SupplierReturn, Quantity: l.OldQuantity - l.Quantity, Codes: l.MarkingCodes,
				Basis: valueOrZero(v.GoodsReceiptID), BasisLine: valueOrZero(l.SourceLine),
			})
		}
	case *work_order.WorkOrder:
		doc.Key, doc.Date = v.EntityDefinition().Key, v.Date
		if v.Status != "closed" {
			break
		}
		if v.ClosedAt != nil {
			doc.Date = *v.ClosedAt
		}
		for _, l := range v.Goods {
			lines = append(lines, marking.Line{
				Product: marking.Product{Organization: valueOrZero(v.OrganizationID), Item: l.ItemID, Characteristic: valueOrZero(l.CharacteristicID), Series: valueOrZero(l.SeriesID)},
				From:    marking.Location{Warehouse: valueOrZero(v.WarehouseID), Bin: valueOrZero(l.BinID)},
				Number:  l.LineNo, Action: marking.Consume, Quantity: l.Quantity, Codes: l.MarkingCodes,
				WorkOrder: v.ID, WorkLine: l.Code, Workshop: v.WorkshopStock, Material: false,
			})
		}
		for _, l := range v.Materials {
			lines = append(lines, marking.Line{
				Product: marking.Product{Organization: valueOrZero(v.OrganizationID), Item: l.ItemID, Characteristic: valueOrZero(l.CharacteristicID), Series: valueOrZero(l.SeriesID)},
				From:    marking.Location{Warehouse: valueOrZero(v.WarehouseID), Bin: valueOrZero(l.BinID)},
				Number:  l.LineNo, Action: marking.Consume, Quantity: l.Quantity, Codes: l.MarkingCodes,
				WorkOrder: v.ID, WorkLine: l.Code, Workshop: v.WorkshopStock, Material: true,
			})
		}
	default:
		return doc, nil, false
	}
	return doc, lines, true
}
