"use client"

import { PackageSearch, Plus, Trash2 } from "lucide-react"
import { useRouter } from "next/navigation"
import { ReferenceField } from "@/components/shared/reference-field"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useCurrencyScale } from "@/hooks/useCurrencyScale"
import { usePermissions } from "@/hooks/use-permissions"
import { invalidateListPage } from "@/lib/entity-list-cache"
import { moneyText } from "@/lib/grid-paste"
import { keyFor, usePartPick, type DeskProps, type Row, type WorkOrderTargetPart } from "../lib/use-part-pick"

const filters = [
  ["organization", "Организация", "organizations"],
  ["warehouse", "Склад", "warehouses"],
  ["customer", "Покупатель", "counterparties", "counterparty"],
  ["currency", "Валюта", "currencies"],
  ["priceType", "Вид цен", "price-types", "price_type"],
  ["vehicle", "Автомобиль по VIN", "vehicles"],
] as const

function Fit({ fitment }: Pick<Row, "fitment">) {
  return <>
    {fitment.status === "fits" ? <Badge variant="success">Подходит</Badge>
      : fitment.status === "excluded" ? <Badge variant="destructive">Не подходит</Badge>
        : <Badge variant="warning">Нужна проверка</Badge>}
    {fitment.note && <p className="text-xs">{fitment.note}</p>}
  </>
}

function Sources({ row }: { row: Row }) {
  return row.supplierId ? <>
    <p>{row.supplier} · {row.stock === undefined ? "остаток неизвестен" : "остаток " + row.stock}</p>
    <p className="text-xs text-muted-foreground">{row.delivery ? row.delivery + " дн." : "Срок не указан"} · кратность {row.multiple}</p>
  </> : row.locations?.length ? row.locations.map(loc => <div key={loc.warehouseId}>
    <p>{loc.warehouse} · свободно <strong>{loc.free}</strong> из {loc.quantity}</p>
    {loc.bins?.map(bin => <p key={bin.name} className="text-xs text-muted-foreground">{bin.name} · {bin.quantity}</p>)}
  </div>) : <span className="text-muted-foreground">Нет доступных остатков</span>
}

export function PartDesk(props: DeskProps) {
  const { has } = usePermissions()
  const {
    rows, cart, edit, add, clear, get, change, error, busy, canBuy, canWrite,
    targetPart, setTargetPart, works, workCode, setWorkCode, search, transfer,
  } = usePartPick(props)
  const { decimalPlaces, symbol } = useCurrencyScale(get("currencyId") || undefined)
  const price = (amount?: string) => amount && decimalPlaces !== null ? moneyText(amount, decimalPlaces) + " " + symbol : "—"
  const doc = props.workOrder ?? props.order
  const isWorkOrder = Boolean(props.workOrder)
  const materialMode = isWorkOrder && targetPart === "materials"
  const ready = !!get("customerId") && !!get("warehouseId") && !!get("organizationId") && decimalPlaces !== null
  const workReady = !materialMode || workCode > 0
  const writable = canWrite && ready && workReady && cart.every(line =>
    /^\d+(?:[.,]\d{1,4})?$/.test(line.quantity) && /[1-9]/.test(line.quantity) &&
    (line.row.fitment.status === "fits" || line.checked) &&
    (materialMode || Boolean(line.row.price)))
  return <div className="flex min-w-0 flex-col gap-4">
    <FieldGroup className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-6">
      {filters.map(([name, label, route, key]) => {
        if (!has("catalog:" + (key ?? name) + ":read") || (doc && name !== "vehicle")) return null
        const field = name + "Id"
        return <Field key={field} className="min-w-0"><FieldLabel htmlFor={"pick-" + field}>{label}</FieldLabel>
          <ReferenceField id={"pick-" + field} apiEndpoint={"/catalog/" + route} value={get(field)}
            placeholder={name === "priceType" ? "Основной" : name === "vehicle" ? "VIN или госномер" : "Выберите"}
            disabled={busy || !!cart.length || !!doc?.[field]} onChange={value => change(field, value || "")} />
        </Field>
      })}
      {isWorkOrder && (
        <Field className="min-w-0">
          <FieldLabel htmlFor="pick-target-part">Раздел заказ-наряда</FieldLabel>
          <Select value={targetPart} disabled={busy || !!cart.length} onValueChange={v => setTargetPart(v as WorkOrderTargetPart)}>
            <SelectTrigger id="pick-target-part"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value="goods">Товары (клиенту)</SelectItem>
              <SelectItem value="materials">Включённые материалы</SelectItem>
            </SelectContent>
          </Select>
        </Field>
      )}
      {materialMode && (
        <Field className="min-w-0 sm:col-span-2">
          <FieldLabel htmlFor="pick-work-code">Работа заказ-наряда</FieldLabel>
          <Select value={workCode > 0 ? String(workCode) : ""} disabled={busy} onValueChange={v => setWorkCode(Number(v))}>
            <SelectTrigger id="pick-work-code"><SelectValue placeholder={works.length ? "Выберите работу" : "Добавьте работу в наряд"} /></SelectTrigger>
            <SelectContent>
              {works.map(w => <SelectItem key={w.workCode} value={String(w.workCode)}>{w.label}</SelectItem>)}
            </SelectContent>
          </Select>
        </Field>
      )}
    </FieldGroup>
    <form className="flex flex-wrap items-end gap-3" onSubmit={event => {
      event.preventDefault()
      event.stopPropagation()
      if (!busy) void search()
    }}>
      <Field className="min-w-48 flex-1"><FieldLabel htmlFor="part-query">Артикул, штрихкод или наименование</FieldLabel>
        <Input id="part-query" disabled={busy} value={get("query")} onChange={e => change("query", e.target.value)} />
      </Field>
      <Field className="w-full sm:w-56"><FieldLabel htmlFor="part-brand">Бренд или синоним</FieldLabel>
        <Input id="part-brand" disabled={busy} value={get("brand")} onChange={e => change("brand", e.target.value)} />
      </Field>
      <Button type="submit" disabled={busy || (!get("query").trim() && !get("vehicleId"))}>
        <PackageSearch data-icon="inline-start" />Найти запчасти
      </Button>
    </form>
    {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    {busy && <p role="status" className="text-sm">Выполняется запрос…</p>}
    {!ready && <p className="text-sm text-muted-foreground">Для остатков выберите организацию, для цен ещё и валюту. Для заказа нужны склад и покупатель.</p>}
    {rows?.length === 0 && <p role="status">Совпадений нет. Проверьте номер, бренд или автомобиль.</p>}
    {!!rows?.length && <Table aria-label="Результаты подбора">
      <TableHeader><TableRow>
        <TableHead>Запчасть</TableHead><TableHead>Применяемость</TableHead><TableHead>Наличие и поставка</TableHead>
        <TableHead>Покупки</TableHead>
        {canBuy && <TableHead className="text-right">Закупка</TableHead>}
        <TableHead className="text-right">Продажа</TableHead>{canWrite && <TableHead />}
      </TableRow></TableHeader>
      <TableBody>{rows.map(row => {
        const selected = cart.some(c => keyFor(c.row) === keyFor(row))
        const available = row.supplierId ? row.stock === undefined || row.stock >= row.multiple
          : row.locations?.some(l => l.warehouseId === get("warehouseId") && l.free > 0)
        return <TableRow key={keyFor(row)}>
          <TableCell className="max-w-60 whitespace-normal break-words">
            <strong>{row.brand} {row.article}</strong><p>{row.name}</p>
            {row.kind && <p className="text-xs text-muted-foreground">{row.kind} · приоритет {row.priority} · вместо {row.origin} {row.fromArticle}</p>}
            {row.inOrder > 0 && <Badge variant="secondary">{isWorkOrder ? "В наряде" : "В заказе"} {row.inOrder}</Badge>}
          </TableCell>
          <TableCell className="max-w-48 whitespace-normal"><Fit fitment={row.fitment} /></TableCell>
          <TableCell className="whitespace-normal tabular-nums"><Sources row={row} /></TableCell>
          <TableCell>{row.history?.map((sale, i) => <p key={i}>{new Date(sale.date).toLocaleDateString("ru-RU")} · {sale.quantity}</p>) ?? "—"}</TableCell>
          {canBuy && <TableCell className="text-right font-mono tabular-nums">{price(row.purchase)}</TableCell>}
          <TableCell className="text-right font-mono tabular-nums">{price(row.price)}</TableCell>
          {canWrite && <TableCell className="text-right"><Button variant="outline" type="button" size="sm"
            disabled={busy || !ready || selected || !available || (!materialMode && !row.price) || row.fitment.status === "excluded" || (!row.itemId && !has("catalog:item:create"))}
            onClick={() => add(row)}>{selected ? "В корзине" : <><Plus data-icon="inline-start" />В корзину</>}</Button></TableCell>}
        </TableRow>
      })}</TableBody>
    </Table>}
    {!!cart.length && <section aria-label="Корзина" className="flex flex-col gap-3 border-t pt-3">
      <div className="flex items-center justify-between"><h2 className="font-semibold">Корзина · {cart.length}</h2>
        <Button type="button" variant="ghost" size="sm" disabled={busy} onClick={clear}>Очистить корзину</Button></div>
      {cart.map(({ row, quantity, checked }, i) => <div key={keyFor(row)} className="flex flex-wrap items-center gap-3">
        <div className="min-w-40 flex-1 text-sm"><strong>{row.brand} {row.article}</strong> · {row.supplier || "Со склада"}
          <p className="text-xs text-muted-foreground">{row.itemId ? row.name : "Карточка будет создана при переносе"}{row.multiple > 1 && " · кратность " + row.multiple}</p></div>
        {row.fitment.status === "check" && <label className="flex items-center gap-2 text-sm"><Checkbox checked={checked} disabled={busy}
          onCheckedChange={v => edit(i, { checked: v === true })} />Применяемость проверена</label>}
        <span className="font-mono text-sm tabular-nums">{price(row.price)} ×</span>
        <Input className="w-24 text-right tabular-nums" aria-label={"Количество " + row.article} inputMode="decimal" value={quantity}
          disabled={busy} onChange={e => edit(i, { quantity: e.target.value })} />
        <Button type="button" variant="ghost" size="icon" aria-label={"Убрать " + row.article} disabled={busy} onClick={() => edit(i)}><Trash2 /></Button>
      </div>)}
      <div className="flex flex-wrap items-center justify-end gap-3">
        {!writable && <span className="text-sm text-muted-foreground">Проверьте реквизиты, работу, количество и применяемость.</span>}
        <Button type="button" disabled={busy || !writable} onClick={() => void transfer()}>
          {isWorkOrder ? "Добавить в заказ-наряд" : props.order ? "Добавить в заказ" : "Создать заказ"}
        </Button>
      </div>
    </section>}
  </div>
}

export function PartPick() {
  const router = useRouter()
  return <PartDesk onDone={id => {
    invalidateListPage("/documents/customer-orders")
    router.push("/documents/customer-orders/" + id)
  }} />
}
