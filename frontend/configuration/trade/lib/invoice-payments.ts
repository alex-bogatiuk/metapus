import { useState } from "react"
import useSWR from "swr"
import { minorUnitsSchema } from "@/lib/money"
import { z } from "zod"
import { toast } from "sonner"
import type { JsonObject } from "@/lib/json-value"
import { processingsApi } from "@/lib/api/processings"
import { useAuthStore } from "@/stores/useAuthStore"

export const paymentsKey = "invoice_payments"
const minor = minorUnitsSchema.transform(Number)
const invoice = z.object({
  invoiceVersion: z.number().int().positive(), number: z.string(), amount: minor, paid: minor, notified: z.boolean(),
  basis: z.object({ refType: z.string(), refId: z.string() }).nullable(),
  state: z.enum(["issued", "unknown", "pending", "check", "confirmed", "expired", "canceled", "paid"]),
  link: z.string().refine(value => !value || value.startsWith("https://qr.nspk.ru/")),
  qr: z.string(),
  matches: z.array(z.object({
    receiptId: z.string(), number: z.string(), amount: minor, reconciled: z.boolean(), manual: z.boolean(),
  })),
})
const rows = z.object({ rows: z.array(z.object({
  number: z.string(), date: z.string(), amount: minor,
  status: z.enum(["match", "manual", "conflict", "done"]),
})) })
export const statusText = {
  issued: "Выставлен", unknown: "Ответ банка не получен", pending: "Ожидает оплаты по СБП",
  check: "Срок ссылки истёк. Проверьте банк", confirmed: "Банк подтвердил оплату", expired: "Срок оплаты истёк",
  canceled: "Платёж отменён", paid: "Оплачен",
}
async function encodeFile(file: File) {
  if (file.size > 512 * 1024) throw Error("Выберите выписку до 512 КБ")
  const data = new Uint8Array(await file.arrayBuffer())
  let raw = ""
  for (let i = 0; i < data.length; i += 8192) raw += String.fromCharCode(...data.subarray(i, i + 8192))
  return btoa(raw)
}

export function useInvoicePayments(invoiceId: string) {
  const scope = useAuthStore(s => s.cacheScope)
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState("")
  const [statement, setStatement] = useState("")
  const [preview, setPreview] = useState<z.infer<typeof rows>>()
  const [selected, select] = useState<number>()
  const { data, error, mutate } = useSWR([paymentsKey, scope, invoiceId], async () =>
    invoice.parse((await processingsApi.preview(paymentsKey, "state", { invoiceId })).data),
    { shouldRetryOnError: false, refreshInterval: v => v?.state === "pending" ? 15000 : 0 })
  async function perform(task: () => Promise<void>) {
    if (busy) return
    setBusy(true)
    setMessage("")
    try { await task() }
    catch (e) { setMessage(e instanceof Error && !(e instanceof z.ZodError) ? e.message : "Не удалось проверить расчёты") }
    finally { setBusy(false) }
  }
  async function load(statement: string) {
    const result = await processingsApi.preview(paymentsKey, "settle", { invoiceId, statement })
    setPreview(rows.parse(result.data))
    setStatement(statement)
  }
  const upload = (file: File) => perform(async () => {
    setPreview(undefined)
    setStatement("")
    await load(await encodeFile(file))
  })
  const refresh = () => perform(async () => {
    await mutate()
    if (statement) await load(statement)
  })
  const sbp = () => perform(async () => {
    try {
      if (!data) return
      const job = await processingsApi.run(paymentsKey, "sbp", { invoiceId, invoiceVersion: data.invoiceVersion })
      if (!job.jobId) throw Error("Не удалось поставить проверку в очередь")
      for (let i = 0; i < 30; i++) {
        const s = await processingsApi.status(paymentsKey, "sbp", job.jobId)
        if (s.status === "completed") return
        if (["cancelled", "failed"].includes(s.status)) throw Error(s.errorMessage || "Проверьте подключение СБП")
        await new Promise(resolve => setTimeout(resolve, 750))
      }
      throw Error("Проверка продолжается. Обновите расчёты позже.")
    } finally { await mutate() }
  })
  const settle = () => perform(async () => {
    if (selected === undefined || !data) return
    const params: JsonObject = selected === 0 ? { invoiceId } : { invoiceId, statement, row: selected, manual: preview?.rows[selected - 1].status === "manual" }
    const result = await processingsApi.run(paymentsKey, "settle", { ...params, invoiceVersion: data.invoiceVersion })
    select(undefined)
    toast.success(result.result?.message || "Поступление учтено")
    await mutate()
    if (statement) await load(statement)
  })
  return { data: error ? undefined : data, message: error ? "Проверьте проведение счёта и права на расчёты" : message,
    busy, upload, refresh, sbp, settle, preview, selected, select }
}
