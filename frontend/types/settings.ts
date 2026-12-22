import type { z } from "zod"
import type { systemSettingsSchema } from "@/lib/schemas/settings"

/** The tenant's system settings; an organization's own ones are in catalog.ts. */
export type SystemSettings = z.infer<typeof systemSettingsSchema>
