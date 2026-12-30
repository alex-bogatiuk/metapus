"use client"

import { lazy, useState, type ComponentType, type LazyExoticComponent } from "react"
import { Layers } from "lucide-react"
import useSWR from "swr"
import AutoForm, { type DraftActionsContext } from "@/components/shared/auto-form"
import { ReferenceField } from "@/components/shared/reference-field"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { usePermissions } from "@/hooks/use-permissions"
import { getSessionGeneration } from "@/lib/auth-scope"
import { parseWireDate } from "@/lib/calendar-date"
import type { EntityFormProps } from "@/lib/entity-registry"
import type { JsonObject } from "@/lib/json-value"
import { optionState } from "@/lib/option-access"
import { useOptionAccess } from "@/stores/useOptionsStore"
import { SERIES_TRACE_KEY, fetchAvailableStock, formatQty, type AvailableResult, type AvailableRow } from "../lib/series-trace"

export interface PickedBatchSlice {
  itemId: string
  characteristicId?: string
  characteristicName?: string
  seriesId?: string
  seriesName?: string
  quantity: number
}

interface StockBatchPickerDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  organizationId: string
  warehouseId: string
  itemId?: string
  characteristicId?: string
  customerOrderId?: string
  targetQuantity?: number
  onApply: (slices: PickedBatchSlice[]) => void
}

function rowId(row: AvailableRow, idx: number): string {
  return `${row.characteristicId ?? ""}|${row.seriesId ?? ""}|${row.binId ?? ""}|${idx}`
}

function formatExpiry(raw?: string | null): string {
  if (!raw) return "—"
  const d = parseWireDate(raw)
  return d ? d.toLocaleDateString("ru-RU") : raw
}

export function StockBatchPickerDialog({
  open,
  onOpenChange,
  organizationId,
  warehouseId,
  itemId: fixedItemId,
  characteristicId,
  customerOrderId,
  targetQuantity: fixedTargetQuantity,
  onApply,
}: StockBatchPickerDialogProps) {
  const [selectedItemId, setSelectedItemId] = useState(fixedItemId ?? "")
  const [targetQtyInput, setTargetQtyInput] = useState(fixedTargetQuantity ? String(fixedTargetQuantity) : "")
  const [validationError, setValidationError] = useState("")
  const [allocations, setAllocations] = useState<Record<string, string>>({})

  const effectiveItemId = fixedItemId || selectedItemId
  const parsedTarget = fixedTargetQuantity ?? Number.parseFloat(targetQtyInput.trim().replace(",", "."))
  const effectiveTarget = Number.isFinite(parsedTarget) && parsedTarget > 0 ? parsedTarget : undefined

  const shouldFetch = Boolean(open && organizationId && warehouseId && effectiveItemId)
  const { data, isLoading: loading, error: fetchError } = useSWR<AvailableResult, Error>(
    shouldFetch
      ? [getSessionGeneration(), SERIES_TRACE_KEY, "picker", organizationId, warehouseId, effectiveItemId, characteristicId ?? "", customerOrderId ?? ""]
      : null,
    () =>
      fetchAvailableStock({
        organizationId,
        warehouseId,
        itemId: effectiveItemId,
        characteristicId: characteristicId || undefined,
        customerOrderId: customerOrderId || undefined,
      }),
    { shouldRetryOnError: false, revalidateOnFocus: false },
  )
  const error = validationError || (fetchError ? fetchError.message || "Не удалось загрузить остатки" : "")

  const selectedTotal = (data?.rows ?? []).reduce((sum, row, idx) => {
    const raw = (allocations[rowId(row, idx)] ?? "").trim().replace(",", ".")
    const val = Number.parseFloat(raw)
    return Number.isFinite(val) && val > 0 ? sum + val : sum
  }, 0)

  const handleAutoDistribute = () => {
    if (!data || !effectiveTarget || effectiveTarget <= 0) return
    let left = effectiveTarget
    const next: Record<string, string> = {}
    for (let i = 0; i < data.rows.length && left > 0; i++) {
      const row = data.rows[i]
      const take = Math.min(left, row.totalAvailable)
      if (take > 0) {
        next[rowId(row, i)] = String(take)
        left = Number((left - take).toFixed(4))
      }
    }
    setAllocations(next)
  }

  const handleApply = () => {
    if (!data || !effectiveItemId) return
    const slices: PickedBatchSlice[] = []
    for (let i = 0; i < data.rows.length; i++) {
      const row = data.rows[i]
      const raw = (allocations[rowId(row, i)] ?? "").trim().replace(",", ".")
      if (!raw) continue
      const qty = Number.parseFloat(raw)
      if (!Number.isFinite(qty) || qty <= 0) continue
      if (qty > row.totalAvailable) {
        setValidationError(`Выбрано больше доступного остатка (${formatQty(row.totalAvailable)}) по строке ${i + 1}`)
        return
      }
      slices.push({
        itemId: effectiveItemId,
        characteristicId: row.characteristicId ?? undefined,
        characteristicName: row.characteristicName,
        seriesId: row.seriesId ?? undefined,
        seriesName: row.seriesName,
        quantity: qty,
      })
    }
    if (slices.length === 0) {
      setValidationError("Укажите количество хотя бы по одной строке")
      return
    }
    onApply(slices)
    onOpenChange(false)
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-3xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Layers className="h-4 w-4" />
            Подбор по остаткам и партиям{data?.itemName ? `: ${data.itemName}` : ""}
          </DialogTitle>
          <DialogDescription>
            Выберите доступные характеристики и партии вручную или распределите потребность по срокам годности.
          </DialogDescription>
        </DialogHeader>

        {!fixedItemId && (
          <div className="grid gap-3 sm:grid-cols-[1fr_10rem]">
            <div className="space-y-1">
              <Label htmlFor="batch-picker-item">Номенклатура</Label>
              <ReferenceField
                id="batch-picker-item"
                value={selectedItemId}
                apiEndpoint="/catalog/items"
                placeholder="Выберите товар"
                onChange={(val) => {
                  setSelectedItemId(val)
                  setAllocations({})
                  setValidationError("")
                }}
              />
            </div>
            <div className="space-y-1">
              <Label htmlFor="batch-picker-qty">Нужно (кол-во)</Label>
              <Input
                id="batch-picker-qty"
                inputMode="decimal"
                placeholder="Например, 12"
                value={targetQtyInput}
                onChange={(e) => setTargetQtyInput(e.target.value)}
              />
            </div>
          </div>
        )}

        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}

        {loading && <p className="text-sm text-muted-foreground">Загрузка доступных остатков…</p>}

        {!loading && effectiveItemId && data && (
          <div className="space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2 text-sm tabular-nums">
              <div className="flex flex-wrap items-center gap-3">
                <span>
                  Свободно: <strong>{formatQty(data.totalFree)}</strong>
                </span>
                {data.totalReserved > 0 && (
                  <span>
                    В резерве заказа: <strong>{formatQty(data.totalReserved)}</strong>
                  </span>
                )}
                {effectiveTarget && effectiveTarget > 0 && (
                  <span>
                    Нужно: <strong>{formatQty(effectiveTarget)}</strong>
                  </span>
                )}
              </div>
              {effectiveTarget && effectiveTarget > 0 && data.rows.length > 0 && (
                <Button type="button" variant="outline" size="sm" onClick={handleAutoDistribute}>
                  Распределить по сроку (FEFO)
                </Button>
              )}
            </div>

            {data.rows.length === 0 ? (
              <p className="text-sm text-muted-foreground">На выбранном складе нет доступных остатков этого товара.</p>
            ) : (
              <div className="max-h-80 overflow-y-auto rounded-md border">
                <Table>
                  <TableHeader>
                    <TableRow>
                      {data.useCharacteristics && <TableHead>Характеристика</TableHead>}
                      {data.useSeries && <TableHead>Серия (партия)</TableHead>}
                      {data.useSeries && <TableHead className="w-28">Годен до</TableHead>}
                      <TableHead className="w-24 text-right">Свободно</TableHead>
                      <TableHead className="w-24 text-right">Резерв</TableHead>
                      <TableHead className="w-28">Выбрать</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {data.rows.map((row, idx) => {
                      const key = rowId(row, idx)
                      return (
                        <TableRow key={key}>
                          {data.useCharacteristics && <TableCell>{row.characteristicName || "—"}</TableCell>}
                          {data.useSeries && (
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
                          {data.useSeries && <TableCell className="tabular-nums">{formatExpiry(row.expiryDate)}</TableCell>}
                          <TableCell className="text-right tabular-nums">{formatQty(row.freeQty)}</TableCell>
                          <TableCell className="text-right tabular-nums">{formatQty(row.reservedQty)}</TableCell>
                          <TableCell>
                            <Input
                              aria-label={`Выбрать по строке ${idx + 1}`}
                              placeholder="0"
                              value={allocations[key] ?? ""}
                              onChange={(e) => {
                                setValidationError("")
                                setAllocations((prev) => ({ ...prev, [key]: e.target.value }))
                              }}
                            />
                          </TableCell>
                        </TableRow>
                      )
                    })}
                  </TableBody>
                </Table>
              </div>
            )}

            <div className="flex justify-end text-sm tabular-nums text-muted-foreground">
              Выбрано всего: <strong className="ml-1 text-foreground">{formatQty(selectedTotal)}</strong>
            </div>
          </div>
        )}

        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            Отмена
          </Button>
          <Button type="button" disabled={loading || selectedTotal <= 0} onClick={handleApply}>
            Перенести в документ
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

interface BatchDocumentConfig {
  routePrefix: string
  warehouseField: string
  orderField?: string
  partName?: string
  detailContent?: ({ id }: { id: string }) => React.ReactNode
}

function DocumentBatchPickerBar({
  context,
  warehouseField,
  orderField,
  partName,
}: {
  context: DraftActionsContext
  warehouseField: string
  orderField?: string
  partName: string
}) {
  const { has } = usePermissions()
  const options = useOptionAccess()
  const [open, setOpen] = useState(false)

  const charEnabled = optionState("item_characteristics", options) === "enabled"
  const seriesEnabled = optionState("item_series", options) === "enabled"

  if ((!charEnabled && !seriesEnabled) || !context.appendRows || !has(`processing:${SERIES_TRACE_KEY}:run`)) {
    return null
  }

  const orgId = typeof context.draft.organizationId === "string" ? context.draft.organizationId : ""
  const whId = typeof context.draft[warehouseField] === "string" ? String(context.draft[warehouseField]) : ""
  const orderId = orderField && typeof context.draft[orderField] === "string" ? String(context.draft[orderField]) : ""
  const ready = Boolean(orgId && whId)

  const handleApply = (slices: PickedBatchSlice[]) => {
    const newRows: JsonObject[] = slices.map((s) => ({
      itemId: s.itemId,
      ...(s.characteristicId ? { characteristicId: s.characteristicId } : {}),
      ...(s.seriesId ? { seriesId: s.seriesId } : {}),
      quantity: s.quantity,
    }))
    context.appendRows?.({ [partName]: newRows })
  }

  return (
    <div className="flex flex-wrap items-center gap-2 px-4 py-1">
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={context.busy || !ready}
        onClick={() => setOpen(true)}
      >
        <Layers className="mr-1.5 h-3.5 w-3.5" />
        Подобрать по остаткам и партиям
      </Button>
      {!ready && (
        <span className="text-xs text-muted-foreground">Укажите организацию и склад, чтобы подобрать партии по остаткам.</span>
      )}
      {open && ready && (
        <StockBatchPickerDialog
          open={open}
          onOpenChange={setOpen}
          organizationId={orgId}
          warehouseId={whId}
          customerOrderId={orderId || undefined}
          onApply={handleApply}
        />
      )}
    </div>
  )
}

/** Factory for document forms that support stock/batch picking into a table part. */
export function createBatchDocumentForm(config: BatchDocumentConfig): LazyExoticComponent<ComponentType<EntityFormProps>> {
  const partName = config.partName ?? "goods"
  const Detail = config.detailContent
  function BatchDocumentForm({ entityName, id }: EntityFormProps) {
    return (
      <AutoForm
        entityName={entityName}
        id={id}
        entityType="document"
        routePrefix={config.routePrefix}
        renderDraftActions={(ctx) => (
          <DocumentBatchPickerBar
            context={ctx}
            warehouseField={config.warehouseField}
            orderField={config.orderField}
            partName={partName}
          />
        )}
        appendContent={id && Detail ? <Detail id={id} /> : undefined}
      />
    )
  }
  return lazy(() => Promise.resolve({ default: BatchDocumentForm }))
}
