import { apiFetch, apiFetchBlob } from "./core"
import type { FileTarget } from "@/lib/file-upload"
import type * as Wire from "@/types/generated/http-contracts"

const file = (objectPath: string, id: string) => `${objectPath}/files/${encodeURIComponent(id)}`

/** Files kept with a catalog item or a document; objectPath is /catalog/<route>/<id> or /document/<route>/<id>. */
export const objectFilesApi = {
    list: (objectPath: string) => apiFetch<Wire.AttachmentListResponse>(`${objectPath}/files`),
    /** Makes a finished upload a file of the object. */
    attach: (objectPath: string, uploadId: string) =>
        apiFetch<Wire.AttachmentResponse>(`${objectPath}/files`, { method: "POST", body: JSON.stringify({ uploadId } satisfies Wire.AttachFileRequest) }),
    remove: (objectPath: string, id: string) => apiFetch<Wire.AttachmentResponse>(file(objectPath, id), { method: "DELETE" }),
    restore: (objectPath: string, id: string) => apiFetch<Wire.AttachmentResponse>(`${file(objectPath, id)}/restore`, { method: "POST" }),
    content: async (objectPath: string, id: string) => (await apiFetchBlob(`${file(objectPath, id)}/content`)).blob,
    uploadTarget: (objectPath: string): FileTarget => ({
        create: (data) => apiFetch<Wire.FileUploadResponse>(`${objectPath}/files/uploads`, { method: "POST", body: JSON.stringify(data) }),
        putChunk: (id, n, data, signal) =>
            apiFetch<void>(`${objectPath}/files/uploads/${encodeURIComponent(id)}/chunks/${n}`, { method: "PUT", body: JSON.stringify(data), signal }),
    }),
}
