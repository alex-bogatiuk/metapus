/**
 * Loading information registers from files: what the screens show of a job
 * and what the browser checks before it sends a file. The server checks the
 * same and more; these checks only spare the user a long upload.
 */

import type * as Contract from "@/types/generated/http-contracts"

export type RegisterImport = Contract.RegisterImportResponse
export type ImportableRegister = Contract.RegisterimportRegister
export type ImportField = Contract.RegisterimportField

export const MAX_FILE_SIZE = 1 << 30
export const MAX_WORKBOOK_SIZE = 100 << 20

const STATUS_LABELS: Record<string, string> = {
    uploading: "Передаётся",
    queued: "В очереди",
    running: "Выполняется",
    cancel_requested: "Отменяется",
    checked: "Проверено",
    completed: "Загружено",
    failed: "Ошибка",
    cancelled: "Отменено",
    expired: "Не передано",
}

const PHASE_LABELS: Record<string, string> = {
    reading: "чтение файла",
    resolving: "поиск ссылок",
    checking: "проверка",
    applying: "запись",
}

const TERMINAL = new Set(["checked", "completed", "failed", "cancelled", "expired"])

export function statusLabel(status: string): string {
    return STATUS_LABELS[status] ?? status
}

export function phaseLabel(phase: string): string {
    return PHASE_LABELS[phase] ?? phase
}

/** A finished job no longer changes, so its screen stops polling. */
export function isTerminal(status: string): boolean {
    return TERMINAL.has(status)
}

/** The job can still be cancelled: before it ends, and not twice. */
export function isCancellable(status: string): boolean {
    return status === "uploading" || status === "queued" || status === "running"
}

export function statusTone(status: string): "default" | "secondary" | "destructive" | "outline" {
    if (status === "failed") return "destructive"
    if (status === "completed" || status === "checked") return "default"
    if (isTerminal(status)) return "secondary"
    return "outline"
}

export function modeLabel(mode: string, dryRun?: boolean): string {
    const label = mode === "replace" ? "Замещение" : mode === "upsert" ? "Добавление и обновление" : "—"
    return dryRun ? `${label}, проверка` : label
}

/** Why the file cannot be loaded, or undefined when it can be sent. */
export function fileProblem(name: string, size: number): string | undefined {
    const extension = name.slice(name.lastIndexOf(".")).toLowerCase()
    if (![".xlsx", ".csv", ".txt"].includes(extension)) return "Загрузить можно файл XLSX или CSV"
    if (size <= 0) return "Файл пустой"
    if (extension === ".xlsx" && size > MAX_WORKBOOK_SIZE) return "Файл XLSX больше 100 МБ: сохраните его в CSV"
    if (size > MAX_FILE_SIZE) return "Файл больше 1 ГБ"
    return undefined
}

/**
 * Fields the start request still lacks: a required field is filled by a
 * mapped column, by the replace scope, or — for the period — by the period
 * fixed for the whole file.
 */
export function missingFields(fields: ImportField[], mapping: Record<string, string>, scope: Record<string, string>, period: string): ImportField[] {
    const mapped = new Set(Object.values(mapping).filter(Boolean))
    return fields.filter((field) => field.required && !mapped.has(field.column) && !scope[field.column]?.trim()
        && !(field.column === "period" && period.trim()))
}

/** The bytes of the file's n-th chunk. */
export function chunkRange(size: number, chunkSize: number, n: number): [number, number] {
    return [n * chunkSize, Math.min(size, (n + 1) * chunkSize)]
}

export function formatBytes(bytes: number): string {
    if (bytes < 1024) return `${bytes} Б`
    if (bytes < 1 << 20) return `${(bytes / 1024).toFixed(1)} КБ`
    if (bytes < 1 << 30) return `${(bytes / (1 << 20)).toFixed(1)} МБ`
    return `${(bytes / (1 << 30)).toFixed(2)} ГБ`
}
