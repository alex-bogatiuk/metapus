"use client"

/**
 * DocumentStatusHistoryDialog lists a document's status changes (история
 * статусов), oldest first: when, from which status to which, who, and for how
 * long the document stayed there, with the total time in each status.
 */

import { useEffect, useState } from "react"
import { Clock } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogHeader,
    DialogTitle,
} from "@/components/ui/dialog"
import { ScrollArea } from "@/components/ui/scroll-area"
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

interface DocumentStatusHistoryDialogProps {
    open: boolean
    onOpenChange: (open: boolean) => void
    /** The document's API path, e.g. "/document/customer-order/<id>". */
    documentPath: string
}

export function DocumentStatusHistoryDialog({ open, onOpenChange, documentPath }: DocumentStatusHistoryDialogProps) {
    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="max-w-xl">
                <DialogHeader>
                    <DialogTitle>История статусов</DialogTitle>
                    <DialogDescription>Каждая запись документа в новом статусе и время, проведённое в нём.</DialogDescription>
                </DialogHeader>
                {open && <StatusHistory documentPath={documentPath} />}
            </DialogContent>
        </Dialog>
    )
}

/** The history, read each time the dialog opens. */
function StatusHistory({ documentPath }: { documentPath: string }) {
    const [data, setData] = useState<HistoryResponse | null>(null)
    const [error, setError] = useState<string | null>(null)

    useEffect(() => {
        let cancelled = false
        apiFetch<HistoryResponse>(`${documentPath}/status-history`)
            .then((answer) => { if (!cancelled) setData(answer) })
            .catch((err: Error) => {
                if (cancelled) return
                setError(err instanceof ApiError ? err.parsedBody?.message ?? `Ошибка ${err.status}` : "Не удалось загрузить историю")
            })
        return () => { cancelled = true }
    }, [documentPath])

    if (error) return <p className="text-sm text-destructive">{error}</p>
    if (data === null) return <p className="text-sm text-muted-foreground">Загрузка…</p>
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
                                Всего в незакрытых: {formatDuration(data.workSeconds)}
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
            <ScrollArea className="max-h-80">
                <ol className="space-y-2 text-sm">
                    {data.items.map((change, index) => (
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
            </ScrollArea>
        </div>
    )
}
