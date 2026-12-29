"use client"

import { useMemo } from "react"
import Link from "next/link"
import useSWR from "swr"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { fieldToInput } from "@/components/shared/auto-form"
import { ProcessingToolbar } from "@/components/shared/processing-toolbar"
import { api } from "@/lib/api"
import { processingsApi } from "@/lib/api/processings"
import { buildEntityUrlByRoute } from "@/lib/entity-url"
import { FOLDERS_ONLY } from "@/lib/group-tree"
import type { JsonObject, JsonValue } from "@/lib/json-value"
import {
    initialMassEditValue, massEditCellText, massEditOutcomes, massEditParams, massEditPreview, previewedItems,
    type MassEditItem, type MassEditOutcome, type MassEditPreview,
} from "@/lib/mass-edit"
import type { ProcessingFormProps } from "@/lib/processing-forms"
import type { MetadataField } from "@/lib/schemas/metadata"
import { useMetadataStore } from "@/stores/useMetadataStore"
import type { ProcessingJobResponse } from "@/types/generated/http-contracts"
import { isActiveJob } from "@/lib/processing-jobs"

const states = {
    change: { label: "Изменится", tone: "default" },
    unchanged: { label: "Уже такое", tone: "secondary" },
    problem: { label: "Нельзя изменить", tone: "destructive" },
} as const

const outcomeTones: Record<MassEditOutcome["state"], string> = {
    changed: "", skipped: "text-destructive", waiting: "text-muted-foreground", untouched: "text-muted-foreground",
}

function ItemLink({ item, routePrefix }: { item: Pick<MassEditItem, "id" | "name">; routePrefix?: string }) {
    const text = item.name || "Без наименования"
    return routePrefix
        ? <Link className="hover:underline" href={buildEntityUrlByRoute(routePrefix, "catalog", item.id)}>{text}</Link>
        : <>{text}</>
}

function PreviewTable({ preview, fields, routePrefix }: { preview: MassEditPreview; fields: MetadataField[]; routePrefix?: string }) {
    const byName = new Map(fields.map(field => [field.name, field]))
    return (
        <div className="max-h-[60vh] overflow-auto rounded-lg border" tabIndex={0} role="region" aria-label="Предпросмотр изменений">
            <Table>
                <TableHeader>
                    <TableRow>
                        <TableHead>Наименование</TableHead>
                        {preview.fields.map(field => <TableHead key={field.field}>{field.label}</TableHead>)}
                        <TableHead>Состояние</TableHead>
                    </TableRow>
                </TableHeader>
                <TableBody>
                    {preview.rows.map(row => (
                        <TableRow key={row.id}>
                            <TableCell><ItemLink item={row} routePrefix={row.version > 0 ? routePrefix : undefined} /></TableCell>
                            {preview.fields.map((field, index) => (
                                <TableCell key={field.field}>
                                    {row.old[index] && <>
                                        <span className="text-muted-foreground">{massEditCellText(row.old[index], byName.get(field.field))}</span>
                                        {" → "}
                                        <span className="font-medium">{massEditCellText(field, byName.get(field.field))}</span>
                                    </>}
                                </TableCell>
                            ))}
                            <TableCell className="whitespace-normal">
                                <Badge variant={states[row.state].tone}>{states[row.state].label}</Badge>
                                {row.problem && <p className="mt-1 text-xs text-muted-foreground">{row.problem}</p>}
                            </TableCell>
                        </TableRow>
                    ))}
                </TableBody>
            </Table>
        </div>
    )
}

/** The form of the bulk change: the selection of a list, new values, and the preview that has to precede the run. */
export function MassEditForm({ values, onChange, disabled, execute, result }: ProcessingFormProps) {
    const params = massEditParams(values)
    const catalog = useMetadataStore(state => state.byKey[params.catalog])
    const { data: meta, error } = useSWR(catalog ? ["mass-edit-fields", catalog.name] : null, () => api.meta.getEntity(catalog!.name))
    const fields = useMemo(() => {
        const off = new Set(meta?.disabledFields)
        return (meta?.fields ?? []).filter(field => field.massEdit && !off.has(field.name))
    }, [meta])
    const preview = massEditPreview(result?.data)
    const items = preview ? previewedItems(preview) : []

    if (!params.items.length) return (
        <p className="pt-4 text-sm">Объекты не выбраны. Откройте список справочника, отметьте нужные строки и выберите в меню списка «Изменить реквизиты…».</p>
    )
    if (error) return <p role="alert" className="pt-4">Не удалось загрузить реквизиты справочника.</p>
    if (!catalog || !meta) return <p role="status" className="pt-4">Загрузка реквизитов…</p>

    const parent = catalog.hierarchy && catalog.routePrefix
        ? { endpoint: `/catalog/${catalog.routePrefix}`, filter: catalog.hierarchy.folderParentOnly ? FOLDERS_ONLY : undefined }
        : undefined
    const setFields = (next: JsonObject[]) => onChange({ ...values, fields: next })
    const chosen = params.fields.map((field): JsonObject =>
        field.value === undefined ? { field: field.field } : { field: field.field, value: field.value })
    const toggle = (field: MetadataField, on: boolean) => setFields(on
        ? [...chosen, initialMassEditValue(field)]
        : chosen.filter(item => item.field !== field.name))
    const setValue = (name: string, value: JsonValue) => setFields(chosen.map(item => item.field === name ? { field: name, value } : item))

    return (
        <div className="space-y-4">
            <ProcessingToolbar>
                <Button size="sm" variant="outline" disabled={disabled || !chosen.length} onClick={() => execute("run", true)}>Проверить изменения</Button>
                <Button size="sm" disabled={disabled || !items.length} onClick={() => execute("run", false, { ...values, items })}>
                    {items.length ? `Изменить (${items.length})` : "Изменить"}
                </Button>
            </ProcessingToolbar>
            <p className="text-sm">
                {catalog.presentation?.plural ?? catalog.name}: выбрано объектов {params.items.length}.{" "}
                {catalog.routePrefix && <Link className="underline" href={buildEntityUrlByRoute(catalog.routePrefix, "catalog")}>Изменить выбор</Link>}
            </p>
            <fieldset className="space-y-3">
                <legend className="mb-2 text-sm font-medium">Отметьте реквизиты и укажите новые значения</legend>
                {fields.map(field => {
                    const value = chosen.find(item => item.field === field.name)
                    const label = field.label || field.name
                    return (
                        <div key={field.name} className="grid items-center gap-2 sm:grid-cols-[14rem_minmax(0,24rem)]">
                            <label className="flex items-center gap-2 text-sm">
                                <Checkbox checked={!!value} disabled={disabled} onCheckedChange={on => toggle(field, on === true)} aria-label={`Изменить «${label}»`} />
                                {label}
                            </label>
                            {value && <div role="group" aria-label={`Новое значение «${label}»`}>
                                {fieldToInput(field, value.value, setValue, disabled, false, false, false, null, undefined, parent)}
                            </div>}
                        </div>
                    )
                })}
            </fieldset>
            <p className="max-w-3xl text-xs text-muted-foreground">
                Изменить можно после проверки. Объекты, которые к этому времени изменит кто-то другой, будут пропущены. При отмене уже записанные изменения сохранятся.
            </p>
            {preview && <PreviewTable preview={preview} fields={fields} routePrefix={catalog.routePrefix} />}
        </div>
    )
}

async function allErrors(key: string, command: string, id: string) {
    const rows = await processingsApi.errors(key, command, id, 0)
    for (let page = rows; page.length === 100;) {
        page = await processingsApi.errors(key, command, id, page[page.length - 1].seq)
        rows.push(...page)
    }
    return rows
}

/** What has become of every item of a run. */
export function MassEditOutcomes({ meta, command, job }: { meta: { key: string }; command: { key: string }; job: ProcessingJobResponse }) {
    const { data: stored, error } = useSWR(["mass-edit-items", job.id], () => processingsApi.parameters(meta.key, command.key, job.id))
    const { data: errors, error: failed } = useSWR(["mass-edit-errors", job.id, job.checkpoint, job.progress.errorCount],
        () => job.progress.errorCount ? allErrors(meta.key, command.key, job.id) : [], { keepPreviousData: true })
    const params = massEditParams(stored)
    const catalog = useMetadataStore(state => state.byKey[params.catalog])
    if (error || failed) return <p role="alert">Не удалось загрузить итог по объектам.</p>
    if (!stored || !errors) return <p role="status">Загрузка итога…</p>
    return (
        <div className="max-h-[60vh] overflow-auto rounded-lg border" tabIndex={0} role="region" aria-label="Итог по объектам">
            <Table>
                <TableHeader><TableRow><TableHead>Наименование</TableHead><TableHead>Итог</TableHead></TableRow></TableHeader>
                <TableBody>
                    {massEditOutcomes(params.items, job.checkpoint, isActiveJob(job.status), errors).map(({ item, state, message }) => (
                        <TableRow key={item.id}>
                            <TableCell><ItemLink item={item} routePrefix={catalog?.routePrefix} /></TableCell>
                            <TableCell className={`whitespace-normal ${outcomeTones[state]}`}>{state === "skipped" ? `Пропущен: ${message}` : message}</TableCell>
                        </TableRow>
                    ))}
                </TableBody>
            </Table>
        </div>
    )
}
