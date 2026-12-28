"use client"

import {
  Bell, CheckCircle2, History, PackageCheck, Printer, RefreshCw, Replace, RotateCcw, Search, Truck, XCircle,
} from "lucide-react"
import Link from "next/link"
import { useRouter } from "next/navigation"
import { useState } from "react"
import { toast } from "sonner"
import { ReferenceField } from "@/components/shared/reference-field"
import { showApiError } from "@/components/shared/show-api-error"
import { Badge, type BadgeProps } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Textarea } from "@/components/ui/textarea"
import { usePermissions } from "@/hooks/use-permissions"
import { printPage } from "@/lib/print-page"
import type { ProcessingFormProps } from "@/lib/processing-forms"
import {
  createIssueResultSchema,
  formatQty,
  loadOrderLineHistory,
  parseQtyInput,
  previewOrderIssue,
  previewOrderLabels,
  runOrderDeskCommand,
  useOrderDesk,
  type OrderDeskRow,
  type OrderLineHistoryEntry,
  type PickIssuePlan,
  type SupplierAllocation,
} from "../lib/order-desk"

const readinessVariant: Record<OrderDeskRow["readiness"], BadgeProps["variant"]> = {
  needs_order: "destructive",
  partial_supply: "warning",
  in_supply: "info",
  partial_ready: "warning",
  ready: "success",
  shipped: "secondary",
}

const orderReadinessVariant: Record<OrderDeskRow["orderReadiness"], BadgeProps["variant"]> = {
  waiting: "secondary",
  partial: "warning",
  ready: "success",
  shipped: "secondary",
}

const readinessChips = [
  { key: "", label: "Все" },
  { key: "needs_order", label: "Требует заказа" },
  { key: "in_supply", label: "В поставке" },
  { key: "ready", label: "Готово к выдаче" },
  { key: "refused", label: "Отказы" },
  { key: "delayed", label: "Перенос срока" },
  { key: "shipped", label: "Выдано" },
] as const

const supplierStatusChoices = [
  { value: "ordered", label: "Заказано" },
  { value: "confirmed", label: "Подтверждён" },
  { value: "in_transit", label: "В пути" },
  { value: "delayed", label: "Перенос срока" },
] as const

export function OrderDeskPage({ values }: ProcessingFormProps) {
  const initialOrderId = typeof values.customerOrderId === "string" ? values.customerOrderId : ""
  const { filters, setFilters, board, loading, error, refresh } = useOrderDesk(
    initialOrderId ? { customerOrderId: initialOrderId } : undefined,
  )
  const { has } = usePermissions()
  const router = useRouter()

  const canUpdateLine = has("processing:order_desk:update_line") && has("document:supplier_order:update")
  const canRefuse = has("processing:order_desk:refuse") && has("document:supplier_order:update")
  const canReorder = has("processing:order_desk:reorder") && has("document:supplier_order:create")
  const canPostSO = has("document:supplier_order:post")
  const canSubstitute = has("processing:order_desk:substitute") && has("document:customer_order:update")
  const canCreateIssue = has("processing:order_desk:create_issue") && has("document:goods_issue:create")
  const canNotify = has("processing:order_desk:notify_ready")

  const [busy, setBusy] = useState(false)
  const [searchInput, setSearchInput] = useState(filters.query)

  // Modal states
  const [trackTarget, setTrackTarget] = useState<{ row: OrderDeskRow; alloc: SupplierAllocation } | null>(null)
  const [trackStatus, setTrackStatus] = useState("confirmed")
  const [trackExtNum, setTrackExtNum] = useState("")
  const [trackExpected, setTrackExpected] = useState("")
  const [trackComment, setTrackComment] = useState("")

  const [refuseTarget, setRefuseTarget] = useState<{ row: OrderDeskRow; alloc: SupplierAllocation } | null>(null)
  const [refuseQty, setRefuseQty] = useState("")
  const [refuseReason, setRefuseReason] = useState("")

  const [reorderTarget, setReorderTarget] = useState<OrderDeskRow | null>(null)
  const [reorderSupplierId, setReorderSupplierId] = useState("")
  const [reorderQty, setReorderQty] = useState("")
  const [reorderExpected, setReorderExpected] = useState("")
  const [reorderExtNum, setReorderExtNum] = useState("")
  const [reorderPost, setReorderPost] = useState(true)

  const [subTarget, setSubTarget] = useState<{ row: OrderDeskRow; alloc?: SupplierAllocation } | null>(null)
  const [subItemId, setSubItemId] = useState("")
  const [subBrandId, setSubBrandId] = useState("")
  const [subArticle, setSubArticle] = useState("")
  const [subName, setSubName] = useState("")
  const [subQty, setSubQty] = useState("")
  const [subFitmentChecked, setSubFitmentChecked] = useState(false)
  const [subComment, setSubComment] = useState("")

  const [historyTarget, setHistoryTarget] = useState<OrderDeskRow | null>(null)
  const [historyEntries, setHistoryEntries] = useState<OrderLineHistoryEntry[]>([])
  const [historyLoading, setHistoryLoading] = useState(false)

  const [issuePlan, setIssuePlan] = useState<PickIssuePlan | null>(null)
  const [issueOnlyReady, setIssueOnlyReady] = useState(true)
  const [issueOrderId, setIssueOrderId] = useState("")

  const openTrack = (row: OrderDeskRow, alloc: SupplierAllocation) => {
    setTrackTarget({ row, alloc })
    setTrackStatus(alloc.supplierStatus && ["ordered", "confirmed", "in_transit", "delayed"].includes(alloc.supplierStatus) ? alloc.supplierStatus : "confirmed")
    setTrackExtNum(alloc.externalNumber ?? "")
    setTrackExpected(alloc.expectedDate ?? "")
    setTrackComment("")
  }

  const submitTrack = async () => {
    if (!trackTarget) return
    setBusy(true)
    try {
      const res = await runOrderDeskCommand("update_line", {
        supplierOrderId: trackTarget.alloc.supplierOrderId,
        supplierOrderVersion: trackTarget.alloc.version,
        supplierLineCode: trackTarget.alloc.supplierLineCode,
        orderLine: trackTarget.row.lineCode,
        supplierStatus: trackStatus,
        externalNumber: trackExtNum.trim(),
        ...(trackExpected ? { expectedDate: trackExpected } : {}),
        comment: trackComment.trim(),
      })
      toast.success(res.result?.message ?? "Статус строки обновлён")
      setTrackTarget(null)
      await refresh()
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось обновить строку поставщика")
    } finally {
      setBusy(false)
    }
  }

  const openRefuse = (row: OrderDeskRow, alloc: SupplierAllocation) => {
    const avail = Math.max(0, alloc.quantity - alloc.refused - alloc.cancelled - alloc.received)
    setRefuseTarget({ row, alloc })
    setRefuseQty(String(avail))
    setRefuseReason("")
  }

  const submitRefuse = async () => {
    if (!refuseTarget) return
    setBusy(true)
    try {
      const res = await runOrderDeskCommand("refuse", {
        supplierOrderId: refuseTarget.alloc.supplierOrderId,
        supplierOrderVersion: refuseTarget.alloc.version,
        supplierLineCode: refuseTarget.alloc.supplierLineCode,
        orderLine: refuseTarget.row.lineCode,
        quantity: parseQtyInput(refuseQty),
        refusalReason: refuseReason.trim(),
      })
      toast.success(res.result?.message ?? "Отказ зафиксирован")
      setRefuseTarget(null)
      await refresh()
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось зафиксировать отказ")
    } finally {
      setBusy(false)
    }
  }

  const openReorder = (row: OrderDeskRow) => {
    setReorderTarget(row)
    setReorderSupplierId("")
    setReorderQty(String(row.lacking))
    setReorderExpected("")
    setReorderExtNum("")
    setReorderPost(canPostSO)
  }

  const submitReorder = async () => {
    if (!reorderTarget) return
    setBusy(true)
    try {
      const res = await runOrderDeskCommand("reorder", {
        customerOrderId: reorderTarget.customerOrderId,
        orderLine: reorderTarget.lineCode,
        supplierId: reorderSupplierId,
        quantity: parseQtyInput(reorderQty),
        ...(reorderExpected ? { expectedDate: reorderExpected } : {}),
        externalNumber: reorderExtNum.trim(),
        post: reorderPost && canPostSO,
      })
      toast.success(res.result?.message ?? "Перезаказ оформлен")
      setReorderTarget(null)
      await refresh()
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось оформить перезаказ")
    } finally {
      setBusy(false)
    }
  }

  const openSubstitute = (row: OrderDeskRow, alloc?: SupplierAllocation) => {
    const replaceable = Math.max(0, row.awaited - row.reserved) || row.awaited
    setSubTarget({ row, alloc })
    setSubItemId("")
    setSubBrandId("")
    setSubArticle("")
    setSubName("")
    setSubQty(String(replaceable))
    setSubFitmentChecked(row.fitmentChecked)
    setSubComment("")
  }

  const submitSubstitute = async () => {
    if (!subTarget) return
    setBusy(true)
    try {
      const res = await runOrderDeskCommand("substitute", {
        customerOrderId: subTarget.row.customerOrderId,
        customerOrderVersion: subTarget.row.customerOrderVersion,
        orderLine: subTarget.row.lineCode,
        ...(subTarget.alloc ? {
          supplierOrderId: subTarget.alloc.supplierOrderId,
          supplierOrderVersion: subTarget.alloc.version,
          supplierLineCode: subTarget.alloc.supplierLineCode,
        } : {}),
        ...(subItemId ? { newItemId: subItemId } : {
          ...(subBrandId ? { newBrandId: subBrandId } : {}),
          newArticle: subArticle.trim(),
          newName: subName.trim(),
        }),
        quantity: parseQtyInput(subQty),
        fitmentChecked: subFitmentChecked,
        comment: subComment.trim(),
      })
      toast.success(res.result?.message ?? "Артикул заменён")
      setSubTarget(null)
      await refresh()
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось выполнить замену артикула")
    } finally {
      setBusy(false)
    }
  }

  const openHistory = async (row: OrderDeskRow) => {
    setHistoryTarget(row)
    setHistoryEntries([])
    setHistoryLoading(true)
    try {
      const entries = await loadOrderLineHistory(row.customerOrderId, row.lineCode)
      setHistoryEntries(entries)
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось загрузить историю строки")
    } finally {
      setHistoryLoading(false)
    }
  }

  const openIssuePicker = async (customerOrderId: string, onlyReady = true) => {
    setBusy(true)
    try {
      const plan = await previewOrderIssue(customerOrderId, onlyReady)
      setIssueOrderId(customerOrderId)
      setIssueOnlyReady(onlyReady)
      setIssuePlan(plan)
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось подобрать позиции к выдаче")
    } finally {
      setBusy(false)
    }
  }

  const submitCreateIssue = async () => {
    if (!issueOrderId) return
    setBusy(true)
    try {
      const res = await runOrderDeskCommand("create_issue", { customerOrderId: issueOrderId, onlyReady: issueOnlyReady })
      const parsed = createIssueResultSchema.parse(res.result?.data)
      toast.success(res.result?.message ?? `Создана расходная накладная № ${parsed.number}`)
      setIssuePlan(null)
      router.push(`/documents/goods-issue/${parsed.goodsIssueId}`)
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось создать расходную накладную")
    } finally {
      setBusy(false)
    }
  }

  const handlePrintLabels = async (customerOrderId: string, orderLine?: number) => {
    setBusy(true)
    try {
      const res = await previewOrderLabels({
        customerOrderId,
        ...(orderLine ? { orderLine } : {}),
      })
      if (res.page) {
        printPage(res.page)
      }
      toast.success(res.message)
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось сформировать этикетку заказа")
    } finally {
      setBusy(false)
    }
  }

  const handleNotifyReady = async (customerOrderId: string) => {
    setBusy(true)
    try {
      const res = await runOrderDeskCommand("notify_ready", { customerOrderId })
      toast.success(res.result?.message ?? "Уведомление о готовности отправлено")
      await refresh()
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось отправить уведомление о готовности")
    } finally {
      setBusy(false)
    }
  }

  const chipCount = (key: string): number | undefined => {
    if (!board) return undefined
    switch (key) {
      case "": return board.summary.total
      case "needs_order": return board.summary.needsOrder
      case "in_supply": return board.summary.inSupply
      case "ready": return board.summary.ready
      case "refused": return board.summary.refused
      case "shipped": return board.summary.shipped
      default: return undefined
    }
  }

  return (
    <div className="flex min-w-0 flex-col gap-4">
      <div className="flex flex-wrap items-end gap-3">
        <form
          className="flex min-w-60 flex-1 items-end gap-2"
          onSubmit={e => {
            e.preventDefault()
            setFilters(prev => ({ ...prev, query: searchInput }))
          }}
        >
          <Field className="flex-1">
            <FieldLabel htmlFor="order-desk-query">Поиск по заказу, артикулу, внешнему № или VIN</FieldLabel>
            <Input
              id="order-desk-query"
              value={searchInput}
              placeholder="ЗП-2026-..., артикул, внешний номер, клиент, VIN"
              onChange={e => setSearchInput(e.target.value)}
            />
          </Field>
          <Button type="submit" variant="outline" size="sm" disabled={loading}>
            <Search data-icon="inline-start" />Найти
          </Button>
        </form>
        {has("catalog:warehouse:read") && (
          <Field className="w-48">
            <FieldLabel htmlFor="order-desk-warehouse">Склад</FieldLabel>
            <ReferenceField
              id="order-desk-warehouse"
              apiEndpoint="/catalog/warehouses"
              value={filters.warehouseId}
              placeholder="Все склады"
              onChange={v => setFilters(prev => ({ ...prev, warehouseId: v || "" }))}
            />
          </Field>
        )}
        {has("catalog:counterparty:read") && (
          <>
            <Field className="w-48">
              <FieldLabel htmlFor="order-desk-customer">Покупатель</FieldLabel>
              <ReferenceField
                id="order-desk-customer"
                apiEndpoint="/catalog/counterparties"
                value={filters.customerId}
                placeholder="Все покупатели"
                onChange={v => setFilters(prev => ({ ...prev, customerId: v || "" }))}
              />
            </Field>
            <Field className="w-48">
              <FieldLabel htmlFor="order-desk-supplier">Поставщик</FieldLabel>
              <ReferenceField
                id="order-desk-supplier"
                apiEndpoint="/catalog/counterparties"
                value={filters.supplierId}
                placeholder="Все поставщики"
                onChange={v => setFilters(prev => ({ ...prev, supplierId: v || "" }))}
              />
            </Field>
          </>
        )}
        <label className="flex h-9 items-center gap-2 text-sm">
          <Checkbox
            checked={filters.includeClosed}
            onCheckedChange={v => setFilters(prev => ({ ...prev, includeClosed: v === true }))}
          />
          Включая закрытые
        </label>
        <Button type="button" variant="outline" size="sm" disabled={loading} onClick={() => void refresh()}>
          <RefreshCw data-icon="inline-start" />Обновить
        </Button>
      </div>

      <div className="flex flex-wrap gap-1.5" role="group" aria-label="Фильтр готовности">
        {readinessChips.map(chip => {
          const active = filters.readiness === chip.key
          const count = chipCount(chip.key)
          return (
            <Button
              key={chip.key || "all"}
              type="button"
              size="sm"
              variant={active ? "default" : "outline"}
              onClick={() => setFilters(prev => ({ ...prev, readiness: chip.key }))}
            >
              {chip.label}
              {count !== undefined && <span className="ml-1.5 opacity-80">{count}</span>}
            </Button>
          )
        })}
      </div>

      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      {loading && <p role="status" className="text-sm text-muted-foreground">Загрузка стола заказов…</p>}

      {!loading && board && board.rows.length === 0 && (
        <p role="status" className="text-sm text-muted-foreground">Нет строк заказов по выбранным условиям.</p>
      )}

      {!loading && board && board.rows.length > 0 && (
        <Table aria-label="Стол заказов">
          <TableHeader>
            <TableRow>
              <TableHead>Заказ покупателя</TableHead>
              <TableHead>Запчасть и запрос</TableHead>
              <TableHead>Обеспечение и готовность</TableHead>
              <TableHead>Поставка и внешний статус</TableHead>
              {board.binsEnabled && <TableHead>Зона и ячейка</TableHead>}
              <TableHead className="text-right">Действия</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {board.rows.map(row => {
              const primaryAlloc = row.allocations.find(a => a.awaited > 0) ?? row.allocations[0]
              return (
                <TableRow key={`${row.customerOrderId}:${row.lineCode}`}>
                  <TableCell className="max-w-52 whitespace-normal align-top">
                    <div className="flex items-center gap-1.5">
                      <Link
                        href={`/documents/customer-order/${row.customerOrderId}`}
                        className="font-medium underline underline-offset-4"
                      >
                        {row.customerOrderNumber}
                      </Link>
                      <Badge variant={orderReadinessVariant[row.orderReadiness]}>{row.orderReadinessLabel}</Badge>
                    </div>
                    <p className="text-xs text-muted-foreground">
                      {new Date(row.customerOrderDate).toLocaleDateString("ru-RU")} · {row.customerName || "—"}
                    </p>
                    {row.vehicleDisplay && <p className="text-xs text-muted-foreground">{row.vehicleDisplay}</p>}
                    {row.warehouseName && <p className="text-xs text-muted-foreground">Склад: {row.warehouseName}</p>}
                  </TableCell>

                  <TableCell className="max-w-60 whitespace-normal align-top">
                    <p className="font-medium">
                      {row.brandName ? `${row.brandName} ` : ""}{row.article || "—"}
                    </p>
                    <p className="text-sm">{row.itemName}</p>
                    {row.requestedArticle && row.requestedArticle.toLowerCase() !== (row.article ?? "").toLowerCase() && (
                      <p className="text-xs text-muted-foreground">
                        Исходный запрос: <strong>{row.requestedArticle}</strong>
                        {row.originLineCode ? ` (из стр. #${row.originLineCode})` : ""}
                      </p>
                    )}
                    {row.originLineCode ? (
                      <Badge variant="outline" className="mt-1">Замена стр. #{row.originLineCode}</Badge>
                    ) : null}
                  </TableCell>

                  <TableCell className="whitespace-normal align-top tabular-nums">
                    <Badge variant={readinessVariant[row.readiness]}>{row.readinessLabel}</Badge>
                    <div className="mt-1 grid grid-cols-2 gap-x-3 text-xs text-muted-foreground">
                      <span>Заказано: <strong>{formatQty(row.ordered)}</strong></span>
                      <span>В резерве: <strong>{formatQty(row.reserved)}</strong></span>
                      <span>Едет: <strong>{formatQty(row.placed)}</strong></span>
                      <span>Не хватает: <strong>{formatQty(row.lacking)}</strong></span>
                      <span>Поступило: <strong>{formatQty(row.received)}</strong></span>
                      <span>Выдано: <strong>{formatQty(row.shipped)}</strong></span>
                    </div>
                  </TableCell>

                  <TableCell className="max-w-64 whitespace-normal align-top">
                    {row.allocations.length === 0 ? (
                      <span className="text-xs text-muted-foreground">Заказов поставщикам нет</span>
                    ) : (
                      <div className="flex flex-col gap-1.5">
                        {row.allocations.map(alloc => (
                          <div key={`${alloc.supplierOrderId}:${alloc.supplierLineCode}`} className="rounded border p-1.5 text-xs">
                            <div className="flex flex-wrap items-center gap-1">
                              <Link
                                href={`/documents/supplier-order/${alloc.supplierOrderId}`}
                                className="font-medium underline underline-offset-2"
                              >
                                {alloc.supplierOrderNumber}
                              </Link>
                              <span>· {alloc.supplierName || "Поставщик"}</span>
                              {alloc.supplierStatusLabel && (
                                <Badge variant={alloc.supplierStatus === "refused" ? "destructive" : "outline"}>
                                  {alloc.supplierStatusLabel}
                                </Badge>
                              )}
                            </div>
                            <p className="text-muted-foreground tabular-nums">
                              Заказ {formatQty(alloc.quantity)}, едет {formatQty(alloc.awaited)}, принято {formatQty(alloc.received)}
                              {alloc.refused > 0 ? `, отказ ${formatQty(alloc.refused)}` : ""}
                            </p>
                            {(alloc.externalNumber || alloc.expectedDate) && (
                              <p className="text-muted-foreground">
                                {alloc.externalNumber ? `Внеш. № ${alloc.externalNumber}` : ""}
                                {alloc.externalNumber && alloc.expectedDate ? " · " : ""}
                                {alloc.expectedDate ? `Срок ${alloc.expectedDate}` : ""}
                              </p>
                            )}
                            {alloc.substituteArticle && (
                              <p className="text-muted-foreground">Замена: <strong>{alloc.substituteArticle}</strong></p>
                            )}
                            {alloc.refusalReason && (
                              <p className="text-destructive">Причина: {alloc.refusalReason}</p>
                            )}
                            <div className="mt-1 flex flex-wrap gap-1">
                              {canUpdateLine && alloc.status === "in_progress" && (
                                <Button type="button" size="sm" variant="ghost" disabled={busy} onClick={() => openTrack(row, alloc)}>
                                  <Truck data-icon="inline-start" />Статус/срок
                                </Button>
                              )}
                              {canRefuse && alloc.status === "in_progress" && (alloc.quantity - alloc.refused - alloc.cancelled - alloc.received) > 0 && (
                                <Button type="button" size="sm" variant="ghost" disabled={busy} onClick={() => openRefuse(row, alloc)}>
                                  <XCircle data-icon="inline-start" />Отказ
                                </Button>
                              )}
                            </div>
                          </div>
                        ))}
                      </div>
                    )}
                    {row.lastStatus && (
                      <p className="mt-1 text-xs text-muted-foreground">
                        Последнее: {row.lastStatus}{row.lastReason ? ` (${row.lastReason})` : ""}
                      </p>
                    )}
                  </TableCell>

                  {board.binsEnabled && (
                    <TableCell className="max-w-44 whitespace-normal align-top text-xs">
                      {row.pickBins.length === 0 ? (
                        <span className="text-muted-foreground">Нет остатка</span>
                      ) : (
                        <div className="flex flex-col gap-1">
                          {row.pickBins.map((b, idx) => (
                            <div key={b.binId ?? `outside-${idx}`}>
                              <span className="font-medium">{b.binName}</span>
                              {b.zoneLabel && <span className="text-muted-foreground"> · {b.zoneLabel}</span>}
                              <span className="ml-1 tabular-nums">({formatQty(b.quantity)})</span>
                              {b.location && <p className="text-muted-foreground">{b.location}</p>}
                            </div>
                          ))}
                        </div>
                      )}
                    </TableCell>
                  )}

                  <TableCell className="align-top text-right">
                    <div className="flex flex-wrap justify-end gap-1">
                      {canReorder && row.lacking > 0 && (
                        <Button type="button" size="sm" variant="outline" disabled={busy} onClick={() => openReorder(row)}>
                          <RotateCcw data-icon="inline-start" />Перезаказ
                        </Button>
                      )}
                      {canSubstitute && row.awaited > 0 && (
                        <Button type="button" size="sm" variant="outline" disabled={busy} onClick={() => openSubstitute(row, primaryAlloc)}>
                          <Replace data-icon="inline-start" />Замена
                        </Button>
                      )}
                      <Button type="button" size="sm" variant="ghost" disabled={busy} onClick={() => void openHistory(row)}>
                        <History data-icon="inline-start" />История
                      </Button>
                      <Button type="button" size="sm" variant="ghost" disabled={busy} onClick={() => void handlePrintLabels(row.customerOrderId, row.lineCode)}>
                        <Printer data-icon="inline-start" />Этикетка
                      </Button>
                      {row.reserved > 0 && row.awaited > 0 && (
                        <>
                          <Button type="button" size="sm" variant="outline" disabled={busy} onClick={() => void openIssuePicker(row.customerOrderId, true)}>
                            <PackageCheck data-icon="inline-start" />Выдать
                          </Button>
                          {canNotify && (
                            <Button type="button" size="sm" variant="ghost" disabled={busy} onClick={() => void handleNotifyReady(row.customerOrderId)}>
                              <Bell data-icon="inline-start" />Уведомить
                            </Button>
                          )}
                        </>
                      )}
                    </div>
                  </TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table>
      )}

      {/* Track / External number / Expected date dialog */}
      <Dialog open={!!trackTarget} onOpenChange={open => { if (!open) setTrackTarget(null) }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Статус, внешний номер и срок</DialogTitle>
            <DialogDescription>
              Заказ поставщику {trackTarget?.alloc.supplierOrderNumber} · {trackTarget?.row.itemName}
            </DialogDescription>
          </DialogHeader>
          <FieldGroup className="grid gap-3">
            <Field>
              <Label htmlFor="track-status">Статус поставщика</Label>
              <Select value={trackStatus} onValueChange={setTrackStatus}>
                <SelectTrigger id="track-status"><SelectValue /></SelectTrigger>
                <SelectContent>
                  {supplierStatusChoices.map(c => (
                    <SelectItem key={c.value} value={c.value}>{c.label}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Field>
              <FieldLabel htmlFor="track-ext">Внешний номер заказа на сайте поставщика</FieldLabel>
              <Input id="track-ext" value={trackExtNum} onChange={e => setTrackExtNum(e.target.value)} />
            </Field>
            <Field>
              <FieldLabel htmlFor="track-date">Ожидаемая дата поступления</FieldLabel>
              <Input id="track-date" type="date" value={trackExpected} onChange={e => setTrackExpected(e.target.value)} />
            </Field>
            <Field>
              <FieldLabel htmlFor="track-comment">Комментарий</FieldLabel>
              <Textarea id="track-comment" value={trackComment} onChange={e => setTrackComment(e.target.value)} />
            </Field>
          </FieldGroup>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setTrackTarget(null)}>Отмена</Button>
            <Button type="button" disabled={busy} onClick={() => void submitTrack()}>Сохранить</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Supplier refusal dialog */}
      <Dialog open={!!refuseTarget} onOpenChange={open => { if (!open) setRefuseTarget(null) }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Отказ поставщика</DialogTitle>
            <DialogDescription>
              Отказ освободит потребность заказа покупателя {refuseTarget?.row.customerOrderNumber} для перезаказа.
            </DialogDescription>
          </DialogHeader>
          <FieldGroup className="grid gap-3">
            <Field>
              <FieldLabel htmlFor="refuse-qty">Количество отказа</FieldLabel>
              <Input id="refuse-qty" value={refuseQty} onChange={e => setRefuseQty(e.target.value)} />
            </Field>
            <Field>
              <FieldLabel htmlFor="refuse-reason">Причина отказа</FieldLabel>
              <Textarea
                id="refuse-reason"
                value={refuseReason}
                placeholder="Например: нет в наличии у дистрибьютора, снято с производства"
                onChange={e => setRefuseReason(e.target.value)}
              />
            </Field>
          </FieldGroup>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setRefuseTarget(null)}>Отмена</Button>
            <Button type="button" variant="destructive" disabled={busy || !refuseReason.trim()} onClick={() => void submitRefuse()}>
              Зафиксировать отказ
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Reorder dialog */}
      <Dialog open={!!reorderTarget} onOpenChange={open => { if (!open) setReorderTarget(null) }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Перезаказ у поставщика</DialogTitle>
            <DialogDescription>
              Заказ покупателя {reorderTarget?.customerOrderNumber} · {reorderTarget?.itemName} (не хватает {reorderTarget ? formatQty(reorderTarget.lacking) : "0"})
            </DialogDescription>
          </DialogHeader>
          <FieldGroup className="grid gap-3">
            <Field>
              <FieldLabel htmlFor="reorder-supplier">Поставщик</FieldLabel>
              <ReferenceField
                id="reorder-supplier"
                apiEndpoint="/catalog/counterparties"
                value={reorderSupplierId}
                placeholder="Выберите поставщика"
                onChange={v => setReorderSupplierId(v || "")}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="reorder-qty">Количество</FieldLabel>
              <Input id="reorder-qty" value={reorderQty} onChange={e => setReorderQty(e.target.value)} />
            </Field>
            <Field>
              <FieldLabel htmlFor="reorder-ext">Внешний номер (если известен)</FieldLabel>
              <Input id="reorder-ext" value={reorderExtNum} onChange={e => setReorderExtNum(e.target.value)} />
            </Field>
            <Field>
              <FieldLabel htmlFor="reorder-date">Ожидаемая дата</FieldLabel>
              <Input id="reorder-date" type="date" value={reorderExpected} onChange={e => setReorderExpected(e.target.value)} />
            </Field>
            {canPostSO && (
              <label className="flex items-center gap-2 text-sm">
                <Checkbox checked={reorderPost} onCheckedChange={v => setReorderPost(v === true)} />
                Провести заказ поставщику сразу
              </label>
            )}
          </FieldGroup>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setReorderTarget(null)}>Отмена</Button>
            <Button type="button" disabled={busy || !reorderSupplierId} onClick={() => void submitReorder()}>
              Оформить заказ поставщику
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Article substitution dialog */}
      <Dialog open={!!subTarget} onOpenChange={open => { if (!open) setSubTarget(null) }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Замена артикула</DialogTitle>
            <DialogDescription>
              Исходный запрос ({subTarget?.row.requestedArticle || subTarget?.row.article}) будет сохранён в строке и истории заказа {subTarget?.row.customerOrderNumber}.
            </DialogDescription>
          </DialogHeader>
          <FieldGroup className="grid gap-3">
            <Field>
              <FieldLabel htmlFor="sub-item">Существующая карточка номенклатуры</FieldLabel>
              <ReferenceField
                id="sub-item"
                apiEndpoint="/catalog/items"
                value={subItemId}
                placeholder="Выберите товар замены или заполните бренд и артикул ниже"
                onChange={v => setSubItemId(v || "")}
              />
            </Field>
            {!subItemId && (
              <>
                <Field>
                  <FieldLabel htmlFor="sub-brand">Бренд новой детали</FieldLabel>
                  <ReferenceField
                    id="sub-brand"
                    apiEndpoint="/catalog/part-brands"
                    value={subBrandId}
                    placeholder="Выберите бренд"
                    onChange={v => setSubBrandId(v || "")}
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor="sub-article">Новый артикул</FieldLabel>
                  <Input id="sub-article" value={subArticle} onChange={e => setSubArticle(e.target.value)} />
                </Field>
                <Field>
                  <FieldLabel htmlFor="sub-name">Наименование (необязательно)</FieldLabel>
                  <Input id="sub-name" value={subName} onChange={e => setSubName(e.target.value)} />
                </Field>
              </>
            )}
            <Field>
              <FieldLabel htmlFor="sub-qty">Количество к замене</FieldLabel>
              <Input id="sub-qty" value={subQty} onChange={e => setSubQty(e.target.value)} />
            </Field>
            <label className="flex items-center gap-2 text-sm">
              <Checkbox checked={subFitmentChecked} onCheckedChange={v => setSubFitmentChecked(v === true)} />
              Применяемость проверена
            </label>
            <Field>
              <FieldLabel htmlFor="sub-comment">Причина замены</FieldLabel>
              <Textarea id="sub-comment" value={subComment} onChange={e => setSubComment(e.target.value)} />
            </Field>
          </FieldGroup>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setSubTarget(null)}>Отмена</Button>
            <Button
              type="button"
              disabled={busy || (!subItemId && (!subBrandId || !subArticle.trim()))}
              onClick={() => void submitSubstitute()}
            >
              Выполнить замену
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Line history dialog */}
      <Dialog open={!!historyTarget} onOpenChange={open => { if (!open) setHistoryTarget(null) }}>
        <DialogContent className="max-w-3xl">
          <DialogHeader>
            <DialogTitle>История строки заказа {historyTarget?.customerOrderNumber}</DialogTitle>
            <DialogDescription>
              {historyTarget?.itemName} · арт. {historyTarget?.article || "—"}
              {historyTarget?.requestedArticle ? ` (запрос: ${historyTarget.requestedArticle})` : ""}
            </DialogDescription>
          </DialogHeader>
          {historyLoading ? (
            <p className="text-sm text-muted-foreground">Загрузка истории…</p>
          ) : historyEntries.length === 0 ? (
            <p className="text-sm text-muted-foreground">Событий по этой строке пока не зафиксировано.</p>
          ) : (
            <Table aria-label="История строки заказа">
              <TableHeader>
                <TableRow>
                  <TableHead>Время</TableHead>
                  <TableHead>Событие</TableHead>
                  <TableHead>Заказ поставщику</TableHead>
                  <TableHead>Подробности</TableHead>
                  <TableHead>Автор</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {historyEntries.map((entry, idx) => (
                  <TableRow key={`${entry.period}-${idx}`}>
                    <TableCell className="whitespace-nowrap text-xs">
                      {new Date(entry.period).toLocaleString("ru-RU")}
                    </TableCell>
                    <TableCell>
                      <Badge variant={entry.status === "refused" ? "destructive" : entry.status === "ready" ? "success" : "outline"}>
                        {entry.statusLabel}
                      </Badge>
                    </TableCell>
                    <TableCell className="text-xs">
                      {entry.supplierOrderNumber || "—"}
                      {entry.externalNumber ? ` (внеш. ${entry.externalNumber})` : ""}
                    </TableCell>
                    <TableCell className="max-w-72 whitespace-normal text-xs">
                      {entry.originalArticle && entry.substituteArticle && (
                        <p>{entry.originalArticle} → <strong>{entry.substituteArticle}</strong></p>
                      )}
                      {entry.expectedDate && <p>Срок: {entry.expectedDate}</p>}
                      {entry.refusalReason && <p>{entry.refusalReason}</p>}
                    </TableCell>
                    <TableCell className="text-xs">{entry.author || "—"}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setHistoryTarget(null)}>Закрыть</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Issue picking preview dialog */}
      <Dialog open={!!issuePlan} onOpenChange={open => { if (!open) setIssuePlan(null) }}>
        <DialogContent className="max-w-3xl">
          <DialogHeader>
            <DialogTitle>Подбор к выдаче · заказ {issuePlan?.customerOrderNumber}</DialogTitle>
            <DialogDescription>
              {issuePlan?.binsEnabled
                ? "Ячейки подобраны по приоритету зон хранения: Выдача заказов → Хранение → Приёмка."
                : "Подобраны готовые к отгрузке позиции заказа."}
            </DialogDescription>
          </DialogHeader>
          {issuePlan && (
            <Table aria-label="Лист подбора к выдаче">
              <TableHeader>
                <TableRow>
                  <TableHead>Деталь</TableHead>
                  <TableHead className="text-right">К выдаче</TableHead>
                  <TableHead className="text-right">Из резерва</TableHead>
                  {issuePlan.binsEnabled && <TableHead>Ячейка и зона</TableHead>}
                </TableRow>
              </TableHeader>
              <TableBody>
                {issuePlan.lines.map((line, idx) => (
                  <TableRow key={`${line.orderLine}-${line.binId ?? idx}`}>
                    <TableCell className="whitespace-normal">
                      <strong>{line.article || "—"}</strong> · {line.itemName}
                      {line.requestedArticle && line.requestedArticle !== line.article && (
                        <p className="text-xs text-muted-foreground">Запрос: {line.requestedArticle}</p>
                      )}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">{formatQty(line.quantity)}</TableCell>
                    <TableCell className="text-right tabular-nums">{formatQty(line.fromReserve)}</TableCell>
                    {issuePlan.binsEnabled && (
                      <TableCell className="text-xs">
                        <strong>{line.binName || "Вне ячеек"}</strong>
                        {line.zoneLabel ? ` · ${line.zoneLabel}` : ""}
                        {line.location ? ` (${line.location})` : ""}
                      </TableCell>
                    )}
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setIssuePlan(null)}>Отмена</Button>
            {canCreateIssue && (
              <Button type="button" disabled={busy} onClick={() => void submitCreateIssue()}>
                <CheckCircle2 data-icon="inline-start" />Создать расходную накладную
              </Button>
            )}
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
