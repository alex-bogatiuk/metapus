import { z } from "zod"

export const settingsSectionSchemas = {
  /** The IANA timezone that names the tenant's calendar day. */
  general: z.object({ timezone: z.string() }).strict(),
  exchangeRates: z.object({ sourceId: z.uuid().nullable() }).strict(),
  /** Number of documents processed in parallel during batch operations. */
  performance: z.object({ batchConcurrency: z.int().min(1).max(10) }).strict(),
  /** The last closed day (YYYY-MM-DD in the tenant timezone), "" when none. */
  periodLock: z.object({ date: z.string().regex(/^(\d{4}-\d{2}-\d{2})?$/) }).strict(),
}
export const systemSettingsSchema = z.object({ ...settingsSectionSchemas, version: z.int(), updatedAt: z.string() })
export type SettingsSection = keyof typeof settingsSectionSchemas
export type SettingValue = string | number | boolean | null
