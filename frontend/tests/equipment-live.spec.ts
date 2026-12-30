import { expect, test, type Page } from "@playwright/test"

/**
 * Reproducible full-stack E2E test against a real isolated Metapus stack
 * (PostgreSQL + Go API + Worker + Frontend + real Metapus Agent on emulator).
 *
 * Opt-in via EQUIPMENT_LIVE_E2E=1 so mocked CI runs stay fast and self-contained.
 * Expected environment variables (all from an isolated test stand):
 *   EQUIPMENT_LIVE_E2E=1
 *   EQUIPMENT_LIVE_UI_URL (e.g. http://127.0.0.1:13681)
 *   EQUIPMENT_LIVE_OPERATOR_EMAIL
 *   EQUIPMENT_LIVE_OPERATOR_PASSWORD
 *   EQUIPMENT_LIVE_SECOND_EMAIL
 *   EQUIPMENT_LIVE_SECOND_PASSWORD
 *   EQUIPMENT_LIVE_OUTSIDER_EMAIL
 *   EQUIPMENT_LIVE_OUTSIDER_PASSWORD
 *   EQUIPMENT_LIVE_WORKPLACE_CODE
 */
const liveEnabled = process.env.EQUIPMENT_LIVE_E2E === "1"

test.describe("E06 Live Full-Stack Equipment Scenario", () => {
  test.skip(!liveEnabled, "Set EQUIPMENT_LIVE_E2E=1 with an isolated Metapus + Agent stand to run live E2E")

  test("operator launches check, closes tab before completion, reopens saved result, second user opens on tablet, outsider denied", async ({ browser }) => {
    const uiUrl = process.env.EQUIPMENT_LIVE_UI_URL || "http://127.0.0.1:13681"
    const opEmail = process.env.EQUIPMENT_LIVE_OPERATOR_EMAIL || ""
    const opPassword = process.env.EQUIPMENT_LIVE_OPERATOR_PASSWORD || ""
    const secondEmail = process.env.EQUIPMENT_LIVE_SECOND_EMAIL || ""
    const secondPassword = process.env.EQUIPMENT_LIVE_SECOND_PASSWORD || ""
    const outsiderEmail = process.env.EQUIPMENT_LIVE_OUTSIDER_EMAIL || ""
    const outsiderPassword = process.env.EQUIPMENT_LIVE_OUTSIDER_PASSWORD || ""
    const workplaceCode = process.env.EQUIPMENT_LIVE_WORKPLACE_CODE || "WP-01"

    const login = async (page: Page, email: string, password: string) => {
      await page.goto(`${uiUrl}/login`)
      await page.getByLabel(/Email|Почта/i).fill(email)
      await page.locator("#password").fill(password)
      await page.getByRole("button", { name: /Войти/i }).click()
      await expect(page).not.toHaveURL(/\/login/, { timeout: 15000 })
    }

    // 1. Operator launches check and closes tab immediately after getting jobId
    const opCtx1 = await browser.newContext()
    const opPage1 = await opCtx1.newPage()
    await login(opPage1, opEmail, opPassword)
    await opPage1.goto(`${uiUrl}/admin/equipment`)
    await opPage1.getByTestId(`workplace-item-${workplaceCode}`).click()
    await opPage1.locator('[data-testid^="check-device-button-"]').first().click()
    await opPage1.getByTestId("confirm-device-check-button").click()

    const card = opPage1.getByTestId("equipment-job-card")
    await expect(card).toBeVisible({ timeout: 10000 })
    const jobId = await card.getAttribute("data-job-id")
    const statusAtClose = await card.getAttribute("data-job-status")
    expect(jobId).toBeTruthy()
    expect(["queued", "claimed", "running"]).toContain(statusAtClose)

    // Close browser context immediately before emulator finishes (server + agent complete independently)
    await opCtx1.close()

    // 2. Operator logs back in cleanly and opens the saved result from history
    const opCtx2 = await browser.newContext()
    const opPage2 = await opCtx2.newPage()
    await login(opPage2, opEmail, opPassword)
    await opPage2.goto(`${uiUrl}/admin/equipment`)
    await opPage2.getByTestId(`workplace-item-${workplaceCode}`).click()
    await expect(opPage2.getByTestId(`job-history-row-${jobId}`)).toBeVisible({ timeout: 15000 })
    await opPage2.getByTestId(`job-history-row-${jobId}`).click()
    await expect(opPage2.getByTestId("equipment-job-status-badge")).toContainText("Готово", { timeout: 15000 })
    await opCtx2.close()

    // 3. Second permitted user opens the exact same job card on a tablet (portrait & landscape)
    for (const viewport of [{ width: 768, height: 1024 }, { width: 1024, height: 768 }]) {
      const tabletCtx = await browser.newContext({ viewport, hasTouch: true })
      const tabletPage = await tabletCtx.newPage()
      await login(tabletPage, secondEmail, secondPassword)
      await tabletPage.goto(`${uiUrl}/admin/equipment/jobs/${jobId}`)
      await expect(tabletPage.getByTestId("equipment-job-card")).toBeVisible({ timeout: 15000 })
      await expect(tabletPage.getByTestId("equipment-job-status-badge")).toContainText("Готово")
      const overflow = await tabletPage.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
      expect(overflow).toBeLessThanOrEqual(1)
      await tabletCtx.close()
    }

    // 4. Outsider cannot read the job card by substituting its ID
    if (outsiderEmail && outsiderPassword) {
      const outCtx = await browser.newContext()
      const outPage = await outCtx.newPage()
      await login(outPage, outsiderEmail, outsiderPassword)
      await outPage.goto(`${uiUrl}/admin/equipment/jobs/${jobId}`)
      await expect(outPage.getByText(/Нет доступа|Задание недоступно или не найдено/)).toBeVisible({ timeout: 10000 })
      await expect(outPage.getByTestId("equipment-job-card")).toHaveCount(0)
      await outCtx.close()
    }
  })
})
