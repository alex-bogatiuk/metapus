"use client"

import Image from "next/image"
import Link from "next/link"
import { Copy, RefreshCw } from "lucide-react"
import { toast } from "sonner"
import { ProcessingToolbar, ToolbarField } from "@/components/shared/processing-toolbar"
import { ReferenceField } from "@/components/shared/reference-field"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { usePermissions } from "@/hooks/use-permissions"
import type { ProcessingFormProps } from "@/lib/processing-forms"
import { statusText, useInvoicePayments } from "../lib/invoice-payments"
import { formatMinor } from "../lib/retail-pos"

const money = (amount: number) => formatMinor(amount, 2, "₽")
const rowText = { match: "Совпадение", manual: "Нужна сверка", done: "Сверено", conflict: "Расхождение" }
const routes: Record<string, string> = { CustomerOrder: "customer-orders", GoodsIssue: "goods-issues", WorkOrder: "work-orders" }

export function InvoicePaymentsForm({ values, onChange, disabled }: ProcessingFormProps) {
  const id = typeof values.invoiceId === "string" ? values.invoiceId : ""
  return <div className="flex flex-col gap-4">
    <ProcessingToolbar>
      <ToolbarField label="Счёт на оплату" htmlFor="invoice-select" className="w-full max-w-sm">
        <ReferenceField id="invoice-select" apiEndpoint="/document/payment-invoice" value={id} disabled={disabled}
          placeholder="Выберите проведённый счёт" onChange={invoiceId => onChange({ invoiceId })} />
      </ToolbarField>
      <Button variant="outline" asChild><Link href="/documents/payment-invoices">Все счета</Link></Button>
    </ProcessingToolbar>
    {id && <InvoiceDetails key={id} id={id} />}
  </div>
}

export function InvoiceDetails({ id }: { id: string }) {
  const { has } = usePermissions()
  if (!has("processing:invoice_payments:run")) return null
  return <Payments key={id} id={id} settleAllowed={has("processing:invoice_payments:settle") && has("document:bank_receipt:create") && has("document:bank_receipt:post")} sbpAllowed={has("processing:invoice_payments:sbp")} />
}

function Payments({ id, settleAllowed, sbpAllowed }: { id: string; settleAllowed: boolean; sbpAllowed: boolean }) {
  const { data, message, busy, refresh, sbp, upload, preview, selected, select, settle } = useInvoicePayments(id)
  const row = selected ? preview?.rows[selected - 1] : undefined
  const rest = data ? data.amount - data.paid : 0
  return <section aria-label="Оплаты по счёту" className="flex min-w-0 flex-col gap-4 rounded-md border p-4 text-sm">
    <div className="flex flex-wrap items-center gap-3">
      <Link href={`/documents/payment-invoices/${id}`} className="font-medium underline">Счёт {data?.number}</Link>
      {data?.basis && <Link className="underline" href={`/documents/${routes[data.basis.refType]}/${data.basis.refId}`}>Основание</Link>}
      {data && <Badge variant="secondary">{statusText[data.state]}</Badge>}
      <Button type="button" className="ml-auto" size="sm" variant="outline" disabled={busy} onClick={refresh}><RefreshCw data-icon="inline-start" />Обновить расчёты</Button>
    </div>
    {message && <Alert variant="destructive"><AlertDescription>{message}</AlertDescription></Alert>}
    {data && <>
      <div className="flex flex-wrap items-center gap-4 tabular-nums">
        <span>Выставлено {money(data.amount)}</span>
        <span>Зачтено {money(data.paid)}</span>
        <strong>Осталось {money(rest)}</strong>
      </div>
      {data.notified && <p>Получено уведомление банка</p>}
      {data.link && <div className="flex flex-wrap items-center gap-4">
        <Image unoptimized width={192} height={192} alt="QR для тестовой оплаты СБП" src={`data:image/png;base64,${data.qr}`} />
        <div className="flex min-w-0 flex-1 flex-col items-start gap-2">
          <strong>СБП · Тестовый терминал</strong>
          <a target="_blank" rel="noreferrer" className="break-all underline" href={data.link}>{data.link}</a>
          <Button type="button" size="sm" variant="outline" onClick={async () => {
            try { await navigator.clipboard.writeText(data.link); toast.success("Ссылка скопирована") }
            catch { toast.error("Скопируйте ссылку вручную") }
          }}><Copy data-icon="inline-start" />Скопировать ссылку</Button>
        </div>
      </div>}
      {sbpAllowed && ["issued", "unknown", "pending", "check"].includes(data.state) &&
        <Button type="button" disabled={busy} className="self-start" onClick={sbp}>{data.state === "issued" ? "Создать ссылку СБП · DEMO" : "Проверить СБП в банке"}</Button>}
      {["expired", "canceled"].includes(data.state) && <p>Для нового платежа выставьте другой счёт на актуальный остаток.</p>}
      {data.state === "confirmed" && settleAllowed && <Button type="button" disabled={busy} className="self-start" onClick={() => select(0)}>Провести поступление</Button>}
      {data.matches.map(m => <div key={m.receiptId} className="flex flex-wrap items-center gap-3">
        <Link className="underline" href={`/documents/bank-receipts/${m.receiptId}`}>Поступление № {m.number}</Link>
        <span className="tabular-nums">{money(m.amount)}</span>
        <Badge variant="outline">{m.manual ? "Сверено вручную" : m.reconciled ? "Сверено" : "Ждём выписку"}</Badge>
      </div>)}
      {settleAllowed && <>
        <Field className="max-w-md">
          <FieldLabel htmlFor={`statement-${id}`}>Банковская выписка</FieldLabel>
          <Input id={`statement-${id}`} type="file" accept=".txt" disabled={busy} onChange={e => {
            const file = e.target.files?.[0]
            e.target.value = ""
            if (file) void upload(file)
          }} />
          <FieldDescription>1CClientBankExchange 1.03 · Windows-1251 · до 512 КБ</FieldDescription>
        </Field>
        {preview && <Table>
          <TableHeader><TableRow><TableHead>Поручение</TableHead><TableHead>Зачислено</TableHead><TableHead className="text-right">Сумма</TableHead><TableHead>Результат</TableHead><TableHead>Действие</TableHead></TableRow></TableHeader>
          <TableBody>{preview.rows.map((r, i) => <TableRow key={i}>
            <TableCell>№ {r.number}</TableCell><TableCell>{r.date}</TableCell><TableCell className="text-right tabular-nums">{money(r.amount)}</TableCell>
            <TableCell>{rowText[r.status]}</TableCell>
            <TableCell>{r.status === "conflict" ? "Сверьте реквизиты и статус банка" : r.status !== "done" &&
              <Button type="button" size="sm" variant="outline" disabled={busy} onClick={() => select(i + 1)}>{r.status === "manual" ? "Сверить вручную" : "Сверить"}</Button>}</TableCell>
          </TableRow>)}</TableBody>
        </Table>}
        <Dialog open={selected !== undefined} onOpenChange={open => { if (!open) select(undefined) }}>
          <DialogContent>
            <DialogHeader><DialogTitle>Подтвердите оплату счёта {data.number}</DialogTitle>
              <DialogDescription>{row ? `Поручение № ${row.number} от ${row.date} на ${money(row.amount)}.` : `СБП на ${money(rest)}.`}
                {" "}{row?.status === "manual" && "В назначении нет точного идентификатора. Сверьте операцию в банке до подтверждения. "}
                {data.state === "paid" ? "Строка будет связана с проведённым поступлением." : "Будет проведено поступление на счёт."}</DialogDescription>
            </DialogHeader>
            {message && <Alert variant="destructive"><AlertDescription>{message}</AlertDescription></Alert>}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => select(undefined)}>Отмена</Button>
              <Button type="button" disabled={busy} onClick={settle}>Подтвердить</Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </>}
    </>}
  </section>
}
