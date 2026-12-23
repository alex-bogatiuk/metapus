import { apiFetch } from "./core"
import type { JsonObject } from "@/lib/json-value"
import { metadataFieldSchema } from "@/lib/schemas/metadata"
import type * as Wire from "@/types/generated/http-contracts"

const item = (key: string) => `/processings/${encodeURIComponent(key)}`
const command = (key: string, name: string) => `${item(key)}/commands/${encodeURIComponent(name)}`
const job = (key: string, name: string, id: string) => `${command(key, name)}/jobs/${encodeURIComponent(id)}`
const fields = (items: Wire.MetadataFieldDef[]) => items.map(field => metadataFieldSchema.parse(field))

export const processingsApi = {
    list: () => apiFetch<Wire.ProcessingListResponse>("/processings"),
    async metadata(key: string) {
        const meta = await apiFetch<Wire.ProcessingMetadataResponse>(item(key))
        return {
            ...meta, fields: fields(meta.fields),
            tableParts: meta.tableParts.map(part => ({ ...part, columns: fields(part.columns) })),
        }
    },
    preview: (key: string, name: string, params: JsonObject) =>
        apiFetch<Wire.ProcessingResultResponse>(`${command(key, name)}/preview`, { method: "POST", body: JSON.stringify(params) }),
    run: (key: string, name: string, params: JsonObject) =>
        apiFetch<Wire.ProcessingRunResponse>(`${command(key, name)}/run`, { method: "POST", body: JSON.stringify(params) }),
    jobs: (key: string, offset: number, limit: number) =>
        apiFetch<Wire.ProcessingJobsResponse>(`${item(key)}/jobs?offset=${offset}&limit=${limit}`),
    status: (key: string, name: string, id: string) => apiFetch<Wire.ProcessingJobResponse>(job(key, name, id)),
    parameters: (key: string, name: string, id: string) =>
        apiFetch<Wire.ProcessingJobParametersResponse>(`${job(key, name, id)}/parameters`),
    errors: (key: string, name: string, id: string, after: number) =>
        apiFetch<Wire.ProcessingErrorsResponse>(`${job(key, name, id)}/errors?after=${after}&limit=100`),
    cancel: (key: string, name: string, id: string) =>
        apiFetch<void>(`${job(key, name, id)}/cancel`, { method: "POST" }),
}

export type ProcessingMetadata = Awaited<ReturnType<typeof processingsApi.metadata>>
