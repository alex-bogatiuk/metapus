"use client"

import { Suspense } from "react"
import { redirect, useParams, usePathname, useRouter, useSearchParams } from "next/navigation"
import Link from "next/link"
import useSWR from "swr"
import { Button } from "@/components/ui/button"
import { fieldToInput } from "@/components/shared/auto-form"
import { FileInput } from "@/components/shared/file-input"
import { MassEditForm } from "@/components/shared/mass-edit-form"
import { RegisterLoadForm } from "@/components/shared/register-load-form"
import { TablePartEditor } from "@/components/shared/table-part-editor"
import { useTabState } from "@/hooks/useTabState"
import { useTabTitle } from "@/hooks/useTabTitle"
import { processingsApi, type ProcessingMetadata } from "@/lib/api/processings"
import { processingForm, processingValuesKey, type ProcessingFormProps } from "@/lib/processing-forms"
import { MASS_EDIT_KEY } from "@/lib/mass-edit"
import { REGISTER_LOAD_KEY } from "@/lib/register-load"
import { withFieldDefaults } from "@/lib/field-defaults"
import type { JsonObject, JsonValue } from "@/lib/json-value"
import type { ProcessingResultResponse } from "@/types/generated/http-contracts"
import { isBackground, jobUrl } from "@/lib/processing-jobs"
import { createTabStateKey, useTabStateStore } from "@/stores/useTabStateStore"
import { useTabsStore } from "@/stores/useTabsStore"
import { JobList } from "./job-list"
import { JobPanel } from "./job-panel"
import { ResultPage } from "./result-page"

/** The platform's own processings with a form of their own. */
const platformForms = new Map([[MASS_EDIT_KEY, MassEditForm], [REGISTER_LOAD_KEY, RegisterLoadForm]])

type Outcome = { error: string } | { preview: boolean; result: ProcessingResultResponse }

const outcomeKey = createTabStateKey<Outcome | null>("processing.outcome")
/** Identifies the request in progress: a tab closed meanwhile takes no answer. */
const requestKey = createTabStateKey<symbol | null>("processing.request")

const hidden = new Set<string>()
const cancellation: Record<string, string> = {
    atomic: "До фиксации результата задание можно отменить без сохранения изменений.",
    batched: "При отмене уже применённые изменения сохранятся.",
    external: "Отмена остановит дальнейшую работу. Уже отправленные внешние запросы могут выполниться.",
}

function rows(value: JsonValue | undefined): JsonObject[] {
    return Array.isArray(value) ? value.filter((row): row is JsonObject =>
        !!row && typeof row === "object" && !Array.isArray(row)) : []
}

// The table editor keeps local row keys and reference captions alongside values.
// Only send the declared columns to the strict parameter decoder.
function parameters(meta: ProcessingMetadata, values: JsonObject) {
    const body = { ...values }
    for (const part of meta.tableParts) {
        const names = new Set(part.columns.map(col => col.name))
        body[part.name] = rows(values[part.name]).map(row =>
            Object.fromEntries(Object.entries(row).filter(([name]) => names.has(name))))
    }
    return body
}

function StandardForm({ meta, values, onChange, disabled, execute }: ProcessingFormProps) {
    const change = (key: string, value: JsonValue) => onChange({ ...values, [key]: value })
    return (
        <div className="space-y-5">
            <div className="grid gap-4 sm:grid-cols-2">
                {meta.fields.map(field => (
                    <div className="space-y-1.5" key={field.name}>
                        <label htmlFor={field.name} className="text-sm font-medium">
                            {field.label || field.name}{field.required && <span className="text-destructive"> *</span>}
                        </label>
                        {field.type === "file"
                            ? <FileInput id={field.name} label={field.label || field.name} value={String(values[field.name] ?? "")} disabled={disabled}
                                target={processingsApi.fileTarget(meta.key)} onChange={id => change(field.name, id)} />
                            : fieldToInput(field, values[field.name], change, disabled, false, false, false, null)}
                    </div>
                ))}
            </div>
            {meta.tableParts.map(part => (
                <TablePartEditor key={part.name} part={part} rows={rows(values[part.name])}
                    writable={part.columns.map(col => col.name)} readOnly={false} disabled={disabled}
                    hiddenColumns={hidden} onChange={next => change(part.name, next)}
                    renderInput={(col, value, set) => fieldToInput(col, value, (_, next) => set(next), disabled, false)}
                    currencyId="" />
            ))}
            <div className="flex flex-wrap gap-3">
                {meta.commands.map(cmd => (
                    <div key={cmd.key} className="max-w-sm space-y-2">
                        <div className="flex items-center gap-2">
                            {cmd.preview && cmd.mode !== "view" && <Button variant="outline" disabled={disabled}
                                aria-label={`Предпросмотр — ${cmd.label}`} onClick={() => execute(cmd.key, true)}>Предпросмотр</Button>}
                            <Button disabled={disabled} onClick={() => execute(cmd.key, cmd.mode === "view")}>{cmd.label}</Button>
                        </div>
                        {cancellation[cmd.mode] && <p className="text-xs text-muted-foreground">{cancellation[cmd.mode]}</p>}
                    </div>
                ))}
            </div>
        </div>
    )
}

function Workspace({ meta }: { meta: ProcessingMetadata }) {
    const router = useRouter()
    const search = useSearchParams()
    const job = search.get("job")
    const command = meta.commands.find(c => c.key === search.get("command") && isBackground(c))
    const tabId = usePathname()
    const [values, setValues] = useTabState(processingValuesKey, withFieldDefaults({}, meta.fields))
    const [outcome, setOutcome] = useTabState(outcomeKey, null)
    const [request, setRequest] = useTabState(requestKey, null)
    const pending = request !== null
    const output = outcome && "result" in outcome ? outcome : undefined
    const Form = processingForm(meta.key) ?? platformForms.get(meta.key) ?? StandardForm
    const execute = async (name: string, preview = false, input = values) => {
        if (pending || !meta.commands.some(c => c.key === name && (!preview || c.preview))) return
        const own = Symbol(name)
        const current = () => useTabStateStore.getState().get(tabId, requestKey) === own
        setRequest(own)
        setOutcome(null)
        try {
            const params = parameters(meta, input)
            if (preview) {
                const result = await processingsApi.preview(meta.key, name, params)
                if (current()) setOutcome({ preview, result })
            } else {
                const { result, jobId } = await processingsApi.run(meta.key, name, params)
                if (!current()) return
                if (jobId) {
                    const url = jobUrl(meta.url, name, jobId)
                    // The user may be in another tab by now: do not take them away from it.
                    if (window.location.pathname === tabId) router.replace(url)
                    else useTabsStore.getState().updateTabUrl(tabId, url)
                } else if (result) setOutcome({ preview, result })
            }
        } catch (e) {
            if (current()) setOutcome({ error: e instanceof Error ? e.message : "Не удалось выполнить команду" })
        } finally {
            if (current()) setRequest(null)
        }
    }

    const notice = <>
        {pending && <p role="status">Выполнение…</p>}
        {outcome && "error" in outcome && <p role="alert" className="text-destructive">{outcome.error}</p>}
    </>

    return (
        <main className="mx-auto w-full max-w-5xl space-y-5 p-6">
            <Link href="/processings" className="text-sm text-muted-foreground hover:underline">Все обработки</Link>
            <header className="space-y-1">
                <h1 className="text-xl font-semibold">{meta.label}</h1>
                {meta.description && <p className="text-sm text-muted-foreground">{meta.description}</p>}
            </header>
            {job ? command
                ? <>
                    <JobPanel key={job} meta={meta} command={command} id={job} disabled={pending}
                        execute={async (name, params) => {
                            setValues(params)
                            await execute(name, false, params)
                        }} />
                    {notice}
                </>
                : <p role="alert">Команда недоступна.</p>
                : <>
                    <Form meta={meta} values={values} disabled={pending} execute={execute} result={output?.result}
                        onChange={next => { setValues(next); setOutcome(null) }} />
                    {notice}
                    {output && <section role="status" className="space-y-2 rounded-lg border p-4">
                        <h2 className="font-medium">{output.preview ? "Предпросмотр" : "Результат"}</h2>
                        <p>{output.result.message}</p>
                        {output.result.page && <ResultPage html={output.result.page} />}
                        {Form === StandardForm && output.result.data !== undefined &&
                            <pre className="overflow-auto text-xs">{JSON.stringify(output.result.data, null, 2)}</pre>}
                    </section>}
                    {meta.commands.some(isBackground) && <JobList meta={meta} />}
                </>}
        </main>
    )
}

export default function ProcessingPage() {
    const { key } = useParams<{ key: string }>()
    const { data, error } = useSWR(["processing", key], () => processingsApi.metadata(key))
    useTabTitle(data?.label, "Обработка")
    if (error) return <p role="alert" className="p-6">Не удалось открыть обработку.</p>
    if (!data) return <p role="status" className="p-6">Загрузка…</p>
    if (data.url !== `/processings/${key}`) redirect(data.url)
    return <Suspense fallback={<p>Загрузка…</p>}><Workspace key={key} meta={data} /></Suspense>
}
