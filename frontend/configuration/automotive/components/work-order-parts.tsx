"use client"

import { ArrowLeftRight, Calculator, PackageSearch } from "lucide-react"
import { useMemo, useState } from "react"
import { toast } from "sonner"
import type { DraftActionsContext } from "@/components/shared/auto-form"
import { ReferenceField } from "@/components/shared/reference-field"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { useCurrencyScale } from "@/hooks/useCurrencyScale"
import { usePermissions } from "@/hooks/use-permissions"
import { moneyText } from "@/lib/grid-paste"
import {
  WORK_SUBSTITUTE_KEY,
  extractWorkOrderPartLines,
  useWorkSubstitute,
  type WorkOrderLineOption,
} from "../lib/work-substitute"
import { PartDesk } from "./part-pick"

function WorkSubstituteBody({
  workOrderId,
  workOrderNumber,
  version,
  currencyId,
  lines,
  canApply,
  onClose,
  onApplied,
}: {
  workOrderId: string
  workOrderNumber: string
  version: number
  currencyId?: string
  lines: WorkOrderLineOption[]
  canApply: boolean
  onClose: () => void
  onApplied: () => void
}) {
  const { decimalPlaces, symbol } = useCurrencyScale(currencyId)
  const money = (amount?: string) => (amount !== undefined && decimalPlaces !== null ? `${moneyText(amount, decimalPlaces)} ${symbol}` : "—")
  const sub = useWorkSubstitute(workOrderId, version, lines, msg => {
    toast.success(msg)
    onApplied()
  })

  const canRunApply = Boolean(
    canApply &&
    sub.plan &&
    !sub.plan.blocked &&
    sub.plan.replacement.fitment.status !== "excluded" &&
    (sub.plan.replacement.fitment.status === "fits" || sub.fitmentChecked) &&
    (!sub.plan.toReagree.required || sub.clientAgreed),
  )

  return (
    <div className="flex flex-col gap-4">
      <FieldGroup className="grid gap-3 sm:grid-cols-2">
        <Field className="sm:col-span-2">
          <FieldLabel htmlFor="sub-line">Строка заказ-наряда № {workOrderNumber}</FieldLabel>
          <Select value={sub.lineCode > 0 ? String(sub.lineCode) : ""} disabled={sub.busy} onValueChange={v => sub.setLineCode(Number(v))}>
            <SelectTrigger id="sub-line"><SelectValue placeholder="Выберите строку" /></SelectTrigger>
            <SelectContent>
              {lines.map(l => <SelectItem key={l.code} value={String(l.code)}>{l.label}</SelectItem>)}
            </SelectContent>
          </Select>
        </Field>
        <Field className="sm:col-span-2">
          <FieldLabel htmlFor="sub-new-item">Новый товар (аналог или замена)</FieldLabel>
          <ReferenceField
            id="sub-new-item"
            apiEndpoint="/catalog/items"
            value={sub.newItemId}
            placeholder="Выберите товар замены"
            disabled={sub.busy}
            onChange={v => sub.setNewItemId(v || "")}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="sub-qty">Количество замены</FieldLabel>
          <Input
            id="sub-qty"
            inputMode="decimal"
            disabled={sub.busy}
            placeholder={sub.selectedLine ? String(sub.selectedLine.quantity) : "1"}
            value={sub.quantity}
            onChange={e => sub.setQuantity(e.target.value)}
          />
        </Field>
        {sub.selectedLine?.part === "goods" && (
          <Field>
            <FieldLabel htmlFor="sub-price">Новая цена (опционально)</FieldLabel>
            <Input
              id="sub-price"
              inputMode="decimal"
              disabled={sub.busy}
              placeholder="По матрице наценок"
              value={sub.price}
              onChange={e => sub.setPrice(e.target.value)}
            />
          </Field>
        )}
        <Field className="sm:col-span-2">
          <FieldLabel htmlFor="sub-comment">Причина замены / комментарий</FieldLabel>
          <Input
            id="sub-comment"
            disabled={sub.busy}
            placeholder="Например: согласованный аналог по отказу поставщика"
            value={sub.comment}
            onChange={e => sub.setComment(e.target.value)}
          />
        </Field>
      </FieldGroup>

      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" variant="outline" disabled={sub.busy || !sub.lineCode || !sub.newItemId} onClick={() => void sub.calculatePlan(decimalPlaces)}>
          <Calculator data-icon="inline-start" />Рассчитать последствия
        </Button>
        {sub.busy && <span role="status" className="text-sm text-muted-foreground">Расчёт…</span>}
      </div>

      {sub.error && <p role="alert" className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm text-destructive">{sub.error}</p>}

      {sub.plan && (
        <div className="flex flex-col gap-3">
          {/* 1. Return from workshop */}
          <section aria-label="Возврат из цеха" className={sub.plan.toReturn.required ? "rounded-md border border-destructive/50 bg-destructive/5 p-3 text-sm" : "rounded-md border bg-muted/30 p-3 text-sm"}>
            <div className="mb-1 flex items-center justify-between gap-2">
              <strong className="font-medium">1. Вернуть из цеха</strong>
              <Badge variant={sub.plan.toReturn.required ? "destructive" : "secondary"}>
                {sub.plan.toReturn.required ? `Требуется возврат: ${sub.plan.toReturn.returnQuantity}` : "Возврат не требуется"}
              </Badge>
            </div>
            {sub.plan.toReturn.required ? (
              <div className="space-y-1 text-xs">
                <p>По строке {sub.plan.target.code} в цехе числится {sub.plan.toReturn.issuedQuantity}. Сначала оформите «Возврат из цеха» на {sub.plan.toReturn.returnQuantity}.</p>
                {sub.plan.toReturn.issues.map(is => (
                  <p key={is.id} className="text-muted-foreground">
                    Выдача {is.number ? `№ ${is.number}` : is.id} · {is.warehouseName || "Склад"} · {is.quantity}
                  </p>
                ))}
              </div>
            ) : (
              <p className="text-xs text-muted-foreground">В цехе по строке {sub.plan.target.code} нет деталей, блокирующих замену.</p>
            )}
          </section>

          {/* 2. Reallocate supply & procurement */}
          <section aria-label="Перераспределение" className="rounded-md border bg-muted/30 p-3 text-sm">
            <div className="mb-1 flex items-center justify-between gap-2">
              <strong className="font-medium">2. Перераспределить (обеспечение и закупка)</strong>
              <Badge variant="outline">
                {sub.plan.toReallocate.hasSupplyOrder ? `Заказ № ${sub.plan.toReallocate.supplyOrderNumber || "—"}` : "Без заказа на обеспечение"}
              </Badge>
            </div>
            <div className="space-y-1 text-xs">
              {sub.plan.toReallocate.hasSupplyOrder ? (
                <>
                  <p>
                    Перенос потребности в обеспечивающем заказе: {sub.plan.toReallocate.reduceOldSupplyQty} → новый резерв со склада: {sub.plan.toReallocate.newReserveFromFree}, дозаказать: {sub.plan.toReallocate.newToOrder}.
                  </p>
                  {sub.plan.toReallocate.reassignedReserve > 0 && (
                    <p>Резерв прежней детали ({sub.plan.toReallocate.reassignedReserve}) автоматически перераспределится на другие строки этого наряда.</p>
                  )}
                  {sub.plan.toReallocate.autoReleasedReserve > 0 && (
                    <p>Излишек резерва заказа ({sub.plan.toReallocate.autoReleasedReserve}) вернётся в свободный остаток склада.</p>
                  )}
                  {sub.plan.toReallocate.receiptReserveExcess > 0 && (
                    <p className="text-amber-700 dark:text-amber-400">
                      Поступивший по приходу резерв ({sub.plan.toReallocate.receiptReserveExcess}) превышает оставшуюся потребность — проверьте перераспределение по складу.
                    </p>
                  )}
                  {sub.plan.toReallocate.supplierRefusals.length > 0 && (
                    <div className="mt-1 space-y-0.5">
                      <p className="font-medium">Отказ по заказам поставщикам:</p>
                      {sub.plan.toReallocate.supplierRefusals.map(r => (
                        <p key={`${r.supplierOrderId}-${r.lineCode}`} className="text-muted-foreground">
                          Заказ поставщику {r.supplierOrderNumber ? `№ ${r.supplierOrderNumber}` : ""} ({r.supplierName || "Поставщик"}), строка {r.lineCode}: отказ {r.refuseQty}, останется в работе {r.keepQty}.
                        </p>
                      ))}
                    </div>
                  )}
                </>
              ) : (
                <p className="text-muted-foreground">Свободный остаток замены на складе: {sub.plan.replacement.freeStock}.</p>
              )}
              {sub.plan.toReallocate.untouchedSameItemLines.length > 0 && (
                <p className="font-medium text-emerald-700 dark:text-emerald-400">
                  Другие строки наряда с той же деталью останутся без изменений: {sub.plan.toReallocate.untouchedSameItemLines.map(s => `строка ${s.code}${s.workCode ? ` (работа ${s.workCode})` : ""} — ${s.quantity}`).join(", ")}.
                </p>
              )}
            </div>
          </section>

          {/* 3. Re-agree with client & fitment */}
          <section aria-label="Пересогласование и применяемость" className="rounded-md border bg-muted/30 p-3 text-sm">
            <div className="mb-1 flex items-center justify-between gap-2">
              <strong className="font-medium">3. Пересогласовать с клиентом</strong>
              <Badge variant={sub.plan.toReagree.required ? "warning" : "secondary"}>
                {sub.plan.toReagree.required ? "Требуется согласование" : "Без пересогласования"}
              </Badge>
            </div>
            <div className="space-y-2 text-xs">
              <p className="text-muted-foreground">{sub.plan.toReagree.reason}</p>
              {sub.plan.toReagree.repairRequestNumber && (
                <p>Связанная заявка на ремонт: <strong>№ {sub.plan.toReagree.repairRequestNumber}</strong> (будет зафиксирована новая версия сметы).</p>
              )}
              {sub.plan.target.part === "goods" && sub.plan.toReagree.oldTotal !== undefined && (
                <p className="font-mono tabular-nums">
                  Было: {money(sub.plan.toReagree.oldTotal)} → Станет: {money(sub.plan.toReagree.newTotal)} (разница: {money(sub.plan.toReagree.priceDelta)})
                </p>
              )}
              <div className="flex items-center gap-2">
                <span>Применимость:</span>
                {sub.plan.replacement.fitment.status === "fits" ? (
                  <Badge variant="success">Подходит</Badge>
                ) : sub.plan.replacement.fitment.status === "excluded" ? (
                  <Badge variant="destructive">Не подходит</Badge>
                ) : (
                  <Badge variant="warning">Нужна проверка</Badge>
                )}
                {sub.plan.replacement.fitment.note && <span className="text-muted-foreground">{sub.plan.replacement.fitment.note}</span>}
              </div>
              {sub.plan.replacement.fitment.status === "check" && (
                <label className="flex items-center gap-2 text-sm">
                  <Checkbox checked={sub.fitmentChecked} disabled={sub.busy} onCheckedChange={v => sub.setFitmentChecked(v === true)} />
                  Применимость нового артикула к автомобилю проверена
                </label>
              )}
              {sub.plan.toReagree.required && (
                <label className="flex items-center gap-2 text-sm">
                  <Checkbox checked={sub.clientAgreed} disabled={sub.busy} onCheckedChange={v => sub.setClientAgreed(v === true)} />
                  Клиент согласовал замену и стоимость
                </label>
              )}
            </div>
          </section>
        </div>
      )}

      <DialogFooter>
        <Button type="button" variant="outline" disabled={sub.busy} onClick={onClose}>Закрыть</Button>
        {canApply && (
          <Button type="button" disabled={sub.busy || !canRunApply} onClick={() => void sub.submitApply(decimalPlaces)}>
            Выполнить замену
          </Button>
        )}
      </DialogFooter>
    </div>
  )
}

export function WorkOrderPartActions({ draft, id, busy, dirty, reload, save }: DraftActionsContext) {
  const { has } = usePermissions()
  const [pickOpen, setPickOpen] = useState(false)
  const [subOpen, setSubOpen] = useState(false)
  const [writing, setWriting] = useState(false)

  const status = typeof draft.status === "string" ? draft.status : "draft"
  const openForWork = status === "draft" || status === "in_progress"
  const lines = useMemo(() => extractWorkOrderPartLines(draft), [draft])

  if (draft.deletionMark || !openForWork) return null

  const canPick = has("processing:part_pick:run") && has("processing:part_pick:transfer") && has("document:work_order:update")
  const canSubPreview = Boolean(id && lines.length > 0 && has(`processing:${WORK_SUBSTITUTE_KEY}:run`))
  const canSubApply = has(`processing:${WORK_SUBSTITUTE_KEY}:apply`) && has("document:work_order:update")

  if (!canPick && !canSubPreview) return null

  return (
    <div className="flex flex-wrap items-center gap-2 px-4 py-1">
      {canPick && (!id || dirty ? (
        <>
          <Button type="button" size="sm" variant="outline" disabled={busy} onClick={save}>Записать для подбора</Button>
          <span className="text-xs text-muted-foreground">Подбор и замена автозапчастей работают с записанным заказ-нарядом.</span>
        </>
      ) : (
        <Dialog open={pickOpen} onOpenChange={next => { if (!writing) setPickOpen(next) }}>
          <DialogTrigger asChild>
            <Button type="button" variant="outline" size="sm" disabled={busy}>
              <PackageSearch data-icon="inline-start" />Подбор автозапчастей
            </Button>
          </DialogTrigger>
          <DialogContent className="max-h-[92dvh] w-[96vw] max-w-7xl grid-cols-[minmax(0,1fr)] overflow-y-auto">
            <DialogHeader>
              <DialogTitle>Подбор автозапчастей в заказ-наряд</DialogTitle>
              <DialogDescription>Корзина дополнит заказ-наряд № {String(draft.number)}. Выберите раздел «Товары» или «Включённые материалы».</DialogDescription>
            </DialogHeader>
            <PartDesk workOrder={{ ...draft, id }} onBusy={setWriting} onDone={() => { setPickOpen(false); reload() }} />
          </DialogContent>
        </Dialog>
      ))}
      {canSubPreview && id && !dirty && (
        <Dialog open={subOpen} onOpenChange={setSubOpen}>
          <DialogTrigger asChild>
            <Button type="button" variant="outline" size="sm" disabled={busy}>
              <ArrowLeftRight data-icon="inline-start" />Замена запчасти
            </Button>
          </DialogTrigger>
          <DialogContent className="max-h-[92dvh] w-[96vw] max-w-2xl overflow-y-auto">
            <DialogHeader>
              <DialogTitle>Согласованная замена запчасти в ремонте</DialogTitle>
              <DialogDescription>Проверьте возврат из цеха, перераспределение обеспечения и согласование с клиентом перед заменой.</DialogDescription>
            </DialogHeader>
            <WorkSubstituteBody
              workOrderId={id}
              workOrderNumber={String(draft.number ?? "")}
              version={Number(draft.version ?? 0)}
              currencyId={typeof draft.currencyId === "string" ? draft.currencyId : undefined}
              lines={lines}
              canApply={canSubApply}
              onClose={() => setSubOpen(false)}
              onApplied={() => { setSubOpen(false); reload() }}
            />
          </DialogContent>
        </Dialog>
      )}
    </div>
  )
}
