import { apiFetch } from "./core"
import { jsonObjectSchema, type JsonObject } from "@/lib/json-value"
import { metadataFieldSchema } from "@/lib/schemas/metadata"
import type * as Wire from "@/types/generated/http-contracts"

const path = "/settings/configuration"

function parse(group: Wire.SettingsGroupResponse) {
  return {
    ...group,
    fields: group.fields.map((field) => metadataFieldSchema.parse(field)),
    values: jsonObjectSchema.parse(group.values),
  }
}

/** The settings the configuration declares (settings.Group on the server). */
export const settingsGroupsApi = {
  list: async () => (await apiFetch<Wire.SettingsGroupListResponse>(path)).map(parse),
  update: async (key: string, values: JsonObject, version: number) => {
    const body: Wire.UpdateSettingsGroupRequest = { values, version }
    return parse(await apiFetch<Wire.SettingsGroupResponse>(`${path}/${encodeURIComponent(key)}`, {
      method: "PUT",
      body: JSON.stringify(body),
    }))
  },
}

export type SettingsGroup = ReturnType<typeof parse>
