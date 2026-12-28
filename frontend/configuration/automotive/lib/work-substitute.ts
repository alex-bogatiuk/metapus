"use client"

import { useCallback, useState } from "react"
import { z } from "zod"
import { ApiError } from "@/lib/api"
import { processingsApi } from "@/lib/api/processings"
import { jsonObjectSnapshot, type JsonObject, type JsonValue } from "@/lib/json-value"

export const WORK_SUBSTITUTE_KEY = "work_substitute"

const issueRefSchema = z.object({
  id: z.string(),
  number: z.string(),
  warehouseId: z.string(),
  warehouseName: z.string().optional(),
  quantity: z.number(),
})

const siblingLineSchema = z.object({
  code: z.number(),
  part: z.enum(["goods", "materials"]),
  workCode: z.number().optional(),
  quantity: z.number(),
})

const reserveTransferSchema = z.object({
  targetSupplyLineCode: z.number(),
  workOrderLine: z.number(),
  transferQty: z.number(),
})

const supplierRefusalSchema = z.object({
  supplierOrderId: z.string(),
  supplierOrderNumber: z.string(),
  lineCode: z.number(),
  supplierId: z.string(),
  supplierName: z.string().optional(),
  available: z.number(),
  refuseQty: z.number(),
  keepQty: z.number(),
  externalNumber: z.string().optional(),
  expectedDate: z.string().optional(),
})

const planSchema = z.object({
  workOrder: z.object({
    id: z.string(),
    number: z.string(),
    version: z.number(),
    status: z.string(),
    workshopStock: z.boolean(),
  }),
  target: z.object({
    lineId: z.string(),
    lineNo: z.number(),
    code: z.number(),
    part: z.enum(["goods", "materials"]),
    workCode: z.number().optional(),
    itemId: z.string(),
    itemName: z.string(),
    article: z.string().optional(),
    requestedArticle: z.string().optional(),
    quantity: z.number(),
    price: z.string().optional(),
    total: z.string().optional(),
  }),
  replacement: z.object({
    itemId: z.string().optional(),
    itemName: z.string(),
    brandId: z.string().optional(),
    brandName: z.string().optional(),
    article: z.string().optional(),
    price: z.string().optional(),
    total: z.string().optional(),
    freeStock: z.number(),
    fitment: z.object({
      status: z.enum(["check", "fits", "excluded"]),
      note: z.string(),
    }),
  }),
  replaceQty: z.number(),
  keepQty: z.number(),
  fullReplace: z.boolean(),
  blocked: z.boolean(),
  toReturn: z.object({
    required: z.boolean(),
    issuedQuantity: z.number(),
    returnQuantity: z.number(),
    issues: z.array(issueRefSchema),
  }),
  toReallocate: z.object({
    hasSupplyOrder: z.boolean(),
    supplyOrderId: z.string().optional(),
    supplyOrderNumber: z.string().optional(),
    supplyOrderLineCode: z.number().optional(),
    reduceOldSupplyQty: z.number(),
    newSupplyQty: z.number(),
    otherLinesNeed: z.number(),
    orderReserveTotal: z.number(),
    reassignedReserve: z.number(),
    autoReleasedReserve: z.number(),
    receiptReserveExcess: z.number(),
    newReserveFromFree: z.number(),
    newToOrder: z.number(),
    reserveTransfers: z.array(reserveTransferSchema),
    supplierRefusals: z.array(supplierRefusalSchema),
    untouchedSameItemLines: z.array(siblingLineSchema),
  }),
  toReagree: z.object({
    required: z.boolean(),
    repairRequestId: z.string().optional(),
    repairRequestNumber: z.string().optional(),
    oldPrice: z.string().optional(),
    newPrice: z.string().optional(),
    oldTotal: z.string().optional(),
    newTotal: z.string().optional(),
    priceDelta: z.string().optional(),
    reason: z.string(),
  }),
})

const appliedSchema = z.object({
  workOrderId: z.string(),
  workOrderNumber: z.string(),
  oldLineCode: z.number(),
  newLineCode: z.number(),
  newItemId: z.string(),
  requestedArticle: z.string().optional(),
  supplyOrderId: z.string().optional(),
  repairRequestId: z.string().optional(),
  estimateVersion: z.number().optional(),
  refusedSuppliersCount: z.number(),
})

export type WorkSubPlan = z.infer<typeof planSchema>
export type WorkSubApplied = z.infer<typeof appliedSchema>

export type WorkOrderLineOption = {
  code: number
  part: "goods" | "materials"
  workCode?: number
  itemId: string
  itemName: string
  quantity: number
  label: string
}

export function extractWorkOrderPartLines(draft: JsonObject): WorkOrderLineOption[] {
  const out: WorkOrderLineOption[] = []
  const parsePart = (part: "goods" | "materials", raw: JsonValue | undefined) => {
    if (!Array.isArray(raw)) return
    for (const entry of raw) {
      if (!entry || typeof entry !== "object" || Array.isArray(entry)) continue
      const row = entry as JsonObject
      const code = Number(row.code ?? 0)
      if (!Number.isInteger(code) || code <= 0) continue
      const itemId = typeof row.itemId === "string" ? row.itemId : ""
      if (!itemId) continue
      const itemObj = row.item && typeof row.item === "object" && !Array.isArray(row.item) ? (row.item as JsonObject) : null
      const itemName = itemObj && typeof itemObj.name === "string" ? itemObj.name : itemId
      const quantity = Number(row.quantity ?? 0)
      const workCode = part === "materials" ? Number(row.workCode ?? 0) : undefined
      const prefix = part === "goods" ? `Товар · строка ${code}` : `Материал (работа ${workCode ?? "—"}) · строка ${code}`
      out.push({
        code,
        part,
        workCode,
        itemId,
        itemName,
        quantity,
        label: `${prefix} · ${itemName} (${quantity})`,
      })
    }
  }
  parsePart("goods", draft.goods)
  parsePart("materials", draft.materials)
  return out
}

export interface WorkSubstitutePayload {
  workOrderId: string
  workOrderVersion: number
  lineCode: number
  quantity?: number
  newItemId?: string
  price?: string
  fitmentChecked?: boolean
  clientAgreed?: boolean
  comment?: string
}

export async function previewWorkSubstitution(payload: WorkSubstitutePayload): Promise<WorkSubPlan> {
  const reply = await processingsApi.preview(WORK_SUBSTITUTE_KEY, "plan", jsonObjectSnapshot(payload))
  return planSchema.parse(reply.data)
}

export async function applyWorkSubstitution(payload: WorkSubstitutePayload): Promise<{ message: string; data: WorkSubApplied }> {
  const reply = await processingsApi.run(WORK_SUBSTITUTE_KEY, "apply", jsonObjectSnapshot(payload))
  return {
    message: reply.result?.message || "Согласованная замена в заказ-наряде выполнена",
    data: appliedSchema.parse(reply.result?.data),
  }
}

export function useWorkSubstitute(workOrderId: string, version: number, lines: WorkOrderLineOption[], onApplied: (msg: string) => void) {
  const [lineCode, setLineCodeState] = useState<number>(() => lines[0]?.code ?? 0)
  const [newItemId, setNewItemIdState] = useState<string>("")
  const [quantity, setQuantityState] = useState<string>("")
  const [price, setPriceState] = useState<string>("")
  const [comment, setComment] = useState<string>("")
  const [fitmentChecked, setFitmentChecked] = useState(false)
  const [clientAgreed, setClientAgreed] = useState(false)
  const [plan, setPlan] = useState<WorkSubPlan | null>(null)
  const [error, setError] = useState<string>("")
  const [busy, setBusy] = useState(false)

  const selectedLine = lines.find(l => l.code === lineCode) ?? lines[0] ?? null
  const activeCode = selectedLine?.code ?? 0

  const resetPlan = useCallback(() => {
    setPlan(null)
    setError("")
    setFitmentChecked(false)
    setClientAgreed(false)
  }, [])

  const setLineCode = useCallback((next: number) => {
    setLineCodeState(next)
    setQuantityState("")
    setPriceState("")
    resetPlan()
  }, [resetPlan])

  const setNewItemId = useCallback((next: string) => {
    setNewItemIdState(next)
    resetPlan()
  }, [resetPlan])

  const setQuantity = useCallback((next: string) => {
    setQuantityState(next)
    resetPlan()
  }, [resetPlan])

  const setPrice = useCallback((next: string) => {
    setPriceState(next)
    resetPlan()
  }, [resetPlan])

  const buildPayload = useCallback((decimalPlaces: number | null): WorkSubstitutePayload | null => {
    if (!activeCode || !newItemId) return null
    const payload: WorkSubstitutePayload = {
      workOrderId,
      workOrderVersion: version,
      lineCode: activeCode,
      newItemId,
      fitmentChecked,
      clientAgreed,
      comment: comment.trim() || undefined,
    }
    const qText = quantity.trim().replace(",", ".")
    if (qText) {
      const qNum = Number(qText)
      if (!Number.isFinite(qNum) || qNum <= 0) return null
      payload.quantity = qNum
    }
    const pText = price.trim().replace(",", ".")
    if (pText && selectedLine?.part === "goods" && decimalPlaces !== null) {
      const pNum = Number(pText)
      if (!Number.isFinite(pNum) || pNum < 0) return null
      const factor = 10 ** decimalPlaces
      payload.price = String(Math.round(pNum * factor))
    }
    return payload
  }, [activeCode, clientAgreed, comment, fitmentChecked, newItemId, price, quantity, selectedLine?.part, version, workOrderId])

  const calculatePlan = useCallback(async (decimalPlaces: number | null) => {
    const payload = buildPayload(decimalPlaces)
    if (!payload) {
      setError("Выберите строку наряда и новый товар для расчёта последствий")
      return
    }
    setBusy(true)
    setError("")
    try {
      const res = await previewWorkSubstitution(payload)
      setPlan(res)
      setFitmentChecked(res.replacement.fitment.status === "fits")
      setClientAgreed(!res.toReagree.required)
    } catch (e) {
      setPlan(null)
      setError(e instanceof ApiError && e.parsedBody?.message ? e.parsedBody.message : "Не удалось рассчитать последствия замены")
    } finally {
      setBusy(false)
    }
  }, [buildPayload])

  const submitApply = useCallback(async (decimalPlaces: number | null) => {
    const payload = buildPayload(decimalPlaces)
    if (!payload) return
    setBusy(true)
    setError("")
    try {
      const res = await applyWorkSubstitution(payload)
      setPlan(null)
      onApplied(res.message)
    } catch (e) {
      setError(e instanceof ApiError && e.parsedBody?.message ? e.parsedBody.message : "Не удалось выполнить замену запчасти")
    } finally {
      setBusy(false)
    }
  }, [buildPayload, onApplied])

  return {
    selectedLine,
    lineCode: activeCode,
    setLineCode,
    newItemId,
    setNewItemId,
    quantity,
    setQuantity,
    price,
    setPrice,
    comment,
    setComment,
    fitmentChecked,
    setFitmentChecked,
    clientAgreed,
    setClientAgreed,
    plan,
    error,
    busy,
    calculatePlan,
    submitApply,
    resetPlan,
  }
}
