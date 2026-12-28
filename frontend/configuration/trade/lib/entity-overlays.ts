/** Entity overlays of the trade configuration: which columns its lists start with. */
import { registerEntityOverlays, type EntityOverlay } from "@/lib/entity-registry-defaults"

import { CustomerOrderHistory } from "../components/order-state-history"
import { ReceiptLabels } from "../components/print-labels"
import { WorkOrderDetails } from "../components/work-order-supply"

export const customerOrderOverlay: EntityOverlay = { detailContent: CustomerOrderHistory, defaultVisibleKeys: ["number", "date", "customer", "totalAmount", "state", "status"], cardBadge: "state" }

const overlays: Record<string, EntityOverlay> = {
  // Goods are told apart by the maker's article; most have no parent group to show.
  Item: { defaultVisibleKeys: ["code", "name", "kind", "article", "manufacturer", "unit"] },
  // The rest is known by the owner or worked out from the code.
  ItemBarcode: { defaultVisibleKeys: ["name", "owner", "package", "format"] },
  ItemPackage: { defaultVisibleKeys: ["name", "owner", "ratio"] },
  VatRate: { defaultVisibleKeys: ["code", "name", "percent", "exempt", "isMain"] },
  Employee: { defaultVisibleKeys: ["code", "name", "position", "crew"] },
  WorkOrder: { detailContent: WorkOrderDetails, defaultVisibleKeys: ["number", "date", "customer", "responsible", "totalAmount", "state"], cardBadge: "state" },
  CustomerOrder: customerOrderOverlay,
  SupplierOrder: { defaultVisibleKeys: ["number", "date", "supplier", "totalAmount", "expectedDate", "status"], cardBadge: "status" },
  GoodsIssue: { defaultVisibleKeys: ["number", "date", "customer", "totalAmount", "warehouse"] },
  BinTransfer: { defaultVisibleKeys: ["number", "date", "warehouse", "organization"] },
  StockTransfer: { defaultVisibleKeys: ["number", "date", "fromWarehouse", "toWarehouse", "description"] },
  StockWriteOff: { defaultVisibleKeys: ["number", "date", "warehouse", "basisDisplay", "description"] },
  StockSurplus: { defaultVisibleKeys: ["number", "date", "warehouse", "totalAmount", "basisDisplay"] },
  StockCount: { defaultVisibleKeys: ["number", "date", "warehouse", "description"] },
  WorkshopIssue: { defaultVisibleKeys: ["number", "date", "workOrder", "warehouse", "recipient", "description"] },
  WorkshopReturn: { defaultVisibleKeys: ["number", "date", "workOrder", "warehouse", "returnedBy", "description"] },
  StorageBin: { defaultVisibleKeys: ["code", "name", "owner"] },
  Qualification: { defaultVisibleKeys: ["code", "name", "description"] },
  WorkSchedule: { defaultVisibleKeys: ["code", "name", "timeZone", "cycleDays", "anchorDate"] },
  Resource: { defaultVisibleKeys: ["code", "name", "kind", "schedule", "timeZone", "capacity", "active"] },
  ResourceBooking: { defaultVisibleKeys: ["number", "date", "status", "subject", "startsAt", "endsAt", "customer"], cardBadge: "status" },
  GoodsReceipt: { detailContent: ReceiptLabels, defaultVisibleKeys: ["number", "date", "supplier", "totalAmount", "warehouse"] },
}

export function registerTradeEntities(): void {
  registerEntityOverlays(overlays)
}
