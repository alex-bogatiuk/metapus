import { expect, test } from "@playwright/test"
import { INITIAL_RULE_STATE, mapRuleFromResponse, mapRuleToCreate, mapRuleToUpdate, mapTriggerChange, webhookAddress } from "../../lib/automation-rule-form"
import { automationRuleSchema } from "../../lib/schemas/automation"
import { ids } from "../helpers"

test("incoming webhook normalizes event and entities and excludes credentials from form state and save", () => {
  const state = { ...INITIAL_RULE_STATE, name: "Incoming", triggerType: "incoming_webhook" as const,
    eventType: "posted", targetEntities: ["document"], conditionCel: "doc.alert == 'firing'", actionTemplate: "{{ json .doc }}" }
  const request = mapRuleToCreate(state)
  expect(request).toMatchObject({ triggerType: "incoming_webhook", eventType: "incoming_webhook", targetEntities: [], conditionCel: state.conditionCel, actionTemplate: state.actionTemplate })
  const response = automationRuleSchema.parse({ ...request, id: ids.wallet, eventType: "posted", targetEntities: ["document"],
    executionCount: 0, errorCount: 0, deletionMark: false, version: 3, createdAt: "2026-01-01T00:00:00Z", updatedAt: "2026-01-01T00:00:00Z",
    webhookTokenIssuedAt: "2026-02-01T00:00:00Z" })
  const form = mapRuleFromResponse(response)
  expect(form).toMatchObject({ triggerType: "incoming_webhook", eventType: "incoming_webhook", targetEntities: [], conditionCel: state.conditionCel, actionTemplate: state.actionTemplate, version: 3 })
  expect(form).not.toHaveProperty("webhookTokenIssuedAt")
  expect(mapRuleToCreate(form)).toEqual(request)
  expect(mapRuleToCreate(form)).not.toHaveProperty("webhookTokenIssuedAt")
})


test("trigger changes preserve custom expressions and reset incompatible settings", () => {
  const initial = { ...INITIAL_RULE_STATE, reactionType: "generate_report" as const, reportDatasetKey: "journal", subscribers: [
    { subscriberType: "doc_field" as const, docFieldPath: "createdBy", deliveryMethod: "push" },
    { subscriberType: "channel" as const, channelId: ids.address, deliveryMethod: "push" },
  ] }
  const webhook = { ...initial, ...mapTriggerChange(initial, "incoming_webhook") }
  expect(webhook).toMatchObject({ triggerType: "incoming_webhook", eventType: "incoming_webhook", conditionCel: "", actionTemplate: "{{ json .doc }}", reactionType: "notify", reportDatasetKey: "" })
  expect(webhook.subscribers).toEqual([initial.subscribers[1]])
  expect(mapTriggerChange(initial, "scheduled").subscribers).toEqual([initial.subscribers[1]])
  expect({ ...webhook, ...mapTriggerChange(webhook, "entity_event") }).toMatchObject({ conditionCel: "", actionTemplate: INITIAL_RULE_STATE.actionTemplate, eventType: "posted" })
  const custom = { ...INITIAL_RULE_STATE, conditionCel: "doc.status == 'firing'", actionTemplate: "{{ .doc.status }}" }
  const customWebhook = { ...custom, ...mapTriggerChange(custom, "incoming_webhook") }
  expect(customWebhook.conditionCel).toBe(custom.conditionCel)
  expect(customWebhook.actionTemplate).toBe(custom.actionTemplate)
  expect({ ...customWebhook, ...mapTriggerChange(customWebhook, "entity_event") }).toMatchObject({ eventType: "posted", conditionCel: custom.conditionCel, actionTemplate: custom.actionTemplate })
})

test("switching to incoming webhook gives the same form state as reading the saved rule", () => {
  for (const [triggerType, eventType, reactionType] of [
    ["entity_event", "posted", "generate_report"],
    ["scheduled", "cron:0 30 12 * * *", "generate_report"],
    ["entity_event", "posted", "notify"], // retained settings from a previously selected report
  ] as const) {
    const source = automationRuleSchema.parse({
      ...mapRuleToCreate({ ...INITIAL_RULE_STATE, name: "Report", description: "Test rule" }),
      id: ids.wallet, triggerType, eventType, targetEntities: ["document"], reactionType,
      conditionCel: triggerType === "scheduled" ? undefined : "doc.totalAmount > 100",
      organizationId: ids.merchant,
      reportConfig: { extraFilters: { ids: [ids.token], active: true }, executorUserId: ids.user, datasetKey: "journal", variantId: ids.token, periodType: "custom_days", customDays: 31, timezone: "UTC", includeEmptyReport: true },
      subscribers: [
        { id: ids.token, ruleId: ids.wallet, subscriberType: "channel", channelId: ids.address, channelName: "Test channel", deliveryMethod: "push", idx: 1 },
        { id: ids.merchant, ruleId: ids.wallet, subscriberType: "doc_field", docFieldPath: "createdBy", deliveryMethod: "push", idx: 2 },
      ],
      executionCount: 0, errorCount: 0, deletionMark: false, version: 3,
      createdAt: "2026-01-01T00:00:00Z", updatedAt: "2026-01-01T00:00:00Z",
    })
    const initial = mapRuleFromResponse(source)
    const unchanged = mapRuleToUpdate(initial)
    expect(unchanged.organizationId).toBe(ids.merchant)
    if (reactionType === "generate_report") {
      expect(unchanged.reportConfig?.extraFilters).toEqual({ ids: [ids.token], active: true })
      expect(unchanged.reportConfig).not.toHaveProperty("executorUserId")
    }
    const changed = { ...initial, ...mapTriggerChange(initial, "incoming_webhook") }
    const request = mapRuleToUpdate(changed)
    // The Go response omits nil pointers, including subscriber targets.
    const saved = mapRuleFromResponse(automationRuleSchema.parse(JSON.parse(JSON.stringify({
      ...source, ...request, version: request.version + 1, reportConfig: request.reportConfig,
      subscribers: request.subscribers.map(sub => ({ ...sub, id: ids.token, ruleId: ids.wallet, channelName: "Test channel" })),
    }, (_, value) => value === null ? undefined : value))))
    expect({ ...changed, version: saved.version }, `${triggerType}/${reactionType}`).toStrictEqual(saved)
  }
})


test("the untouched default text follows the trigger", () => {
  const scheduled = { ...INITIAL_RULE_STATE, ...mapTriggerChange(INITIAL_RULE_STATE, "scheduled") }
  expect(scheduled.actionTemplate).toBe("{{ .doc.ruleName }}: {{ .doc.date }} {{ .doc.time }}")
  const webhook = { ...scheduled, ...mapTriggerChange(scheduled, "incoming_webhook") }
  expect(webhook.actionTemplate).toBe("{{ json .doc }}")
  expect(mapTriggerChange(webhook, "scheduled").actionTemplate).toBe(scheduled.actionTemplate)
  expect(mapTriggerChange(scheduled, "entity_event").actionTemplate).toBe(INITIAL_RULE_STATE.actionTemplate)
  expect(mapTriggerChange({ ...scheduled, actionTemplate: "Own text" }, "entity_event")).not.toHaveProperty("actionTemplate")
})

test("only a scheduled rule saves the days of its schedule", () => {
  const schedulePeriod = { startDate: "2026-12-20", everyDays: 2 }
  const scheduled = { ...INITIAL_RULE_STATE, name: "Schedule", triggerType: "scheduled" as const, schedulePeriod }
  expect(mapRuleToCreate(scheduled).schedulePeriod).toEqual(schedulePeriod)
  expect(mapRuleToCreate({ ...scheduled, triggerType: "entity_event" }).schedulePeriod).toBeUndefined()
  expect(mapTriggerChange(scheduled, "entity_event").schedulePeriod).toBeNull()
})

test("webhook addresses use the API origin and the current tenant", () => {
  const origin = "https://erp.example.com"
  const suffix = `/hooks/automations/${ids.merchant}/${ids.wallet}`
  expect(webhookAddress("/api/v1/", origin, ids.merchant, ids.wallet)).toBe(`${origin}/api/v1${suffix}`)
  expect(webhookAddress("https://api.example.com/prefix/api/v1/", origin, ids.merchant, ids.wallet)).toBe(`https://api.example.com/prefix/api/v1${suffix}`)
  expect(webhookAddress("/api/v1", origin, "", ids.wallet)).toBeNull()
  expect(webhookAddress("/api/v1", origin, ids.merchant)).toBeNull()
})
