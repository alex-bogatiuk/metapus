import { z } from "zod"
import type { AutomationAccount, AutomationChannel, AutomationHistoryEntry } from "@/types/automation"
import * as wire from "@/lib/generated/http-contract-schemas"

const accountType = z.enum(["telegram", "email", "webhook", "rocketchat", "slack"])
export const automationAccountSchema = wire.AutomationAccountResponseSchema.transform((value): AutomationAccount => ({
  ...value, accountType: accountType.parse(value.accountType), status: z.enum(["active", "error", "disabled"]).parse(value.status),
  organizationId: value.organizationId ?? null, lastError: value.lastError ?? null, lastSuccessAt: value.lastSuccessAt ?? null,
}))
export const automationChannelSchema = wire.AutomationChannelResponseSchema.transform((value): AutomationChannel => ({
  ...value, accountType: value.accountType === undefined ? undefined : accountType.parse(value.accountType),
}))
export const automationHistorySchema = wire.AutomationHistoryResponseSchema.transform((value): AutomationHistoryEntry => ({
  ...value, status: z.enum(["success", "error", "condition_false", "skipped", "pending"]).parse(value.status),
  aggregateId: value.aggregateId ?? null, aggregateName: value.aggregateName ?? null, channelId: value.channelId ?? null,
  channelName: value.channelName ?? null, accountName: value.accountName ?? null, renderedPayload: value.renderedPayload ?? null,
  errorText: value.errorText ?? null, durationMs: value.durationMs ?? null,
}))
export const subscriberTypeSchema = z.enum(["channel", "user", "role", "doc_field"])

// Keep every wire field, narrowing only the closed enums and identifiers used by the form.
const ruleFields = z.object({
  id: z.uuid(),
  triggerType: z.enum(["entity_event", "scheduled", "incoming_webhook"]),
  reactionType: z.enum(["notify", "webhook_call", "generate_report"]),
  messageFormat: z.enum(["text", "markdown", "html"]),
  organizationId: z.uuid().optional(),
  subscribers: z.array(z.object({
    id: z.uuid(), ruleId: z.uuid(), subscriberType: subscriberTypeSchema,
    channelId: z.uuid().optional(), userId: z.uuid().optional(),
  })),
  reportConfig: z.object({
    executorUserId: z.uuid(), variantId: z.uuid().optional(),
    periodType: z.enum(["today", "yesterday", "current_week", "last_week", "current_month", "last_month", "as_of_now", "custom_days"]),
  }).optional(),
})

const ruleResponse = wire.AutomationRuleResponseSchema.and(ruleFields)
type Subscriber = z.infer<typeof ruleResponse>["subscribers"][number]

function normalizeSubscribers(subscribers: ArrayLike<Subscriber>) {
  return Array.from(subscribers, sub => ({
    ...sub,
    channelId: sub.channelId ?? null, userId: sub.userId ?? null,
    roleName: sub.roleName ?? null, docFieldPath: sub.docFieldPath ?? null,
  }))
}

export const automationRuleSchema = ruleResponse.transform(value => ({
  ...value,
  description: value.description ?? null,
  conditionCel: value.conditionCel ?? null,
  organizationId: value.organizationId ?? null,
  notifSeverity: value.notifSeverity ?? "info",
  lastExecutedAt: value.lastExecutedAt ?? null,
  webhookTokenIssuedAt: value.webhookTokenIssuedAt ?? null,
  reportConfig: value.reportConfig ?? null,
  schedulePeriod: value.schedulePeriod ?? null,
  subscribers: normalizeSubscribers(value.subscribers),
}))
