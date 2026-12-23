"use client"

/**
 * RegisterImportDialog sends a file to the background loading of an
 * information register (загрузка регистра сведений). The file goes up in
 * parts with their checksums; the server reads its headers and suggests a
 * mapping; the user corrects it, chooses the mode and starts the job, which
 * runs in the worker. The dialog closes at the start: the job's own page
 * shows its progress, and the author is notified when it ends.
 */

import { useCallback, useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from "@/components/ui/dialog"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { FilePicker } from "@/components/shared/file-input"
import { api } from "@/lib/api"
import { uploadErrorMessage, uploadFile, type Transfer } from "@/lib/file-upload"
import {
    fileProblem,
    missingFields,
    type ImportableRegister,
    type ImportField,
} from "@/lib/register-import"
import type * as Contract from "@/types/generated/http-contracts"

type Preview = Contract.RegisterImportPreviewResponse

const SKIP = "__skip"

interface RegisterImportDialogProps {
    open: boolean
    onOpenChange: (open: boolean) => void
    register: ImportableRegister
    /** Called with the job's ID once it is queued. */
    onStarted: (id: string) => void
}

function fieldLabel(field: ImportField): string {
    return `${field.label}${field.required ? " *" : ""}`
}

export function RegisterImportDialog({ open, onOpenChange, register, onStarted }: RegisterImportDialogProps) {
    const [fields, setFields] = useState<ImportField[]>([])
    const [transfer, setTransfer] = useState<Transfer | null>(null)
    const [fileName, setFileName] = useState("")
    const [preview, setPreview] = useState<Preview | null>(null)
    const [mapping, setMapping] = useState<Record<string, string>>({})
    const [mode, setMode] = useState<"upsert" | "replace">("upsert")
    const [scope, setScope] = useState<Record<string, string>>({})
    const [period, setPeriod] = useState("")
    const [busy, setBusy] = useState(false)
    // The job uploaded but not started: closing the dialog cancels it.
    const pending = useRef<string | null>(null)
    const abort = useRef<AbortController | null>(null)

    useEffect(() => {
        if (!open) return
        let current = true
        api.registerImports.fields(register.key)
            .then((answer) => { if (current) setFields(answer.columns) })
            .catch((err) => toast.error(uploadErrorMessage(err)))
        return () => { current = false }
    }, [open, register.key])

    const discard = useCallback(() => {
        abort.current?.abort()
        abort.current = null
        const id = pending.current
        pending.current = null
        if (id) void api.registerImports.cancel(id).catch(() => undefined)
    }, [])

    const reset = useCallback(() => {
        discard()
        setTransfer(null)
        setFileName("")
        setPreview(null)
        setMapping({})
        setMode("upsert")
        setScope({})
        setPeriod("")
        setBusy(false)
    }, [discard])

    // An unmounted dialog leaves no upload running.
    useEffect(() => discard, [discard])

    const close = (next: boolean) => {
        if (!next) reset()
        onOpenChange(next)
    }

    const choose = async (file: File) => {
        const problem = fileProblem(file.name, file.size)
        if (problem) {
            toast.error(problem)
            return
        }
        reset()
        const controller = new AbortController()
        abort.current = controller
        setFileName(file.name)
        setBusy(true)
        try {
            const id = await uploadFile(file, {
                create: async (data) => {
                    const upload = await api.registerImports.create(register.key, data)
                    pending.current = upload.id
                    return upload
                },
                putChunk: api.registerImports.putChunk,
            }, controller.signal, setTransfer)
            setTransfer({ label: "Чтение заголовков", done: file.size, total: file.size })
            const answer = await api.registerImports.preview(id)
            controller.signal.throwIfAborted()
            setPreview(answer)
            setMapping(answer.mapping)
            setTransfer(null)
            setBusy(false)
        } catch (err) {
            // Closing the dialog aborts the upload and resets it already.
            if (controller.signal.aborted) return
            toast.error(uploadErrorMessage(err instanceof Error ? err : undefined))
            discard()
            setTransfer(null)
            setFileName("")
            setBusy(false)
        }
    }

    const periodic = register.periodicity !== "none"
    const dimensions = fields.filter((field) => field.dimension)
    const filledScope = Object.fromEntries(Object.entries(scope).map(([k, v]) => [k, v.trim()]).filter(([, v]) => v))
    const activeScope = mode === "replace" ? filledScope : {}
    const missing = preview ? missingFields(fields, mapping, activeScope, period) : []
    const scopeMissing = mode === "replace" && Object.keys(filledScope).length === 0
    const periodMissing = mode === "replace" && periodic && !period.trim()
    const ready = !!preview && !busy && missing.length === 0 && !scopeMissing && !periodMissing

    const start = async (dryRun: boolean) => {
        const id = pending.current
        if (!id || !ready) return
        setBusy(true)
        try {
            const chosen = Object.fromEntries(Object.entries(mapping).filter(([, column]) => column))
            await api.registerImports.start(id, {
                mapping: chosen,
                mode,
                ...(mode === "replace" ? { scope: filledScope } : {}),
                ...(period.trim() ? { period: period.trim() } : {}),
                ...(dryRun ? { dryRun: true } : {}),
            })
            pending.current = null
            toast.success(dryRun ? "Проверка файла поставлена в очередь" : "Загрузка поставлена в очередь")
            onStarted(id)
            close(false)
        } catch (err) {
            toast.error(uploadErrorMessage(err instanceof Error ? err : undefined))
            setBusy(false)
        }
    }

    const taken = new Set(Object.values(mapping).filter(Boolean))
    const sample = (index: number) =>
        (preview?.rows ?? []).slice(0, 3).map((row) => row[index]).filter(Boolean).join(", ")

    return (
        <Dialog open={open} onOpenChange={close}>
            <DialogContent className="max-w-3xl">
                <DialogHeader>
                    <DialogTitle>Загрузка из файла: {register.label}</DialogTitle>
                    <DialogDescription>
                        CSV до 1 ГБ или XLSX до 100 МБ, первая строка — заголовки колонок. Ссылки ищутся по коду или наименованию.
                        Загрузка идёт в фоне: окно можно закрыть после запуска.
                    </DialogDescription>
                </DialogHeader>

                <div className="space-y-4">
                    <FilePicker label="Файл для загрузки" fileName={fileName} transfer={transfer} disabled={busy} onChoose={(file) => void choose(file)} />

                    {preview && (
                        <ScrollArea className="max-h-64 rounded-md border">
                            <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_220px] gap-x-3 gap-y-1 p-3 text-sm">
                                <div className="text-xs font-medium text-muted-foreground">Колонка файла</div>
                                <div className="text-xs font-medium text-muted-foreground">Значения</div>
                                <div className="text-xs font-medium text-muted-foreground">Поле регистра</div>
                                {preview.headers.map((header, index) => (
                                    <div key={`${header}-${index}`} className="contents">
                                        <div className="truncate py-1.5">{header}</div>
                                        <div className="truncate py-1.5 text-muted-foreground">{sample(index)}</div>
                                        <Select
                                            value={mapping[header] || SKIP}
                                            onValueChange={(value) => setMapping((m) => ({ ...m, [header]: value === SKIP ? "" : value }))}
                                        >
                                            <SelectTrigger className="h-8 text-sm" aria-label={`Поле для колонки «${header}»`}><SelectValue /></SelectTrigger>
                                            <SelectContent>
                                                <SelectItem value={SKIP}>Не загружать</SelectItem>
                                                {fields.map((field) => (
                                                    <SelectItem
                                                        key={field.column}
                                                        value={field.column}
                                                        disabled={taken.has(field.column) && mapping[header] !== field.column}
                                                    >
                                                        {fieldLabel(field)}
                                                    </SelectItem>
                                                ))}
                                            </SelectContent>
                                        </Select>
                                    </div>
                                ))}
                            </div>
                        </ScrollArea>
                    )}

                    {preview && (
                        <div className="grid gap-4 sm:grid-cols-2">
                            <RadioGroup value={mode} onValueChange={(value) => setMode(value as "upsert" | "replace")} aria-label="Режим загрузки">
                                <div className="flex items-start gap-2">
                                    <RadioGroupItem id="register-import-upsert" value="upsert" />
                                    <Label htmlFor="register-import-upsert" className="text-sm font-normal leading-snug">
                                        Добавить и обновить
                                        <span className="block text-xs text-muted-foreground">Записи из файла заменяют записи с теми же измерениями, остальные остаются</span>
                                    </Label>
                                </div>
                                <div className="flex items-start gap-2">
                                    <RadioGroupItem id="register-import-replace" value="replace" disabled={dimensions.length === 0} />
                                    <Label htmlFor="register-import-replace" className="text-sm font-normal leading-snug">
                                        Заместить в области
                                        <span className="block text-xs text-muted-foreground">Записи области, которых нет в файле, удаляются</span>
                                    </Label>
                                </div>
                            </RadioGroup>

                            <div className="space-y-2">
                                {mode === "replace" && dimensions.map((field) => (
                                    <div key={field.column} className="space-y-1">
                                        <Label htmlFor={`register-import-scope-${field.column}`} className="text-xs">{field.label}</Label>
                                        <Input
                                            id={`register-import-scope-${field.column}`}
                                            className="h-8"
                                            placeholder={field.refKey ? "Код или наименование" : "Значение"}
                                            value={scope[field.column] ?? ""}
                                            onChange={(e) => setScope((s) => ({ ...s, [field.column]: e.target.value }))}
                                        />
                                    </div>
                                ))}
                                {periodic && (
                                    <div className="space-y-1">
                                        <Label htmlFor="register-import-period" className="text-xs">
                                            Период{mode === "replace" ? " *" : " для всех строк"}
                                        </Label>
                                        <Input
                                            id="register-import-period"
                                            className="h-8"
                                            placeholder={register.periodicity === "second" ? "ДД.ММ.ГГГГ или ДД.ММ.ГГГГ чч:мм:сс" : "ДД.ММ.ГГГГ"}
                                            value={period}
                                            onChange={(e) => setPeriod(e.target.value)}
                                        />
                                    </div>
                                )}
                            </div>
                        </div>
                    )}

                    {preview && (missing.length > 0 || scopeMissing || periodMissing) && (
                        <p className="text-sm text-destructive">
                            {missing.length > 0 && `Не сопоставлены обязательные поля: ${missing.map((field) => field.label).join(", ")}. `}
                            {scopeMissing && "Укажите хотя бы одно измерение области замещения. "}
                            {periodMissing && "Укажите период замещения."}
                        </p>
                    )}
                </div>

                <DialogFooter>
                    <Button variant="ghost" onClick={() => close(false)}>Отмена</Button>
                    <Button variant="outline" disabled={!ready} onClick={() => void start(true)}>Проверить</Button>
                    <Button disabled={!ready} onClick={() => void start(false)}>Загрузить</Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    )
}
