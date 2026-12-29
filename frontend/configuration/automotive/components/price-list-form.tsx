"use client"

import { useState } from "react"
import useSWR from "swr"
import { Button } from "@/components/ui/button"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { fieldToInput } from "@/components/shared/auto-form"
import { FileInput } from "@/components/shared/file-input"
import { PROCESSING_FIELDS, ProcessingToolbar } from "@/components/shared/processing-toolbar"
import { PriceListBrands } from "@/configuration/automotive/components/price-list-brands"
import {
  brandDecisions, COLUMNS, decided, mapColumns, missingParameters, priceListParams, priceListSample, type PriceListSample,
} from "@/configuration/automotive/lib/price-list"
import { processingsApi } from "@/lib/api/processings"
import { uploadErrorMessage } from "@/lib/file-upload"
import type { JsonValue } from "@/lib/json-value"
import type { ProcessingFormProps } from "@/lib/processing-forms"

const NO_COLUMN = "__none"

async function readColumns(key: string, file: string): Promise<PriceListSample> {
  const { data } = await processingsApi.preview(key, "columns", { file })
  const sample = priceListSample(data)
  if (!sample) throw new Error("Не удалось прочитать заголовки файла")
  return sample
}

/** The form of the loading of price lists: the file, its columns and the terms of the check. */
export function PriceListForm({ meta, values, onChange, disabled, execute }: ProcessingFormProps) {
  const [sending, setSending] = useState(false)
  const file = typeof values.file === "string" ? values.file : ""
  const { data: sample, error, isLoading } = useSWR(file ? ["price-list-columns", meta.key, file] : null, () => readColumns(meta.key, file), {
    // The file does not change; its headers suggest the columns once it is read.
    revalidateOnFocus: false, revalidateIfStale: false, shouldRetryOnError: false,
    onSuccess: (answer) => onChange({ ...values, ...mapColumns(values, answer.headers) }),
  })
  const busy = disabled || sending
  const change = (name: string, value: JsonValue) => onChange({ ...values, [name]: value })
  const input = (name: string, hint?: string) => {
    const field = meta.fields.find((item) => item.name === name)
    if (!field) return null
    return (
      <div className="space-y-1.5">
        <label htmlFor={field.name} className="text-sm font-medium">{field.label || field.name}</label>
        {fieldToInput(field, values[name], change, busy, false)}
        {hint && <p className="text-xs text-muted-foreground">{hint}</p>}
      </div>
    )
  }
  const missing = missingParameters(values)
  const decisions = brandDecisions(values.brands)
  const incomplete = decisions.some((decision) => !decided(decision))

  return (
    <div className="space-y-6">
      <ProcessingToolbar>
        <Button size="sm" disabled={!sample || busy || missing.length > 0 || incomplete} onClick={() => execute("check", false, priceListParams(values))}>Проверить прайс</Button>
        {sample && <p className="self-center text-sm text-muted-foreground">
          {missing.length > 0 ? `Укажите: ${missing.join(", ")}.`
            : incomplete ? "Выберите бренд для каждого решения «Это другой бренд»."
              : "Проверка ничего не записывает. Загрузить прайс можно после неё."}
        </p>}
      </ProcessingToolbar>
      <section className="max-w-3xl space-y-2" aria-labelledby="price-list-file">
        <h2 id="price-list-file" className="font-medium">Файл поставщика</h2>
        <FileInput id="file" label="Файл прайса" value={file} fileName={sample?.fileName} disabled={disabled}
          target={processingsApi.fileTarget(meta.key)} onChange={(id) => change("file", id)} onBusy={setSending} />
        <p className="text-xs text-muted-foreground">XLSX до 100 МБ, CSV или TXT до 1 ГБ. Первая строка — заголовки колонок.</p>
        {isLoading && <p role="status" className="text-sm">Чтение заголовков…</p>}
        {error && <p role="alert" className="text-sm text-destructive">{uploadErrorMessage(error instanceof Error ? error : undefined)}</p>}
      </section>

      {sample && <>
        <section className="space-y-3" aria-labelledby="price-list-columns">
          <h2 id="price-list-columns" className="font-medium">Колонки</h2>
          <div className="space-y-2">
            {COLUMNS.map(({ name, required }) => {
              const label = meta.fields.find((field) => field.name === name)?.label ?? name
              const chosen = typeof values[name] === "string" ? values[name] : ""
              const index = sample.headers.indexOf(chosen)
              const examples = index < 0 ? "" : (sample.rows ?? []).map((row) => row[index]).filter(Boolean).slice(0, 3).join(" · ")
              const taken = new Set(COLUMNS.filter((column) => column.name !== name).map((column) => values[column.name]))
              return (
                <div key={name} className="grid items-center gap-x-3 gap-y-1 sm:grid-cols-[14rem_16rem_minmax(0,1fr)]">
                  <span className="text-sm">{label}{required && <span className="text-destructive"> *</span>}</span>
                  <Select disabled={busy} value={chosen || NO_COLUMN} onValueChange={(value) => change(name, value === NO_COLUMN ? "" : value)}>
                    <SelectTrigger className="h-8 w-full" aria-label={label}><SelectValue /></SelectTrigger>
                    <SelectContent>
                      <SelectItem value={NO_COLUMN}>Нет в файле</SelectItem>
                      {[...new Set(sample.headers)].filter(Boolean).map((header) => (
                        <SelectItem key={header} value={header} disabled={taken.has(header)}>{header}</SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <span className="truncate text-sm text-muted-foreground" title={examples}>{examples}</span>
                </div>
              )
            })}
          </div>
        </section>

        <section className="space-y-3" aria-labelledby="price-list-terms">
          <h2 id="price-list-terms" className="font-medium">Условия загрузки</h2>
          <div className={PROCESSING_FIELDS}>
            {input("supplierId")}
            {input("currencyId")}
            {!values.brandColumn && input("brandId", "Нужен, когда в файле нет колонки бренда")}
            {!values.deliveryColumn && input("deliveryDays", "Одинаковый для всех предложений прайса")}
            {input("rate", "Пустое поле — действующий курс на момент загрузки")}
            {input("mode", "При замене предложения, которых нет в файле, удаляются")}
            {input("maxChange", "Цены, которые изменились сильнее, проверка покажет отдельно")}
            {input("changes")}
          </div>
        </section>

        {decisions.length > 0 && (
          <section className="space-y-2" aria-labelledby="price-list-decisions">
            <h2 id="price-list-decisions" className="font-medium">Решения по брендам</h2>
            <PriceListBrands meta={meta} unknown={[]} decisions={decisions} disabled={busy} onChange={(next) => onChange({ ...values, brands: next })} />
          </section>
        )}

      </>}
    </div>
  )
}
