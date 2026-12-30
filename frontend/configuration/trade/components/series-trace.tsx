"use client"

import { useState } from "react"
import Link from "next/link"
import useSWR from "swr"
import { ArrowDownLeft, ArrowUpRight, ExternalLink, Layers, PackageSearch, RefreshCw } from "lucide-react"
import { ProcessingToolbar, ToolbarField } from "@/components/shared/processing-toolbar"
import { ReferenceField } from "@/components/shared/reference-field"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { usePermissions } from "@/hooks/use-permissions"
import { getSessionGeneration } from "@/lib/auth-scope"
import { parseWireDate } from "@/lib/calendar-date"
import { optionState } from "@/lib/option-access"
import type { ProcessingFormProps } from "@/lib/processing-forms"
import { useOptionAccess } from "@/stores/useOptionsStore"
import {
  SERIES_TRACE_KEY,
  fetchAvailableStock,
  fetchDocumentBatches,
  fetchSeriesTrace,
  formatQty,
  type AvailableResult,
  type DocumentBatchesResult,
  type TraceResult,
} from "../lib/series-trace"

function formatDate(raw?: string | null): string {
  if (!raw) return "—"
  const parsed = parseWireDate(raw)
  return parsed ? parsed.toLocaleDateString("ru-RU") : raw
}

function formatDateTime(raw: string): string {
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return raw
  return date.toLocaleString("ru-RU", {
    day: "2-digit",
    month: "2-digit",
    year: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  })
}

function TraceView({ data, compact = false }: { data: TraceResult; compact?: boolean }) {
  const { series } = data
  return (
    <div className="flex flex-col gap-4">
      <div className="grid gap-3 rounded-md border bg-muted/20 p-3 sm:grid-cols-2 lg:grid-cols-4">
        <div className="space-y-0.5">
          <div className="text-xs text-muted-foreground">Номенклатура</div>
          <div className="font-medium text-sm">
            {series.itemName || "Недоступно"}
            {series.characteristicName && (
              <span className="ml-1.5 text-muted-foreground font-normal">· {series.characteristicName}</span>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-1.5 pt-0.5">
            <Badge variant="outline">{series.name}</Badge>
            {series.batchNumber && <Badge variant="secondary">№ партии: {series.batchNumber}</Badge>}
            {series.serialNumber && <Badge variant="secondary">Серийный №</Badge>}
          </div>
        </div>

        <div className="space-y-0.5">
          <div className="text-xs text-muted-foreground">Даты партии</div>
          <div className="text-sm tabular-nums">Произведена: {formatDate(series.productionDate)}</div>
          <div className="text-sm tabular-nums">Годна до: {formatDate(series.expiryDate)}</div>
        </div>

        <div className="space-y-0.5">
          <div className="text-xs text-muted-foreground">Документ поступления</div>
          {series.originDocument ? (
            series.originDocument.url ? (
              <Link
                href={series.originDocument.url}
                className="inline-flex items-center gap-1 text-sm font-medium underline underline-offset-4"
              >
                {series.originDocument.name || "Открыть документ"}
                <ExternalLink className="h-3.5 w-3.5" />
              </Link>
            ) : (
              <span className="text-sm text-muted-foreground">{series.originDocument.name || "Недоступный документ"}</span>
            )
          ) : (
            <span className="text-sm text-muted-foreground">Поступлений нет</span>
          )}
        </div>

        <div className="space-y-0.5">
          <div className="text-xs text-muted-foreground">Текущий остаток</div>
          <div className="text-sm tabular-nums">
            На складах: <strong className="text-foreground">{formatQty(data.totalStock)}</strong>
          </div>
          <div className="text-sm tabular-nums">
            В цехе: <strong className="text-foreground">{formatQty(data.totalWorkshop)}</strong>
          </div>
        </div>
      </div>

      {data.warehouses.length > 0 && (
        <section className="space-y-1.5">
          <h3 className="text-sm font-medium">Остатки на складах и в резервах</h3>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Организация</TableHead>
                <TableHead>Склад</TableHead>
                <TableHead>Назначение</TableHead>
                <TableHead className="w-28 text-right">Остаток</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {data.warehouses.map((row, idx) => (
                <TableRow key={`${row.organizationId}-${row.warehouseId}-${row.customerOrderId ?? "free"}-${idx}`}>
                  <TableCell>{row.organizationName || "—"}</TableCell>
                  <TableCell>{row.warehouseName || "Недоступный склад"}</TableCell>
                  <TableCell>
                    {row.customerOrderId ? (
                      row.customerOrderUrl ? (
                        <Link href={row.customerOrderUrl} className="underline underline-offset-4">
                          Резерв: {row.customerOrderName || "Заказ"}
                        </Link>
                      ) : (
                        <span>Резерв: {row.customerOrderName || "Недоступный заказ"}</span>
                      )
                    ) : (
                      <Badge variant="outline">Свободно</Badge>
                    )}
                  </TableCell>
                  <TableCell className="text-right tabular-nums font-medium">{formatQty(row.quantity)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </section>
      )}

      {data.bins.length > 0 && (
        <section className="space-y-1.5">
          <h3 className="text-sm font-medium">Остатки по ячейкам</h3>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Склад</TableHead>
                <TableHead>Ячейка</TableHead>
                <TableHead className="w-28 text-right">Остаток</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {data.bins.map((row, idx) => (
                <TableRow key={`${row.warehouseId}-${row.binId ?? "none"}-${idx}`}>
                  <TableCell>{row.warehouseName || "Недоступный склад"}</TableCell>
                  <TableCell>{row.binName || "Недоступная ячейка"}</TableCell>
                  <TableCell className="text-right tabular-nums font-medium">{formatQty(row.quantity)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </section>
      )}

      {data.workshop.length > 0 && (
        <section className="space-y-1.5">
          <h3 className="text-sm font-medium">Детали в цехе (НЗП)</h3>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Заказ-наряд</TableHead>
                <TableHead className="w-24">Строка</TableHead>
                <TableHead>Склад выдачи</TableHead>
                <TableHead className="w-28 text-right">Остаток</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {data.workshop.map((row, idx) => (
                <TableRow key={`${row.workOrderId}-${row.lineCode}-${row.warehouseId}-${idx}`}>
                  <TableCell>
                    {row.workOrderUrl ? (
                      <Link href={row.workOrderUrl} className="underline underline-offset-4">
                        {row.workOrderName || "Заказ-наряд"}
                      </Link>
                    ) : (
                      row.workOrderName || "Недоступный наряд"
                    )}
                  </TableCell>
                  <TableCell className="tabular-nums">{row.lineCode}</TableCell>
                  <TableCell>{row.warehouseName || "Недоступный склад"}</TableCell>
                  <TableCell className="text-right tabular-nums font-medium">{formatQty(row.quantity)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </section>
      )}

      <section className="space-y-1.5">
        <h3 className="text-sm font-medium">Хронология движений партии</h3>
        {data.history.length === 0 ? (
          <p className="text-sm text-muted-foreground">По этой партии ещё нет проведённых движений.</p>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="w-36">Дата</TableHead>
                <TableHead className="w-24">Контур</TableHead>
                <TableHead>Документ</TableHead>
                <TableHead>Склад</TableHead>
                {!compact && <TableHead>Заказ / наряд</TableHead>}
                <TableHead className="w-24 text-right">Движение</TableHead>
                <TableHead className="w-24 text-right">Склад ост.</TableHead>
                {!compact && <TableHead className="w-24 text-right">Цех ост.</TableHead>}
              </TableRow>
            </TableHeader>
            <TableBody>
              {data.history.map((entry, idx) => (
                <TableRow key={`${entry.period}-${entry.document.id}-${entry.register}-${idx}`}>
                  <TableCell className="tabular-nums text-xs">{formatDateTime(entry.period)}</TableCell>
                  <TableCell>
                    <Badge variant={entry.register === "work_in_progress" ? "secondary" : "outline"}>
                      {entry.registerLabel}
                    </Badge>
                  </TableCell>
                  <TableCell>
                    {entry.document.url ? (
                      <Link href={entry.document.url} className="underline underline-offset-4">
                        {entry.document.name || entry.document.type}
                      </Link>
                    ) : (
                      <span className="text-muted-foreground">{entry.document.name || "Недоступный документ"}</span>
                    )}
                  </TableCell>
                  <TableCell>{entry.warehouseName || "—"}</TableCell>
                  {!compact && (
                    <TableCell>
                      {entry.orderRef ? (
                        entry.orderRef.url ? (
                          <Link href={entry.orderRef.url} className="underline underline-offset-4">
                            {entry.orderRef.name || entry.orderRef.type}
                          </Link>
                        ) : (
                          <span>{entry.orderRef.name || "Недоступно"}</span>
                        )
                      ) : (
                        "—"
                      )}
                    </TableCell>
                  )}
                  <TableCell className="text-right tabular-nums">
                    <span className="inline-flex items-center gap-0.5 font-medium">
                      {entry.delta >= 0 ? (
                        <ArrowDownLeft className="h-3.5 w-3.5 text-success" />
                      ) : (
                        <ArrowUpRight className="h-3.5 w-3.5 text-warning" />
                      )}
                      {entry.delta > 0 ? `+${formatQty(entry.delta)}` : formatQty(entry.delta)}
                    </span>
                  </TableCell>
                  <TableCell className="text-right tabular-nums">{formatQty(entry.stockBalance)}</TableCell>
                  {!compact && <TableCell className="text-right tabular-nums">{formatQty(entry.workshopBalance)}</TableCell>}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </section>
    </div>
  )
}

export function SeriesTraceForm({ values, onChange, disabled }: ProcessingFormProps) {
  const options = useOptionAccess()
  const seriesEnabled = optionState("item_series", options) === "enabled"
  const charEnabled = optionState("item_characteristics", options) === "enabled"

  const initialSeriesId = typeof values.seriesId === "string" ? values.seriesId : ""
  const [tab, setTab] = useState<"trace" | "available">("trace")
  const activeTab = seriesEnabled ? tab : "available"
  const [seriesId, setSeriesId] = useState(initialSeriesId)

  // Availability lookup state
  const [orgId, setOrgId] = useState(typeof values.organizationId === "string" ? values.organizationId : "")
  const [warehouseId, setWarehouseId] = useState(typeof values.warehouseId === "string" ? values.warehouseId : "")
  const [itemId, setItemId] = useState(typeof values.itemId === "string" ? values.itemId : "")
  const [characteristicId, setCharacteristicId] = useState(
    typeof values.characteristicId === "string" ? values.characteristicId : "",
  )
  const [customerOrderId, setCustomerOrderId] = useState(
    typeof values.customerOrderId === "string" ? values.customerOrderId : "",
  )

  const traceQuery = useSWR<TraceResult, Error>(
    seriesEnabled && seriesId ? [getSessionGeneration(), SERIES_TRACE_KEY, "trace", seriesId] : null,
    () => fetchSeriesTrace(seriesId),
    { shouldRetryOnError: false },
  )

  const availQuery = useSWR<AvailableResult, Error>(
    orgId && warehouseId && itemId
      ? [getSessionGeneration(), SERIES_TRACE_KEY, "available", orgId, warehouseId, itemId, characteristicId, customerOrderId]
      : null,
    () =>
      fetchAvailableStock({
        organizationId: orgId,
        warehouseId,
        itemId,
        characteristicId: characteristicId || undefined,
        customerOrderId: customerOrderId || undefined,
      }),
    { shouldRetryOnError: false },
  )

  return (
    <section className="flex min-w-0 flex-col gap-4">
      <Tabs value={activeTab} onValueChange={(v) => setTab(v as "trace" | "available")}>
        <TabsList>
          {seriesEnabled && (
            <TabsTrigger value="trace">
              <Layers className="mr-1.5 h-4 w-4" />
              История партии
            </TabsTrigger>
          )}
          <TabsTrigger value="available">
            <PackageSearch className="mr-1.5 h-4 w-4" />
            Остатки по характеристикам и партиям
          </TabsTrigger>
        </TabsList>

        {seriesEnabled && (
          <TabsContent value="trace" className="mt-3 flex flex-col gap-4">
            <ProcessingToolbar
              actions={
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={disabled || !seriesId || traceQuery.isLoading}
                  onClick={() => void traceQuery.mutate()}
                >
                  <RefreshCw className="mr-1.5 h-3.5 w-3.5" />
                  Обновить
                </Button>
              }
            >
              <ToolbarField label="Серия (партия)" htmlFor="trace-series-field" className="w-80">
                <ReferenceField
                  id="trace-series-field"
                  value={seriesId}
                  disabled={Boolean(disabled)}
                  apiEndpoint="/catalog/item-series"
                  placeholder="Выберите серию или партию"
                  onChange={(val) => {
                    setSeriesId(val)
                    onChange({ ...values, seriesId: val })
                  }}
                />
              </ToolbarField>
            </ProcessingToolbar>

            {traceQuery.error && (
              <Alert variant="destructive">
                <AlertDescription>{traceQuery.error.message || "Не удалось загрузить историю партии"}</AlertDescription>
              </Alert>
            )}

            {!seriesId && (
              <Empty>
                <EmptyHeader>
                  <EmptyTitle>Выберите серию или партию</EmptyTitle>
                  <EmptyDescription>
                    Показывает документ поступления, текущие остатки на складах, в ячейках, в резервах и в цехе, а также
                    полную хронологию движений до каждого документа.
                  </EmptyDescription>
                </EmptyHeader>
              </Empty>
            )}

            {traceQuery.isLoading && <p role="status" className="text-sm text-muted-foreground">Загрузка истории партии…</p>}
            {traceQuery.data && <TraceView data={traceQuery.data} />}
          </TabsContent>
        )}

        <TabsContent value="available" className="mt-3 flex flex-col gap-4">
          <ProcessingToolbar
            actions={
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={disabled || !orgId || !warehouseId || !itemId || availQuery.isLoading}
                onClick={() => void availQuery.mutate()}
              >
                <RefreshCw className="mr-1.5 h-3.5 w-3.5" />
                Обновить
              </Button>
            }
          >
            <ToolbarField label="Организация" htmlFor="avail-org" className="w-56">
              <ReferenceField
                id="avail-org"
                value={orgId}
                disabled={Boolean(disabled)}
                apiEndpoint="/catalog/organizations"
                placeholder="Организация"
                onChange={setOrgId}
              />
            </ToolbarField>
            <ToolbarField label="Склад" htmlFor="avail-wh" className="w-56">
              <ReferenceField
                id="avail-wh"
                value={warehouseId}
                disabled={Boolean(disabled)}
                apiEndpoint="/catalog/warehouses"
                placeholder="Склад"
                onChange={setWarehouseId}
              />
            </ToolbarField>
            <ToolbarField label="Номенклатура" htmlFor="avail-item" className="w-64">
              <ReferenceField
                id="avail-item"
                value={itemId}
                disabled={Boolean(disabled)}
                apiEndpoint="/catalog/items"
                placeholder="Товар"
                onChange={(val) => {
                  setItemId(val)
                  setCharacteristicId("")
                }}
              />
            </ToolbarField>
            {charEnabled && itemId && (
              <ToolbarField label="Характеристика" htmlFor="avail-char" className="w-56">
                <ReferenceField
                  id="avail-char"
                  value={characteristicId}
                  disabled={Boolean(disabled)}
                  apiEndpoint="/catalog/item-characteristics"
                  filter={[{ field: "ownerId", operator: "eq", value: itemId }]}
                  placeholder="Все характеристики"
                  onChange={setCharacteristicId}
                />
              </ToolbarField>
            )}
            <ToolbarField label="Заказ (резерв)" htmlFor="avail-order" className="w-56">
              <ReferenceField
                id="avail-order"
                value={customerOrderId}
                disabled={Boolean(disabled)}
                apiEndpoint="/document/customer-orders"
                placeholder="Без заказа"
                onChange={setCustomerOrderId}
              />
            </ToolbarField>
          </ProcessingToolbar>

          {availQuery.error && (
            <Alert variant="destructive">
              <AlertDescription>{availQuery.error.message || "Не удалось загрузить остатки"}</AlertDescription>
            </Alert>
          )}

          {(!orgId || !warehouseId || !itemId) && (
            <Empty>
              <EmptyHeader>
                <EmptyTitle>Укажите организацию, склад и номенклатуру</EmptyTitle>
                <EmptyDescription>
                  Покажет свободные остатки и резервы по характеристикам и партиям с датами годности.
                </EmptyDescription>
              </EmptyHeader>
            </Empty>
          )}

          {availQuery.data && (
            <div className="space-y-3">
              <div className="flex flex-wrap items-center gap-3 text-sm tabular-nums">
                <span>
                  Свободно: <strong>{formatQty(availQuery.data.totalFree)}</strong>
                </span>
                {availQuery.data.totalReserved > 0 && (
                  <span>
                    В резерве заказа: <strong>{formatQty(availQuery.data.totalReserved)}</strong>
                  </span>
                )}
              </div>
              {availQuery.data.rows.length === 0 ? (
                <p className="text-sm text-muted-foreground">Свободных остатков и резервов по заданному отбору нет.</p>
              ) : (
                <Table>
                  <TableHeader>
                    <TableRow>
                      {charEnabled && <TableHead>Характеристика</TableHead>}
                      {seriesEnabled && <TableHead>Серия (партия)</TableHead>}
                      {seriesEnabled && <TableHead className="w-28">Годен до</TableHead>}
                      <TableHead className="w-28 text-right">Свободно</TableHead>
                      <TableHead className="w-28 text-right">Резерв</TableHead>
                      <TableHead className="w-28 text-right">Доступно</TableHead>
                      {seriesEnabled && <TableHead className="w-28" />}
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {availQuery.data.rows.map((row, idx) => (
                      <TableRow key={`${row.characteristicId ?? ""}-${row.seriesId ?? ""}-${idx}`}>
                        {charEnabled && <TableCell>{row.characteristicName || "—"}</TableCell>}
                        {seriesEnabled && (
                          <TableCell>
                            <span className="font-medium">{row.seriesName || "—"}</span>
                            {row.batchNumber && (
                              <span className="ml-1.5 text-xs text-muted-foreground">№ {row.batchNumber}</span>
                            )}
                            {row.serialNumber && (
                              <Badge variant="secondary" className="ml-1.5">
                                S/N
                              </Badge>
                            )}
                          </TableCell>
                        )}
                        {seriesEnabled && <TableCell className="tabular-nums">{formatDate(row.expiryDate)}</TableCell>}
                        <TableCell className="text-right tabular-nums">{formatQty(row.freeQty)}</TableCell>
                        <TableCell className="text-right tabular-nums">{formatQty(row.reservedQty)}</TableCell>
                        <TableCell className="text-right tabular-nums font-medium">{formatQty(row.totalAvailable)}</TableCell>
                        {seriesEnabled && (
                          <TableCell>
                            {row.seriesId && (
                              <Button
                                type="button"
                                variant="link"
                                size="sm"
                                className="h-auto p-0"
                                onClick={() => {
                                  setSeriesId(row.seriesId ?? "")
                                  setTab("trace")
                                }}
                              >
                                История
                              </Button>
                            )}
                          </TableCell>
                        )}
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              )}
            </div>
          )}
        </TabsContent>
      </Tabs>
    </section>
  )
}

/** Mounted on the ItemSeries card to show live batch balances and chronological history. */
export function ItemSeriesTraceDetails({ id }: { id: string }) {
  const { has } = usePermissions()
  const seriesEnabled = optionState("item_series", useOptionAccess()) === "enabled"
  const [open, setOpen] = useState(true)

  const { data, error, isLoading, mutate } = useSWR<TraceResult, Error>(
    seriesEnabled && open && has(`processing:${SERIES_TRACE_KEY}:run`)
      ? [getSessionGeneration(), SERIES_TRACE_KEY, "card", id]
      : null,
    () => fetchSeriesTrace(id),
    { shouldRetryOnError: false },
  )

  if (!seriesEnabled || !has(`processing:${SERIES_TRACE_KEY}:run`)) return null

  return (
    <details
      open={open}
      className="rounded-md border p-3 text-sm"
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary className="cursor-pointer font-medium">Прослеживание партии и текущие остатки</summary>
      {open && (
        <div className="mt-3 space-y-3">
          {isLoading && <p role="status" className="text-muted-foreground">Загрузка истории партии…</p>}
          {error && (
            <p role="alert" className="text-destructive">
              {error.message || "Не удалось загрузить историю партии"}{" "}
              <Button type="button" variant="link" size="sm" className="h-auto p-0" onClick={() => void mutate()}>
                Повторить
              </Button>
            </p>
          )}
          {data && <TraceView data={data} compact />}
        </div>
      )}
    </details>
  )
}

/** Expandable batch trace panel for documents that move series/batches. */
export function DocumentBatchesPanel({ documentType, id }: { documentType: string; id: string }) {
  const { has } = usePermissions()
  const seriesEnabled = optionState("item_series", useOptionAccess()) === "enabled"
  const [open, setOpen] = useState(false)

  const { data, error, isLoading } = useSWR<DocumentBatchesResult, Error>(
    seriesEnabled && open && has(`processing:${SERIES_TRACE_KEY}:run`)
      ? [getSessionGeneration(), SERIES_TRACE_KEY, "doc", documentType, id]
      : null,
    () => fetchDocumentBatches(documentType, id),
    { shouldRetryOnError: false },
  )

  if (!seriesEnabled || !has(`processing:${SERIES_TRACE_KEY}:run`)) return null

  return (
    <details
      className="rounded-md border p-3 text-sm"
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary className="cursor-pointer font-medium">Прослеживание партий документа</summary>
      {open && (
        <div className="mt-3">
          {isLoading && <p role="status" className="text-muted-foreground">Загрузка партий…</p>}
          {error && <p role="alert" className="text-destructive">{error.message || "Не удалось загрузить партии"}</p>}
          {data && data.batches.length === 0 && (
            <p className="text-muted-foreground">По этому документу нет проведённых движений с сериями (партиями).</p>
          )}
          {data && data.batches.length > 0 && (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Номенклатура</TableHead>
                  <TableHead>Серия (партия)</TableHead>
                  <TableHead>Документ поступления</TableHead>
                  <TableHead className="w-24 text-right">В док.</TableHead>
                  <TableHead className="w-28 text-right">Ост. склад</TableHead>
                  <TableHead className="w-24 text-right">Ост. цех</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {data.batches.map((b) => (
                  <TableRow key={b.seriesId}>
                    <TableCell>
                      {b.itemName || "—"}
                      {b.characteristicName && <span className="ml-1 text-muted-foreground">· {b.characteristicName}</span>}
                    </TableCell>
                    <TableCell>
                      <Link href={`/catalogs/item-series/${b.seriesId}`} className="underline underline-offset-4 font-medium">
                        {b.name}
                      </Link>
                      {b.batchNumber && (
                        <span className="ml-1.5 text-xs text-muted-foreground">№ {b.batchNumber}</span>
                      )}
                    </TableCell>
                    <TableCell>
                      {b.originDocument?.url ? (
                        <Link href={b.originDocument.url} className="underline underline-offset-4">
                          {b.originDocument.name || b.originDocument.type}
                        </Link>
                      ) : (
                        b.originDocument?.name || "—"
                      )}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">{formatQty(b.movedQty)}</TableCell>
                    <TableCell className="text-right tabular-nums">{formatQty(b.remainingStock)}</TableCell>
                    <TableCell className="text-right tabular-nums">{formatQty(b.remainingWorkshop)}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </div>
      )}
    </details>
  )
}
