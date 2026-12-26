/** Entity overlays of the trade configuration: which columns its lists start with. */
import { registerEntityOverlays, type EntityOverlay } from "@/lib/entity-registry-defaults"

const overlays: Record<string, EntityOverlay> = {
  // Goods are told apart by the maker's article; most have no parent group to show.
  Item: { defaultVisibleKeys: ["code", "name", "article", "manufacturer", "unit"] },
  VatRate: { defaultVisibleKeys: ["code", "name", "percent", "exempt", "isMain"] },
  CustomerOrder: { defaultVisibleKeys: ["number", "date", "customer", "totalAmount", "state", "status"], cardBadge: "state" },
  SupplierOrder: { defaultVisibleKeys: ["number", "date", "supplier", "totalAmount", "expectedDate", "status"], cardBadge: "status" },
  GoodsIssue: { defaultVisibleKeys: ["number", "date", "customer", "totalAmount", "warehouse"] },
  BinTransfer: { defaultVisibleKeys: ["number", "date", "warehouse", "organization"] },
  StockTransfer: { defaultVisibleKeys: ["number", "date", "fromWarehouse", "toWarehouse", "description"] },
  StockWriteOff: { defaultVisibleKeys: ["number", "date", "warehouse", "basisDisplay", "description"] },
  StockSurplus: { defaultVisibleKeys: ["number", "date", "warehouse", "totalAmount", "basisDisplay"] },
  StockCount: { defaultVisibleKeys: ["number", "date", "warehouse", "description"] },
  StorageBin: { defaultVisibleKeys: ["code", "name", "owner"] },
  GoodsReceipt: { defaultVisibleKeys: ["number", "date", "supplier", "totalAmount", "warehouse"] },
}

export function registerTradeEntities(): void {
  registerEntityOverlays(overlays)
}
