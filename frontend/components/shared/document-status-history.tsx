"use client"

/**
 * DocumentStatusHistory lists a document's status changes, newest first: when,
 * from which status to which, who, and for how long the document stayed there,
 * with the total time in each status. It is a tab of the history of an object.
 */

import { useEffect, useState } from "react"
import { Clock } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { apiFetch, ApiError } from "@/lib/api"
import { formatDateTime } from "@/lib/format"
import type * as Contract from "@/types/generated/http-contracts"

type HistoryResponse = Contract.DocumentStatusHistoryResponse

function formatDuration(seconds: number): string {
    if (seconds < 60) return `${seconds} с`
    const mins = Math.floor(seconds / 60)
    if (mins < 60) return `${mins} мин`
    const hours = Math.floor(mins / 60)
    const remMins = mins % 60
    if (hours < 24) return remMins > 0 ? `${hours} ч ${remMins} мин` : `${hours} ч`
    const days = Math.floor(hours / 24)
    const remHours = hours % 24
    return remHours > 0 ? `${days} д ${remHours} ч` : `${days} д`
}

/** documentPath is the document's API path, e.g. "/document/customer-order/<id>". */
export function DocumentStatusHistory({ documentPath }: { documentPath: string }) {
    const [data, setData] = useState<HistoryResponse | null>(null)
    const [error, setError] = useState<string | null>(null)
    const [attempt, setAttempt] = useState(0)

    useEffect(() => {
        let cancelled = false
        apiFetch<HistoryResponse>(`${documentPath}/status-history`)
            .then((answer) => { if (!cancelled) setData(answer) })
            .catch((err: Error) => {
                if (cancelled) return
                setError(err instanceof ApiError ? err.parsedBody?.message ?? `Ошибка ${err.status}` : "Не удалось загрузить историю")
            })
        return () => { cancelled = true }
    }, [documentPath, attempt])

    if (error) return (
        <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
            <span className="text-destructive">{error}</span>
            <Button variant="outline" size="sm" onClick={() => { setError(null); setAttempt(attempt + 1) }}>Повторить</Button>
        </div>
    )
    if (data === null) return <p role="status" className="text-sm text-muted-foreground">Загрузка…</p>
    if (data.items.length === 0) return <p className="text-sm text-muted-foreground">Статус не менялся.</p>
    return (
        <div className="space-y-3">
            {data.summary.length > 0 && (
                <div className="rounded-md border border-border bg-muted/30 p-3 space-y-2">
                    <div className="flex items-center justify-between text-xs text-muted-foreground">
                        <span className="flex items-center gap-1.5 font-medium text-foreground">
                            <Clock className="h-3.5 w-3.5" />
                            Время по статусам
                        </span>
                        {data.workSeconds > 0 && (
                            <span className="tabular-nums">
                                До закрытия: {formatDuration(data.workSeconds)}
                            </span>
                        )}
                    </div>
                    <div className="flex flex-wrap gap-1.5">
                        {data.summary.map((s) => (
                            <Badge key={s.status} variant={s.ongoing ? "default" : "secondary"} className="gap-1 font-normal text-xs">
                                <span>{s.statusLabel}</span>
                                {(s.ongoing || s.totalSeconds > 0) && (
                                    <span className="tabular-nums opacity-85">
                                        {formatDuration(s.totalSeconds)}
                                        {s.ongoing ? " · сейчас" : ""}
                                    </span>
                                )}
                            </Badge>
                        ))}
                    </div>
                </div>
            )}
            <ol className="space-y-2 text-sm">
                {[...data.items].reverse().map((change, index) => (
                    <li key={index} className="grid grid-cols-[9rem_minmax(0,1fr)_auto] items-start gap-x-3">
                        <span className="tabular-nums text-muted-foreground">{formatDateTime(change.changedAt)}</span>
                        <span>
                            {change.previousStatusLabel ? `${change.previousStatusLabel} → ` : ""}
                            <span className="font-medium">{change.statusLabel}</span>
                            <span className="block truncate text-xs text-muted-foreground">{change.changedByName || "Система"}</span>
                        </span>
                        {change.durationSeconds != null && (
                            <span className="text-xs tabular-nums text-muted-foreground">
                                {formatDuration(change.durationSeconds)}
                            </span>
                        )}
                    </li>
                ))}
            </ol>
        </div>
    )
}
