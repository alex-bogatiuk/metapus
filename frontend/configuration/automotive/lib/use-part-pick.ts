"use client"

import { useRef, useState } from "react"
import { z } from "zod"
import { useTabState } from "@/hooks/useTabState"
import { usePermissions } from "@/hooks/use-permissions"
import { ApiError } from "@/lib/api"
import { processingsApi } from "@/lib/api/processings"
import { getSessionGeneration, isCurrentSession } from "@/lib/auth-scope"
import { type JsonObject, jsonObjectSnapshot } from "@/lib/json-value"
import { minorUnitsSchema } from "@/lib/money"
import { createTabStateKey } from "@/stores/useTabStateStore"

const result = z.array(z.object({
  fromBrand: z.string(), fromArticle: z.string(), origin: z.string(), brandId: z.string(), brand: z.string(), article: z.string(),
  name: z.string(), itemId: z.string().optional(), kind: z.string(), priority: z.number(),
  fitment: z.object({ status: z.enum(["check", "fits", "excluded"]), note: z.string() }),
  locations: z.array(z.object({ warehouseId: z.string(), warehouse: z.string(), free: z.number(), quantity: z.number(),
    bins: z.array(z.object({ name: z.string(), quantity: z.number() })).optional() })).optional(),
  history: z.array(z.object({ date: z.string(), quantity: z.number() })).optional(),
  supplierId: z.string().optional(), supplier: z.string(), delivery: z.number(), multiple: z.number(), stock: z.number().optional(),
  price: minorUnitsSchema.optional(), purchase: minorUnitsSchema.optional(), inOrder: z.number(),
}))
export type Row = z.infer<typeof result>[number]
type Choice = { row: Row; query: string; quantity: string; checked: boolean }
export const keyFor = (r: Row) => [r.fromBrand, r.fromArticle, r.brandId, r.article, r.supplierId].join(":")
const cartKey = createTabStateKey<{ version: number; lines: Choice[] }>("part-pick.cart")
const fieldsKey = createTabStateKey<JsonObject>("part-pick.fields")
const saved = z.object({ id: z.string().uuid() })
export type WorkOrderTargetPart = "goods" | "materials"
export type WorkOption = { workCode: number; label: string }
export type DeskProps = {
  order?: JsonObject
  workOrder?: JsonObject
  onDone: (id: string) => void
  onBusy?: (busy: boolean) => void
}

function extractWorks(workOrder?: JsonObject): WorkOption[] {
  const raw = workOrder?.works
  if (!Array.isArray(raw)) return []
  const list: WorkOption[] = []
  for (const row of raw) {
    if (!row || typeof row !== "object" || Array.isArray(row)) continue
    const code = Number((row as JsonObject).workCode ?? 0)
    if (!Number.isInteger(code) || code <= 0) continue
    const nameObj = (row as JsonObject).item
    const itemName = nameObj && typeof nameObj === "object" && !Array.isArray(nameObj) && typeof (nameObj as JsonObject).name === "string"
      ? String((nameObj as JsonObject).name)
      : ""
    list.push({ workCode: code, label: itemName ? `Работа ${code} · ${itemName}` : `Работа ${code}` })
  }
  return list
}

export function usePartPick({ order, workOrder, onDone, onBusy }: DeskProps) {
  const { has } = usePermissions()
  const [fields, setFields] = useTabState(fieldsKey, {})
  const doc = workOrder ?? order
  const version = Number(doc?.version ?? 0)
  const [basket, saveBasket] = useTabState(cartKey, { version, lines: [] })
  const cart = basket.version === version ? basket.lines : []
  const setCart = (lines: Choice[]) => saveBasket({ version, lines })
  const [rows, setRows] = useState<Row[]>()
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  const [targetPart, setTargetPart] = useState<WorkOrderTargetPart>("goods")
  const works = extractWorks(workOrder)
  const [selectedWorkCode, setSelectedWorkCode] = useState<number>(() => (works.length === 1 ? works[0].workCode : 0))
  const workCode = selectedWorkCode > 0 && works.some(w => w.workCode === selectedWorkCode)
    ? selectedWorkCode
    : (works.length === 1 ? works[0].workCode : 0)
  const lock = useRef(false)
  const canBuy = has("register:supplier_prices:read")
  const offers = has("processing:part_pick:offers")
  const canWrite = has("processing:part_pick:transfer") && has(
    workOrder ? "document:work_order:update" : order ? "document:customer_order:update" : "document:customer_order:create",
  )
  const get = (name: string) => String(doc?.[name] || fields[name] || "")
  const change = (name: string, value: string) => {
    setRows(undefined)
    setError("")
    setFields({ ...fields, [name]: value, ...(name === "currencyId" && { priceTypeId: "" }) })
  }
  const header = () => {
    const params: JsonObject = workOrder
      ? {
          workOrderId: String(workOrder.id),
          version: Number(workOrder.version),
          targetPart,
          ...(targetPart === "materials" && workCode > 0 ? { workCode } : {}),
        }
      : order
        ? { orderId: String(order.id), version: Number(order.version) }
        : {}
    for (const key of ["vehicleId", "customerId", "warehouseId", "organizationId", "currencyId", "priceTypeId"]) {
      if ((!doc || key === "vehicleId") && get(key)) params[key] = get(key)
    }
    return params
  }
  const run = async (transfer: boolean) => {
    if (lock.current) return
    const generation = getSessionGeneration()
    lock.current = true
    setBusy(true)
    onBusy?.(true)
    setError("")
    try {
      if (transfer) {
        const choices = cart.map(({ row, query, quantity, checked }) => ({
          query, fromBrand: row.fromBrand, fromArticle: row.fromArticle, brandId: row.brandId, article: row.article,
          supplierId: row.supplierId, price: row.price ?? "0", quantity: quantity.replace(",", "."), checked,
        }))
        const reply = await processingsApi.run("part_pick", "transfer", jsonObjectSnapshot({ ...header(), cart: choices }))
        const checked = saved.safeParse(reply.result?.data)
        if (!checked.success) throw new Error()
        if (!isCurrentSession(generation)) return
        setCart([])
        setRows(undefined)
        onDone(checked.data.id)
      } else {
        setRows(undefined)
        const reply = await processingsApi.preview("part_pick", offers ? "offers" : "find", { ...header(), brand: get("brand"), query: get("query") })
        const checked = result.safeParse(reply.data)
        if (!checked.success) throw new Error()
        if (isCurrentSession(generation)) setRows(checked.data)
      }
    } catch (e) {
      if (isCurrentSession(generation)) setError(e instanceof ApiError && e.parsedBody?.message || (transfer
        ? "Не удалось подтвердить перенос. Проверьте документ перед повтором." : "Не удалось выполнить подбор. Повторите поиск."))
    } finally {
      lock.current = false
      setBusy(false)
      onBusy?.(false)
    }
  }
  const add = (row: Row) => setCart([...cart, { row, quantity: String(row.multiple || 1), checked: false, query: get("query") }])
  const edit = (index: number, patch?: Partial<Choice>) => setCart(cart.flatMap((line, i) =>
    i !== index ? [line] : patch ? [{ ...line, ...patch }] : []))
  return {
    rows, cart, edit, add, clear: () => setCart([]), get, change, error, busy, canBuy, canWrite,
    targetPart, setTargetPart, works, workCode, setWorkCode: setSelectedWorkCode,
    search: () => run(false), transfer: () => run(true),
  }
}
