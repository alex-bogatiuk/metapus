"use client"

import { useState } from "react"
import Link from "next/link"
import useSWR from "swr"
import { ArrowLeft } from "lucide-react"
import { Button } from "@/components/ui/button"
import { ProcessingToolbar } from "@/components/shared/processing-toolbar"
import { MassEditOutcomes } from "@/components/shared/mass-edit-form"
import { RegisterLoadOutcome } from "@/components/shared/register-load-form"
import { formatBytes } from "@/lib/file-upload"
import { MASS_EDIT_KEY } from "@/lib/mass-edit"
import { REGISTER_LOAD_KEY } from "@/lib/register-load"
import { processingsApi, type ProcessingMetadata } from "@/lib/api/processings"
import { processingOutcome, type ProcessingOutcomeProps } from "@/lib/processing-forms"
import { isActiveJob, jobStatusLabel } from "@/lib/processing-jobs"
import type { ProcessingCommandInfo } from "@/types/generated/http-contracts"
import { ResultPage } from "./result-page"

type JobProps = Pick<ProcessingOutcomeProps, "disabled" | "execute"> & { meta: ProcessingMetadata; command: ProcessingCommandInfo; id: string }

function JobErrors({ meta, command, id, count }: Pick<JobProps, "meta" | "command" | "id"> & { count: number }) {
    const [cursors, setCursors] = useState([0])
    const after = cursors.at(-1) ?? 0
    const { data, error } = useSWR(["processing-errors", meta.key, command.key, id, after],
        () => processingsApi.errors(meta.key, command.key, id, after))
    if (error) return <p role="alert">Не удалось загрузить ошибки.</p>
    if (!data) return <p>Загрузка ошибок…</p>
    const last = data.at(-1)
    return (
        <div className="space-y-2">
            {data.map(row => <p key={row.seq}>{[row.line > 0 && `Строка ${row.line}`, row.column].filter(Boolean).join(" ") || `Ошибка ${row.seq}`} — {row.message}</p>)}
            {after > 0 && <Button variant="outline" onClick={() => setCursors(cursors.slice(0, -1))}>Назад</Button>}
            {last && data.length === 100 && last.seq < Math.min(count, 1000) &&
                <Button variant="outline" onClick={() => setCursors([...cursors, last.seq])}>Далее</Button>}
        </div>
    )
}

export function JobPanel(props: JobProps) {
    const { meta, command, id, disabled, execute } = props
    const Outcome = processingOutcome(meta.key) ?? (meta.key === REGISTER_LOAD_KEY ? RegisterLoadOutcome : undefined)
    const [cancelling, setCancelling] = useState(false)
    const [errorText, setErrorText] = useState("")
    const { data, error, mutate } = useSWR(["processing-job", meta.key, command.key, id],
        () => processingsApi.status(meta.key, command.key, id),
        { refreshInterval: state => state && isActiveJob(state.status) ? 1500 : 0 })
    async function cancel() {
        setCancelling(true)
        setErrorText("")
        try {
            await processingsApi.cancel(meta.key, command.key, id)
            await mutate()
        } catch {
            setErrorText("Не удалось подтвердить отмену. Проверьте состояние задания.")
        } finally {
            setCancelling(false)
        }
    }
    if (error) return <p role="alert" className="pt-4">Не удалось получить состояние задания.</p>
    if (!data) return <p role="status" className="pt-4">Загрузка задания…</p>
    const { status, progress, result } = data
    return (
        <section className="space-y-4">
            <ProcessingToolbar>
                {isActiveJob(status)
                    ? <Button size="sm" variant="outline" disabled={cancelling || status === "cancel_requested"} onClick={cancel}>Отменить задание</Button>
                    : <Button asChild size="sm" variant="outline"><Link href={meta.url} replace><ArrowLeft data-icon="inline-start" />Вернуться к параметрам</Link></Button>}
            </ProcessingToolbar>
            {errorText && <p role="alert">{errorText}</p>}
            <h2 className="font-medium" role="status">{command.label} — {jobStatusLabel(status)}</h2>
            {/* A phase the processing names itself; the queue's own ones are the status above. */}
            {isActiveJob(status) && progress.phase && jobStatusLabel(progress.phase) === progress.phase && <p>{progress.phase}</p>}
            {data.fileName && <p className="text-sm">Файл {data.fileName}{data.fileSize ? `, ${formatBytes(data.fileSize)}` : ""}</p>}
            {isActiveJob(status) && progress.bytesRead > 0 && <p className="text-sm tabular-nums">
                Прочитано {formatBytes(progress.bytesRead)}{data.fileSize ? ` из ${formatBytes(data.fileSize)}` : ""}
            </p>}
            <p className="text-sm">Строк обработано {progress.rows} · Применено {progress.applied} · Ошибок {progress.errorCount}</p>
            {command.mode === "batched" && isActiveJob(status) && <p>При отмене уже применённые изменения сохранятся.</p>}
            {data.errorMessage && <p role="alert" className="text-destructive">{data.errorMessage}</p>}
            {meta.key === MASS_EDIT_KEY
                ? <MassEditOutcomes meta={meta} command={command} job={data} />
                : progress.errorCount > 0 && <JobErrors meta={meta} command={command} id={id} count={progress.errorCount} />}
            {result.message && <p>{result.message}</p>}
            {result.page && <ResultPage html={result.page} />}
            {Outcome
                ? <Outcome meta={meta} command={command} job={data} disabled={disabled} execute={execute} />
                : result.data !== undefined && <pre className="overflow-auto text-xs">{JSON.stringify(result.data, null, 2)}</pre>}
        </section>
    )
}
