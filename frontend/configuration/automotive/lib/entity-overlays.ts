/** Entity overlays of the add-on: which columns its lists start with. */
import {
  customerOrderOverlay,
  withDocumentBatches,
  WorkshopIssueDetails,
  WorkshopIssueForm,
} from "@/configuration/trade/lib/entity-overlays"
import { lazy } from "react"
import { CounterpartyDossierSection } from "../components/counterparty-dossier"
import { ReceiptOrderLabels } from "../components/receipt-order-labels"
import { VehicleDetails } from "../components/vehicle-details"
import { registerEntityOverlays, type EntityOverlay } from "@/lib/entity-registry-defaults"

const overlays: Record<string, EntityOverlay> = {
  Counterparty: { detailContent: CounterpartyDossierSection },
  CustomerOrder: { ...customerOrderOverlay, formComponent: lazy(() => import("../components/part-order")) },
  GoodsReceipt: { detailContent: withDocumentBatches("GoodsReceipt", ReceiptOrderLabels), defaultVisibleKeys: ["number", "date", "supplier", "totalAmount", "warehouse"] },
  StorageBin: { defaultVisibleKeys: ["code", "name", "owner", "zone", "rack", "row", "shelf", "barcode"] },
  RepairRequest: {
    formComponent: lazy(() => import("../components/repair-request-form")),
    defaultVisibleKeys: ["number", "date", "clientName", "phone", "model", "plannedAt", "advisor", "totalAmount", "agreedAmount"],
    defaultFilterKeys: ["phone", "clientName", "model", "advisorId", "plannedAt"],
  },
  VehicleInspection: {
    formComponent: lazy(() => import("../components/vehicle-inspection-form")),
    defaultVisibleKeys: ["number", "date", "vehicle", "clientName", "advisor", "mileage", "revision"],
    defaultFilterKeys: ["vehicleId", "clientName", "advisorId"],
  },
  VehicleEquipment: { defaultVisibleKeys: ["code", "name"] },
  WorkClass: { defaultVisibleKeys: ["code", "name"] },
  WorkPackage: { defaultVisibleKeys: ["code", "name", "reason"] },
  RefusalReason: { defaultVisibleKeys: ["code", "name"] },
  RepairReason: { defaultVisibleKeys: ["code", "name"] },
  WorkOrder: {
    formComponent: lazy(() => import("../components/reception-form")),
    defaultVisibleKeys: ["number", "date", "vehicle", "customer", "advisor", "totalAmount", "state"],
    defaultFilterKeys: ["vehicleId", "advisorId", "stateId", "customerId"],
    cardBadge: "state",
  },
  WorkshopIssue: { formComponent: WorkshopIssueForm, detailContent: WorkshopIssueDetails, defaultVisibleKeys: ["number", "date", "workOrder", "warehouse", "workshop", "serviceBay", "recipient"] },
  WorkshopReturn: { detailContent: withDocumentBatches("WorkshopReturn"), defaultVisibleKeys: ["number", "date", "workOrder", "warehouse", "workshop", "serviceBay", "returnedBy"] },
  RepairKind: { defaultVisibleKeys: ["code", "name", "walkInCustomer"] },
  Workshop: { defaultVisibleKeys: ["code", "name", "owner"] },
  ServiceBay: { defaultVisibleKeys: ["code", "name", "owner"] },
  Vehicle: { detailContent: VehicleDetails, defaultVisibleKeys: ["name", "plate", "vin", "proprietor", "make", "model", "trim", "mileage"] },
  VehicleMake: { defaultVisibleKeys: ["code", "name", "country"] },
  VehicleModel: { defaultVisibleKeys: ["name", "owner", "generation"] },
  VehicleTrim: { defaultVisibleKeys: ["name", "owner", "engine", "power", "transmission", "drive", "yearFrom", "yearTo"] },
  PartBrand: { defaultVisibleKeys: ["code", "name", "country", "original", "quality"] },
  PartBrandSynonym: { defaultVisibleKeys: ["name", "owner"] },
  PriceListLoad: { defaultVisibleKeys: ["number", "date", "supplier", "author", "fileName", "added", "changed", "removed", "skipped"] },
}

export function registerAutomotiveEntities(): void {
  registerEntityOverlays(overlays)
}
