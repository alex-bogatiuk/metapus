"use client"

import { useState } from "react"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogTitle, DialogDescription, DialogHeader } from "@/components/ui/dialog"
import { Field, FieldLabel, FieldGroup } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import type { JsonObject } from "@/lib/json-value"
import { useReconciliation, type Settlement } from "../lib/retail-pos"

const labels: Record<string, string> = {
  ready: "ожидает запуска", unknown: "итог неизвестен", pending: "ожидается подтверждение",
  held: "сумма зарезервирована", confirmed: "подтверждено", failed: "отказ", cancelled: "отменено",
}
const actions: Record<string, string> = {
  pay: "Оплата или возврат", check_payment: "Проверка эквайринга", capture: "Списание",
  cancel: "Отмена авторизации", register: "Регистрация чека", check_receipt: "Поиск чека",
  retry_receipt: "Разрешена новая попытка", outside: "Чек вне системы", apply: "Проведение", void: "Отказ от расчёта", stop: "Запрошена отмена", checkout: "Подготовка",
}

export function evidenceText(e: Settlement) {
  if (e.voided) return "Расчёт отменён"
  if (e.document) return [e.external ? "Внесён вручную" : "Зарегистрирован", "ФН " + e.document.drive,
    "ФД " + e.document.number, "ФП " + e.document.sign].join(" · ")
  return "Чек — " + labels[e.fiscal]
}

export function Reconciliation({ receiptId }: { receiptId: string }) {
  const { history, error, load, close } = useReconciliation(receiptId)
  return <>
    <Button type="button" size="sm" variant="link" onClick={() => void load()}>История сверки</Button>
    <Dialog open={history.length > 0 || !!error} onOpenChange={close}>
      <DialogContent className="max-h-[80vh] overflow-y-auto">
        <DialogHeader><DialogTitle>Сверка чека</DialogTitle><DialogDescription>{error || "Последние события показаны первыми"}</DialogDescription></DialogHeader>
        {history.map(e => <div key={e.revision} className="flex flex-col gap-1 text-sm">
          <strong>{new Date(e.at).toLocaleString("ru-RU")} · {actions[e.action.replace(/^(start|result|manual)_/, "")]}</strong>
          <span>{e.action.startsWith("manual_") ? "Ручной поиск у провайдера" : e.action.startsWith("start_") ? "Запуск" : "Итог"} · {e.actor}</span>
          <span>Оплата — {labels[e.payment]} {e.bankRef}</span>
          <span>{evidenceText(e)} {e.fiscalRef}</span>
        </div>)}
      </DialogContent>
    </Dialog>
  </>
}

interface Props {
  entry: Settlement
  title: string
  refund: boolean
  disabled: boolean
  canResolve: boolean
  run: (command: "dispatch" | "finish", params: JsonObject, message: string) => Promise<boolean>
}

export function SettlementPanel({ entry: e, disabled, canResolve, run, title, refund }: Props) {
  const [reference, setReference] = useState("")
  const bank = e.payment !== "confirmed"
  const lookup = bank ? "check_payment" : "check_receipt"
  const missing = bank ? !e.bankRef : !e.fiscalRef
  const verify = ["unknown", "pending"].includes(bank ? e.payment : e.fiscal)
  const button = (step: string, label: string, secondary = false) => {
    const params: JsonObject = { receiptId: e.receiptId, revision: e.revision, step }
    if (step === lookup && missing) Object.assign(params, { reference: reference.trim(), reason: "provider" })
    return <Button type="button" size="sm" disabled={disabled || (step === lookup && missing && !reference.trim())}
      variant={secondary ? "outline" : "default"}
      onClick={() => void run(["apply", "void", "stop", "retry_receipt"].includes(step) ? "finish" : "dispatch", params, "Состояние расчёта обновлено")}>{label}</Button>
  }
  return <Alert>
    <AlertTitle>{title}</AlertTitle>
    <AlertDescription className="flex flex-col items-start gap-2" aria-live="polite">
      <span>Оплата — {labels[e.payment]} {e.bankRef} · {evidenceText(e)} {e.fiscalRef}</span>
      {verify && missing && <span className="break-all">Идентификатор для поиска — {e.receiptId}{!bank && e.attempt ? "-" + e.attempt : ""}</span>}
      {e.reason === "mismatch" && <strong>Данные провайдера расходятся с чеком. Проверьте устройство и документ.</strong>}
      {e.cancelRequested && bank && e.payment !== "cancelled" && <span>Отмена запрошена. Проверьте результат у банка.</span>}
      {verify && <strong>{bank ? "Проверьте оплату. Повторно деньги не принимайте." : "Оплата принята. Проверьте чек, не пробивайте его повторно."}</strong>}
      {verify && missing && (canResolve ? <Field className="max-w-sm">
        <FieldLabel htmlFor="provider-id">Идентификатор {bank ? "операции ЮKassa" : "чека CloudKassir"} из кабинета</FieldLabel>
        <Input id="provider-id" value={reference} maxLength={64} onChange={event => setReference(event.target.value)} />
      </Field> : <span>Передайте чек ответственному за сверку.</span>)}
      <div className="flex flex-wrap gap-2">
        {e.redirect && !e.cancelRequested && <Button asChild size="sm"><a href={e.redirect} target="_blank" rel="noreferrer">Перейти к оплате</a></Button>}
        {e.fiscal === "failed" && !canResolve && <span>Касса подтвердила отказ. Обратитесь к ответственному за сверку.</span>}
        {e.payment === "ready" && button("pay", refund ? "Вернуть на карту" : "Оформить оплату картой")}
        {e.payment === "held" && !e.cancelRequested && button("capture", "Списать с карты")}
        {e.payment === "held" && button("cancel", "Отменить авторизацию", true)}
        {canResolve && e.fiscal === "failed" && e.reason === "not_registered" && button("retry_receipt", "Разрешить новую попытку после отказа")}
        {!bank && e.fiscal === "ready" && button("register", refund ? "Пробить чек возврата" : "Пробить чек")}
        {verify && (!missing || canResolve) && button(lookup, bank ? "Проверить оплату" : "Найти чек")}
        {bank && verify && !refund && !e.cancelRequested && button("stop", "Запросить отмену", true)}
        {e.fiscal === "confirmed" && button("apply", "Отразить в учёте")}
        {((["ready", "cancelled", "failed"].includes(e.payment)) || (!bank && !e.bankRef && ["ready", "failed"].includes(e.fiscal))) &&
          button("void", "Отказаться от расчёта", true)}
      </div>
    </AlertDescription>
  </Alert>
}

const proofFields = [
  ["drive", "Номер ФН"], ["fd", "Номер ФД"], ["sign", "Фискальный признак"], ["device", "Номер ККТ"],
  ["fiscalDate", "Дата и время регистрации"], ["reference", "ID операции банка при оплате картой"],
]
export function OutsideForm({ proof, change }: { proof: Record<string, string>, change: (value: Record<string, string>) => void }) {
  return <FieldGroup className="grid gap-3 sm:grid-cols-3">
    {proofFields.map(([name, label]) => <Field key={name}>
      <FieldLabel htmlFor={"outside-" + name}>{label}</FieldLabel>
      <Input id={"outside-" + name} type={name === "fiscalDate" ? "datetime-local" : "text"}
        value={proof[name] ?? ""} onChange={event => change({ ...proof, [name]: event.target.value })} />
    </Field>)}
  </FieldGroup>
}
