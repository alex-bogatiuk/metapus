/** Entity overlays of the trade configuration: which columns its lists start with. */
import { createElement } from "react"
import { registerEntityOverlays, type EntityOverlay } from "@/lib/entity-registry-defaults"

import {
  GoodsIssueClosingDetails,
  SalesCorrectionClosingDetails,
  SalesReturnClosingDetails,
  TaxCorrectionClosingDetails,
  TaxInvoiceClosingDetails,
} from "../components/closing-documents"
import { InvoiceDetails } from "../components/invoice-payments"
import { CustomerOrderHistory } from "../components/order-state-history"
import { ReceiptLabels } from "../components/print-labels"
import { DocumentBatchesPanel, ItemSeriesTraceDetails } from "../components/series-trace"
import { createBatchDocumentForm } from "../components/stock-batch-picker"
import { WorkOrderDetails } from "../components/work-order-supply"

export function withDocumentBatches(documentType: string, Primary?: ({ id }: { id: string }) => React.ReactNode) {
  return function DocumentWithBatches({ id }: { id: string }) {
    return createElement(
      "div",
      { className: "space-y-2" },
      Primary ? createElement(Primary, { id }) : null,
      createElement(DocumentBatchesPanel, { documentType, id }),
    )
  }
}

const GoodsIssueDetails = withDocumentBatches("GoodsIssue", GoodsIssueClosingDetails)
const StockTransferDetails = withDocumentBatches("StockTransfer")
const StockWriteOffDetails = withDocumentBatches("StockWriteOff")
export const WorkshopIssueDetails = withDocumentBatches("WorkshopIssue")

export const WorkshopIssueForm = createBatchDocumentForm({
  routePrefix: "workshop-issues",
  warehouseField: "warehouseId",
  detailContent: WorkshopIssueDetails,
})

export const customerOrderOverlay: EntityOverlay = { detailContent: CustomerOrderHistory, defaultVisibleKeys: ["number", "date", "customer", "totalAmount", "state", "status"], cardBadge: "state" }

const overlays: Record<string, EntityOverlay> = {
  // Goods are told apart by the maker's article; most have no parent group to show.
  Item: { defaultVisibleKeys: ["code", "name", "kind", "article", "manufacturer", "unit"] },
  ItemCharacteristic: { defaultVisibleKeys: ["code", "name", "owner"] },
  ItemSeries: { detailContent: ItemSeriesTraceDetails, defaultVisibleKeys: ["code", "name", "owner", "characteristic", "productionDate", "expiryDate", "originDocumentDisplay"] },
  // The rest is known by the owner or worked out from the code.
  ItemBarcode: { defaultVisibleKeys: ["name", "owner", "characteristic", "package", "format"] },
  ItemPackage: { defaultVisibleKeys: ["name", "owner", "ratio"] },
  VatRate: { defaultVisibleKeys: ["code", "name", "percent", "exempt", "isMain"] },
  Employee: { defaultVisibleKeys: ["code", "name", "position", "crew"] },
  WorkOrder: { detailContent: WorkOrderDetails, defaultVisibleKeys: ["number", "date", "customer", "responsible", "totalAmount", "state"], cardBadge: "state" },
  CustomerOrder: customerOrderOverlay,
  SupplierOrder: { defaultVisibleKeys: ["number", "date", "supplier", "totalAmount", "expectedDate", "status"], cardBadge: "status" },
  GoodsIssue: {
    formComponent: createBatchDocumentForm({ routePrefix: "goods-issue", warehouseField: "warehouseId", orderField: "customerOrderId", detailContent: GoodsIssueDetails }),
    detailContent: GoodsIssueDetails,
    defaultVisibleKeys: ["number", "date", "customer", "totalAmount", "warehouse"],
  },
  SalesReturn: { detailContent: withDocumentBatches("SalesReturn", SalesReturnClosingDetails), defaultVisibleKeys: ["number", "date", "customer", "goodsIssue", "totalAmount", "refundAmount"] },
  PurchaseReturn: { detailContent: withDocumentBatches("PurchaseReturn"), defaultVisibleKeys: ["number", "date", "supplier", "goodsReceipt", "totalAmount", "refundAmount"] },
  SalesCorrection: { detailContent: SalesCorrectionClosingDetails, defaultVisibleKeys: ["number", "date", "customer", "goodsIssue", "totalAmount", "refundAmount"] },
  PurchaseCorrection: { defaultVisibleKeys: ["number", "date", "supplier", "goodsReceipt", "totalAmount", "refundAmount"] },
  TaxInvoice: { detailContent: TaxInvoiceClosingDetails, defaultVisibleKeys: ["number", "date", "docFunction", "customer", "totalAmount", "revisionNo", "edoStatus"], cardBadge: "edoStatus" },
  TaxCorrection: { detailContent: TaxCorrectionClosingDetails, defaultVisibleKeys: ["number", "date", "docFunction", "customer", "increaseTotal", "decreaseTotal", "revisionNo", "edoStatus"], cardBadge: "edoStatus" },
  BinTransfer: { defaultVisibleKeys: ["number", "date", "warehouse", "organization"] },
  StockTransfer: {
    formComponent: createBatchDocumentForm({ routePrefix: "stock-transfers", warehouseField: "fromWarehouseId", detailContent: StockTransferDetails }),
    detailContent: StockTransferDetails,
    defaultVisibleKeys: ["number", "date", "fromWarehouse", "toWarehouse", "description"],
  },
  StockWriteOff: {
    formComponent: createBatchDocumentForm({ routePrefix: "stock-write-offs", warehouseField: "warehouseId", detailContent: StockWriteOffDetails }),
    detailContent: StockWriteOffDetails,
    defaultVisibleKeys: ["number", "date", "warehouse", "basisDisplay", "description"],
  },
  StockSurplus: { detailContent: withDocumentBatches("StockSurplus"), defaultVisibleKeys: ["number", "date", "warehouse", "totalAmount", "basisDisplay"] },
  StockCount: { defaultVisibleKeys: ["number", "date", "warehouse", "description"] },
  WorkshopIssue: { formComponent: WorkshopIssueForm, detailContent: WorkshopIssueDetails, defaultVisibleKeys: ["number", "date", "workOrder", "warehouse", "recipient", "description"] },
  WorkshopReturn: { detailContent: withDocumentBatches("WorkshopReturn"), defaultVisibleKeys: ["number", "date", "workOrder", "warehouse", "returnedBy", "description"] },
  StorageBin: { defaultVisibleKeys: ["code", "name", "owner"] },
  Qualification: { defaultVisibleKeys: ["code", "name", "description"] },
  WorkSchedule: { defaultVisibleKeys: ["code", "name", "timeZone", "cycleDays", "anchorDate"] },
  Resource: { defaultVisibleKeys: ["code", "name", "kind", "schedule", "timeZone", "capacity", "active"] },
  ResourceBooking: { defaultVisibleKeys: ["number", "date", "status", "subject", "startsAt", "endsAt", "customer"], cardBadge: "status" },
  PosRegister: { defaultVisibleKeys: ["code", "name", "owner", "warehouse", "currency", "active"] },
  RetailShift: { defaultVisibleKeys: ["number", "date", "posRegister", "cashier", "status", "totalAmount", "closingCash"], cardBadge: "status" },
  RetailReceipt: { detailContent: withDocumentBatches("RetailReceipt"), defaultVisibleKeys: ["number", "date", "operation", "posRegister", "customer", "totalAmount", "cashAmount", "cardAmount", "sbpAmount"], cardBadge: "operation" },
  PosCashOperation: { defaultVisibleKeys: ["number", "date", "operation", "posRegister", "amount"], cardBadge: "operation" },
  PaymentInvoice: { detailContent: InvoiceDetails, defaultVisibleKeys: ["number", "date", "counterparty", "amount", "currency", "bankAccount", "basisDisplay"] },
  MoneyTransfer: { defaultVisibleKeys: ["number", "date", "fromAccountDisplay", "toAccountDisplay", "amount", "currency"] },
  GoodsReceipt: { detailContent: withDocumentBatches("GoodsReceipt", ReceiptLabels), defaultVisibleKeys: ["number", "date", "supplier", "totalAmount", "warehouse"] },
}

export function registerTradeEntities(): void {
  registerEntityOverlays(overlays)
}
