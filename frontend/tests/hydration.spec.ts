import { expect, test } from "@playwright/test"

test("the theme script hydrates without a mismatch and runs under the CSP", async ({ page }) => {
  const errors: string[] = []
  page.on("console", (message) => { if (message.type() === "error") errors.push(message.text()) })
  page.on("pageerror", (error) => errors.push(error.message))
  await page.addInitScript(() => {
    localStorage.setItem("metapus-user-prefs", JSON.stringify({ state: { interface: { theme: "dark" } }, version: 0 }))
  })
  await page.goto("/login")
  // The form appears only after hydration, which is when React reports a mismatch.
  await expect(page.locator("form")).toBeVisible()
  await expect(page.locator("html")).toHaveClass(/(^|\s)dark(\s|$)/)
  expect(errors.filter((text) => /hydrat|Content Security Policy/i.test(text))).toEqual([])
})
