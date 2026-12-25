"use client"

import { useCallback, useMemo, useState } from "react"
import { useRouter } from "next/navigation"
import { Eye, FileText, Pencil, Trash2 } from "lucide-react"
import { toast } from "sonner"
import { CatalogListPage } from "@/components/shared/catalog-list-page"
import { RegisterRecordDialog } from "@/components/registers/register-record-dialog"
import {
    AlertDialog,
    AlertDialogAction,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { ContextMenuItem, ContextMenuSeparator, ContextMenuShortcut } from "@/components/ui/context-menu"
import { registerRecordsPath, registersApi, type RegisterRow } from "@/lib/api/registers"
import type { ListPageWindow } from "@/lib/list-window"
import { recordPayload, recorderUrl, registerColumns } from "@/lib/register-records"
import type { EntityMetadata } from "@/lib/schemas/metadata"
import { useMetadataStore } from "@/stores/useMetadataStore"
import { createTabStateKey } from "@/stores/useTabStateStore"
import type { CursorListParams } from "@/types/common"

const windowState = createTabStateKey<ListPageWindow<RegisterRow>>("registerRecords.window")

type Command = { row?: RegisterRow; deleting?: boolean; refresh: () => void }

/**
 * The records of any register, page after page. A record is opened as the
 * document that wrote it; one without a document, by itself. `editable` when
 * the register is open to changes by hand and the person has the right.
 */
export function RegisterRecordsPage({ register, editable }: { register: EntityMetadata; editable: boolean }) {
    const { key, fields, presentation } = register
    const router = useRouter()
    const byName = useMetadataStore((state) => state.byName)
    const [command, setCommand] = useState<Command | null>(null)
    const columns = useMemo(() => registerColumns(fields), [fields])
    const visibleKeys = useMemo(() => columns.map((column) => column.key), [columns])
    const fetcher = useCallback((params?: CursorListParams) => registersApi.list(key, params), [key])

    async function remove({ row, refresh }: Command) {
        if (!row) return
        try {
            await registersApi.change(key, { original: recordPayload(row, fields) })
            toast.success("Запись удалена")
            refresh()
        } catch (cause) {
            toast.error(cause instanceof Error ? cause.message : "Не удалось удалить запись")
        }
    }

    return (
        <>
            <CatalogListPage
                config={{
                    windowState,
                    title: presentation.plural,
                    entityKey: key,
                    columns,
                    allColumns: columns,
                    defaultVisibleKeys: visibleKeys,
                    fetcher,
                    basePath: registerRecordsPath(key),
                    periodField: fields.some((field) => field.name === "period") ? "period" : undefined,
                    records: {
                        onOpen: (row, refresh) => {
                            const url = recorderUrl(row, byName)
                            if (url) router.push(url)
                            else setCommand({ row, refresh })
                        },
                        onCreate: editable ? (refresh) => setCommand({ refresh }) : undefined,
                        renderContextMenu: (row, _targets, refresh) => {
                            const url = recorderUrl(row, byName)
                            return (
                                <>
                                    {url && (
                                        <ContextMenuItem onClick={() => router.push(url)}>
                                            <FileText className="mr-2 h-3.5 w-3.5" />Открыть документ
                                            <ContextMenuShortcut>Enter</ContextMenuShortcut>
                                        </ContextMenuItem>
                                    )}
                                    <ContextMenuItem onClick={() => setCommand({ row, refresh })}>
                                        {editable ? <Pencil className="mr-2 h-3.5 w-3.5" /> : <Eye className="mr-2 h-3.5 w-3.5" />}
                                        {editable ? "Изменить" : "Показать запись"}
                                        {!url && <ContextMenuShortcut>Enter</ContextMenuShortcut>}
                                    </ContextMenuItem>
                                    {editable && (
                                        <>
                                            <ContextMenuSeparator />
                                            <ContextMenuItem className="text-destructive" onClick={() => setCommand({ row, refresh, deleting: true })}>
                                                <Trash2 className="mr-2 h-3.5 w-3.5" />Удалить…
                                            </ContextMenuItem>
                                        </>
                                    )}
                                </>
                            )
                        },
                    },
                }}
            />
            {command && !command.deleting && (
                <RegisterRecordDialog
                    register={register}
                    row={command.row}
                    editable={editable}
                    onClose={() => setCommand(null)}
                    onSaved={() => {
                        toast.success(command.row ? "Запись изменена" : "Запись добавлена")
                        command.refresh()
                        setCommand(null)
                    }}
                />
            )}
            <AlertDialog open={!!command?.deleting} onOpenChange={(open) => { if (!open) setCommand(null) }}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>Удалить запись?</AlertDialogTitle>
                        <AlertDialogDescription>
                            Запись регистра «{presentation.plural}» будет удалена сразу и без возможности восстановления.
                            Её значения останутся в журнале событий.
                        </AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>Отмена</AlertDialogCancel>
                        <AlertDialogAction
                            className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
                            onClick={() => { if (command) void remove(command) }}
                        >
                            Удалить
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </>
    )
}
