import { useCallback, useEffect, useRef, useState } from "react"
import { z } from "zod"
import { processingsApi } from "@/lib/api/processings"
import type { JsonObject } from "@/lib/json-value"

export const RETAIL_POS_KEY = "retail_pos"

const moneyValue = z.union([z.number(), z.string()]).transform((v) =>
  typeof v === "number" ? Math.round(v) : Number.parseInt(v, 10) || 0,
)

export const posRegisterSummarySchema = z.object({
  id: z.string(),
  code: z.string(),
  name: z.string(),
  organizationId: z.string(),
  currencyId: z.string(),
  currencyCode: z.string(),
  currencyDecimalPlaces: z.number(),
  warehouseId: z.string(),
  warehouseName: z.string(),
  cashDeskId: z.string().nullable().optional(),
  priceTypeId: z.string().nullable().optional(),
  retailCustomerId: z.string().nullable().optional(),
  retailCustomerName: z.string().optional(),
  active: z.boolean(),
})

export const openShiftSummarySchema = z.object({
  id: z.string(),
  number: z.string(),
  version: z.number(),
  posRegisterId: z.string(),
  organizationId: z.string(),
  currencyId: z.string(),
  cashierId: z.string().nullable().optional(),
  cashierName: z.string().optional(),
  status: z.string(),
  openedAt: z.string(),
  openingCash: moneyValue,
  closingCash: moneyValue,
  liveCashBalance: moneyValue,
  salesCash: moneyValue,
  salesCard: moneyValue,
  salesSbp: moneyValue,
  returnsCash: moneyValue,
  returnsCard: moneyValue,
  returnsSbp: moneyValue,
  workOrderCash: moneyValue,
  workOrderCard: moneyValue,
  workOrderSbp: moneyValue,
  workOrderRefundCash: moneyValue,
  workOrderRefundCard: moneyValue,
  workOrderRefundSbp: moneyValue,
  cashIn: moneyValue,
  cashOut: moneyValue,
  totalCash: moneyValue,
  totalCard: moneyValue,
  totalSbp: moneyValue,
  totalAmount: moneyValue,
  receiptCount: z.number(),
  draftCount: z.number(),
})

export const shiftReceiptRowSchema = z.object({
  id: z.string(),
  number: z.string(),
  date: z.string(),
  operation: z.enum(["sale", "return", "work_order_payment", "work_order_refund"]),
  posted: z.boolean(),
  customerId: z.string(),
  customerName: z.string(),
  workOrderId: z.string().nullable().optional(),
  workOrderNumber: z.string().optional(),
  originalReceiptId: z.string().nullable().optional(),
  totalAmount: moneyValue,
  cashAmount: moneyValue,
  cardAmount: moneyValue,
  sbpAmount: moneyValue,
})

export const shiftCashOpRowSchema = z.object({
  id: z.string(),
  number: z.string(),
  date: z.string(),
  operation: z.enum(["deposit", "withdrawal"]),
  posted: z.boolean(),
  amount: moneyValue,
})

export const returnableLineSchema = z.object({
  itemId: z.string(),
  itemName: z.string(),
  characteristicId: z.string().nullable().optional(),
  characteristicName: z.string().optional(),
  seriesId: z.string().nullable().optional(),
  seriesName: z.string().optional(),
  binId: z.string().nullable().optional(),
  binName: z.string().optional(),
  unit: z.string(),
  soldQuantity: z.union([z.number(), z.string()]),
  remainingQuantity: z.union([z.number(), z.string()]),
  price: moneyValue,
  vatRateId: z.string().nullable().optional(),
})

export const settlementSchema = z.object({
  receiptId: z.string(), attempt: z.number().optional(), revision: z.number(), action: z.string(), actor: z.string(), at: z.string(),
  payment: z.string(), fiscal: z.string(), applied: z.boolean(), voided: z.boolean(),
  external: z.boolean().optional(), cancelRequested: z.boolean().optional(),
  reason: z.string().optional(), bankRef: z.string().optional(), fiscalRef: z.string().optional(),
  redirect: z.string().url().optional(),
  document: z.object({ drive: z.string(), number: z.string(), sign: z.string(), device: z.string(), date: z.string() }).optional(),
})
export type Settlement = z.infer<typeof settlementSchema>

export const retailPOSStateSchema = z.object({
  connected: z.boolean().optional(),
  settlements: z.array(settlementSchema).optional(),
  registers: z.array(posRegisterSummarySchema),
  selectedRegisterId: z.string().nullable().optional(),
  openShift: openShiftSummarySchema.nullable().optional(),
  receipts: z.array(shiftReceiptRowSchema),
  cashOperations: z.array(shiftCashOpRowSchema),
  originalCustomerId: z.string().optional(),
  returnableLines: z.array(returnableLineSchema).optional(),
})

export type PosRegisterSummary = z.infer<typeof posRegisterSummarySchema>
export type OpenShiftSummary = z.infer<typeof openShiftSummarySchema>
export type ShiftReceiptRow = z.infer<typeof shiftReceiptRowSchema>
export type ShiftCashOpRow = z.infer<typeof shiftCashOpRowSchema>
export type ReturnableLine = z.infer<typeof returnableLineSchema>
export type RetailPOSState = z.infer<typeof retailPOSStateSchema>

export function formatMinor(minor: number, decimals: number, code?: string): string {
  const factor = 10 ** Math.max(decimals, 0)
  const value = minor / factor
  const formatted = new Intl.NumberFormat("ru-RU", {
    minimumFractionDigits: decimals,
    maximumFractionDigits: decimals,
  }).format(value)
  return code ? `${formatted} ${code}` : formatted
}

export function parseMajorToMinor(raw: string, decimals: number): number | null {
  const cleaned = raw.trim().replace(/\s+/g, "").replace(",", ".")
  if (!cleaned) return 0
  if (!/^\d+(\.\d+)?$/.test(cleaned)) return null
  const [whole, frac = ""] = cleaned.split(".")
  if (frac.length > decimals) return null
  const padded = frac.padEnd(decimals, "0")
  const combined = Number.parseInt(whole + padded, 10)
  return Number.isSafeInteger(combined) ? combined : null
}

function errorText(err: Error | { message?: string } | null | undefined): string {
  if (err && typeof err.message === "string" && err.message) {
    return err.message
  }
  return "Не удалось выполнить операцию"
}

export function useRetailPOS(initialPosRegisterId?: string) {
  const [state, setState] = useState<RetailPOSState | null>(null)
  const [selectedRegisterId, setSelectedRegisterId] = useState<string>(initialPosRegisterId ?? "")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const [notice, setNotice] = useState("")
  const lockRef = useRef(false)
  const intent = useRef("")

  const refresh = useCallback(async (registerId?: string, originalReceiptId?: string) => {
    setBusy(true)
    setError("")
    try {
      const params: JsonObject = {}
      const target = registerId ?? selectedRegisterId
      if (target) params.posRegisterId = target
      if (originalReceiptId) params.originalReceiptId = originalReceiptId
      const result = await processingsApi.preview(RETAIL_POS_KEY, "state", params)
      const parsed = retailPOSStateSchema.parse(result.data)
      setState(parsed)
      if (parsed.selectedRegisterId) {
        setSelectedRegisterId(parsed.selectedRegisterId)
      }
      return parsed
    } catch (err) {
      setError(errorText(err instanceof Error ? err : null))
      return null
    } finally {
      setBusy(false)
    }
  }, [selectedRegisterId])

  useEffect(() => {
    void refresh(initialPosRegisterId)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const run = useCallback(async (
    command: "open_shift" | "close_shift" | "checkout" | "cash_op" | "outside" | "dispatch" | "finish",
    params: JsonObject,
    successMessage: string,
  ): Promise<boolean> => {
    if (lockRef.current) return false
    lockRef.current = true
    setBusy(true)
    setError("")
    setNotice("")
    try {
      const preparing = state?.connected && (command === "checkout" || command === "outside")
      if (preparing && !intent.current) intent.current = crypto.randomUUID()
      const response = await processingsApi.run(RETAIL_POS_KEY, command, preparing
        ? { ...params, posRegisterId: selectedRegisterId, intentId: intent.current } : params)
      if (response.jobId) {
        setNotice("Запрос передан. Если связь прервётся, обновите состояние кассы.")
        for (let attempt = 0; attempt < 25; attempt++) {
          const job = await processingsApi.status(RETAIL_POS_KEY, command, response.jobId)
          if (job.status === "completed") break
          if (["failed", "cancelled"].includes(job.status)) throw new Error(job.errorMessage || "Проверьте итог операции в РМК")
          if (attempt === 24) throw new Error("Ответ ещё не получен. Обновите состояние кассы перед продолжением.")
          await new Promise(resolve => setTimeout(resolve, 600))
        }
      }
      if (preparing) intent.current = ""
      setNotice(preparing && command === "checkout" ? "Состав сохранён. Завершите расчёт." : successMessage)
      await refresh(selectedRegisterId)
      return true
    } catch (err) {
      if (state?.connected) {
        const latest = await refresh(selectedRegisterId)
        if (latest?.settlements?.some(entry => !entry.applied && !entry.voided)) intent.current = ""
      }
      setNotice("")
      setError(errorText(err instanceof Error ? err : null))
      return false
    } finally {
      lockRef.current = false
      setBusy(false)
    }
  }, [refresh, selectedRegisterId, state?.connected])

  const connected = Boolean(state?.connected)
  const pending = state?.settlements?.find(e => !e.applied && !e.voided)
  const current = state?.receipts.find(r => r.id === pending?.receiptId)
  const [outside, setOutside] = useState(false)
  const [proof, setProof] = useState<Record<string, string>>({})
  const [paymentReceipt, setPaymentReceipt] = useState("")
  const checkout = async (params: JsonObject, message: string) => {
    if (!outside || !connected) return run("checkout", params, connected ? "Расчёт подготовлен" : message)
    if (!proof.fiscalDate || !Number.isFinite(Date.parse(proof.fiscalDate))) {
      setError("Укажите дату регистрации по чеку")
      return false
    }
    const done = await run("outside", { ...params, ...proof, fiscalDate: new Date(proof.fiscalDate).toISOString(), reason: "outside" }, "Внешний чек учтён")
    if (done) { setProof({}); setOutside(false) }
    return done
  }

  const selectRegister = async (registerId: string) => {
    const next = await refresh(registerId)
    if (!next) return
    intent.current = ""
    setOutside(false)
    setProof({})
    setPaymentReceipt("")
    setNotice("")
  }

  return {
    selectRegister, connected, current, pending, outside, setOutside, proof, setProof, paymentReceipt, setPaymentReceipt, checkout,
    state,
    selectedRegisterId,
    busy,
    error,
    notice,
    setError,
    setNotice,
    refresh,
    run,
  }
}

export function useReconciliation(receiptId: string) {
  const [history, setHistory] = useState<Settlement[]>([])
  const [error, setError] = useState("")
  async function load() {
    try {
      const result = await processingsApi.preview(RETAIL_POS_KEY, "reconcile", { receiptId })
      setHistory(settlementSchema.array().parse(result.data))
    } catch { setError("Не удалось открыть историю сверки") }
  }
  const close = () => { setHistory([]); setError("") }
  return { history, error, load, close }
}
