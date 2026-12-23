"use client"

import { useEffect, useRef, useState } from "react"
import { FileUp, Loader2 } from "lucide-react"
import { Progress } from "@/components/ui/progress"
import { uploadErrorMessage, uploadFile, type FileTarget, type Transfer } from "@/lib/file-upload"
import { fileProblem, formatBytes } from "@/lib/register-import"

interface FilePickerProps {
    id?: string
    label: string
    fileName: string
    transfer: Transfer | null
    disabled: boolean
    onChoose: (file: File) => void
}

/** The place a file is chosen in, with the progress of sending it. */
export function FilePicker({ id, label, fileName, transfer, disabled, onChoose }: FilePickerProps) {
    const percent = transfer && transfer.total > 0 ? Math.round((transfer.done / transfer.total) * 100) : 0
    return (
        <div className="space-y-2">
            <label className="flex cursor-pointer items-center gap-3 rounded-md border border-dashed p-3 text-sm focus-within:ring-2 focus-within:ring-ring hover:bg-muted/50 has-disabled:cursor-default has-disabled:opacity-70">
                {transfer ? <Loader2 className="size-4 animate-spin text-muted-foreground" /> : <FileUp className="size-4 text-muted-foreground" />}
                <span className="min-w-0 flex-1 truncate">{fileName || "Выберите файл"}</span>
                <input
                    id={id}
                    type="file"
                    accept=".xlsx,.csv,.txt"
                    className="sr-only"
                    aria-label={label}
                    disabled={disabled}
                    onChange={(e) => {
                        const file = e.target.files?.[0]
                        e.target.value = ""
                        if (file) onChoose(file)
                    }}
                />
            </label>
            {transfer && (
                <div className="space-y-1.5" role="status">
                    <div className="flex justify-between text-xs text-muted-foreground">
                        <span>{transfer.label}</span>
                        <span className="tabular-nums">{formatBytes(transfer.done)} из {formatBytes(transfer.total)}</span>
                    </div>
                    <Progress value={percent} aria-label={transfer.label} />
                </div>
            )}
        </div>
    )
}

/** Names of the files sent from this window: the server is only told their IDs. */
const sentNames = new Map<string, string>()

interface FileInputProps {
    id?: string
    label: string
    /** The ID of the sent file, empty when there is none. */
    value: string
    fileName?: string
    disabled: boolean
    target: FileTarget
    onChange: (id: string) => void
    /** The upload has started or ended. */
    onBusy?: (busy: boolean) => void
}

/** A parameter that is a file: it is sent once chosen, and the value is its ID. */
export function FileInput({ id, label, value, fileName, disabled, target, onChange, onBusy }: FileInputProps) {
    const [transfer, setTransfer] = useState<Transfer | null>(null)
    const [chosen, setChosen] = useState("")
    const [error, setError] = useState("")
    const abort = useRef<AbortController | null>(null)
    useEffect(() => () => abort.current?.abort(), [])

    const choose = async (file: File) => {
        const problem = fileProblem(file.name, file.size)
        setError(problem ?? "")
        if (problem) return
        const controller = new AbortController()
        abort.current = controller
        setChosen(file.name)
        onBusy?.(true)
        try {
            const sent = await uploadFile(file, target, controller.signal, setTransfer)
            sentNames.set(sent, file.name)
            onChange(sent)
        } catch (err) {
            // The form is gone, and so is its upload.
            if (controller.signal.aborted) return
            setError(uploadErrorMessage(err instanceof Error ? err : undefined))
        }
        setTransfer(null)
        setChosen("")
        onBusy?.(false)
    }

    const name = chosen || fileName || sentNames.get(value) || (value ? "Файл передан" : "")
    return (
        <div className="space-y-1.5">
            <FilePicker id={id} label={label} fileName={name} transfer={transfer} disabled={disabled || transfer !== null} onChoose={(file) => void choose(file)} />
            {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
        </div>
    )
}
