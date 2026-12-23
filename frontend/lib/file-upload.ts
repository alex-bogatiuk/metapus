/**
 * Sending a file to the server in parts with their checksums, for every
 * screen that hands a file to a background job, and what the browser checks
 * before that. The server checks the same and more; these checks only spare
 * the user a long upload.
 */

import { ApiError } from "@/lib/api/core"
import { Sha256, sha256Hex } from "@/lib/api/sha256"
import type { CreateFileRequest, FileUploadResponse, PutFileChunkRequest } from "@/types/generated/http-contracts"

export const MAX_FILE_SIZE = 1 << 30
export const MAX_WORKBOOK_SIZE = 100 << 20
const HASH_PART = 8 << 20
const FAILED = "Не удалось передать файл"

/** The routes that take the file. */
export interface FileTarget {
    create: (data: CreateFileRequest) => Promise<FileUploadResponse>
    putChunk: (id: string, n: number, data: PutFileChunkRequest, signal?: AbortSignal) => Promise<void>
}

export interface Transfer {
    label: string
    done: number
    total: number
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

/** The blob's content in base64, as the chunk routes take it. */
function readBase64(blob: Blob): Promise<string> {
    return new Promise((resolve, reject) => {
        const reader = new FileReader()
        reader.onload = () => {
            const url = String(reader.result ?? "")
            resolve(url.slice(url.indexOf(",") + 1))
        }
        reader.onerror = () => reject(reader.error)
        reader.readAsDataURL(blob)
    })
}

/** What the user reads of a failed upload or of a request about its file. */
export function uploadErrorMessage(err: Error | undefined): string {
    if (err instanceof ApiError) return err.parsedBody?.message ?? `Ошибка ${err.status}`
    return err?.message || FAILED
}

/** Sends the file and returns its ID on the server; an aborted signal rejects. */
export async function uploadFile(file: File, target: FileTarget, signal: AbortSignal, report: (transfer: Transfer) => void): Promise<string> {
    const step = (label: string) => (done: number) => report({ label, done, total: file.size })
    const hashed = step("Подсчёт контрольной суммы")
    hashed(0)
    const hash = new Sha256()
    for (let offset = 0; offset < file.size; offset += HASH_PART) {
        hash.update(new Uint8Array(await file.slice(offset, offset + HASH_PART).arrayBuffer()))
        signal.throwIfAborted()
        hashed(Math.min(file.size, offset + HASH_PART))
    }
    const upload = await target.create({ fileName: file.name, size: file.size, sha256: hash.hex() })
    const sent = step("Передача файла")
    sent(0)
    for (let n = 0; n < upload.chunks; n++) {
        signal.throwIfAborted()
        const [from, to] = chunkRange(file.size, upload.chunkSize, n)
        const part = file.slice(from, to)
        const bytes = new Uint8Array(await part.arrayBuffer())
        await target.putChunk(upload.id, n, { content: await readBase64(part), sha256: sha256Hex(bytes) }, signal)
        sent(to)
    }
    signal.throwIfAborted()
    return upload.id
}
