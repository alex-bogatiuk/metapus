/** Entity overlays of the trade configuration: which columns its lists start with. */
import { registerEntityOverlays, type EntityOverlay } from "@/lib/entity-registry-defaults"

import { CustomerOrderHistory } from "../components/order-state-history"
import { WorkOrderDetails } from "../components/work-order-supply"

const overlays: Record<string, EntityOverlay> = {
  // Goods are told apart by the maker's article; most have no parent group to show.
  Item: { defaultVisibleKeys: ["code", "name", "kind", "article", "manufacturer", "unit"] },
  VatRate: { defaultVisibleKeys: ["code", "name", "percent", "exempt", "isMain"] },
  Employee: { defaultVisibleKeys: ["code", "name", "position", "crew"] },
  WorkOrder: { detailContent: WorkOrderDetails, defaultVisibleKeys: ["number", "date", "customer", "responsible", "totalAmount", "state"], cardBadge: "state" },
  CustomerOrder: { detailContent: CustomerOrderHistory, defaultVisibleKeys: ["number", "date", "customer", "totalAmount", "state", "status"], cardBadge: "state" },
  SupplierOrder: { defaultVisibleKeys: ["number", "date", "supplier", "totalAmount", "expectedDate", "status"], cardBadge: "status" },
  GoodsIssue: { defaultVisibleKeys: ["number", "date", "customer", "totalAmount", "warehouse"] },
  BinTransfer: { defaultVisibleKeys: ["number", "date", "warehouse", "organization"] },
  StockTransfer: { defaultVisibleKeys: ["number", "date", "fromWarehouse", "toWarehouse", "description"] },
  StockWriteOff: { defaultVisibleKeys: ["number", "date", "warehouse", "basisDisplay", "description"] },
  StockSurplus: { defaultVisibleKeys: ["number", "date", "warehouse", "totalAmount", "basisDisplay"] },
  StockCount: { defaultVisibleKeys: ["number", "date", "warehouse", "description"] },
  WorkshopIssue: { defaultVisibleKeys: ["number", "date", "workOrder", "warehouse", "description"] },
  WorkshopReturn: { defaultVisibleKeys: ["number", "date", "workOrder", "warehouse", "description"] },
  StorageBin: { defaultVisibleKeys: ["code", "name", "owner"] },
  GoodsReceipt: { defaultVisibleKeys: ["number", "date", "supplier", "totalAmount", "warehouse"] },
}

export function registerTradeEntities(): void {
  registerEntityOverlays(overlays)
}
