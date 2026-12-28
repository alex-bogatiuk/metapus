"use client"

import Link from "next/link"
import { useRouter } from "next/navigation"
import { useEffect, useRef, useState } from "react"
import useSWR from "swr"
import { toast } from "sonner"
import { z } from "zod"
import AutoForm, { type DocumentActionsContext } from "@/components/shared/auto-form"
import { ReferenceField } from "@/components/shared/reference-field"
import { showApiError } from "@/components/shared/show-api-error"
import { Button } from "@/components/ui/button"
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { Label } from "@/components/ui/label"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { usePermissions } from "@/hooks/use-permissions"
import { processingsApi } from "@/lib/api/processings"
import { getSessionGeneration } from "@/lib/auth-scope"
import { invalidateListPage } from "@/lib/entity-list-cache"
import type { EntityFormProps } from "@/lib/entity-registry"
import { buildEntityUrlByRoute } from "@/lib/entity-url"
import type { JsonValue } from "@/lib/json-value"
import { moneyText } from "@/lib/grid-paste"
import { isRow } from "@/lib/http-contracts"
import { minorUnitsSchema } from "@/lib/money"
import { optionState } from "@/lib/option-access"
import { newRowKey, ROW_KEY } from "@/lib/table-part-rows"
import { useOptionAccess } from "@/stores/useOptionsStore"

import { Decisions, EstimateVersions } from "./estimate-decisions"
import { EstimatePicker } from "./estimate-picker"
import { RemovedFromEstimate, RequestRecommendations } from "./recommendations"
import { SERVICE_APPOINTMENTS_KEY } from "../lib/service-appointments"

const reception = "repair_reception"
const trace = z.object({ source: z.number(), reason: z.number(), part: z.enum(["works", "goods"]), target: z.number() })
const finding = z.object({ recommendationId: z.string().uuid(), reasonId: z.string().uuid().optional(), reason: z.string(), complaint: z.string(), act: z.string() })
const status = z.object({
  /** The order the work goes to; not linked until the first transfer into an order that came before the request. */
  orderId: z.string().uuid().optional(), number: z.string().optional(), linked: z.boolean(), open: z.boolean(),
  waiting: z.number(), waitingAmount: minorUnitsSchema,
  moved: z.array(z.string()).default([]), lines: z.array(trace).default([]), findings: z.array(finding).default([]),
  vehicleId: z.string().uuid().optional(), customerId: z.string().uuid().optional(),
})
type Status = z.infer<typeof status>
const accepted = z.object({ orderId: z.string().uuid() })
/** The links with recommendations are kept with the rows, of no use to people. */
const hiddenFields = ["reasons.recommendationId", "lines.recommendationId"]
const orderPath = (id?: string) => buildEntityUrlByRoute("work-order", "document", id)

export default function RepairRequestForm({ entityName, id }: EntityFormProps) {
  const { has } = usePermissions()
  const optionAccess = useOptionAccess()
  const enabled = optionState("auto_service", optionAccess) === "enabled"
  const schedulingEnabled = optionState("resource_scheduling", optionAccess) === "enabled"
  const canSchedule = enabled && schedulingEnabled && has(`processing:${SERVICE_APPOINTMENTS_KEY}:run`)
  const check = enabled && id && has("processing:repair_reception:run") && has("document:work_order:read")
  const { data, error, mutate } = useSWR(
    check ? [getSessionGeneration(), reception, id] : null,
    async () => status.parse((await processingsApi.preview(reception, "status", { requestId: id! })).data),
    { shouldRetryOnError: false },
  )
  const canPick = enabled && has("processing:estimate_pick:run") && has("document:repair_request:update")
    && has("register:maintenance_components:read") && has("catalog:item:read")
  const canAccept = has("processing:repair_reception:accept") && has("document:work_order:create")
    && has("catalog:vehicle:read") && has("catalog:counterparty:read")
  const finished = !!data?.linked && !data.open

  return (
    <AutoForm entityName={entityName} id={id} entityType="document" routePrefix="repair-request" readOnly={finished || !enabled}
      hiddenFields={hiddenFields}
      renderDocumentActions={context => {
        if (context.saved.deletionMark) return null
        const key = context.saved.version
        const editable = !finished && (!check || data)
        return (
          <div className="flex shrink-0 flex-wrap items-center gap-2 border-b bg-muted/30 px-6 py-2 text-sm empty:hidden">
            <AfterSave version={context.saved.version} refresh={() => void mutate()} />
            {data?.orderId && <Button asChild size="sm"><Link href={orderPath(data.orderId)}>Открыть заказ-наряд</Link></Button>}
            {canSchedule && !finished && (
              <Button asChild size="sm" variant="outline">
                <Link href={`/processings/${SERVICE_APPOINTMENTS_KEY}?repairRequestId=${context.id}`}>Записать в сервис</Link>
              </Button>
            )}
            {error && <Button type="button" size="sm" variant="outline" onClick={() => void mutate()}>Повторить проверку наряда</Button>}
            {check && !data && !error && <span role="status">Проверяем приёмку…</span>}
            {data && canAccept && !finished && (data.orderId
              ? <Transfer key={"transfer-" + key} {...context} state={data} refresh={() => mutate()} />
              : <Accept key={"accept-" + key} {...context} state={data} />)}
            {canPick && editable && context.appendRows && <EstimatePicker key={"pick-" + key} {...context} />}
            {editable && data && <Findings {...context} findings={data.findings} />}
            <RequestRecommendations key={"advice-" + key} {...context} appendRows={editable ? context.appendRows : undefined} />
            {editable && <Decisions key={"answer-" + key} {...context} moved={data?.moved ?? []} />}
            {enabled && has("processing:estimate_versions:run") && Number(context.saved.estimateVersion) > 0 && <EstimateVersions {...context} />}
            {data && data.lines.length > 0 && <LineTrace lines={data.lines} />}
            {editable && <RemovedFromEstimate {...context} moved={data?.moved ?? []} />}
          </div>
        )
      }}
    />
  )
}

/** What waits for the order and which findings are new both change with a save. */
function AfterSave({ version, refresh }: { version: JsonValue | undefined; refresh: () => void }) {
  const seen = useRef(version)
  useEffect(() => {
    if (seen.current === version) return
    seen.current = version
    refresh()
  }, [version, refresh])
  return null
}

/** Takes the works found by a signed inspection into the reasons of the request. */
function Findings({ draft, appendRows, busy, findings }: DocumentActionsContext & { findings: Status["findings"] }) {
  const reasons = Array.isArray(draft.reasons) ? draft.reasons.filter(isRow) : []
  const fresh = findings.filter(item => !reasons.some(reason => reason.recommendationId === item.recommendationId))
  if (!appendRows || !fresh.length) return null
  const last = Math.max(0, ...reasons.map(reason => Number(reason.reasonCode) || 0))
  return (
    <Button type="button" size="sm" variant="outline" disabled={busy}
      title={fresh.map(item => [item.reason, item.complaint].filter(Boolean).join(" · ")).join("\n")}
      onClick={() => appendRows({ reasons: fresh.map((item, i) => ({
        [ROW_KEY]: newRowKey(), reasonCode: last + i + 1, complaint: item.complaint, source: "inspection", recommendationId: item.recommendationId,
        ...(item.reasonId ? { reasonId: item.reasonId, reason: { id: item.reasonId, name: item.reason } } : {}),
      })) })}>Добавить выявленное при осмотре ({fresh.length})</Button>
  )
}

/** Moves what was agreed after the reception into the order of the visit. */
function Transfer({ saved, id, busy, dirty, currency, state, refresh }: DocumentActionsContext & { state: Status; refresh: () => Promise<Status | undefined> }) {
  const [running, setRunning] = useState(false)
  if (!state.waiting) return null
  const amount = currency ? moneyText(state.waitingAmount, currency.scale) + " " + currency.code : ""

  async function transfer() {
    setRunning(true)
    try {
      await processingsApi.run(reception, "accept", { requestId: id, version: saved.version })
      invalidateListPage(orderPath())
      toast.success(`Согласованное перенесено в заказ-наряд № ${state.number}`)
      await refresh()
    } catch (reason) {
      showApiError(reason instanceof Error ? reason : null, "Не удалось перенести согласованное в заказ-наряд")
    } finally {
      setRunning(false)
    }
  }

  return <>
    <Button type="button" size="sm" disabled={dirty || busy || running || !state.open} onClick={() => void transfer()}>
      {running ? "Переносим…" : `Перенести в наряд (${state.waiting})`}
    </Button>
    <span className="text-muted-foreground">
      {!state.open ? "Заказ-наряд уже завершён." : dirty ? "Запишите изменения перед переносом." : `Согласовано и не перенесено: ${amount}`}
    </span>
  </>
}

function LineTrace({ lines }: { lines: z.infer<typeof trace>[] }) {
  return (
    <Dialog>
      <DialogTrigger asChild><Button type="button" size="sm" variant="outline">Перенесённые строки</Button></DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Перенесённые строки</DialogTitle>
          <DialogDescription>Номера строк заказ-наряда с учётом последующих изменений.</DialogDescription>
        </DialogHeader>
        <div className="max-h-[55vh] overflow-y-auto">
          <Table>
            <TableHeader><TableRow><TableHead>Код причины</TableHead><TableHead>Строка сметы</TableHead><TableHead>В заказ-наряде</TableHead></TableRow></TableHeader>
            <TableBody>{lines.map(line => (
              <TableRow key={line.source}>
                <TableCell>{line.reason}</TableCell><TableCell>{line.source}</TableCell>
                <TableCell>{line.target ? (line.part === "works" ? "Работы и услуги" : "Товары") + " · " + line.target : "Строка удалена"}</TableCell>
              </TableRow>
            ))}</TableBody>
          </Table>
        </div>
      </DialogContent>
    </Dialog>
  )
}

function Accept({ saved, id, busy, dirty, currency, state }: DocumentActionsContext & { state: Status }) {
  const router = useRouter()
  const [open, setOpen] = useState(false)
  const [customer, setCustomer] = useState(state.customerId ?? "")
  const [vehicle, setVehicle] = useState(state.vehicleId ?? "")
  const [running, setRunning] = useState(false)
  const lines = Array.isArray(saved.lines) ? saved.lines.filter(isRow).filter(line => line.decision === "agreed") : []
  const needsWarehouse = !saved.warehouseId && lines.some(line => line.itemKind === "goods")
  const total = minorUnitsSchema.safeParse(saved.agreedAmount)
  const amount = total.success && currency ? moneyText(total.data, currency.scale) + " " + currency.code : ""
  const hint = dirty ? "Запишите изменения перед приёмкой."
    : !lines.length ? "Отметьте согласованные работы и детали в смете."
    : needsWarehouse ? "Укажите склад для согласованных деталей." : ""
  const locked = !!hint || busy || running
  const phone = String(saved.phone ?? "")

  async function accept() {
    if (locked || !customer || !vehicle) return
    setRunning(true)
    try {
      const result = await processingsApi.run(reception, "accept", {
        requestId: id, version: saved.version, customerId: customer, vehicleId: vehicle,
      })
      const { orderId } = accepted.parse(result.result?.data)
      invalidateListPage(orderPath())
      router.push(orderPath(orderId))
    } catch (reason) {
      showApiError(reason instanceof Error ? reason : null, "Не удалось оформить заказ-наряд")
      setRunning(false)
    }
  }

  return (
    <>
      <Dialog open={open} onOpenChange={next => { if (!running) setOpen(next) }}>
        <DialogTrigger asChild><Button type="button" size="sm" disabled={locked}>Принять автомобиль</Button></DialogTrigger>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Приёмка по заявке № {String(saved.number)}</DialogTitle>
            <DialogDescription>
              {[saved.clientName, phone, saved.model, saved.vin].filter(Boolean).join(" · ")}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-2">
            <Label htmlFor="request-customer">Клиент</Label>
            <ReferenceField id="request-customer" value={customer} onChange={setCustomer} disabled={running}
              apiEndpoint="/catalog/counterparties" initialSearch={phone} placeholder="Поиск по телефону или имени" />
            <Label className="mt-2" htmlFor="request-vehicle">Автомобиль</Label>
            <ReferenceField id="request-vehicle" value={vehicle} onChange={setVehicle} disabled={running || !!state.vehicleId}
              apiEndpoint="/catalog/vehicles" initialSearch={String(saved.vin || phone)} placeholder="VIN, госномер или телефон владельца" />
            {state.vehicleId && <p className="text-xs text-muted-foreground">Автомобиль и пробег взяты из подписанного акта осмотра.</p>}
          </div>
          <p className="text-sm">В черновик войдут только согласованные позиции ({lines.length}){amount && " на " + amount}. Работы, которые клиент согласует позже, можно перенести в этот же наряд.</p>
          <DialogFooter>
            <DialogClose asChild><Button type="button" variant="outline" disabled={running}>Отмена</Button></DialogClose>
            <Button type="button" disabled={locked || !customer || !vehicle} onClick={accept}>
              {running ? "Оформляем…" : "Оформить заказ-наряд"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <span className="text-muted-foreground">{hint || (amount && "Согласовано на " + amount)}</span>
    </>
  )
}
