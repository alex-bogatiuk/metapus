"use client"

import { useState } from "react"
import Link from "next/link"
import useSWR from "swr"
import { Button } from "@/components/ui/button"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { fieldToInput } from "@/components/shared/auto-form"
import { PriceListBrands } from "@/configuration/automotive/components/price-list-brands"
import {
  brandDecisions, decided, priceChange, priceListReport, type BrandDecision, type PriceListReport,
} from "@/configuration/automotive/lib/price-list"
import { processingsApi } from "@/lib/api/processings"
import { buildEntityUrlByRoute } from "@/lib/entity-url"
import { jsonObjectSchema, type JsonObject } from "@/lib/json-value"
import { formatRawMinor } from "@/lib/money"
import type { ProcessingOutcomeProps } from "@/lib/processing-forms"

function Counters({ report, loaded }: { report: PriceListReport; loaded: boolean }) {
  const counters = [
    { label: "Новые", value: report.added },
    { label: "Изменённые", value: report.changed },
    { label: "Без изменений", value: report.same },
    { label: loaded ? "Удалено" : "Будет удалено", value: report.removed },
    { label: "Оставлены прежними", value: report.held },
    { label: "Пропущено строк", value: report.skipped + report.unbranded },
  ]
  return (
    <dl className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6">
      {counters.map((counter) => (
        <div key={counter.label} className="rounded-md border p-2">
          <dt className="text-xs text-muted-foreground">{counter.label}</dt>
          <dd className="text-lg font-medium tabular-nums">{counter.value.toLocaleString("ru-RU")}</dd>
        </div>
      ))}
    </dl>
  )
}

function Deviations({ report }: { report: PriceListReport }) {
  const price = (value: string) => formatRawMinor(value, report.decimalPlaces)
  return (
    <div className="max-h-[50vh] overflow-auto rounded-lg border" tabIndex={0} role="region" aria-label="Отклонения цен">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className="text-right">Строка</TableHead>
            <TableHead>Артикул</TableHead>
            <TableHead>Бренд</TableHead>
            <TableHead>Наименование</TableHead>
            <TableHead className="text-right">Было, {report.currency}</TableHead>
            <TableHead className="text-right">Стало, {report.currency}</TableHead>
            <TableHead className="text-right">Изменение</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {report.deviations.map((row) => (
            <TableRow key={row.line}>
              <TableCell className="text-right tabular-nums">{row.line}</TableCell>
              <TableCell>{row.article}</TableCell>
              <TableCell>{row.brand}</TableCell>
              <TableCell className="max-w-64 truncate" title={row.name}>{row.name}</TableCell>
              <TableCell className="text-right tabular-nums">{price(row.oldPrice)}</TableCell>
              <TableCell className="text-right tabular-nums">{price(row.newPrice)}</TableCell>
              <TableCell className="text-right tabular-nums">{priceChange(row.oldPrice, row.newPrice)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  )
}

/** The decisions a check asks for, and the load they allow. */
function Decisions({ meta, report, params, disabled, execute }: Pick<ProcessingOutcomeProps, "meta" | "disabled" | "execute"> & { report: PriceListReport; params: JsonObject }) {
  const checked = brandDecisions(params.brands)
  const [edited, setEdited] = useState<{ brands?: BrandDecision[]; changes?: string }>({})
  const decisions = edited.brands ?? checked
  const changesField = meta.fields.find((field) => field.name === "changes")
  const changes = edited.changes ?? String(params.changes ?? "")
  const dirty = JSON.stringify(decisions) !== JSON.stringify(checked) || changes !== String(params.changes ?? "")
  const incomplete = decisions.some((decision) => !decided(decision))
  const known = new Set(decisions.map((decision) => decision.name))
  const open = report.brands.filter((brand) => !known.has(brand.name))
  const nothing = report.added + report.changed + report.same + report.held === 0
  const next: JsonObject = { ...params, brands: decisions, changes }
  return (
    <>
      {report.brandCount > 0 && (
        <section className="space-y-2" aria-labelledby="price-list-brands">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 id="price-list-brands" className="font-medium">Неизвестные бренды: {report.brandCount}</h3>
            {open.length > 0 && <Button variant="outline" size="sm" disabled={disabled} onClick={() => setEdited({
              ...edited, brands: [...decisions, ...open.map((brand) => ({ name: brand.name, brandId: null, create: true }))],
            })}>Создать все нерешённые ({open.length})</Button>}
          </div>
          <p className="text-sm text-muted-foreground">
            Строки без решения не загрузятся. Если это другой бренд, написание сохранится как его синоним.
            {report.brandCount > report.brands.length && ` Показаны ${report.brands.length} самых частых.`}
          </p>
          <PriceListBrands meta={meta} unknown={report.brands} decisions={decisions} disabled={disabled} onChange={(brands) => setEdited({ ...edited, brands })} />
        </section>
      )}
      {report.deviationCount > 0 && (
        <section className="space-y-2" aria-labelledby="price-list-deviations">
          <h3 id="price-list-deviations" className="font-medium">Цены изменились больше чем на {String(params.maxChange)} %: {report.deviationCount}</h3>
          {changesField && (
            <div className="max-w-sm space-y-1.5">
              <label htmlFor="changes" className="text-sm">Что сделать с этими ценами</label>
              {fieldToInput(changesField, changes, (_, value) => setEdited({ ...edited, changes: String(value ?? "") }), disabled, false)}
            </div>
          )}
          {report.deviationCount > report.deviations.length && <p className="text-sm text-muted-foreground">Показаны {report.deviations.length} самых больших отклонений.</p>}
          <Deviations report={report} />
        </section>
      )}
      <div className="space-y-2">
        <div className="flex flex-wrap gap-2">
          {dirty && <Button disabled={disabled || incomplete} onClick={() => execute("check", next)}>Проверить с решениями</Button>}
          <Button variant={dirty ? "outline" : "default"} disabled={disabled || dirty || nothing} onClick={() => execute("load", params)}>Загрузить прайс</Button>
        </div>
        <p className="text-xs text-muted-foreground">
          {incomplete ? "Выберите бренд для каждого решения «Это другой бренд»."
            : dirty ? "Решения изменились. Проверьте прайс ещё раз, чтобы увидеть итог до загрузки."
              : nothing ? "Загружать нечего: ни одна строка не стала предложением."
                : "Загрузка ещё раз сравнит цены с действующими предложениями и запишет всё сразу или ничего."}
        </p>
      </div>
    </>
  )
}

/** The result of a check, with the decisions it needs, or of a load, with its document. */
export function PriceListOutcome({ meta, command, job, disabled, execute }: ProcessingOutcomeProps) {
  const report = priceListReport(job.result.data)
  const check = command.key === "check"
  const { data: params, error } = useSWR(report && check ? ["processing-parameters", meta.key, command.key, job.id] : null,
    async () => jsonObjectSchema.parse(await processingsApi.parameters(meta.key, command.key, job.id)), { revalidateOnFocus: false })
  if (!report) return null
  return (
    <div className="space-y-5">
      <Counters report={report} loaded={!check} />
      {report.recurrency > 0 && <p className="text-sm">Валюта изменилась у {report.recurrency} предложений. Их цены не сравнивались.</p>}
      {report.documentId && (
        <p className="text-sm">
          Документ: <Link className="underline" href={buildEntityUrlByRoute("price-list-loads", "document", report.documentId)}>Загрузка прайс-листа {report.documentNumber}</Link>
          {report.rate && `, курс ${report.rate}`}
        </p>
      )}
      {!check && report.deviationCount > 0 && <Deviations report={report} />}
      {error && <p role="alert">Не удалось прочитать параметры проверки. Вернитесь к параметрам и проверьте прайс снова.</p>}
      {params && <Decisions key={job.id} meta={meta} report={report} params={params} disabled={disabled} execute={execute} />}
    </div>
  )
}
