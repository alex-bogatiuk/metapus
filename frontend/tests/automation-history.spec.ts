import { expect, test } from "@playwright/test"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const entry = (id: string, ruleName: string, fields: object) => ({
  id, ruleId: ids.user, ruleName, eventType: "posted", status: "error", errorText: "failed", createdAt: "2026-01-01T00:00:00Z", ...fields,
})

test("offers to repeat only a channel delivery and explains why the others cannot be repeated", async ({ page }) => {
  await installSession(page, admin)
  const replays: string[] = []
  await page.route("**/api/v1/**", async route => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/auth/me/permissions") return json(route, { items: ["system:admin"] })
    if (path.endsWith("/replay")) {
      replays.push(path)
      return json(route, { id: ids.merchant, status: "queued" })
    }
    if (path === "/api/v1/system/automation-history/stats") return json(route, { total: 3, byStatus: { error: 3 } })
    if (path === "/api/v1/system/automation-history") return json(route, { total: 3, items: [
      entry(ids.merchant, "Channel rule", { channelId: ids.address, channelName: "Slack", renderedPayload: "message" }),
      entry(ids.wallet, "Internal rule", { renderedPayload: "message" }),
      entry(ids.network, "Empty rule", { channelId: ids.address, channelName: "Slack" }),
    ] })
    if (/\/system\/automation-(accounts|channels|rules)$/.test(path)) return json(route, [])
    return json(route, commonAPIResponse(path, admin) ?? { items: [] })
  })
  await page.goto("/admin", { waitUntil: "domcontentloaded" })
  await page.getByRole("button", { name: /Интеграции и автоматизации/ }).click()
  await page.getByRole("tab", { name: /Журнал/ }).click()

  const dialog = page.getByRole("dialog")
  const repeat = dialog.getByRole("button", { name: "Повторить отправку" })
  for (const [rule, reason] of [["Internal rule", "только отправку в канал"], ["Empty rule", "нет текста сообщения"]]) {
    await page.getByRole("row", { name: new RegExp(rule) }).click()
    await expect(repeat).toBeDisabled()
    await expect(repeat).toHaveAccessibleDescription(new RegExp(reason))
    await expect(dialog.getByText(new RegExp(reason))).toBeVisible()
    await dialog.getByRole("button", { name: "Закрыть" }).click()
  }

  await page.getByRole("row", { name: /Channel rule/ }).click()
  await repeat.click()
  await expect(dialog).toHaveCount(0)
  expect(replays).toEqual([`/api/v1/system/automation-history/${ids.merchant}/replay`])
})
