"use client"

import { useState } from "react"
import type { DocumentActionsContext } from "@/components/shared/auto-form"
import { ToolbarField } from "@/components/shared/processing-toolbar"
import { ReferenceField } from "@/components/shared/reference-field"
import { Button } from "@/components/ui/button"
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { usePermissions } from "@/hooks/use-permissions"
import type { JsonObject, JsonValue } from "@/lib/json-value"
import { optionState } from "@/lib/option-access"
import type { ProcessingFormProps } from "@/lib/processing-forms"
import { newRowKey, referenceDisplayName, ROW_KEY } from "@/lib/table-part-rows"
import { useOptionAccess } from "@/stores/useOptionsStore"
import {
  offerRows, RECOMMENDATIONS_KEY, removedLines, rowsOf, takenRecommendations, useRecommendations, type Recommendation,
} from "../lib/recommendations"
import { RecommendationList } from "./recommendation-list"

const OPEN: JsonObject = { state: "open" }
const OWN_REASON = "__own"

function useAllowed() {
  const { has } = usePermissions()
  return optionState("auto_service", useOptionAccess()) === "enabled" && has(`processing:${RECOMMENDATIONS_KEY}:run`)
}

/** The page of the processing: the recommendations of all the cars or of one. */
export function RecommendationsPage({ values, onChange }: ProcessingFormProps) {
  const vehicle = typeof values.vehicleId === "string" ? values.vehicleId : ""
  const filter = Object.fromEntries(Object.entries(values).filter(([name]) => ["state", "source", "urgent", "from", "to"].includes(name)))
  return (
    <RecommendationList context={vehicle ? { vehicleId: vehicle } : {}} filter={{ ...filter, state: filter.state || "open" }}
      onFilter={next => onChange({ ...values, ...next })}
      lead={<ToolbarField label="Автомобиль" htmlFor="recommendations-vehicle" className="w-56">
        <ReferenceField id="recommendations-vehicle" value={vehicle} apiEndpoint="/catalog/vehicles" placeholder="Все автомобили"
          onChange={vehicleId => onChange({ ...values, vehicleId: vehicleId || null })} />
      </ToolbarField>} />
  )
}

/** The section of the card of a car. */
export function VehicleRecommendations({ id }: { id: string }) {
  const allowed = useAllowed()
  const [filter, setFilter] = useState(OPEN)
  if (!allowed) return null
  return (
    <section className="flex flex-col gap-2" aria-label="Рекомендации">
      <h2 className="text-sm font-semibold">Рекомендации</h2>
      <RecommendationList context={{ vehicleId: id }} filter={filter} onFilter={setFilter} />
    </section>
  )
}

function Summary({ rows }: { rows: readonly Recommendation[] }) {
  const actual = rows.filter(row => row.state === "actual")
  const urgent = actual.filter(row => row.urgent).length
  if (!actual.length) return null
  return <span className="text-muted-foreground">Актуальных: {actual.length}{urgent > 0 && `, срочных: ${urgent}`}</span>
}

/** The recommendations of the car in a work order. New work goes through a request, so the order only shows them. */
export function OrderRecommendations({ saved, draft, busy, appendRows }: DocumentActionsContext) {
  const allowed = useAllowed()
  const vehicle = typeof saved.vehicleId === "string" ? saved.vehicleId : ""
  const [filter, setFilter] = useState(OPEN)
  const { data } = useRecommendations(allowed && vehicle ? { ...OPEN, vehicleId: vehicle } : null, saved.version)
  const advised = new Set(rowsOf(draft.recommendations).map(row => row.itemId))
  const removed = vehicle ? [...removedLines(saved, draft, "works"), ...removedLines(saved, draft, "goods")].filter(row => !advised.has(row.itemId)) : []
  const open = data?.rows ?? []
  if (!allowed || !vehicle || saved.deletionMark || (!open.length && !(appendRows && removed.length))) return null
  return (
    <div role="group" aria-label="Рекомендации" className="flex shrink-0 flex-wrap items-center gap-2 border-b bg-muted/30 px-6 py-2 text-sm">
      {open.length > 0 && <Dialog>
        <DialogTrigger asChild><Button type="button" size="sm" variant="outline">Рекомендации ({open.length})</Button></DialogTrigger>
        <DialogContent className="max-h-[90vh] w-[96vw] max-w-5xl grid-cols-[minmax(0,1fr)] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>Рекомендации автомобилю</DialogTitle>
            <DialogDescription>Чтобы предложить работу в этом заезде, создайте на основании наряда заявку на дополнительные работы.</DialogDescription>
          </DialogHeader>
          <RecommendationList context={{ vehicleId: vehicle }} filter={filter} onFilter={setFilter} revision={saved.version} />
        </DialogContent>
      </Dialog>}
      <Summary rows={open} />
      {appendRows && <Removed from="наряда" rows={removed} busy={busy} defer={rows => appendRows({ recommendations: rows.map(row => ({
        [ROW_KEY]: newRowKey(), itemId: row.itemId, item: row.item ?? null, description: "", quantity: row.quantity, urgent: false,
      })) })} />}
    </div>
  )
}

/** Offers to keep the removed work for a later visit. It never stands in the way of saving. */
function Removed({ from, rows, busy, defer }: { from: string; rows: JsonObject[]; busy: boolean; defer: (rows: JsonObject[]) => void }) {
  if (!rows.length) return null
  return (
    <div role="status" className="flex flex-wrap items-center gap-2">
      <span>Удалено из {from}. Отложить в рекомендации?</span>
      {rows.map(row => {
        const name = referenceDisplayName(row, "itemId") || "Строка " + String(row.lineNo ?? "")
        return <Button key={String(row.lineId)} type="button" size="sm" variant="outline" disabled={busy} onClick={() => defer([row])}>Отложить: {name}</Button>
      })}
      {rows.length > 1 && <Button type="button" size="sm" variant="outline" disabled={busy} onClick={() => defer(rows)}>Отложить все ({rows.length})</Button>}
    </div>
  )
}

/** Keeps a removed line in the estimate as a deferred one: then its document is known. */
export function RemovedFromEstimate({ saved, draft, busy, appendRows, moved }: DocumentActionsContext & { moved: readonly string[] }) {
  const allowed = useAllowed()
  if (!allowed || !appendRows) return null
  const removed = removedLines(saved, draft, "lines").filter(row => !moved.includes(String(row.lineId)) && row.decision !== "declined" && row.decision !== "deferred")
  const linked = removed.filter(row => row.recommendationId)
  const defer = (rows: JsonObject[]) => {
    const codes = new Set(rowsOf(draft.reasons).map(reason => reason.reasonCode))
    const reasons = rowsOf(saved.reasons).filter(reason => !codes.has(reason.reasonCode) && rows.some(row => row.reasonCode === reason.reasonCode))
    appendRows({ reasons, lines: rows.map(row => ({ ...row, decision: "deferred" })) })
  }
  return <>
    <Removed from="сметы" rows={removed.filter(row => !row.recommendationId)} busy={busy} defer={defer} />
    {linked.length > 0 && <span role="status">
      После записи снова {linked.length === 1 ? "станет актуальной рекомендация" : "станут актуальными рекомендации"}: {linked.map(row => referenceDisplayName(row, "itemId")).filter(Boolean).join(", ")}
    </span>}
  </>
}

/** Shows the recommendations of the car of a request and puts the chosen ones into its estimate. */
export function RequestRecommendations({ id, saved, draft, busy, appendRows }: DocumentActionsContext) {
  const allowed = useAllowed()
  const [open, setOpen] = useState(false)
  const [filter, setFilter] = useState(OPEN)
  const [chosen, setChosen] = useState<ReadonlyMap<string, Recommendation>>(new Map())
  const [target, setTarget] = useState(OWN_REASON)
  const { data } = useRecommendations(allowed ? { ...OPEN, requestId: id } : null, saved.version)
  if (!allowed) return null
  const reasons = rowsOf(draft.reasons).filter(reason => Number(reason.reasonCode) > 0)
  const taken = takenRecommendations(draft)
  const rows = data?.rows ?? []
  const toggle = (row: Recommendation) => setChosen(current => {
    const next = new Map(current)
    if (!next.delete(row.id)) next.set(row.id, row)
    return next
  })
  const title = (reason: JsonObject): JsonValue => referenceDisplayName(reason, "reasonId") || reason.complaint || "Типовая причина"

  function apply() {
    appendRows?.(offerRows([...chosen.values()], target === OWN_REASON ? null : Number(target), saved, draft))
    setOpen(false)
  }

  return <>
    <Dialog open={open} onOpenChange={next => { setOpen(next); setChosen(new Map()); setTarget(OWN_REASON) }}>
      <DialogTrigger asChild><Button type="button" size="sm" variant="outline" disabled={busy}>Рекомендации{rows.length > 0 && ` (${rows.length})`}</Button></DialogTrigger>
      <DialogContent className="max-h-[90vh] w-[96vw] max-w-5xl grid-cols-[minmax(0,1fr)] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>Рекомендации автомобилю</DialogTitle>
          <DialogDescription>Выбранное войдёт в смету и после записи заявки станет предложенным. Выполненным оно станет, когда закроют заказ-наряд.</DialogDescription>
        </DialogHeader>
        <RecommendationList context={{ requestId: id }} filter={filter} onFilter={setFilter} revision={saved.version}
          pick={appendRows && { chosen, taken, toggle }} />
        {appendRows && <DialogFooter className="items-end gap-3 sm:justify-between">
          <div className="grid gap-1 text-left">
            <Label htmlFor="recommendation-target">Причина обращения</Label>
            <Select value={target} onValueChange={setTarget}>
              <SelectTrigger id="recommendation-target" className="w-72"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value={OWN_REASON}>Своя причина для каждой</SelectItem>
                {reasons.map(reason => <SelectItem key={String(reason.reasonCode)} value={String(reason.reasonCode)}>{String(reason.reasonCode)} · {String(title(reason))}</SelectItem>)}
              </SelectContent>
            </Select>
            {target !== OWN_REASON && [...chosen.values()].some(row => !row.itemId) &&
              <p className="text-xs text-muted-foreground">Рекомендация без номенклатуры станет отдельной причиной.</p>}
          </div>
          <div className="flex gap-2">
            <DialogClose asChild><Button type="button" variant="outline">Отмена</Button></DialogClose>
            <Button type="button" disabled={!chosen.size || busy} onClick={apply}>Добавить в заявку ({chosen.size})</Button>
          </div>
        </DialogFooter>}
      </DialogContent>
    </Dialog>
    <Summary rows={rows.filter(row => !taken.has(row.id))} />
  </>
}
