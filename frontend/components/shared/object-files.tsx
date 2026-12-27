"use client"

/**
 * The files of a catalog item or a document: a button in its form with how
 * many there are, and a panel to look at them, add and remove. Adding a file
 * does not change the object, so the form needs no saving for it.
 */

import { useRef, useState, type DragEvent, type MouseEvent } from "react"
import useSWR from "swr"
import { Download, File as FileIcon, FileImage, FileText, FileUp, Loader2, Lock, Paperclip, Trash2, Undo2, X } from "lucide-react"
import { toast } from "sonner"
import { ObjectFilePreview } from "@/components/shared/object-file-preview"
import { showApiError } from "@/components/shared/show-api-error"
import { Button } from "@/components/ui/button"
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { Progress } from "@/components/ui/progress"
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle, SheetTrigger } from "@/components/ui/sheet"
import { ApiError } from "@/lib/api"
import { objectFilesApi } from "@/lib/api/object-files"
import { getSessionGeneration } from "@/lib/auth-scope"
import { downloadBlob } from "@/lib/download"
import { formatBytes, uploadErrorMessage, uploadFile, type Transfer } from "@/lib/file-upload"
import { ERROR_TOAST } from "@/lib/error-toast"
import { fmtDate } from "@/lib/format"
import { cn } from "@/lib/utils"
import type { AttachmentResponse } from "@/types/generated/http-contracts"

interface Upload {
    key: number
    name: string
    /** null while the file waits for its turn. */
    transfer: Transfer | null
    error?: string
    abort: AbortController
}

/** Saves a file under its name. */
export async function saveObjectFile(objectPath: string, file: AttachmentResponse) {
    try {
        downloadBlob(await objectFilesApi.content(objectPath, file.id), file.name)
    } catch (err) {
        showApiError(err instanceof Error ? err : null, "Не удалось скачать файл")
    }
}

/** Sends the chosen files one after another; one that fails does not stop the rest. */
function useUploads(objectPath: string, refresh: () => Promise<void>) {
    const [uploads, setUploads] = useState<Upload[]>([])
    const queue = useRef<Promise<void>>(Promise.resolve())
    const nextKey = useRef(0)

    const patch = (key: number, change: Partial<Upload>) =>
        setUploads((all) => all.map((upload) => (upload.key === key ? { ...upload, ...change } : upload)))
    const drop = (key: number) => setUploads((all) => all.filter((upload) => upload.key !== key))

    const send = async (upload: Upload, file: File) => {
        try {
            upload.abort.signal.throwIfAborted()
            const id = await uploadFile(file, objectFilesApi.uploadTarget(objectPath), upload.abort.signal, (transfer) => patch(upload.key, { transfer }))
            await objectFilesApi.attach(objectPath, id)
            await refresh()
            drop(upload.key)
        } catch (err) {
            if (!upload.abort.signal.aborted) patch(upload.key, { transfer: null, error: uploadErrorMessage(err instanceof Error ? err : undefined) })
        }
    }

    // Leaving the form does not stop the queue: a chosen file still gets to its object.
    const add = (files: File[], maxSize: number) => {
        const added = files.map((file): [Upload, File] => [{
            key: nextKey.current++, name: file.name, transfer: null, abort: new AbortController(),
            error: file.size > maxSize ? `Файл больше ${formatBytes(maxSize)}` : file.size === 0 ? "Файл пустой" : undefined,
        }, file])
        setUploads((all) => [...all, ...added.map(([upload]) => upload)])
        for (const [upload, file] of added) {
            if (!upload.error) queue.current = queue.current.then(() => send(upload, file))
        }
    }

    const cancel = (upload: Upload) => {
        upload.abort.abort()
        drop(upload.key)
    }
    return { uploads, add, cancel }
}

interface ObjectFilesButtonProps {
    objectPath: string
    /** Changes with each write of the object: a deletion mark closes its files to changes. */
    version: string
}

export function ObjectFilesButton({ objectPath, version }: ObjectFilesButtonProps) {
    const [open, setOpen] = useState(false)
    const { data, error, mutate } = useSWR([getSessionGeneration(), "object-files", objectPath, version],
        () => objectFilesApi.list(objectPath), { keepPreviousData: true, revalidateOnFocus: false, shouldRetryOnError: false })
    const refresh = async () => { await mutate() }
    const { uploads, add, cancel } = useUploads(objectPath, refresh)
    const sending = uploads.some((upload) => !upload.error)
    // A field policy hides the files from this person.
    if (error instanceof ApiError && error.status === 403) return null

    const count = data?.items.length ?? 0
    return (
        <Sheet open={open} onOpenChange={setOpen}>
            <SheetTrigger asChild>
                <Button type="button" variant="outline" size="sm">
                    {sending ? <Loader2 className="mr-1.5 h-3.5 w-3.5 animate-spin" aria-label="Файлы передаются" /> : <Paperclip className="mr-1.5 h-3.5 w-3.5" />}
                    Файлы
                    {count > 0 && <span className="ml-1.5 rounded-full bg-muted px-1.5 text-xs tabular-nums text-muted-foreground">{count}</span>}
                </Button>
            </SheetTrigger>
            <SheetContent className="flex w-full flex-col gap-4 sm:max-w-md">
                <SheetHeader className="text-left">
                    <SheetTitle>Файлы</SheetTitle>
                    <SheetDescription className="sr-only">Файлы, прикреплённые к этой карточке</SheetDescription>
                </SheetHeader>
                {data ? (
                    <FilesPanel objectPath={objectPath} files={data.items} removed={data.removed} canChange={data.canChange} maxSize={data.maxSize}
                        uploads={uploads} onAdd={(files) => add(files, data.maxSize)} onCancel={cancel} refresh={refresh} />
                ) : error ? (
                    <div role="alert" className="space-y-3 text-sm">
                        <p className="text-destructive">Не удалось загрузить список файлов</p>
                        <Button type="button" variant="outline" size="sm" onClick={() => void mutate()}>Повторить</Button>
                    </div>
                ) : <p role="status" className="text-sm text-muted-foreground">Загрузка…</p>}
            </SheetContent>
        </Sheet>
    )
}

interface FilesPanelProps {
    objectPath: string
    files: AttachmentResponse[]
    removed: AttachmentResponse[]
    canChange: boolean
    maxSize: number
    uploads: Upload[]
    onAdd: (files: File[]) => void
    onCancel: (upload: Upload) => void
    refresh: () => Promise<void>
}

function FilesPanel({ objectPath, files, removed, canChange, maxSize, uploads, onAdd, onCancel, refresh }: FilesPanelProps) {
    const [busy, setBusy] = useState<string | null>(null)
    const [shown, setShown] = useState<string | null>(null)
    const [dragging, setDragging] = useState(false)
    const opener = useRef<HTMLButtonElement>(null)
    const previews = files.filter((file) => file.preview)

    const change = async (file: AttachmentResponse, run: typeof objectFilesApi.remove, failed: string) => {
        setBusy(file.id)
        try {
            await run(objectPath, file.id)
            await refresh()
            return true
        } catch (err) {
            showApiError(err instanceof Error ? err : null, failed)
            return false
        } finally {
            setBusy(null)
        }
    }
    const restore = (file: AttachmentResponse) => change(file, objectFilesApi.restore, "Не удалось вернуть файл")
    const remove = async (file: AttachmentResponse) => {
        if (await change(file, objectFilesApi.remove, "Не удалось удалить файл")) {
            toast(`Файл «${file.name}» удалён`, {
                duration: ERROR_TOAST.duration,
                action: { label: "Вернуть", onClick: () => void restore(file) },
                classNames: { actionButton: "pointer-events-auto" }, // the panel is modal
            })
        }
    }
    const onDrop = (event: DragEvent) => {
        event.preventDefault()
        setDragging(false)
        const dropped = [...event.dataTransfer.files]
        if (dropped.length > 0) onAdd(dropped)
    }
    const drop = canChange ? {
        onDragOver: (event: DragEvent) => { event.preventDefault(); setDragging(true) },
        onDragLeave: () => setDragging(false),
        onDrop,
    } : {}

    return (
        <div className="flex min-h-0 flex-1 flex-col gap-4 text-sm" {...drop}>
            {canChange && (
                <label className={cn("flex shrink-0 cursor-pointer items-center gap-3 rounded-md border border-dashed p-3 focus-within:ring-2 focus-within:ring-ring hover:bg-muted/50",
                    dragging && "border-primary bg-muted/50")}>
                    <FileUp className="size-4 shrink-0 text-muted-foreground" />
                    <span className="min-w-0">
                        <span className="block">Добавить файлы</span>
                        <span className="block text-xs text-muted-foreground">Выберите или перетащите сюда, до {formatBytes(maxSize)} каждый</span>
                    </span>
                    <input type="file" multiple className="sr-only" aria-label="Добавить файлы" onChange={(event) => {
                        const chosen = [...event.target.files ?? []]
                        event.target.value = ""
                        if (chosen.length > 0) onAdd(chosen)
                    }} />
                </label>
            )}
            <div className="-mx-2 min-h-0 flex-1 space-y-4 overflow-y-auto px-2">
                {uploads.length > 0 && (
                    <ul aria-label="Передаются" className="space-y-3">
                        {uploads.map((upload) => <UploadRow key={upload.key} upload={upload} onCancel={() => onCancel(upload)} />)}
                    </ul>
                )}
                {files.length > 0 ? (
                    <ul aria-label="Файлы">
                        {files.map((file) => (
                            <FileRow key={file.id} file={file} note={[formatBytes(file.size), fmtDate(file.createdAt), file.author].filter(Boolean).join(" · ")} kept={file.protected}
                                onOpen={(event) => {
                                    opener.current = event.currentTarget
                                    if (file.preview) setShown(file.id)
                                    else void saveObjectFile(objectPath, file)
                                }}>
                                <IconAction label={`Скачать ${file.name}`} onClick={() => void saveObjectFile(objectPath, file)}><Download className="size-4" /></IconAction>
                                {canChange && !file.protected && (
                                    <IconAction label={`Удалить ${file.name}`} disabled={busy !== null} onClick={() => void remove(file)}><Trash2 className="size-4" /></IconAction>
                                )}
                            </FileRow>
                        ))}
                    </ul>
                ) : uploads.length === 0 && (
                    <Empty>
                        <EmptyHeader>
                            <EmptyTitle>Файлов пока нет</EmptyTitle>
                            {canChange && <EmptyDescription>Здесь хранят фотографии, сканы и подписанные документы</EmptyDescription>}
                        </EmptyHeader>
                    </Empty>
                )}
                {removed.length > 0 && (
                    <details className="border-t pt-3">
                        <summary className="cursor-pointer text-muted-foreground">Удалённые: {removed.length}</summary>
                        <ul aria-label="Удалённые" className="mt-2">
                            {removed.map((file) => (
                                <FileRow key={file.id} file={file} note={`Можно вернуть до ${fmtDate(file.keptUntil)}${file.removedBy ? ` · кто удалил: ${file.removedBy}` : ""}`}
                                    onOpen={() => void saveObjectFile(objectPath, file)}>
                                    <IconAction label={`Вернуть ${file.name}`} disabled={busy !== null} onClick={() => void restore(file)}><Undo2 className="size-4" /></IconAction>
                                </FileRow>
                            ))}
                        </ul>
                    </details>
                )}
            </div>
            <ObjectFilePreview objectPath={objectPath} files={previews} shown={shown} opener={opener} onShow={setShown} onSave={(file) => void saveObjectFile(objectPath, file)} />
        </div>
    )
}

const PREVIEW_ICONS: Record<string, typeof FileIcon> = { image: FileImage, pdf: FileText }

function FileRow({ file, note, kept, onOpen, children }: { file: AttachmentResponse; note: string; /** Why the file cannot be removed. */ kept?: string; onOpen: (event: MouseEvent<HTMLButtonElement>) => void; children: React.ReactNode }) {
    const Icon = PREVIEW_ICONS[file.preview ?? ""] ?? FileIcon
    return (
        <li className="flex items-center gap-1 rounded-md hover:bg-muted/50">
            <button type="button" onClick={onOpen} title={file.name}
                className="flex min-w-0 flex-1 items-center gap-3 rounded-md px-2 py-2 text-left outline-none focus-visible:ring-2 focus-visible:ring-ring">
                <Icon className="size-4 shrink-0 text-muted-foreground" />
                <span className="min-w-0">
                    <span className="block truncate">{file.name}</span>
                    <span className="block truncate text-xs text-muted-foreground">{note}</span>
                    {kept && <span className="flex gap-1 text-xs text-muted-foreground"><Lock aria-hidden className="mt-0.5 size-3 shrink-0" />{kept}</span>}
                </span>
            </button>
            {children}
        </li>
    )
}

function UploadRow({ upload, onCancel }: { upload: Upload; onCancel: () => void }) {
    const { transfer, error } = upload
    const percent = transfer && transfer.total > 0 ? Math.round((transfer.done / transfer.total) * 100) : 0
    return (
        <li className="flex items-center gap-1">
            <div className="min-w-0 flex-1 space-y-1 px-2">
                <p className="truncate" title={upload.name}>{upload.name}</p>
                {error ? <p role="alert" className="text-xs text-destructive">{error}</p> : (
                    <>
                        <Progress value={percent} aria-label={`Передача ${upload.name}`} />
                        <p className="text-xs text-muted-foreground">{transfer ? transfer.label : "Ожидает очереди"}</p>
                    </>
                )}
            </div>
            <IconAction label={error ? `Скрыть ${upload.name}` : `Отменить передачу ${upload.name}`} onClick={onCancel}><X className="size-4" /></IconAction>
        </li>
    )
}

function IconAction({ label, disabled, onClick, children }: { label: string; disabled?: boolean; onClick: () => void; children: React.ReactNode }) {
    return (
        <Button type="button" variant="ghost" size="icon" className="size-8 shrink-0 text-muted-foreground" aria-label={label} title={label} disabled={disabled} onClick={onClick}>
            {children}
        </Button>
    )
}
