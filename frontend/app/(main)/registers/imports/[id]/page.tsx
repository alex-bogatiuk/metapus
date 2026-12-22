"use client"

/**
 * One load of an information register: its status, refreshed until it ends,
 * the progress of the running attempt, the result and the first row errors.
 * The author and administrators see the file, the options and the errors;
 * other users with the register's import right see the status only.
 */

import { useState } from "react"
import { useParams } from "next/navigation"
import useSWR from "swr"
import { toast } from "sonner"
import { Loader2 } from "lucide-react"
import { PermissionGate } from "@/components/auth/permission-gate"
import { REGISTER_IMPORT_ANY } from "@/lib/system-permissions"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Progress } from "@/components/ui/progress"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useTabTitle } from "@/hooks/useTabTitle"
import { api, ApiError } from "@/lib/api"
import { formatDateTime } from "@/lib/format"
import {
    formatBytes,
    isCancellable,
    isTerminal,
    modeLabel,
    phaseLabel,
    statusLabel,
    statusTone,
    type RegisterImport,
} from "@/lib/register-import"
import type * as Contract from "@/types/generated/http-contracts"

const ERRORS_PAGE = 100
const MAX_ERRORS = 1000

function Fact({ label, children }: { label: string; children: React.ReactNode }) {
    return (
        <div className="space-y-0.5">
            <dt className="text-xs text-muted-foreground">{label}</dt>
            <dd className="text-sm tabular-nums">{children}</dd>
        </div>
    )
}

function RowErrors({ id, count, labels }: { id: string; count: number; labels: Map<string, string> }) {
    const [pages, setPages] = useState(1)
    const errors = useSWR(["register-import:errors", id, pages], async () => {
        const rows: Contract.RegisterImportErrorsResponse = []
        for (let page = 0; page < pages; page++) {
            const next = await api.registerImports.errors(id, rows.at(-1)?.seq ?? 0, ERRORS_PAGE)
            rows.push(...next)
            if (next.length < ERRORS_PAGE) break
        }
        return rows
    }, { keepPreviousData: true })
    const rows = errors.data ?? []
    return (
        <Card>
            <CardHeader className="pb-3">
                <CardTitle className="text-base">Ошибки в строках</CardTitle>
                {count > MAX_ERRORS && (
                    <p className="text-xs text-muted-foreground">Сохранены первые {MAX_ERRORS} ошибок из {count}</p>
                )}
            </CardHeader>
            <CardContent className="space-y-3">
                <Table>
                    <TableHeader>
                        <TableRow>
                            <TableHead className="w-24">Строка</TableHead>
                            <TableHead className="w-48">Поле</TableHead>
                            <TableHead>Ошибка</TableHead>
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        {rows.map((row) => (
                            <TableRow key={row.seq}>
                                <TableCell className="text-sm tabular-nums">{row.line || "—"}</TableCell>
                                <TableCell className="text-sm">{row.column ? labels.get(row.column) ?? row.column : "—"}</TableCell>
                                <TableCell className="text-sm text-destructive">{row.message}</TableCell>
                            </TableRow>
                        ))}
                    </TableBody>
                </Table>
                {rows.length === pages * ERRORS_PAGE && (
                    <Button variant="outline" size="sm" disabled={errors.isValidating} onClick={() => setPages((p) => p + 1)}>
                        Показать ещё
                    </Button>
                )}
            </CardContent>
        </Card>
    )
}

function resultFacts(job: RegisterImport) {
    if (job.status === "checked") {
        return <><Fact label="Будет записано">{job.wouldWrite}</Fact><Fact label="Будет удалено">{job.wouldDelete}</Fact></>
    }
    if (job.status === "completed") {
        return <><Fact label="Записано">{job.written}</Fact><Fact label="Удалено">{job.deleted}</Fact></>
    }
    return null
}

function RegisterImportContent() {
    const { id } = useParams<{ id: string }>()
    const [cancelling, setCancelling] = useState(false)
    const job = useSWR(["register-import", id], () => api.registerImports.get(id), {
        refreshInterval: (data) => data && isTerminal(data.status) ? 0 : 2000,
    })
    const registers = useSWR("register-imports:registers", () => api.registerImports.registers())
    const registerLabel = registers.data?.find((r) => r.key === job.data?.register)?.label ?? job.data?.register
    useTabTitle(job.data?.fileName ?? registerLabel, "Загрузка регистра")
    const register = job.data?.register
    const fields = useSWR(register ? ["register-imports:fields", register] : null, () => api.registerImports.fields(register!))
    const labels = new Map((fields.data?.columns ?? []).map((field) => [field.column, field.label]))

    if (job.error) {
        const message = job.error instanceof ApiError ? job.error.parsedBody?.message : undefined
        return <p className="p-6 text-sm text-muted-foreground">{message ?? "Загрузка не найдена"}</p>
    }
    const data = job.data
    if (!data) return null

    const label = registerLabel ?? data.register
    const details = data.fileName !== undefined
    const running = data.status === "running" || data.status === "cancel_requested"
    const percent = data.fileSize ? Math.min(100, Math.round((data.bytesRead / data.fileSize) * 100)) : undefined
    const scope = Object.entries(data.scope ?? {})

    const cancel = async () => {
        setCancelling(true)
        try {
            await api.registerImports.cancel(data.id)
            await job.mutate()
        } catch (err) {
            toast.error(err instanceof ApiError ? err.parsedBody?.message ?? `Ошибка ${err.status}` : "Не удалось отменить загрузку")
        } finally {
            setCancelling(false)
        }
    }

    return (
        <ScrollArea fitWidth className="flex-1">
            <div className="space-y-4 p-6">
                <div className="flex flex-wrap items-start justify-between gap-3">
                    <div>
                        <h1 className="text-2xl font-semibold tracking-tight">Загрузка: {label}</h1>
                        <p className="mt-1 text-sm text-muted-foreground">{data.fileName ?? "Файл другого пользователя"}</p>
                    </div>
                    <div className="flex items-center gap-2">
                        <Badge variant={statusTone(data.status)} className="text-sm">{statusLabel(data.status)}</Badge>
                        {details && isCancellable(data.status) && (
                            <Button variant="outline" size="sm" disabled={cancelling} onClick={() => void cancel()}>
                                {cancelling && <Loader2 className="mr-2 size-4 animate-spin" />}
                                Отменить
                            </Button>
                        )}
                    </div>
                </div>

                {running && (
                    <div className="space-y-1.5" role="status">
                        <div className="flex justify-between text-xs text-muted-foreground">
                            <span>Этап: {phaseLabel(data.phase)}</span>
                            <span className="tabular-nums">
                                {formatBytes(data.bytesRead)}{data.fileSize ? ` из ${formatBytes(data.fileSize)}` : ""}, строк: {data.rows}
                            </span>
                        </div>
                        {data.phase === "reading" && percent !== undefined && <Progress value={percent} aria-label="Прочитано из файла" />}
                    </div>
                )}

                {data.status === "failed" && data.errorMessage && (
                    <p className="rounded-md border border-destructive/40 bg-destructive/5 p-3 text-sm text-destructive">{data.errorMessage}</p>
                )}

                <Card>
                    <CardContent className="pt-6">
                        <dl className="grid grid-cols-2 gap-4 sm:grid-cols-4">
                            <Fact label="Режим">{modeLabel(data.mode, data.dryRun)}</Fact>
                            <Fact label="Строк прочитано">{data.rows}</Fact>
                            <Fact label="Ошибок">{data.errorCount}</Fact>
                            {resultFacts(data)}
                            {data.period && <Fact label="Период">{data.period}</Fact>}
                            {scope.length > 0 && <Fact label="Область">{scope.map(([column, value]) => `${labels.get(column) ?? column}: ${value}`).join(", ")}</Fact>}
                            <Fact label="Создана">{formatDateTime(data.createdAt)}</Fact>
                            {data.startedAt && <Fact label="Начата">{formatDateTime(data.startedAt)}</Fact>}
                            {data.finishedAt && <Fact label="Завершена">{formatDateTime(data.finishedAt)}</Fact>}
                            {data.failures > 0 && <Fact label="Повторов после сбоя">{data.failures}</Fact>}
                        </dl>
                    </CardContent>
                </Card>

                {details && data.errorCount > 0 && <RowErrors id={data.id} count={data.errorCount} labels={labels} />}
            </div>
        </ScrollArea>
    )
}

export default function RegisterImportPage() {
    return (
        <PermissionGate permission={REGISTER_IMPORT_ANY} subject="загрузке регистров">
            <RegisterImportContent />
        </PermissionGate>
    )
}
