import { apiFetch } from "./core"
import type * as Types from "@/types/generated/http-contracts"

const register = (key: string) => `/registers/information/${encodeURIComponent(key)}`
const job = (id: string) => `/register-imports/${encodeURIComponent(id)}`

/** Background loading of information registers from files. */
export const registerImportsApi = {
    /** Importable registers the user may load. */
    registers: () => apiFetch<Types.ImportableRegistersResponse>("/registers/information"),
    fields: (key: string) => apiFetch<Types.RegisterImportFieldsResponse>(`${register(key)}/import/fields`),
    create: (key: string, data: Types.CreateRegisterImportRequest) =>
        apiFetch<Types.RegisterImportUploadResponse>(`${register(key)}/imports`, { method: "POST", body: JSON.stringify(data) }),
    /** The register's journal, newest first. */
    list: (key: string, offset = 0, limit = 50) =>
        apiFetch<Types.RegisterImportListResponse>(`${register(key)}/imports?offset=${offset}&limit=${limit}`),
    putChunk: (id: string, n: number, data: Types.PutRegisterImportChunkRequest, signal?: AbortSignal) =>
        apiFetch<void>(`${job(id)}/chunks/${n}`, { method: "PUT", body: JSON.stringify(data), signal }),
    preview: (id: string) => apiFetch<Types.RegisterImportPreviewResponse>(`${job(id)}/preview`, { method: "POST" }),
    start: (id: string, data: Types.StartRegisterImportRequest) =>
        apiFetch<void>(`${job(id)}/start`, { method: "POST", body: JSON.stringify(data) }),
    get: (id: string) => apiFetch<Types.RegisterImportResponse>(job(id)),
    errors: (id: string, after = 0, limit = 100) =>
        apiFetch<Types.RegisterImportErrorsResponse>(`${job(id)}/errors?after=${after}&limit=${limit}`),
    cancel: (id: string) => apiFetch<void>(`${job(id)}/cancel`, { method: "POST" }),
}
