"use client"

import { useEffect, useState, type KeyboardEvent, type RefObject } from "react"
import { ChevronLeft, ChevronRight, Download } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { objectFilesApi } from "@/lib/api/object-files"
import type { AttachmentResponse } from "@/types/generated/http-contracts"

interface ObjectFilePreviewProps {
    objectPath: string
    /** The pictures and PDF files of the object, in the order of the list. */
    files: AttachmentResponse[]
    /** The ID of the open one; null closes the preview. */
    shown: string | null
    /** What opened the preview: the focus goes back to it. */
    opener: RefObject<HTMLButtonElement | null>
    onShow: (id: string | null) => void
    onSave: (file: AttachmentResponse) => void
}

/** Shows the pictures and PDF files of an object one by one; the arrow keys go through them. */
export function ObjectFilePreview({ objectPath, files, shown, opener, onShow, onSave }: ObjectFilePreviewProps) {
    const at = files.findIndex((file) => file.id === shown)
    const file = files[at]
    const step = (by: number) => {
        const next = files[at + by]
        if (next) onShow(next.id)
    }
    const onKeyDown = (event: KeyboardEvent) => {
        if (event.key === "ArrowLeft") step(-1)
        if (event.key === "ArrowRight") step(1)
    }
    return (
        <Dialog open={!!file} onOpenChange={(open) => !open && onShow(null)}>
            {file && (
                <DialogContent className="flex h-[90dvh] max-w-5xl flex-col gap-3 p-4" onKeyDown={onKeyDown}
                    onCloseAutoFocus={(event) => { event.preventDefault(); opener.current?.focus() }}>
                    <DialogHeader className="shrink-0 pr-8 text-left">
                        <DialogTitle className="break-words text-sm">{file.name}</DialogTitle>
                        <DialogDescription className="text-xs">{files.length > 1 ? `${at + 1} из ${files.length}` : "Просмотр файла"}</DialogDescription>
                    </DialogHeader>
                    <Content key={file.id} objectPath={objectPath} file={file} />
                    <div className="flex shrink-0 items-center gap-2">
                        {files.length > 1 && (
                            <>
                                <Button type="button" variant="outline" size="icon" className="size-8" aria-label="Предыдущий файл" disabled={at === 0} onClick={() => step(-1)}>
                                    <ChevronLeft className="size-4" />
                                </Button>
                                <Button type="button" variant="outline" size="icon" className="size-8" aria-label="Следующий файл" disabled={at === files.length - 1} onClick={() => step(1)}>
                                    <ChevronRight className="size-4" />
                                </Button>
                            </>
                        )}
                        <Button type="button" variant="outline" size="sm" className="ml-auto" onClick={() => onSave(file)}>
                            <Download className="mr-1.5 size-3.5" />
                            Скачать
                        </Button>
                    </div>
                </DialogContent>
            )}
        </Dialog>
    )
}

/** The file is read with the person's rights, so a plain link to it opens nothing. */
function Content({ objectPath, file }: { objectPath: string; file: AttachmentResponse }) {
    const [url, setUrl] = useState<string>()
    const [failed, setFailed] = useState(false)
    useEffect(() => {
        let current: string | undefined
        let closed = false
        objectFilesApi.content(objectPath, file.id).then((blob) => {
            if (closed) return
            current = URL.createObjectURL(blob)
            setUrl(current)
        }).catch(() => { if (!closed) setFailed(true) })
        return () => {
            closed = true
            if (current) URL.revokeObjectURL(current)
        }
    }, [objectPath, file.id])

    return (
        <div className="flex min-h-0 flex-1 items-center justify-center overflow-hidden rounded-md bg-muted/50">
            {failed ? <p role="alert" className="text-sm text-destructive">Не удалось открыть файл</p>
                : !url ? <p role="status" className="text-sm text-muted-foreground">Загрузка…</p>
                    : file.preview === "pdf" ? <iframe src={url} title={file.name} className="h-full w-full" />
                        // eslint-disable-next-line @next/next/no-img-element -- a blob URL has nothing to optimize
                        : <img src={url} alt={file.name} className="max-h-full max-w-full object-contain" onError={() => setFailed(true)} />}
        </div>
    )
}
