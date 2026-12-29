"use client"

import { Suspense, useEffect, useMemo, useRef } from "react"
import { redirect, useParams, usePathname, useRouter, useSearchParams } from "next/navigation"
import useSWR from "swr"
import { MassEditForm } from "@/components/shared/mass-edit-form"
import { ProcessingPageContext } from "@/components/shared/processing-toolbar"
import { RegisterLoadForm } from "@/components/shared/register-load-form"
import { StandardProcessingForm, processingParameters } from "@/components/shared/standard-processing-form"
import { ScrollArea } from "@/components/ui/scroll-area"
import { useTabState } from "@/hooks/useTabState"
import { useTabTitle } from "@/hooks/useTabTitle"
import { processingsApi, type ProcessingMetadata } from "@/lib/api/processings"
import { processingForm, processingValuesKey } from "@/lib/processing-forms"
import { MASS_EDIT_KEY } from "@/lib/mass-edit"
import { REGISTER_LOAD_KEY } from "@/lib/register-load"
import { withFieldDefaults } from "@/lib/field-defaults"
import type { JsonObject } from "@/lib/json-value"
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
    const failure = outcome && "error" in outcome ? outcome.error : undefined
    const page = useMemo(() => ({ description: meta.description }), [meta.description])
    const Form = processingForm(meta.key) ?? platformForms.get(meta.key) ?? StandardProcessingForm
    const resultRef = useRef<HTMLElement>(null)
    const arrived = useRef(false)
    // A form with a screen of its own shows what it found itself; anything else appears under the form.
    const shownBelow = !!output && (Form === StandardProcessingForm || !!output.result.page)
    useEffect(() => {
        if (!output || !arrived.current) return
        arrived.current = false
        if (shownBelow) resultRef.current?.scrollIntoView({ block: "nearest" })
    }, [output, shownBelow])
    const execute = async (name: string, preview = false, input = values) => {
        if (pending || !meta.commands.some(c => c.key === name && (!preview || c.preview))) return
        const own = Symbol(name)
        const current = () => useTabStateStore.getState().get(tabId, requestKey) === own
        setRequest(own)
        setOutcome(null)
        try {
            const params = processingParameters(meta, input)
            if (preview) {
                const result = await processingsApi.preview(meta.key, name, params)
                if (current()) {
                    arrived.current = true
                    setOutcome({ preview, result })
                }
            } else {
                const { result, jobId } = await processingsApi.run(meta.key, name, params)
                if (!current()) return
                if (jobId) {
                    const url = jobUrl(meta.url, name, jobId)
                    // The user may be in another tab by now: do not take them away from it.
                    if (window.location.pathname === tabId) router.replace(url)
                    else useTabsStore.getState().updateTabUrl(tabId, url)
                } else if (result) {
                    arrived.current = true
                    setOutcome({ preview, result })
                }
            }
        } catch (e) {
            if (current()) setOutcome({ error: e instanceof Error ? e.message : "Не удалось выполнить команду" })
        } finally {
            if (current()) setRequest(null)
        }
    }

    return (
        <ScrollArea fitWidth className="flex-1">
            <main className="flex w-full flex-col gap-4 px-4 pb-4">
                {/* The tab names the page, as it names a list. On a phone the tabs are out of sight. */}
                <h1 className="-mb-2 pt-2 text-sm font-semibold md:sr-only">{meta.label}</h1>
                <ProcessingPageContext value={page}>
                    {job ? command
                        ? <JobPanel key={job} meta={meta} command={command} id={job} disabled={pending}
                            execute={async (name, params) => {
                                setValues(params)
                                await execute(name, false, params)
                            }} />
                        : <p role="alert" className="pt-4">Команда недоступна.</p>
                        : <Form meta={meta} values={values} disabled={pending} execute={execute} result={output?.result}
                            onChange={next => { setValues(next); setOutcome(null) }} />}
                </ProcessingPageContext>
                {!job && output && <section ref={resultRef} role="status" className="space-y-2 border-t pt-4 lg:scroll-mt-16">
                    <h2 className="font-medium">{output.preview ? "Предпросмотр" : "Результат"}</h2>
                    <p>{output.result.message}</p>
                    {output.result.page && <ResultPage html={output.result.page} />}
                    {Form === StandardProcessingForm && output.result.data !== undefined &&
                        <pre className="overflow-auto text-xs">{JSON.stringify(output.result.data, null, 2)}</pre>}
                </section>}
                {!job && meta.commands.some(isBackground) && <JobList meta={meta} />}
                {/* The command is at the top and the content may be long, so its answer never waits below the fold. */}
                {(pending || failure) && <div className="sticky bottom-0 z-40 -mx-4 -mb-4 border-t bg-background px-4 py-2 text-sm">
                    {pending ? <p role="status">Выполнение…</p> : <p role="alert" className="text-destructive">{failure}</p>}
                </div>}
            </main>
        </ScrollArea>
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
