import { apiFetch, buildListQS } from "./core"
import type { JsonObject } from "@/lib/json-value"
import type { CursorListParams, CursorListResponse } from "@/types/common"
import type { ChangeRegisterRecordRequest } from "@/types/generated/http-contracts"

/** A stored record by the names of its metadata fields; `id` is its key, opaque to the client. */
export type RegisterRow = JsonObject & { id: string }

/** The API path of a register's records; the number of them is at `/count` below it. */
export function registerRecordsPath(key: string): string {
    return `/registers/${key}/records`
}

export const registersApi = {
    list: (key: string, params?: CursorListParams) =>
        apiFetch<CursorListResponse<RegisterRow>>(`${registerRecordsPath(key)}${buildListQS(params)}`),
    /** Adds `record`, replaces `original` with it or, without one, deletes `original`. */
    change: (key: string, change: ChangeRegisterRecordRequest) =>
        apiFetch<void>(`${registerRecordsPath(key)}/changes`, { method: "POST", body: JSON.stringify(change) }),
}
