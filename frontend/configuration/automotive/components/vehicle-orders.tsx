"use client"

import Link from "next/link"
import { useState } from "react"
import useSWR from "swr"
import { Button } from "@/components/ui/button"
import { LoadError } from "@/components/shared/load-error"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import type { WorkOrderListRow } from "@/configuration/trade/types/generated/http-contracts"
import { usePermissions } from "@/hooks/use-permissions"
import { api, apiFetch, buildListQS } from "@/lib/api"
import { getSessionGeneration } from "@/lib/auth-scope"
import { parseWireDate } from "@/lib/calendar-date"
import { hasDocumentCapability } from "@/lib/document-capabilities"
import { buildEntityUrlByRoute } from "@/lib/entity-url"
import { optionState } from "@/lib/option-access"
import { useMetadataStore } from "@/stores/useMetadataStore"
import { useFieldMetadataRevision, useOptionAccess } from "@/stores/useOptionsStore"
import type { CursorListParams, CursorListResponse } from "@/types/common"
import type { WorkOrderAutomotiveListRow } from "../types/generated/http-contracts"

type Order = WorkOrderListRow & WorkOrderAutomotiveListRow

export function VehicleOrders({ id }: { id: string }) {
  const { has } = usePermissions()
  const options = useOptionAccess()
  const revision = useFieldMetadataRevision()
  const order = useMetadataStore(s => s.byKey.work_order)
  const enabled = optionState("auto_service", options) === "enabled" && optionState("work_orders", options) === "enabled"
  const { data: filters, error, mutate } = useSWR(
    enabled && order && has("document:work_order:read") ? [getSessionGeneration(), "order-filters", revision, order.name] : null,
    () => api.meta.getFilters(order.name),
  )
  if (error) return <LoadError message="Не удалось проверить доступ к истории нарядов." retry={async () => { await mutate() }} />
  // A role with the vehicle field hidden cannot filter by it either.
  if (!filters?.some(field => field.key === "vehicleId")) return null
  return <Visits key={id} id={id} create={has("document:work_order:create") && hasDocumentCapability(order.capabilities, "create")} />
}

function Visits({ id, create }: { id: string; create: boolean }) {
  const [page, setPage] = useState<Pick<CursorListParams, "before" | "after">>({})
  const path = "/document/work-order" + buildListQS({
    ...page, limit: 10, skipCount: true,
    filter: [{ field: "vehicle_id", operator: "eq", value: id }],
  })
  const { data, error, mutate } = useSWR([getSessionGeneration(), path], () => apiFetch<CursorListResponse<Order>>(path))
  const list = buildEntityUrlByRoute("work-order", "document")
  return (
    <section className="flex flex-col gap-2" aria-label="Заказ-наряды автомобиля">
      <header className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-semibold">Заказ-наряды автомобиля</h2>
        {create && <Button asChild size="sm" variant="outline">
          <Link href={`${list}/new?${new URLSearchParams({ draft: id })}`}>Новый заезд</Link>
        </Button>}
      </header>
      {error ? <LoadError message="Не удалось загрузить заказ-наряды." retry={async () => { await mutate() }} />
        : !data ? <p role="status" className="text-sm text-muted-foreground">Загрузка…</p>
        : !data.items.length ? <p className="text-sm text-muted-foreground">Заказ-нарядов пока нет</p>
        : <Table>
          <TableHeader><TableRow>
            <TableHead>Наряд</TableHead><TableHead>Дата</TableHead><TableHead>Пробег, км</TableHead>
            <TableHead>Вид ремонта</TableHead><TableHead>Мастер-приёмщик</TableHead><TableHead>Состояние</TableHead>
          </TableRow></TableHeader>
          <TableBody>{data.items.map(row => (
            <TableRow key={row.id}>
              <TableCell><Link className="underline underline-offset-4" href={`${list}/${row.id}`}>{row.number || "Открыть"}</Link></TableCell>
              <TableCell>{row.date && parseWireDate(row.date)?.toLocaleDateString("ru-RU")}</TableCell>
              <TableCell>{row.mileage ? row.mileage.toLocaleString("ru-RU") : "—"}</TableCell>
              <TableCell>{row.repairKind?.name ?? "—"}</TableCell>
              <TableCell>{row.advisor?.name ?? "—"}</TableCell>
              <TableCell>{row.state?.name ?? "—"}</TableCell>
            </TableRow>
          ))}</TableBody>
        </Table>}
      {(data?.hasMore || data?.hasPrev) && <div className="flex gap-2">
        <Button type="button" size="sm" variant="outline" disabled={!data.prevCursor} onClick={() => setPage({ before: data.prevCursor })}>Назад</Button>
        <Button type="button" size="sm" variant="outline" disabled={!data.nextCursor} onClick={() => setPage({ after: data.nextCursor })}>Далее</Button>
      </div>}
    </section>
  )
}
