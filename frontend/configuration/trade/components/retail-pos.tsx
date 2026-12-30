"use client"

import { RetailMarking } from "./retail-marking"
import { evidenceText, OutsideForm, Reconciliation, SettlementPanel } from "./retail-settlement"
import { StockBatchPickerDialog, type PickedBatchSlice } from "./stock-batch-picker"
import { optionState } from "@/lib/option-access"
import { useOptionAccess } from "@/stores/useOptionsStore"
import { useState } from "react"
import Link from "next/link"
import { ArrowDownToLine, ArrowUpFromLine, CreditCard, Layers, Plus, Receipt, RefreshCw, Store, Trash2, Wrench } from "lucide-react"
import { ProcessingToolbar, ToolbarField } from "@/components/shared/processing-toolbar"
import { ReferenceField } from "@/components/shared/reference-field"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { Field, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import type { JsonObject } from "@/lib/json-value"
import type { ProcessingFormProps } from "@/lib/processing-forms"
import {
  formatMinor,
  parseMajorToMinor,
  useRetailPOS,
  type PosRegisterSummary,
} from "../lib/retail-pos"

interface CartLine {
  key: string
  itemId: string
  characteristicId: string
  characteristicName?: string
  seriesId: string
  seriesName?: string
  binId: string
  binName?: string
  quantity: string
  price: string
}

const OP_LABELS: Record<string, string> = {
  sale: "Продажа",
  return: "Возврат",
  work_order_payment: "Оплата наряда",
  work_order_refund: "Возврат наряда",
}

const CASH_OP_LABELS: Record<string, string> = {
  deposit: "Внесение",
  withdrawal: "Выемка",
}

function makeLine(): CartLine {
  return { key: Math.random().toString(36).slice(2, 10), itemId: "", characteristicId: "", seriesId: "", binId: "", quantity: "1", price: "" }
}

export function RetailPOSForm({ meta, values, onChange, disabled }: ProcessingFormProps) {
  const initialPos = typeof values.posRegisterId === "string" ? values.posRegisterId : ""
  const {
    state, selectedRegisterId, busy, error, notice, setError, refresh, run, selectRegister,
    connected, current, pending, outside, setOutside, proof, setProof, paymentReceipt, setPaymentReceipt, checkout,
  } = useRetailPOS(initialPos)

  const [tab, setTab] = useState<"sale" | "return" | "work_order">("sale")
  const [cashierId, setCashierId] = useState("")
  const [customerId, setCustomerId] = useState("")
  const [cart, setCart] = useState<CartLine[]>([makeLine()])
  const [cashPay, setCashPay] = useState("")
  const [cardPay, setCardPay] = useState("")
  const [sbpPay, setSbpPay] = useState("")

  // Return state
  const [originalReceiptId, setOriginalReceiptId] = useState("")
  const [returnQtyByItem, setReturnQtyByItem] = useState<Record<string, string>>({})
  const [returnBinByLine, setReturnBinByLine] = useState<Record<string, { id: string; name?: string }>>({})

  // Work order payment state
  const [workOrderId, setWorkOrderId] = useState("")
  const [woRefund, setWoRefund] = useState(false)

  // Cash operation dialog
  const [cashDialog, setCashDialog] = useState<"deposit" | "withdrawal" | null>(null)
  const [cashOpAmount, setCashOpAmount] = useState("")
  const [cashOpDeskId, setCashOpDeskId] = useState("")

  // Close shift confirm dialog
  const [closeConfirm, setCloseConfirm] = useState(false)
  // Batch / stock picker dialog for a specific cart row
  const [pickerLineKey, setPickerLineKey] = useState<string | null>(null)

  const activeRegister: PosRegisterSummary | undefined = state?.registers.find((r) => r.id === selectedRegisterId)
  const decimals = activeRegister?.currencyDecimalPlaces ?? 2
  const currencyCode = activeRegister?.currencyCode || "RUB"
  const shift = state?.openShift ?? null
  const options = useOptionAccess()
  const workOrders = optionState("work_orders", options) === "enabled"
  const useBins = optionState("storage_bins", options) === "enabled"
  const useCharacteristics = optionState("item_characteristics", options) === "enabled"
  const useSeries = optionState("item_series", options) === "enabled"
  const binOwnerFilter = activeRegister?.warehouseId
    ? [{ field: "ownerId", operator: "eq" as const, value: activeRegister.warehouseId }]
    : undefined
  const canResolve = meta.commands.some(c => c.key === "reconcile")
  const blocked = Boolean(disabled) || busy
  const pickerLine = pickerLineKey ? cart.find((row) => row.key === pickerLineKey) ?? null : null

  const applyPickedBatches = (lineKey: string, slices: PickedBatchSlice[]) => {
    setCart((prev) => {
      const idx = prev.findIndex((row) => row.key === lineKey)
      if (idx < 0) return prev
      const base = prev[idx]
      const replacements: CartLine[] = slices.map((s) => ({
        key: Math.random().toString(36).slice(2, 10),
        itemId: base.itemId,
        characteristicId: s.characteristicId ?? base.characteristicId,
        characteristicName: s.characteristicName ?? base.characteristicName,
        seriesId: s.seriesId ?? "",
        seriesName: s.seriesName,
        binId: base.binId,
        binName: base.binName,
        quantity: String(s.quantity),
        price: base.price,
      }))
      return [...prev.slice(0, idx), ...replacements, ...prev.slice(idx + 1)]
    })
  }

  const fmt = (minor: number) => formatMinor(minor, decimals, currencyCode)

  const cartTotalMinor = cart.reduce((acc, line) => {
    const qty = Number.parseFloat(line.quantity.replace(",", "."))
    const price = parseMajorToMinor(line.price, decimals)
    if (!Number.isFinite(qty) || qty <= 0 || price === null) return acc
    return acc + Math.round(qty * price)
  }, 0)

  const buildPayments = (): JsonObject[] | null => {
    const cCash = parseMajorToMinor(cashPay, decimals)
    const cCard = parseMajorToMinor(cardPay, decimals)
    const cSbp = parseMajorToMinor(sbpPay, decimals)
    if (cCash === null || cCard === null || cSbp === null) {
      setError("Проверьте формат сумм по способам оплаты")
      return null
    }
    const list: JsonObject[] = []
    if (cCash > 0) list.push({ method: "cash", amount: String(cCash) })
    if (cCard > 0) list.push({ method: "card", amount: String(cCard) })
    if (cSbp > 0) list.push({ method: "sbp", amount: String(cSbp) })
    if (list.length === 0) {
      setError("Укажите сумму хотя бы по одному способу оплаты")
      return null
    }
    return list
  }

  const resetPayments = () => {
    setCashPay("")
    setCardPay("")
    setSbpPay("")
  }

  const fillFullPayment = (method: "cash" | "card" | "sbp", minor: number) => {
    const formatted = formatMinor(minor, decimals).replace(/\s+/g, "")
    setCashPay(method === "cash" ? formatted : "")
    setCardPay(method === "card" ? formatted : "")
    setSbpPay(method === "sbp" ? formatted : "")
  }

  const handleOpenShift = async () => {
    if (!selectedRegisterId) return
    const params: JsonObject = { posRegisterId: selectedRegisterId }
    if (cashierId) params.cashierId = cashierId
    await run("open_shift", params, "Кассовая смена открыта")
  }

  const handleCloseShift = async () => {
    if (!shift) return
    const ok = await run("close_shift", { shiftId: shift.id }, "Кассовая смена закрыта и сверена по способам оплаты")
    if (ok) setCloseConfirm(false)
  }

  const handleSaleCheckout = async () => {
    if (!shift) return
    const payments = buildPayments()
    if (!payments) return
    const goods: JsonObject[] = []
    for (const line of cart) {
      if (!line.itemId) continue
      const qty = Number.parseFloat(line.quantity.replace(",", "."))
      const price = parseMajorToMinor(line.price, decimals)
      if (!Number.isFinite(qty) || qty <= 0 || price === null) {
        setError("Проверьте количество и цену в строках чека")
        return
      }
      goods.push({
        itemId: line.itemId,
        ...(useCharacteristics && line.characteristicId ? { characteristicId: line.characteristicId } : {}),
        ...(useSeries && line.seriesId ? { seriesId: line.seriesId } : {}),
        ...(useBins && line.binId ? { binId: line.binId } : {}),
        quantity: qty,
        price: String(price),
      })
    }
    if (goods.length === 0) {
      setError("Добавьте хотя бы одну позицию номенклатуры")
      return
    }
    const effectiveCustomer = customerId || activeRegister?.retailCustomerId || ""
    if (!effectiveCustomer) {
      setError("Укажите покупателя (или задайте розничного покупателя в карточке кассы ККМ)")
      return
    }
    const ok = await checkout(
      {
        shiftId: shift.id,
        operation: "sale",
        customerId: effectiveCustomer,
        goods,
        payments,
      },
      "Чек продажи проведён",
    )
    if (ok) {
      setCart([makeLine()])
      resetPayments()
    }
  }

  const returnKey = (line: { itemId: string; characteristicId?: string | null; seriesId?: string | null; price: number; vatRateId?: string | null }) =>
    [line.itemId, line.characteristicId ?? "", line.seriesId ?? "", line.price, line.vatRateId ?? ""].join("/")

  const handleReturnCheckout = async () => {
    if (!shift || !originalReceiptId) {
      setError("Выберите исходный чек продажи")
      return
    }
    const payments = buildPayments()
    if (!payments) return
    const returnable = state?.returnableLines ?? []
    const goods: JsonObject[] = []
    for (const line of returnable) {
      const key = returnKey(line)
      const raw = (returnQtyByItem[key] ?? "").trim()
      if (!raw) continue
      const qty = Number.parseFloat(raw.replace(",", "."))
      if (!Number.isFinite(qty) || qty <= 0) continue
      const chosenBin = key in returnBinByLine ? returnBinByLine[key].id : (line.binId ?? "")
      goods.push({
        itemId: line.itemId,
        ...(line.characteristicId ? { characteristicId: line.characteristicId } : {}),
        ...(line.seriesId ? { seriesId: line.seriesId } : {}),
        ...(useBins && chosenBin ? { binId: chosenBin } : {}),
        quantity: qty,
        price: String(line.price),
        ...(line.vatRateId ? { vatRateId: line.vatRateId } : {}),
      })
    }
    if (goods.length === 0) {
      setError("Укажите количество возврата хотя бы по одной позиции")
      return
    }
    const orig = state?.receipts.find((r) => r.id === originalReceiptId)
    const effectiveCustomer = state?.originalCustomerId || orig?.customerId || customerId || activeRegister?.retailCustomerId || ""
    const ok = await checkout(
      {
        shiftId: shift.id,
        operation: "return",
        customerId: effectiveCustomer,
        originalReceiptId,
        goods,
        payments,
      },
      "Чек возврата проведён",
    )
    if (ok) {
      setOriginalReceiptId("")
      setReturnQtyByItem({})
      setReturnBinByLine({})
      resetPayments()
    }
  }

  const handleWorkOrderCheckout = async () => {
    if (connected && woRefund && !paymentReceipt) {
      setError("Выберите чек исходной оплаты")
      return
    }
    if (!shift || !workOrderId) {
      setError("Выберите заказ-наряд")
      return
    }
    const payments = buildPayments()
    if (!payments) return
    const ok = await checkout(
      {
        shiftId: shift.id,
        operation: woRefund ? "work_order_refund" : "work_order_payment",
        workOrderId,
        ...(connected && woRefund ? { originalReceiptId: paymentReceipt } : {}),
        payments,
      },
      woRefund ? "Чек возврата по заказ-наряду проведён" : "Оплата заказ-наряда проведена без повторной реализации",
    )
    if (ok) {
      setWorkOrderId("")
      setPaymentReceipt("")
      resetPayments()
    }
  }

  const handleCashOp = async () => {
    if (!shift || !cashDialog) return
    const minor = parseMajorToMinor(cashOpAmount, decimals)
    if (minor === null || minor <= 0) {
      setError("Укажите сумму операции больше нуля")
      return
    }
    const params: JsonObject = {
      shiftId: shift.id,
      cashOperation: cashDialog,
      amount: String(minor),
    }
    const desk = cashOpDeskId || activeRegister?.cashDeskId || ""
    if (desk) params.cashDeskId = desk
    const ok = await run(
      "cash_op",
      params,
      cashDialog === "deposit" ? "Внесение наличных проведено" : "Выемка наличных проведена",
    )
    if (ok) {
      setCashDialog(null)
      setCashOpAmount("")
    }
  }

  return (
    <section className="flex min-w-0 flex-col gap-4">
      <ProcessingToolbar actions={<>
        <Button type="button" variant="outline" size="sm" disabled={blocked} onClick={() => void refresh(selectedRegisterId)}>
          <RefreshCw className="mr-1.5 h-3.5 w-3.5" />
          Обновить
        </Button>
        {shift && (
          <>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={blocked}
              onClick={() => {
                setCashOpDeskId(activeRegister?.cashDeskId ?? "")
                setCashDialog("deposit")
              }}
            >
              <ArrowDownToLine className="mr-1.5 h-3.5 w-3.5" />
              Внесение
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={blocked}
              onClick={() => {
                setCashOpDeskId(activeRegister?.cashDeskId ?? "")
                setCashDialog("withdrawal")
              }}
            >
              <ArrowUpFromLine className="mr-1.5 h-3.5 w-3.5" />
              Выемка
            </Button>
            <Button type="button" variant="destructive" size="sm" disabled={blocked || !!pending} onClick={() => setCloseConfirm(true)}>
              Закрыть смену
            </Button>
          </>
        )}
      </>}>
        <ToolbarField label="Касса ККМ" htmlFor="pos-register-select" className="w-72">
          <Select
            value={selectedRegisterId}
            disabled={blocked || !state?.registers.length}
            onValueChange={(val) => {
              resetPayments()
              setCart([makeLine()])
              setOriginalReceiptId("")
              setReturnQtyByItem({})
              setReturnBinByLine({})
              setCustomerId("")
              setWorkOrderId("")
              setCashierId("")
              onChange({ posRegisterId: val })
              void selectRegister(val)
            }}
          >
            <SelectTrigger id="pos-register-select">
              <SelectValue placeholder="Выберите кассу ККМ" />
            </SelectTrigger>
            <SelectContent>
              {(state?.registers ?? []).map((reg) => (
                <SelectItem key={reg.id} value={reg.id}>
                  {reg.name} ({reg.code}) · {reg.warehouseName}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </ToolbarField>
        {shift ? (
          <div className="flex flex-wrap items-center gap-2 self-center">
            <Badge variant="default">Смена № {shift.number} открыта</Badge>
            <span className="text-sm text-muted-foreground tabular-nums">
              В кассе: <strong className="text-foreground">{fmt(shift.liveCashBalance)}</strong>
            </span>
          </div>
        ) : (
          <Badge variant="secondary" className="mb-2">Смена не открыта</Badge>
        )}
      </ProcessingToolbar>

      {error && (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      {notice && (
        <Alert>
          <AlertDescription>{notice}</AlertDescription>
        </Alert>
      )}

      {state && state.registers.length === 0 && (
        <Empty>
          <EmptyHeader>
            <EmptyTitle>Нет активных касс ККМ</EmptyTitle>
            <EmptyDescription>
              Создайте кассу ККМ в разделе «Деньги → Кассы ККМ», чтобы открывать смены и пробивать чеки.
            </EmptyDescription>
          </EmptyHeader>
          <Button asChild variant="outline">
            <Link href="/catalogs/pos-registers/new">Создать кассу ККМ</Link>
          </Button>
        </Empty>
      )}

      {activeRegister && !shift && (
        <div className="flex flex-wrap items-end gap-3 rounded-md border bg-muted/30 p-4">
          <Field className="w-72">
            <FieldLabel htmlFor="pos-cashier">{connected ? "Кассир" : "Кассир (необязательно)"}</FieldLabel>
            <ReferenceField
              id="pos-cashier"
              value={cashierId}
              disabled={blocked}
              apiEndpoint="/catalog/employees"
              placeholder="Выберите сотрудника"
              onChange={setCashierId}
            />
          </Field>
          <Button type="button" disabled={blocked || (connected && !cashierId)} onClick={() => void handleOpenShift()}>
            <Store className="mr-1.5 h-4 w-4" />
            Открыть смену
          </Button>
        </div>
      )}

      {state && activeRegister && shift && (
        <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_22rem]">
          <div className="flex min-w-0 flex-col gap-4">
            {!connected && <Badge variant="outline">Только учёт · без фискализации</Badge>}
            {connected && <Badge variant="outline">CloudKassir · тестовое подключение · {shift.cashierName}</Badge>}
            {pending && current && <SettlementPanel key={pending.receiptId} entry={pending} run={run}
              title={[OP_LABELS[current.operation], current.number, fmt(current.totalAmount)].join(" · ")}
              disabled={blocked} canResolve={canResolve} refund={current.operation === "return" || current.operation === "work_order_refund"} />}
            {connected && !pending && meta.commands.some(c => c.key === "outside") && <>
              <Button type="button" className="self-start" variant="outline" disabled={blocked}
                onClick={() => setOutside(!outside)}>{outside ? "Вернуться к обычному расчёту" : "Чек пробит вне системы"}</Button>
              {outside && <>
                <Alert><AlertDescription>Сверьте состав, оплату и реквизиты с оригиналом. Повторного обращения к кассе или банку не будет.</AlertDescription></Alert>
                <OutsideForm proof={proof} change={setProof} />
              </>}
            </>}
            {!pending && <Tabs value={tab} onValueChange={(v) => setTab(v as "sale" | "return" | "work_order")}>
              <TabsList>
                <TabsTrigger value="sale">
                  <Receipt className="mr-1.5 h-4 w-4" />
                  Розничная продажа
                </TabsTrigger>
                <TabsTrigger value="return">Возврат по чеку</TabsTrigger>
                {workOrders && <TabsTrigger value="work_order">
                  <Wrench className="mr-1.5 h-4 w-4" />
                  Оплата заказ-наряда
                </TabsTrigger>}
              </TabsList>

              <TabsContent value="sale" className="mt-3 flex flex-col gap-3 rounded-md border p-4">
                <RetailMarking key={JSON.stringify([shift.id, cart, customerId, cashPay, cardPay, sbpPay])}
                  disabled={disabled || busy} organization={activeRegister?.organizationId} lines={cart} />
                <div className="flex flex-wrap items-end gap-3">
                  <Field className="w-72">
                    <FieldLabel htmlFor="pos-sale-customer">Покупатель</FieldLabel>
                    <ReferenceField
                      id="pos-sale-customer"
                      value={customerId || activeRegister.retailCustomerId || ""}
                      displayName={!customerId ? activeRegister.retailCustomerName : undefined}
                      disabled={blocked}
                      apiEndpoint="/catalog/counterparties"
                      placeholder={activeRegister.retailCustomerName || "Выберите покупателя"}
                      onChange={setCustomerId}
                    />
                  </Field>
                </div>

                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Номенклатура</TableHead>
                      {useCharacteristics && <TableHead className="w-44">Характеристика</TableHead>}
                      {useSeries && <TableHead className="w-44">Серия (партия)</TableHead>}
                      {useBins && <TableHead className="w-44">Ячейка</TableHead>}
                      <TableHead className="w-24">Кол-во</TableHead>
                      <TableHead className="w-32">Цена ({currencyCode})</TableHead>
                      {(useCharacteristics || useSeries) && <TableHead className="w-10" />}
                      <TableHead className="w-10" />
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {cart.map((line, index) => (
                      <TableRow key={line.key}>
                        <TableCell>
                          <ReferenceField
                            id={`pos-item-${index}`}
                            value={line.itemId}
                            disabled={blocked}
                            apiEndpoint="/catalog/items"
                            placeholder="Товар или услуга"
                            onChange={(itemId) =>
                              setCart((prev) =>
                                prev.map((row) =>
                                  row.key === line.key
                                    ? { ...row, itemId, characteristicId: "", characteristicName: undefined, seriesId: "", seriesName: undefined }
                                    : row,
                                ),
                              )
                            }
                          />
                        </TableCell>
                        {useCharacteristics && (
                          <TableCell>
                            <ReferenceField
                              id={`pos-char-${index}`}
                              value={line.characteristicId}
                              displayName={line.characteristicName}
                              disabled={blocked || !line.itemId}
                              apiEndpoint="/catalog/item-characteristics"
                              filter={line.itemId ? [{ field: "ownerId", operator: "eq", value: line.itemId }] : undefined}
                              placeholder={line.itemId ? "Характеристика" : "Сначала товар"}
                              onChange={(characteristicId, characteristicName) =>
                                setCart((prev) =>
                                  prev.map((row) =>
                                    row.key === line.key
                                      ? { ...row, characteristicId, characteristicName, seriesId: "", seriesName: undefined }
                                      : row,
                                  ),
                                )
                              }
                            />
                          </TableCell>
                        )}
                        {useSeries && (
                          <TableCell>
                            <ReferenceField
                              id={`pos-series-${index}`}
                              value={line.seriesId}
                              displayName={line.seriesName}
                              disabled={blocked || !line.itemId}
                              apiEndpoint="/catalog/item-series"
                              filter={
                                line.itemId
                                  ? [
                                      { field: "ownerId", operator: "eq", value: line.itemId },
                                      ...(useCharacteristics && line.characteristicId
                                        ? [{ field: "characteristicId", operator: "eq" as const, value: line.characteristicId }]
                                        : []),
                                    ]
                                  : undefined
                              }
                              placeholder={line.itemId ? "Серия / партия" : "Сначала товар"}
                              onChange={(seriesId, seriesName) =>
                                setCart((prev) =>
                                  prev.map((row) => (row.key === line.key ? { ...row, seriesId, seriesName } : row)),
                                )
                              }
                            />
                          </TableCell>
                        )}
                        {useBins && (
                          <TableCell>
                            <ReferenceField
                              id={`pos-bin-${index}`}
                              value={line.binId}
                              displayName={line.binName}
                              disabled={blocked || !activeRegister?.warehouseId}
                              apiEndpoint="/catalog/storage-bins"
                              filter={binOwnerFilter}
                              placeholder="Ячейка"
                              onChange={(binId, binName) =>
                                setCart((prev) =>
                                  prev.map((row) => (row.key === line.key ? { ...row, binId, binName } : row)),
                                )
                              }
                            />
                          </TableCell>
                        )}
                        <TableCell>
                          <Input
                            aria-label={`Количество строка ${index + 1}`}
                            disabled={blocked}
                            value={line.quantity}
                            onChange={(e) =>
                              setCart((prev) =>
                                prev.map((row) => (row.key === line.key ? { ...row, quantity: e.target.value } : row)),
                              )
                            }
                          />
                        </TableCell>
                        <TableCell>
                          <Input
                            aria-label={`Цена строка ${index + 1}`}
                            disabled={blocked}
                            placeholder="0.00"
                            value={line.price}
                            onChange={(e) =>
                              setCart((prev) =>
                                prev.map((row) => (row.key === line.key ? { ...row, price: e.target.value } : row)),
                              )
                            }
                          />
                        </TableCell>
                        {(useCharacteristics || useSeries) && (
                          <TableCell>
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon"
                              disabled={blocked || !line.itemId || !activeRegister}
                              aria-label="Подобрать по остаткам и партиям"
                              title="Подобрать по остаткам и партиям"
                              onClick={() => setPickerLineKey(line.key)}
                            >
                              <Layers className="h-4 w-4" />
                            </Button>
                          </TableCell>
                        )}
                        <TableCell>
                          {cart.length > 1 && (
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon"
                              aria-label="Удалить строку"
                              onClick={() => setCart((prev) => prev.filter((row) => row.key !== line.key))}
                            >
                              <Trash2 className="h-4 w-4" />
                            </Button>
                          )}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>

                {pickerLine && activeRegister && (
                  <StockBatchPickerDialog
                    open={Boolean(pickerLineKey)}
                    onOpenChange={(next) => {
                      if (!next) setPickerLineKey(null)
                    }}
                    organizationId={activeRegister.organizationId}
                    warehouseId={activeRegister.warehouseId}
                    itemId={pickerLine.itemId}
                    characteristicId={useCharacteristics && pickerLine.characteristicId ? pickerLine.characteristicId : undefined}
                    targetQuantity={Number.parseFloat(pickerLine.quantity.replace(",", ".")) || undefined}
                    onApply={(slices) => applyPickedBatches(pickerLine.key, slices)}
                  />
                )}

                <div className="flex flex-wrap items-center justify-between gap-2">
                  <Button type="button" variant="outline" size="sm" disabled={blocked} onClick={() => setCart((prev) => [...prev, makeLine()])}>
                    <Plus className="mr-1.5 h-3.5 w-3.5" />
                    Добавить строку
                  </Button>
                  <div className="flex items-center gap-2 text-sm tabular-nums">
                    <span className="text-muted-foreground">Итого по строкам:</span>
                    <strong className="text-base">{fmt(cartTotalMinor)}</strong>
                  </div>
                </div>

                <PaymentInputs
                  connected={connected}
                  decimals={decimals}
                  currencyCode={currencyCode}
                  cash={cashPay}
                  card={cardPay}
                  sbp={sbpPay}
                  disabled={blocked}
                  onCash={setCashPay}
                  onCard={setCardPay}
                  onSbp={setSbpPay}
                  onQuickFill={(m) => fillFullPayment(m, cartTotalMinor)}
                  showQuickFill={cartTotalMinor > 0}
                />

                <div className="flex justify-end">
                  <Button type="button" disabled={blocked} onClick={() => void handleSaleCheckout()}>
                    <CreditCard className="mr-1.5 h-4 w-4" />
                    {connected ? outside ? "Учесть внешний чек" : "Подготовить расчёт" : "Пробить чек продажи"}
                  </Button>
                </div>
              </TabsContent>

              <TabsContent value="return" className="mt-3 flex flex-col gap-3 rounded-md border p-4">
                <Field className="max-w-md">
                  <FieldLabel htmlFor="pos-return-receipt">Исходный чек продажи</FieldLabel>
                  {connected ? <ReferenceField id="pos-return-receipt" apiEndpoint="/document/retail-receipt"
                    value={originalReceiptId} disabled={blocked}
                    onChange={(val) => {
                      setOriginalReceiptId(val)
                      setReturnQtyByItem({})
                      setReturnBinByLine({})
                      void refresh(selectedRegisterId, val)
                    }} /> : <Select
                    value={originalReceiptId}
                    disabled={blocked}
                    onValueChange={(val) => {
                      setOriginalReceiptId(val)
                      setReturnQtyByItem({})
                      setReturnBinByLine({})
                      void refresh(selectedRegisterId, val)
                    }}
                  >
                    <SelectTrigger id="pos-return-receipt">
                      <SelectValue placeholder="Выберите проведённый чек продажи" />
                    </SelectTrigger>
                    <SelectContent>
                      {state.receipts
                        .filter((r) => r.operation === "sale" && r.posted)
                        .map((r) => (
                          <SelectItem key={r.id} value={r.id}>
                            Чек № {r.number} · {fmt(r.totalAmount)} ({r.customerName})
                          </SelectItem>
                        ))}
                    </SelectContent>
                  </Select>}
                </Field>

                {originalReceiptId && (state.returnableLines ?? []).length > 0 && (
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>Номенклатура</TableHead>
                        {useCharacteristics && <TableHead>Характеристика</TableHead>}
                        {useSeries && <TableHead>Серия (партия)</TableHead>}
                        {useBins && <TableHead className="w-44">Ячейка</TableHead>}
                        <TableHead className="w-28 text-right">Доступно</TableHead>
                        <TableHead className="w-32 text-right">Цена</TableHead>
                        <TableHead className="w-28">Вернуть</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {(state.returnableLines ?? []).map((line, index) => {
                        const key = returnKey(line)
                        const override = returnBinByLine[key]
                        const binId = override !== undefined ? override.id : (line.binId ?? "")
                        const binName = override !== undefined ? override.name : line.binName
                        return (
                        <TableRow key={key}>
                          <TableCell>{line.itemName}</TableCell>
                          {useCharacteristics && <TableCell>{line.characteristicName || "—"}</TableCell>}
                          {useSeries && <TableCell>{line.seriesName || "—"}</TableCell>}
                          {useBins && (
                            <TableCell>
                              <ReferenceField
                                id={`pos-return-bin-${index}`}
                                value={binId}
                                displayName={binName}
                                disabled={blocked || !activeRegister?.warehouseId}
                                apiEndpoint="/catalog/storage-bins"
                                filter={binOwnerFilter}
                                placeholder="Ячейка"
                                onChange={(nextId, nextName) =>
                                  setReturnBinByLine((prev) => ({ ...prev, [key]: { id: nextId, name: nextName } }))
                                }
                              />
                            </TableCell>
                          )}
                          <TableCell className="text-right tabular-nums">{String(line.remainingQuantity)}</TableCell>
                          <TableCell className="text-right tabular-nums">{fmt(line.price)}</TableCell>
                          <TableCell>
                            <Input
                              aria-label={`Вернуть ${line.itemName}`}
                              disabled={blocked}
                              placeholder="0"
                              value={returnQtyByItem[key] ?? ""}
                              onChange={(e) =>
                                setReturnQtyByItem((prev) => ({ ...prev, [key]: e.target.value }))
                              }
                            />
                          </TableCell>
                        </TableRow>
                        )
                      })}
                    </TableBody>
                  </Table>
                )}

                <PaymentInputs
                  connected={connected}
                  decimals={decimals}
                  currencyCode={currencyCode}
                  cash={cashPay}
                  card={cardPay}
                  sbp={sbpPay}
                  disabled={blocked}
                  onCash={setCashPay}
                  onCard={setCardPay}
                  onSbp={setSbpPay}
                />

                <div className="flex justify-end">
                  <Button type="button" variant="destructive" disabled={blocked} onClick={() => void handleReturnCheckout()}>
                    {connected ? outside ? "Учесть внешний возврат" : "Подготовить возврат" : "Оформить возврат"}
                  </Button>
                </div>
              </TabsContent>

              <TabsContent value="work_order" className="mt-3 flex flex-col gap-3 rounded-md border p-4">
                <p className="text-sm text-muted-foreground">
                  При оплате заказ-наряда чек закрывает расчёты и принимает деньги в кассу ККМ без повторной реализации товаров и работ.
                </p>
                <div className="flex flex-wrap items-end gap-3">
                  <Field className="w-80">
                    <FieldLabel htmlFor="pos-work-order">Заказ-наряд</FieldLabel>
                    <ReferenceField
                      id="pos-work-order"
                      value={workOrderId}
                      disabled={blocked}
                      apiEndpoint="/document/work-order"
                      placeholder="Выберите заказ-наряд"
                      onChange={setWorkOrderId}
                    />
                  </Field>
                  {connected && woRefund && <Field className="w-72">
                    <FieldLabel htmlFor="pos-paid-order">Чек исходной оплаты</FieldLabel>
                    <ReferenceField id="pos-paid-order" value={paymentReceipt} disabled={blocked}
                      apiEndpoint="/document/retail-receipt" onChange={setPaymentReceipt} />
                  </Field>}
                  <div className="flex items-center gap-2 pb-1">
                    <Button
                      type="button"
                      size="sm"
                      variant={!woRefund ? "default" : "outline"}
                      disabled={blocked}
                      onClick={() => setWoRefund(false)}
                    >
                      Оплата
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant={woRefund ? "destructive" : "outline"}
                      disabled={blocked}
                      onClick={() => setWoRefund(true)}
                    >
                      Возврат оплаты
                    </Button>
                  </div>
                </div>

                <PaymentInputs
                  connected={connected}
                  decimals={decimals}
                  currencyCode={currencyCode}
                  cash={cashPay}
                  card={cardPay}
                  sbp={sbpPay}
                  disabled={blocked}
                  onCash={setCashPay}
                  onCard={setCardPay}
                  onSbp={setSbpPay}
                />

                <div className="flex justify-end">
                  <Button type="button" disabled={blocked} onClick={() => void handleWorkOrderCheckout()}>
                    {connected ? outside ? "Учесть внешний чек" : "Подготовить расчёт" : woRefund ? "Пробить возврат по наряду" : "Пробить оплату наряда"}
                  </Button>
                </div>
              </TabsContent>
            </Tabs>}

            <div className="rounded-md border p-4">
              <h3 className="mb-2 text-sm font-semibold">Чеки текущей смены ({state.receipts.length})</h3>
              {state.receipts.length === 0 ? (
                <p className="text-sm text-muted-foreground">В этой смене чеков пока нет.</p>
              ) : (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Номер</TableHead>
                      <TableHead>Операция</TableHead>
                      <TableHead>Покупатель / Наряд</TableHead>
                      <TableHead className="text-right">Наличные</TableHead>
                      <TableHead className="text-right">Карта</TableHead>
                      <TableHead className="text-right">СБП</TableHead>
                      <TableHead className="text-right">Итого</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {state.receipts.map((r) => (
                      <TableRow key={r.id}>
                        <TableCell className="font-medium">
                          <Link href={`/documents/retail-receipts/${r.id}`} className="underline-offset-2 hover:underline">
                            {r.number || "Черновик"}
                          </Link>
                          {state.settlements?.filter(e => e.receiptId === r.id).map(e => (
                            <div key={e.receiptId} className="flex flex-col items-start text-xs">
                              <span>{evidenceText(e)}</span>
                              {canResolve && <Reconciliation receiptId={e.receiptId} />}
                            </div>
                          ))}
                        </TableCell>
                        <TableCell>
                          <Badge variant={r.operation === "return" || r.operation === "work_order_refund" ? "destructive" : "outline"}>
                            {OP_LABELS[r.operation] ?? r.operation}
                          </Badge>
                        </TableCell>
                        <TableCell>
                          {r.customerName}
                          {r.workOrderNumber ? ` · ЗН ${r.workOrderNumber}` : ""}
                        </TableCell>
                        <TableCell className="text-right tabular-nums">{fmt(r.cashAmount)}</TableCell>
                        <TableCell className="text-right tabular-nums">{fmt(r.cardAmount)}</TableCell>
                        <TableCell className="text-right tabular-nums">{fmt(r.sbpAmount)}</TableCell>
                        <TableCell className="text-right font-medium tabular-nums">{fmt(r.totalAmount)}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              )}
            </div>
          </div>

          <aside className="flex flex-col gap-3 rounded-md border bg-muted/20 p-4 text-sm">
            <h3 className="font-semibold">Сверка итогов смены № {shift.number}</h3>
            <dl className="grid grid-cols-[1fr_auto] gap-y-1.5 tabular-nums">
              <dt className="text-muted-foreground">Наличные на начало</dt>
              <dd>{fmt(shift.openingCash)}</dd>
              <dt className="text-muted-foreground">Внесения наличных</dt>
              <dd>{fmt(shift.cashIn)}</dd>
              <dt className="text-muted-foreground">Выемки наличных</dt>
              <dd>{fmt(shift.cashOut)}</dd>
              <dt className="border-t pt-1.5 font-medium">Итого наличные</dt>
              <dd className="border-t pt-1.5 font-medium">{fmt(shift.totalCash)}</dd>
              <dt className="font-medium">Итого карта</dt>
              <dd className="font-medium">{fmt(shift.totalCard)}</dd>
              <dt className="font-medium">Итого СБП</dt>
              <dd className="font-medium">{fmt(shift.totalSbp)}</dd>
              <dt className="border-t pt-1.5 font-semibold">Итого за смену</dt>
              <dd className="border-t pt-1.5 font-semibold">{fmt(shift.totalAmount)}</dd>
              <dt className="font-semibold">Наличные в ККМ</dt>
              <dd className="font-semibold">{fmt(shift.closingCash)}</dd>
            </dl>

            <div className="border-t pt-3">
              <h4 className="mb-1.5 text-xs font-medium uppercase tracking-wide text-muted-foreground">По видам операций</h4>
              <dl className="grid grid-cols-[1fr_auto] gap-y-1 text-xs tabular-nums">
                <dt className="text-muted-foreground">Продажи (нал / карта / СБП)</dt>
                <dd>{fmt(shift.salesCash + shift.salesCard + shift.salesSbp)}</dd>
                <dt className="text-muted-foreground">Возвраты продаж</dt>
                <dd>{fmt(shift.returnsCash + shift.returnsCard + shift.returnsSbp)}</dd>
                <dt className="text-muted-foreground">Оплата заказ-нарядов</dt>
                <dd>{fmt(shift.workOrderCash + shift.workOrderCard + shift.workOrderSbp)}</dd>
                <dt className="text-muted-foreground">Возвраты по нарядам</dt>
                <dd>{fmt(shift.workOrderRefundCash + shift.workOrderRefundCard + shift.workOrderRefundSbp)}</dd>
              </dl>
            </div>

            {state.cashOperations.length > 0 && (
              <div className="border-t pt-3">
                <h4 className="mb-1.5 text-xs font-medium uppercase tracking-wide text-muted-foreground">Операции с наличными</h4>
                <ul className="space-y-1 text-xs tabular-nums">
                  {state.cashOperations.map((op) => (
                    <li key={op.id} className="flex items-center justify-between">
                      <span>{CASH_OP_LABELS[op.operation] ?? op.operation} № {op.number}</span>
                      <span>{fmt(op.amount)}</span>
                    </li>
                  ))}
                </ul>
              </div>
            )}

            <div className="mt-auto flex flex-col gap-1.5 border-t pt-3 text-xs">
              <Link href="/reports/trade-retail-sales" className="text-primary underline-offset-2 hover:underline">
                Отчёт о розничных продажах →
              </Link>
              <Link href="/reports/trade-funds" className="text-primary underline-offset-2 hover:underline">
                Движение по кассам ККМ →
              </Link>
            </div>
          </aside>
        </div>
      )}

      <Dialog open={cashDialog !== null} onOpenChange={(open) => !open && setCashDialog(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{cashDialog === "deposit" ? "Внесение наличных в ККМ" : "Выемка наличных из ККМ"}</DialogTitle>
            <DialogDescription>
              При выборе основной кассы деньги будут перемещены между основной кассой и кассой ККМ атомарно.
            </DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-3">
            <Field>
              <FieldLabel htmlFor="pos-cash-op-amount">Сумма ({currencyCode})</FieldLabel>
              <Input
                id="pos-cash-op-amount"
                placeholder="0.00"
                value={cashOpAmount}
                onChange={(e) => setCashOpAmount(e.target.value)}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="pos-cash-op-desk">Основная касса (необязательно)</FieldLabel>
              <ReferenceField
                id="pos-cash-op-desk"
                value={cashOpDeskId}
                apiEndpoint="/catalog/cash-desks"
                placeholder="Выберите кассу"
                onChange={setCashOpDeskId}
              />
            </Field>
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setCashDialog(null)}>Отмена</Button>
            <Button type="button" disabled={blocked} onClick={() => void handleCashOp()}>Провести</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={closeConfirm} onOpenChange={setCloseConfirm}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Закрыть кассовую смену № {shift?.number}?</DialogTitle>
            <DialogDescription>
              После закрытия смены итоги по способам оплаты фиксируются, а оформление и изменение чеков в этой смене блокируется.
            </DialogDescription>
          </DialogHeader>
          {shift && (
            <dl className="grid grid-cols-[1fr_auto] gap-y-1.5 text-sm tabular-nums">
              <dt className="text-muted-foreground">Итого наличные</dt>
              <dd>{fmt(shift.totalCash)}</dd>
              <dt className="text-muted-foreground">Итого карта</dt>
              <dd>{fmt(shift.totalCard)}</dd>
              <dt className="text-muted-foreground">Итого СБП</dt>
              <dd>{fmt(shift.totalSbp)}</dd>
              <dt className="font-semibold">Остаток наличных в ККМ</dt>
              <dd className="font-semibold">{fmt(shift.closingCash)}</dd>
            </dl>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setCloseConfirm(false)}>Отмена</Button>
            <Button type="button" variant="destructive" disabled={blocked} onClick={() => void handleCloseShift()}>
              Подтвердить закрытие смены
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </section>
  )
}

interface PaymentInputsProps {
  connected: boolean
  decimals: number
  currencyCode: string
  cash: string
  card: string
  sbp: string
  disabled: boolean
  onCash: (v: string) => void
  onCard: (v: string) => void
  onSbp: (v: string) => void
  onQuickFill?: (method: "cash" | "card" | "sbp") => void
  showQuickFill?: boolean
}

function PaymentInputs({
  connected,
  currencyCode,
  cash,
  card,
  sbp,
  disabled,
  onCash,
  onCard,
  onSbp,
  onQuickFill,
  showQuickFill,
}: PaymentInputsProps) {
  return (
    <div className="flex flex-col gap-2 rounded-md bg-muted/30 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-xs font-medium uppercase tracking-wide text-muted-foreground">
          Оплата по способам ({currencyCode})
        </span>
        {showQuickFill && onQuickFill && (
          <div className="flex gap-1.5">
            <Button type="button" variant="outline" size="sm" disabled={disabled} onClick={() => onQuickFill("cash")}>
              Всё наличными
            </Button>
            <Button type="button" variant="outline" size="sm" disabled={disabled} onClick={() => onQuickFill("card")}>
              Всё картой
            </Button>
            {!connected && <Button type="button" variant="outline" size="sm" disabled={disabled} onClick={() => onQuickFill("sbp")}>
              Всё СБП
            </Button>}
          </div>
        )}
      </div>
      <div className="grid gap-3 sm:grid-cols-3">
        <Field>
          <FieldLabel htmlFor="pos-pay-cash">Наличные</FieldLabel>
          <Input id="pos-pay-cash" placeholder="0.00" disabled={disabled} value={cash} onChange={(e) => onCash(e.target.value)} />
        </Field>
        <Field>
          <FieldLabel htmlFor="pos-pay-card">Карта</FieldLabel>
          <Input id="pos-pay-card" placeholder="0.00" disabled={disabled} value={card} onChange={(e) => onCard(e.target.value)} />
        </Field>
        {!connected && <Field>
          <FieldLabel htmlFor="pos-pay-sbp">СБП</FieldLabel>
          <Input id="pos-pay-sbp" placeholder="0.00" disabled={disabled} value={sbp} onChange={(e) => onSbp(e.target.value)} />
        </Field>}
      </div>
    </div>
  )
}
