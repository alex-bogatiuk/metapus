"use client"

import Link from "next/link"
import { useState } from "react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Empty, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { Skeleton } from "@/components/ui/skeleton"
import { SupplyPanel } from "@/configuration/trade/components/supply-panel"
import { duration } from "@/configuration/trade/lib/execution"
import { buildEntityUrlByRoute } from "@/lib/entity-url"
import { useWorkshopCard, type WorkshopCardTarget } from "../lib/appointment-planning"
import {
  formatDateTimeInZone,
  formatMinutes,
  type ExpressWorkOrder,
  type ServiceVisit,
} from "../lib/service-appointments"

export function VisitIntervals({ visit, zone }: { visit: ServiceVisit, zone: string }) {
  const groups = new Map<string, string[]>()
  for (const line of visit.lines) {
    const label = formatDateTimeInZone(line.startsAt, zone) + " – " + formatDateTimeInZone(line.endsAt, zone)
    groups.set(label, [...groups.get(label) ?? [], line.resource || "Ресурс"])
  }
  return <div className="flex flex-col gap-1 text-sm tabular-nums">
    {Array.from(groups, ([label, names]) => <p key={label}>
      <span className="font-medium">{label}</span> · {names.join(", ")}
    </p>)}
  </div>
}

const stages: Record<string, string> = { draft: "Заявка", in_progress: "В работе", completed: "Выполнен", closed: "Закрыт", cancelled: "Отменён" }
const states = { ready: "К выполнению", working: "В работе", idle: "Простой", paused: "Пауза", finished: "Завершено" }

function OrderFacts({ target, workOrderNumber, zone }: { target: WorkshopCardTarget, workOrderNumber?: string, zone: string }) {
  const { data, error, mutate } = useWorkshopCard(target)
  const [details, setDetails] = useState(false)
  const workOrderId = target.workOrderId
  if (!workOrderId) return <p>Нет доступного наряда</p>
  if (error) return <p role="alert">Данные наряда недоступны. Обновите записи.</p>
  if (!data) return <Skeleton className="h-16" />
  const supply = data.supply
  return <>
    <div className="flex flex-wrap items-center gap-2">
      <Link className="text-primary underline" href={buildEntityUrlByRoute("work-order", "document", workOrderId)}>
        Заказ-наряд {workOrderNumber}
      </Link>
      <Badge variant="outline">{stages[data.status]}</Badge>
      <span className="text-muted-foreground">Факт на {formatDateTimeInZone(data.asOf, zone)}</span>
      <Button type="button" size="sm" variant="ghost" onClick={() => void mutate()}>Обновить факт</Button>
      {data.tracking && workOrderNumber && <Link className="text-primary underline" href={"/processings/work_execution?number=" + encodeURIComponent(workOrderNumber)}>Задания и отметки</Link>}
    </div>
    <div className="grid gap-3 border-t pt-2 lg:grid-cols-2">
      <div className="flex flex-col gap-1.5">
        <h4 className="font-medium">Работы и исполнители</h4>
        {!data.tracking && <p className="text-muted-foreground">Нет доступных отметок времени</p>}
        {!data.works ? "Нет доступа к заданиям" : !data.works.length ? "Работы не указаны" : data.works.map((work, i) =>
          <div key={i}>
            <p>№ {work.code} · {work.work} · {work.performer || "Не назначено"} {work.share && Number(work.share) + "%"}</p>
            {work.state && <div className="flex flex-wrap items-center gap-1">
              <Badge variant={work.state === "idle" ? "warning" : "secondary"}>{states[work.state]}</Badge>
              {work.since && "с " + formatDateTimeInZone(work.since, zone)} {work.reason}
            </div>}
            {work.state && <p className="text-xs tabular-nums text-muted-foreground">
              Работа {duration(work.totals.workMs)} · простой {duration(work.totals.idleMs)} · пауза {duration(work.totals.pauseMs)}
            </p>}
          </div>)}
      </div>
      <div className="flex flex-col gap-1.5">
        <h4 className="font-medium">Обеспеченность деталей</h4>
        {!supply ? "Нет доступа к обеспечению" : !supply.active ? "Нет активной потребности" : <>
          {supply.reason && <p>{supply.reason}</p>}
          {!supply.lines?.length && "Нет деталей по наряду"}
          {supply.lines?.map(line => <div key={line.code}>
            <div>{line.work && "Работа № " + line.work + " · "}{line.item || "Строка " + line.code} × {line.required}{" "}
              <Badge variant={line.lacking > 0 ? "destructive" : "outline"}>{line.label}</Badge>
            </div>
            <p className="text-xs tabular-nums">
              {supply.workshop && "В цехе " + line.inWorkshop + " · "}резерв {line.reserved} · свободно {line.free} · в пути {line.coming} · не хватает {line.lacking}
            </p>
          </div>)}
          <Button type="button" size="sm" variant="outline" className="self-start" aria-expanded={details}
            onClick={() => setDetails(!details)}>{details ? "Скрыть расшифровку" : "Склады и документы строк"}</Button>
        </>}
      </div>
    </div>
    {details && supply?.active && <SupplyPanel id={workOrderId} />}
  </>
}

export function WorkshopMonitor({
  visits,
  expressOrders = [],
  zone,
  open,
}: {
  visits: ServiceVisit[]
  expressOrders?: ExpressWorkOrder[]
  zone: string
  open: (id: string) => void
}) {
  const active = visits.filter(v => v.posted && ["confirmed", "in_progress", "completed"].includes(v.status))
  if (!active.length && !expressOrders.length) {
    return <Empty><EmptyHeader><EmptyTitle>На выбранный день нет назначений и экспресс-нарядов</EmptyTitle></EmptyHeader></Empty>
  }
  return <section aria-label="Монитор цеха" className="flex min-w-0 flex-col gap-3 text-sm">
    {active.map(visit => <Card key={visit.bookingId}>
      <CardHeader>
        <CardTitle className="flex flex-wrap items-center gap-2">
          <Button type="button" variant="outline" size="sm" onClick={() => open(visit.bookingId)}>Запись {visit.number}</Button>
          План · {formatMinutes(visit.bookedMinutes)}
          {visit.normMinutes > 0 && " · норматив " + formatMinutes(visit.normMinutes)}
        </CardTitle>
        <VisitIntervals visit={visit} zone={zone} />
      </CardHeader>
      <CardContent className="flex flex-col gap-2">
        <OrderFacts target={visit} workOrderNumber={visit.workOrder} zone={zone} />
      </CardContent>
    </Card>)}
    {expressOrders.map(order => {
      const car = [order.plate, order.vehicle].filter(Boolean).join(" ")
      const place = [order.workshop, order.serviceBay].filter(Boolean).join(" · ")
      const subtitle = [
        `Открыт ${formatDateTimeInZone(order.date, zone)}`,
        car,
        order.customer,
        place,
      ].filter(Boolean).join(" · ")
      return <Card key={`express:${order.workOrderId}`}>
        <CardHeader>
          <CardTitle className="flex flex-wrap items-center gap-2">
            <Badge variant="secondary">Без записи (экспресс)</Badge>
            <span>Заказ-наряд {order.number}</span>
            {order.normMinutes > 0 && (
              <span className="font-normal text-muted-foreground">· норматив {formatMinutes(order.normMinutes)}</span>
            )}
          </CardTitle>
          <p className="text-sm text-muted-foreground tabular-nums">{subtitle}</p>
        </CardHeader>
        <CardContent className="flex flex-col gap-2">
          <OrderFacts
            target={{ workOrderId: order.workOrderId, version: order.version }}
            workOrderNumber={order.number}
            zone={zone}
          />
        </CardContent>
      </Card>
    })}
  </section>
}
