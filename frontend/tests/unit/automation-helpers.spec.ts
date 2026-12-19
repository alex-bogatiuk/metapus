import { expect, test } from "@playwright/test"
import { ACCOUNT_TYPE_META, getAccountConfigFields, getChannelDestinationFields, getCredentialLabel } from "../../lib/automation-helpers"
import { cleanConfigFields, requiredFieldErrors, updateConfigField } from "../../components/settings/integrations/config-fields"
import type { AccountType } from "../../types/automation"

test("all account types specify credentials and required destinations", () => {
  const types = Object.keys(ACCOUNT_TYPE_META) as AccountType[]
  expect(types.sort()).toEqual(["email", "rocketchat", "slack", "telegram", "webhook"])
  const expected: Record<AccountType, string> = {
    email: "to", rocketchat: "room_id", slack: "channel_id", telegram: "chat_id", webhook: "url",
  }
  for (const type of types) {
    expect(getCredentialLabel(type)).toBeTruthy()
    expect(getChannelDestinationFields(type).filter(field => field.required).map(field => field.key)).toEqual([expected[type]])
  }
  expect(getChannelDestinationFields("webhook").map(field => field.key)).toEqual(["url"])
  expect(getAccountConfigFields("rocketchat").filter(field => field.required).map(field => field.key)).toEqual(["base_url", "user_id"])
  expect(getAccountConfigFields("email").filter(field => field.required).map(field => field.key)).toEqual(["smtp_host", "from"])
})


test("field editing clears only described settings and checks required fields", () => {
  const accountFields = getAccountConfigFields("webhook")
  const original = { auth_type: "header", header_name: "X-Secret", headers: { "X-Extra": "value" }, retryLimit: 7 }
  expect(cleanConfigFields(accountFields, updateConfigField(original, "header_name", ""))).toEqual({
    auth_type: "header", headers: { "X-Extra": "value" }, retryLimit: 7,
  })
  expect(original.header_name).toBe("X-Secret")
  expect(cleanConfigFields(getAccountConfigFields("telegram"), { parse_mode: "", future: false })).toEqual({ future: false })
  expect(requiredFieldErrors(getAccountConfigFields("rocketchat"), { base_url: " " })).toEqual({
    base_url: "Заполните обязательное поле", user_id: "Заполните обязательное поле",
  })
  expect(requiredFieldErrors(getChannelDestinationFields("slack"), {})).toHaveProperty("channel_id")
  expect(requiredFieldErrors(getChannelDestinationFields("rocketchat"), {})).toHaveProperty("room_id")
  expect(requiredFieldErrors(getChannelDestinationFields("telegram"), { chat_id: -123 })).toEqual({})
})
