"use client"

import { useState } from "react"
import useSWR from "swr"
import { z } from "zod"
import { FileInput } from "@/components/shared/file-input"
import { ProcessingToolbar, ToolbarField } from "@/components/shared/processing-toolbar"
import { ReferenceField } from "@/components/shared/reference-field"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { usePermissions } from "@/hooks/use-permissions"
import { processingsApi } from "@/lib/api/processings"
import { jsonObjectSchema } from "@/lib/json-value"
import { ownerFilter } from "@/lib/owner-field"
import type { ProcessingFormProps, ProcessingOutcomeProps } from "@/lib/processing-forms"

const rows = z.array(z.object({
  brand: z.string(), article: z.string(), kind: z.string(), source: z.string(), priority: z.number().int(),
  bilateral: z.boolean(), reverse: z.boolean(),
  fitment: z.object({ status: z.enum(["fits", "check", "excluded"]), note: z.string() }),
})).min(1)

const verdict = {
  fits: { variant: "success", text: "Подходит" },
  excluded: { variant: "destructive", text: "Не подходит" },
  check: { variant: "warning", text: "Нужна проверка" },
} as const

function PartResults({ result }: Pick<ProcessingFormProps, "result">) {
  if (!result) return null
  const parsed = rows.safeParse(result.data)
  if (!parsed.success) return <p role="alert">Не удалось прочитать результат проверки.</p>
  return (
    <section className="flex flex-col gap-2" aria-label="Результаты проверки">
      <Table>
        <TableHeader><TableRow>
          <TableHead>Бренд и артикул</TableHead>
          <TableHead>Применяемость</TableHead>
          <TableHead>Тип аналога</TableHead>
          <TableHead>Источник</TableHead>
          <TableHead className="text-right">Приоритет</TableHead>
        </TableRow></TableHeader>
        <TableBody>
          {parsed.data.map((row, i) => {
            const status = verdict[row.fitment.status]
            return (
              <TableRow key={i}>
                <TableCell className="max-w-56 whitespace-normal break-words">{row.brand} <strong>{row.article}</strong></TableCell>
                <TableCell className="max-w-60 whitespace-normal break-words">
                  <Badge variant={status.variant}>{status.text}</Badge>
                  {row.fitment.note && <p className="text-xs">{row.fitment.note}</p>}
                </TableCell>
                <TableCell>{i === 0 ? "Исходная деталь" : row.kind}
                  {row.bilateral && <p className="text-xs text-muted-foreground">{row.reverse ? "Обратное направление" : "В обе стороны"}</p>}
                </TableCell>
                <TableCell className="max-w-44 whitespace-normal break-words">{row.source}</TableCell>
                <TableCell className="text-right tabular-nums">{row.priority || ""}</TableCell>
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
      {parsed.data.length === 1 && <p>Для этого артикула нет направленных замен.</p>}
      {parsed.data.some(row => row.fitment.status === "check") &&
        <p className="text-sm">Для деталей с отметкой «Нужна проверка» сверьте применяемость по каталогу производителя до продажи.</p>}
    </section>
  )
}

export function PartLookup({ values, onChange, disabled, execute, result }: ProcessingFormProps) {
  const { has, loading } = usePermissions()
  const brand = String(values.brand ?? "")
  const article = String(values.article ?? "")
  const modelId = String(values.modelId ?? "")
  const trimId = String(values.trimId ?? "")
  if (loading) return <p role="status" className="pt-4">Проверка доступа…</p>
  if (!["register:part_crosses:read", "register:part_fitments:read", "catalog:part_brand:read", "catalog:part_brand_synonym:read"].every(has)) {
    return <p role="alert" className="pt-4">Для проверки нужны права чтения брендов, синонимов, кроссов и применяемости.</p>
  }
  return (
    <form className="flex flex-col gap-4" onSubmit={event => {
      event.preventDefault()
      if (!disabled) void execute("find", true, { brand, article, ...(modelId && { modelId }), ...(trimId && { trimId }) })
    }}>
      <ProcessingToolbar>
        <ToolbarField label="Бренд" htmlFor="brand">
          <Input id="brand" required disabled={disabled} value={brand} onChange={event => onChange({ ...values, brand: event.target.value })} />
        </ToolbarField>
        <ToolbarField label="Артикул" htmlFor="article">
          <Input id="article" required disabled={disabled} value={article} onChange={event => onChange({ ...values, article: event.target.value })} />
        </ToolbarField>
        <ToolbarField label="Модель" htmlFor="modelId">
          <ReferenceField id="modelId" value={modelId} apiEndpoint="/catalog/vehicle-models" disabled={disabled || !has("catalog:vehicle_model:read")}
            onChange={modelId => onChange({ ...values, modelId, trimId: "" })} />
        </ToolbarField>
        <ToolbarField label="Комплектация" htmlFor="trimId">
          <ReferenceField id="trimId" value={trimId} apiEndpoint="/catalog/vehicle-trims" disabled={disabled || !modelId || !has("catalog:vehicle_trim:read")}
            filter={ownerFilter({ id: modelId, label: "Модель" })} onChange={trimId => onChange({ ...values, trimId })} />
        </ToolbarField>
        <Button type="submit" disabled={disabled || !brand.trim() || !article.trim()}>Проверить замены</Button>
      </ProcessingToolbar>
      <PartResults result={result} />
    </form>
  )
}

const samples = [
  ["Кроссы", "Бренд;Артикул;Бренд аналога;Артикул аналога;Тип аналога;Двусторонняя замена;Источник;Приоритет"],
  ["Применяемость", "Бренд;Артикул;Модель;Комплектация;Подходит;Примечание"],
]

function useImportAccess() {
  const { has, loading } = usePermissions()
  return { loading, allowed: ["part_crosses", "part_fitments"].every(key => has("register:" + key + ":update") && has("register:" + key + ":read")) }
}

export function PartRuleImport({ meta, values, onChange, disabled, execute }: ProcessingFormProps) {
  const [sending, setSending] = useState(false)
  const { loading, allowed } = useImportAccess()
  if (loading) return <p role="status" className="pt-4">Проверка доступа…</p>
  if (!allowed) return <p role="alert" className="pt-4">Для загрузки нужны права чтения и изменения обоих регистров.</p>
  return (
    <div className="flex flex-col gap-4">
      <ProcessingToolbar>
        <Button size="sm" disabled={disabled || sending || !values.file} onClick={() => execute("check")}>Проверить файл</Button>
        {samples.map(([label, header]) => (
          <Button key={label} asChild variant="outline" size="sm">
            <a download={label + ".csv"} href={"data:text/csv;charset=utf-8," + encodeURIComponent("\uFEFF" + header + "\r\n")}>{label} · шаблон CSV</a>
          </Button>
        ))}
      </ProcessingToolbar>
      <div className="max-w-3xl">
        <FileInput label="Файл правил" value={String(values.file ?? "")} disabled={disabled} target={processingsApi.fileTarget(meta.key)}
          onBusy={setSending} onChange={file => onChange({ file })} />
      </div>
      <p className="max-w-3xl text-sm">До 200 000 строк в CSV, TXT или XLSX. Сохраните заголовки и порядок колонок образца.</p>
      <p className="max-w-3xl text-sm">Тип аналога — «Оригинал», «Прямой дубликат», «Эконом» или «Устаревший». Приоритет от 1 до 9999, сначала 1.
        Для двусторонней замены и признака «Подходит» укажите «Да» или «Нет». Пустая комплектация означает всю модель.</p>
    </div>
  )
}

export function PartRuleOutcome({ meta, command, job, disabled, execute }: ProcessingOutcomeProps) {
  const { allowed } = useImportAccess()
  const canLoad = allowed && command.key === "check" && job.status === "completed" && !job.progress.errorCount && meta.commands.some(c => c.key === "load")
  const { data: params, error } = useSWR(canLoad ? ["processing-parameters", meta.key, command.key, job.id] : null,
    async () => jsonObjectSchema.parse(await processingsApi.parameters(meta.key, command.key, job.id)), { revalidateOnFocus: false })
  if (!canLoad) return null
  if (error) return <p role="alert">Не удалось открыть проверенный файл. Повторите проверку.</p>
  return <Button disabled={disabled || !params} onClick={() => params && execute("load", params)}>Загрузить проверенный файл</Button>
}
