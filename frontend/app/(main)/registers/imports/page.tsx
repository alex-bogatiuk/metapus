"use client"

/**
 * Загрузка регистров сведений: the importable registers the user may load,
 * each register's journal of loads, and the dialog that starts a new one.
 */

import { useCallback, useState } from "react"
import { useRouter, useSearchParams } from "next/navigation"
import useSWR from "swr"
import { FileUp } from "lucide-react"
import { PermissionGate } from "@/components/auth/permission-gate"
import { REGISTER_IMPORT_ANY } from "@/lib/system-permissions"
import { RegisterImportDialog } from "@/components/shared/register-import-dialog"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { api } from "@/lib/api"
import { formatDateTime } from "@/lib/format"
import {
    isTerminal,
    modeLabel,
    statusLabel,
    statusTone,
    type RegisterImport,
} from "@/lib/register-import"
import { resolveTitleFromUrl } from "@/lib/tab-utils"
import { useTabsStore } from "@/stores/useTabsStore"

const JOURNAL_SIZE = 50

/** Loaded rows, or the forecast of a check. */
function resultText(job: RegisterImport): string {
    if (job.status === "checked") return `${job.wouldWrite} / ${job.wouldDelete}`
    if (job.status === "completed") return `${job.written} / ${job.deleted}`
    return "—"
}

function RegisterImportsContent() {
    const router = useRouter()
    const searchParams = useSearchParams()
    const openTab = useTabsStore((s) => s.openTab)
    const [dialogOpen, setDialogOpen] = useState(false)

    const registers = useSWR("register-imports:registers", () => api.registerImports.registers())
    const requested = searchParams.get("register")
    const register = registers.data?.find((r) => r.key === requested) ?? registers.data?.[0]

    const journal = useSWR(register ? ["register-imports:journal", register.key] : null,
        () => api.registerImports.list(register!.key, 0, JOURNAL_SIZE),
        { refreshInterval: (jobs) => jobs?.some((job) => !isTerminal(job.status)) ? 3000 : 0 })

    const select = (key: string) => router.replace(`/registers/imports?register=${encodeURIComponent(key)}`)

    const openJob = useCallback((id: string) => {
        const url = `/registers/imports/${id}`
        openTab({ id: url, title: resolveTitleFromUrl(url), url })
        router.push(url)
    }, [openTab, router])

    if (registers.isLoading) return null
    if (!registers.data?.length) {
        return <p className="p-6 text-sm text-muted-foreground">Нет регистров, которые вы можете загружать из файла.</p>
    }

    return (
        <ScrollArea fitWidth className="flex-1">
            <div className="space-y-4 p-6">
                <div>
                    <h1 className="text-2xl font-semibold tracking-tight">Загрузка регистров сведений</h1>
                    <p className="mt-1 text-sm text-muted-foreground">
                        Большие файлы загружаются в фоне. Когда загрузка закончится, придёт уведомление.
                    </p>
                </div>

                <div className="flex flex-wrap items-center gap-3">
                    <Select value={register?.key} onValueChange={select}>
                        <SelectTrigger className="w-80" aria-label="Регистр"><SelectValue /></SelectTrigger>
                        <SelectContent>
                            {registers.data.map((r) => <SelectItem key={r.key} value={r.key}>{r.label}</SelectItem>)}
                        </SelectContent>
                    </Select>
                    <Button onClick={() => setDialogOpen(true)} disabled={!register}>
                        <FileUp className="mr-2 size-4" />
                        Загрузить из файла
                    </Button>
                </div>

                <Table>
                    <TableHeader>
                        <TableRow>
                            <TableHead>Создана</TableHead>
                            <TableHead>Файл</TableHead>
                            <TableHead>Режим</TableHead>
                            <TableHead>Статус</TableHead>
                            <TableHead className="text-right">Строк</TableHead>
                            <TableHead className="text-right">Ошибок</TableHead>
                            <TableHead className="text-right">Записано / удалено</TableHead>
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        {journal.data?.length === 0 && (
                            <TableRow>
                                <TableCell colSpan={7} className="py-8 text-center text-sm text-muted-foreground">
                                    Регистр ещё не загружали
                                </TableCell>
                            </TableRow>
                        )}
                        {journal.data?.map((job) => (
                            <TableRow key={job.id} className="cursor-pointer hover:bg-primary/5" onClick={() => openJob(job.id)}>
                                <TableCell className="text-sm tabular-nums">{formatDateTime(job.createdAt)}</TableCell>
                                <TableCell className="max-w-64 truncate text-sm">{job.fileName ?? "—"}</TableCell>
                                <TableCell className="text-sm">{modeLabel(job.mode, job.dryRun)}</TableCell>
                                <TableCell><Badge variant={statusTone(job.status)}>{statusLabel(job.status)}</Badge></TableCell>
                                <TableCell className="text-right text-sm tabular-nums">{job.rows}</TableCell>
                                <TableCell className="text-right text-sm tabular-nums">{job.errorCount}</TableCell>
                                <TableCell className="text-right text-sm tabular-nums">{resultText(job)}</TableCell>
                            </TableRow>
                        ))}
                    </TableBody>
                </Table>
                {journal.data?.length === JOURNAL_SIZE && (
                    <p className="text-xs text-muted-foreground">Показаны последние {JOURNAL_SIZE} загрузок</p>
                )}
            </div>

            {register && (
                <RegisterImportDialog
                    open={dialogOpen}
                    onOpenChange={setDialogOpen}
                    register={register}
                    onStarted={(id) => { void journal.mutate(); openJob(id) }}
                />
            )}
        </ScrollArea>
    )
}

export default function RegisterImportsPage() {
    return (
        <PermissionGate permission={REGISTER_IMPORT_ANY} subject="загрузке регистров">
            <RegisterImportsContent />
        </PermissionGate>
    )
}
