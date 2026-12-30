import { z } from "zod"
import { processingsApi } from "@/lib/api/processings"
import type { JsonObject } from "@/lib/json-value"
import { formatReportCell } from "@/lib/report-cell"

export const SERIES_TRACE_KEY = "series_trace"

const qtyValue = z.union([z.number(), z.string()]).transform((v) =>
  typeof v === "number" ? v : Number.parseFloat(v.replace(",", ".")) || 0,
)

export const documentRefSchema = z.object({
  type: z.string(),
  id: z.string(),
  name: z.string(),
  url: z.string().optional(),
})

export const seriesCardSchema = z.object({
  id: z.string(),
  code: z.string(),
  name: z.string(),
  batchNumber: z.string().optional(),
  itemId: z.string(),
  itemName: z.string(),
  characteristicId: z.string().nullable().optional(),
  characteristicName: z.string().optional(),
  productionDate: z.string().nullable().optional(),
  expiryDate: z.string().nullable().optional(),
  serialNumber: z.boolean(),
  originDocument: documentRefSchema.nullable().optional(),
})

export const warehouseBalanceSchema = z.object({
  organizationId: z.string(),
  organizationName: z.string().optional(),
  warehouseId: z.string(),
  warehouseName: z.string(),
  customerOrderId: z.string().nullable().optional(),
  customerOrderName: z.string().optional(),
  customerOrderUrl: z.string().optional(),
  quantity: qtyValue,
})

export const binBalanceSchema = z.object({
  organizationId: z.string(),
  warehouseId: z.string(),
  warehouseName: z.string(),
  binId: z.string().nullable().optional(),
  binName: z.string(),
  quantity: qtyValue,
})

export const workshopBalanceSchema = z.object({
  organizationId: z.string(),
  workOrderId: z.string(),
  workOrderName: z.string(),
  workOrderUrl: z.string().optional(),
  lineCode: z.string(),
  warehouseId: z.string(),
  warehouseName: z.string(),
  quantity: qtyValue,
})

export const historyEntrySchema = z.object({
  period: z.string(),
  register: z.string(),
  registerLabel: z.string(),
  recordType: z.enum(["receipt", "expense"]),
  document: documentRefSchema,
  organizationId: z.string(),
  organizationName: z.string().optional(),
  warehouseId: z.string(),
  warehouseName: z.string(),
  orderRef: documentRefSchema.nullable().optional(),
  lineCode: z.string().optional(),
  delta: qtyValue,
  stockBalance: qtyValue,
  workshopBalance: qtyValue,
})

export const traceResultSchema = z.object({
  series: seriesCardSchema,
  totalStock: qtyValue,
  totalWorkshop: qtyValue,
  warehouses: z.array(warehouseBalanceSchema),
  bins: z.array(binBalanceSchema),
  workshop: z.array(workshopBalanceSchema),
  history: z.array(historyEntrySchema),
})

export const documentBatchSchema = z.object({
  seriesId: z.string(),
  code: z.string(),
  name: z.string(),
  batchNumber: z.string().optional(),
  itemId: z.string(),
  itemName: z.string(),
  characteristicId: z.string().nullable().optional(),
  characteristicName: z.string().optional(),
  productionDate: z.string().nullable().optional(),
  expiryDate: z.string().nullable().optional(),
  serialNumber: z.boolean(),
  originDocument: documentRefSchema.nullable().optional(),
  movedQty: qtyValue,
  remainingStock: qtyValue,
  remainingWorkshop: qtyValue,
})

export const documentBatchesResultSchema = z.object({
  document: documentRefSchema,
  batches: z.array(documentBatchSchema),
})

export const availableRowSchema = z.object({
  characteristicId: z.string().nullable().optional(),
  characteristicName: z.string().optional(),
  seriesId: z.string().nullable().optional(),
  seriesName: z.string().optional(),
  batchNumber: z.string().optional(),
  productionDate: z.string().nullable().optional(),
  expiryDate: z.string().nullable().optional(),
  serialNumber: z.boolean().optional(),
  binId: z.string().nullable().optional(),
  binName: z.string().optional(),
  freeQty: qtyValue,
  reservedQty: qtyValue,
  totalAvailable: qtyValue,
})

export const availableResultSchema = z.object({
  organizationId: z.string(),
  warehouseId: z.string(),
  itemId: z.string(),
  itemName: z.string(),
  useCharacteristics: z.boolean(),
  useSeries: z.boolean(),
  serialNumbers: z.boolean(),
  useBins: z.boolean(),
  totalFree: qtyValue,
  totalReserved: qtyValue,
  rows: z.array(availableRowSchema),
})

export type TraceResult = z.infer<typeof traceResultSchema>
export type DocumentBatchesResult = z.infer<typeof documentBatchesResultSchema>
export type AvailableRow = z.infer<typeof availableRowSchema>
export type AvailableResult = z.infer<typeof availableResultSchema>

export function formatQty(value: number): string {
  return formatReportCell(value, { key: "quantity", label: "", type: "quantity" })
}

export async function fetchSeriesTrace(seriesId: string): Promise<TraceResult> {
  const res = await processingsApi.preview(SERIES_TRACE_KEY, "trace", { seriesId })
  return traceResultSchema.parse(res.data)
}

export async function fetchDocumentBatches(documentType: string, documentId: string): Promise<DocumentBatchesResult> {
  const res = await processingsApi.preview(SERIES_TRACE_KEY, "document_batches", {
    documentType,
    documentId,
  })
  return documentBatchesResultSchema.parse(res.data)
}

export async function fetchAvailableStock(params: {
  organizationId: string
  warehouseId: string
  itemId: string
  characteristicId?: string
  customerOrderId?: string
  binId?: string
}): Promise<AvailableResult> {
  const payload: JsonObject = {
    organizationId: params.organizationId,
    warehouseId: params.warehouseId,
    itemId: params.itemId,
  }
  if (params.characteristicId) payload.characteristicId = params.characteristicId
  if (params.customerOrderId) payload.customerOrderId = params.customerOrderId
  if (params.binId) payload.binId = params.binId
  const res = await processingsApi.preview(SERIES_TRACE_KEY, "available", payload)
  return availableResultSchema.parse(res.data)
}
