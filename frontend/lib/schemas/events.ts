import { z } from "zod"
import { NotificationResponseSchema } from "@/lib/generated/http-contract-schemas"
import type { NotificationListResponse, NotificationResponse } from "@/types/notification"

export const notificationSchema: z.ZodType<NotificationResponse> = NotificationResponseSchema.and(z.object({
  id: z.uuid(), userId: z.uuid(),
  severity: z.enum(["info", "warning", "error", "success"]),
}))

export const notificationListSchema: z.ZodType<NotificationListResponse> = z.object({
  items: z.array(notificationSchema),
  unreadCount: z.int().nonnegative(),
})

const count = z.int().nonnegative()
const counts = { processed: count.optional().default(0), success: count.optional().default(0), failed: count.optional().default(0), total: count }
export const batchProgressSchema = z.discriminatedUnion("type", [
  z.object({ type: z.literal("started"), ...counts }),
  z.object({ type: z.literal("progress"), ...counts }),
  z.object({ type: z.literal("completed"), ...counts }),
  z.object({ type: z.literal("cancelled"), ...counts }),
])
