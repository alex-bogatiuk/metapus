import { expect, test } from "@playwright/test"
import type { useCatalogForm } from "../../hooks/useCatalogForm"
import type { FieldRule } from "../../hooks/useFormValidation"
import { INITIAL_RULE_STATE, automationRuleFieldRules } from "../../lib/automation-rule-form"
import { INITIAL_COUNTERPARTY_STATE, counterpartyFieldRules } from "../../lib/counterparty-form"
import { integrationCredentialFieldRules, prepareCredentialKeys } from "../../lib/integrations/account-settings"
import { integrationPoolFieldRules } from "../../lib/integrations/pool-form-rules"
import definitions from "../fixtures/integration-providers.json"

function errorsFor<T>(rules: FieldRule<T>[], state: T) {
  return Object.fromEntries(rules.flatMap(rule => {
    const error = rule.validate(state)
    return error ? [[rule.field, error]] : []
  }))
}

test("the counterparty name rule checks blank and whitespace-only names", () => {
  for (const name of ["", " "]) {
    expect(errorsFor(counterpartyFieldRules, { ...INITIAL_COUNTERPARTY_STATE, name })).toEqual({ name: "Укажите наименование" })
  }
  expect(errorsFor(counterpartyFieldRules, { ...INITIAL_COUNTERPARTY_STATE, name: "Компания" })).toEqual({})
})

test("automation validation preserves trigger, action, report and subscriber messages at their fields", () => {
  const valid = { ...INITIAL_RULE_STATE, name: "Правило", eventType: "posted", subscribers: [{
    subscriberType: "role" as const, roleName: "admin", deliveryMethod: "push" as const, displayName: "admin",
  }] }
  expect(errorsFor(automationRuleFieldRules, valid)).toEqual({})
  expect(errorsFor(automationRuleFieldRules, { ...valid, name: "", subscribers: [] })).toEqual({
    name: "Укажите наименование", subscribers: "Добавьте хотя бы одного подписчика",
  })
  expect(errorsFor(automationRuleFieldRules, { ...valid, triggerType: "scheduled", cronExpression: "", eventType: "" }))
    .toEqual({ cronExpression: "Настройте расписание" })
  expect(errorsFor(automationRuleFieldRules, { ...valid, triggerType: "entity_event", eventType: "" }))
    .toEqual({ eventType: "Укажите событие" })
  expect(errorsFor(automationRuleFieldRules, { ...valid, triggerType: "business_event", eventType: "" }))
    .toEqual({ eventType: "Укажите тип события" })
  expect(automationRuleFieldRules.find(rule => rule.field === "reactionType")?.validate({
    ...valid, reactionType: "" as typeof valid.reactionType,
  })).toBe("Укажите тип действия")
  const report = { ...valid, reactionType: "generate_report", reportPeriodType: "custom_days" } as const
  expect(errorsFor(automationRuleFieldRules, { ...report, reportDatasetKey: "", reportCustomDays: 0 })).toEqual({
    reportDatasetKey: "Выберите набор данных для отчёта", reportCustomDays: "Укажите количество дней для периода",
  })
  expect(errorsFor(automationRuleFieldRules, { ...report, reportDatasetKey: "orders", reportCustomDays: 1 })).toEqual({})
})

test("pool validation points to the missing selection, name or membership", () => {
  const rules = integrationPoolFieldRules(definitions.providers, true)
  const state = { kind: "rpc", provider: "alchemy", name: "Pool", isActive: true, accountIds: ["id"] }
  expect(errorsFor(rules, state)).toEqual({})
  expect(errorsFor(rules, { ...state, kind: "", provider: "" })).toEqual({ kind: "Выберите назначение и провайдера." })
  expect(errorsFor(rules, { ...state, provider: "" })).toEqual({ provider: "Выберите назначение и провайдера." })
  expect(errorsFor(rules, { ...state, name: " ", accountIds: [] })).toEqual({
    name: "Укажите наименование", accountIds: "Добавьте аккаунты или отключите пул",
  })
  expect(errorsFor(rules, { ...state, isActive: false, accountIds: [] })).toEqual({})
})

test("credential rules use the prepared errors for each key and skip existing credentials when keeping or deleting them", () => {
  const provider = "alchemy"
  const keys = [{ name: "default", value: "https://unsupported.example/key" }]
  const options = { providers: definitions.providers, secretDraft: { provider, keys } }
  const ruleSets = [
    integrationCredentialFieldRules({ ...options, isNew: true, replacing: false }),
    integrationCredentialFieldRules({ ...options, isNew: false, replacing: true }),
  ]
  for (const rules of ruleSets) {
    expect(rules.every(rule => rule.trigger === "submit")).toBe(true)
    const errors = errorsFor(rules, { provider })
    expect(errors).toHaveProperty("key-value-0")
    expect(errors).toEqual(prepareCredentialKeys(provider, keys, definitions.providers).errors)
  }
  expect(integrationCredentialFieldRules({ ...options, isNew: false, replacing: false })).toEqual([])
  const valid = integrationCredentialFieldRules({
    ...options, isNew: false, replacing: true, secretDraft: { provider, keys: [{ name: "default", value: "valid-test-key" }] },
  })
  expect(errorsFor(valid, { provider })).toEqual({})
})

// @ts-expect-error Catalog forms accept only fieldRules for validation.
export type LegacyCatalogValidation = Parameters<typeof useCatalogForm>[0]["validate"]
