"use client"

import { useState } from "react"
import Link from "next/link"
import useSWR from "swr"
import { Button } from "@/components/ui/button"
import { processingsApi, type ProcessingMetadata } from "@/lib/api/processings"
import type { ProcessingCommandInfo } from "@/types/generated/http-contracts"

const statuses: Record<string, string> = {
    queued: "В очереди", running: "В работе", cancel_requested: "Отменяется",
    completed: "Завершено", cancelled: "Отменено", failed: "Ошибка", expired: "Срок хранения истёк",
}
const active = (status: string) => ["queued", "running", "cancel_requested"].includes(status)

type JobProps = { meta: ProcessingMetadata; command: ProcessingCommandInfo; id: string }

function JobErrors({ meta, command, id, count }: JobProps & { count: number }) {
    const [cursors, setCursors] = useState([0])
    const after = cursors.at(-1) ?? 0
    const { data, error } = useSWR(["processing-errors", meta.key, command.key, id, after],
        () => processingsApi.errors(meta.key, command.key, id, after))
    if (error) return <p role="alert">Не удалось загрузить ошибки.</p>
    if (!data) return <p>Загрузка ошибок…</p>
    const last = data.at(-1)
    return (
        <div className="space-y-2">
            {data.map(row => <p key={row.seq}>Строка {row.line} {row.column} — {row.message}</p>)}
            {after > 0 && <Button variant="outline" onClick={() => setCursors(cursors.slice(0, -1))}>Назад</Button>}
            {last && data.length === 100 && last.seq < Math.min(count, 1000) &&
                <Button variant="outline" onClick={() => setCursors([...cursors, last.seq])}>Далее</Button>}
        </div>
    )
}

export function JobPanel(props: JobProps) {
    const { meta, command, id } = props
    const [cancelling, setCancelling] = useState(false)
    const [errorText, setErrorText] = useState("")
    const { data, error, mutate } = useSWR(["processing-job", meta.key, command.key, id],
        () => processingsApi.status(meta.key, command.key, id),
        { refreshInterval: state => state && active(state.status) ? 1500 : 0 })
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
    if (error) return <p role="alert">Не удалось получить состояние задания.</p>
    if (!data) return <p role="status">Загрузка задания…</p>
    const { status, progress, result } = data
    return (
        <section className="space-y-4 rounded-lg border p-4">
            <h2 className="font-medium" role="status">{command.label} — {statuses[status] ?? status}</h2>
            {progress.phase && progress.phase !== status && <p>{progress.phase}</p>}
            {progress.bytesRead > 0 && <p className="text-sm">Прочитано байт {progress.bytesRead}</p>}
            <p className="text-sm">Строк обработано {progress.rows} · Применено {progress.applied} · Ошибок {progress.errorCount}</p>
            {command.mode === "batched" && <p>При отмене уже применённые изменения сохранятся.</p>}
            {data.errorMessage && <p role="alert" className="text-destructive">{data.errorMessage}</p>}
            {progress.errorCount > 0 && <JobErrors {...props} count={progress.errorCount} />}
            {result.message && <p>{result.message}</p>}
            {result.data !== undefined && <pre className="overflow-auto text-xs">{JSON.stringify(result.data, null, 2)}</pre>}
            {errorText && <p role="alert">{errorText}</p>}
            {active(status)
                ? <Button variant="outline" disabled={cancelling || status === "cancel_requested"} onClick={cancel}>Отменить задание</Button>
                : <Button asChild variant="outline"><Link href={meta.url} replace>Вернуться к параметрам</Link></Button>}
        </section>
    )
}
