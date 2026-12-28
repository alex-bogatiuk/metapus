import { test, expect } from "@playwright/test"
import { installSession, erpUser, commonAPIResponse, ids, json } from "./helpers"
import type { JsonObject } from "@/lib/json-value"
import type { ProcessingMetadataResponse } from "@/types/generated/http-contracts"

const key = "work_execution"
const path = "/processings/" + key
const at = "2026-06-02T06:00:00.000Z"
const user = { ...erpUser, isAdmin: false }
const permission = "processing:" + key + ":"

for (const role of ["performer", "manager", "accountant"]) {
  test("Задания по наряду · " + role, async ({ page }) => {
    test.setTimeout(120000)
    const errors: string[] = []
    page.on("pageerror", e => errors.push(e.message))
    const permissions = ["run", ...(role === "accountant" ? ["settlement", "agree"] :
      role === "manager" ? ["adjust", "clock"] : ["clock"])].map(p => permission + p)
    if (role === "manager") permissions.push("processing:resource_schedule:run")
    const meta: ProcessingMetadataResponse = {
      key, label: "Рабочее место исполнителя", description: "Задания", subsystem: "Продажи", url: path,
      fields: [], tableParts: [], type: "processing", permission: permission + "run",
      commands: ["tasks", "clock", "adjust", "settlement", "agree"].map(name => ({
        key: name, label: name, mode: ["tasks", "settlement"].includes(name) ? "view" : "sync",
        preview: ["tasks", "settlement"].includes(name), sensitive: false, permission: permission + (name === "tasks" ? "run" : name),
      })),
    }
    let state = role === "performer" ? "ready" : "finished"
    const calls: JsonObject[] = []
    await installSession(page, user)
    await page.route("**/api/v1/**", route => {
      const req = route.request()
      const { pathname } = new URL(req.url())
      if (pathname === "/api/v1/auth/me/permissions") return json(route, { items: permissions })
      if (pathname === "/api/v1/options") return json(route, ["work_orders", key, "resource_scheduling", "auto_service"].map(key => ({ key, label: key, enabled: true })))
      if (pathname.endsWith("/resource_schedule/commands/availability/preview")) {
        return json(route, { message: "Доступность", data: {
          from: "2026-06-02T00:00:00Z", to: "2026-06-03T00:00:00Z", timeZone: "UTC", commonFreeWindows: [],
          resources: [{ id: ids.merchant, name: "Петров", code: "M", kind: "employee", color: "blue",
            timeZone: "UTC", capacity: 1, qualifications: [], freeWindows: [], bookings: [],
            workingWindows: [{ startsAt: at, endsAt: "2026-06-02T15:00:00Z" }] }],
        } })
      }
      if (pathname === "/api/v1" + path) return json(route, meta)
      if (pathname.startsWith("/api/v1" + path + "/commands/")) {
        const name = pathname.split("/").at(-2)
        if (name !== "tasks" && !permissions.includes(permission + name)) errors.push(pathname)
        if (pathname.endsWith("/run")) {
          const body: JsonObject = req.postDataJSON()
          calls.push(body)
          if (!req.headers()["idempotency-key"]) errors.push("missing key")
          if (body.action === "idle") state = "idle"
          if (body.action === "start" || body.action === "resume") state = "working"
          if (body.action === "pause") state = "paused"
          if (body.action === "finish") state = "finished"
          return json(route, { result: { message: "Записано" } })
        }
        const data = {
          number: "ЗН-011", version: 3, asOf: at, status: role === "performer" ? "in_progress" : "closed",
          plan: [{ employee: "Петров", employeeId: ids.user, resourceIds: [ids.merchant], durationMs: 3600000, windows: [{ startsAt: at, endsAt: "2026-06-02T07:00:00Z" }] }],
          tasks: [{ workCode: 1, performerId: ids.user, performer: "Петров", crew: false, share: "60", item: "Диагностика",
            state, revision: calls.length + 1, norm: "1.2000", totals: { workMs: 1800000, pauseMs: 600000, idleMs: 1200000 },
            marks: [{ revision: 1, at, state: "working" }],
            history: [{ revision: 1, actor: ids.user, recorded: at, action: "start", reason: "", target: 0, at }],
            ...(role === "accountant" ? { settlement: { currency: "RUB", basis: "600.00", amount: "75.00", percentBp: 2500, targetMinutes: 60 } } : {}),
          }],
        }
        return json(route, { message: "Задания", data })
      }
      return json(route, commonAPIResponse(pathname, user) ?? [])
    })
    await page.goto(path)
    const number = page.getByLabel("Номер заказ-наряда")
    await number.fill("ЗН-011")
    await number.press("Enter")
    await expect(page.getByText("1 · Диагностика")).toBeVisible()
    await expect(page.getByText("1,2 ч")).toBeVisible()
    await expect(page.getByText("Петров · 01:00:00")).toBeVisible()
    const button = (name: string) => page.getByRole("button", { name, exact: true })
    if (role === "performer") {
      await page.setViewportSize({ width: 420, height: 860 })
      await button("Начать работу").click()
      await button("Пауза").click()
      await button("Продолжить").click()
      await button("Отметить простой").click()
      await button("Подтвердить").click()
      expect(calls).toHaveLength(3)
      await page.getByLabel("Причина").fill("Нет детали")
      await button("Подтвердить").click()
      await button("Продолжить").click()
      await button("Завершить").click()
      await expect(page.getByText("Завершено", { exact: true })).toBeVisible()
      expect(calls.map(c => c.action)).toEqual(["start", "pause", "resume", "idle", "resume", "finish"])
      await page.getByText("Отметки и история изменений").click()
      await expect(page.getByText("Исправить", { exact: false })).toHaveCount(0)
      await expect(page.getByText(/Начислено|Выработка|Согласовать условия/)).toHaveCount(0)
    } else if (role === "manager") {
      await button("Сверить со сменами").click()
      await expect(page.getByTestId("resource-calendar")).toBeVisible()
      await expect(page.locator("[data-resize-handle]")).toHaveCount(0)
      await page.getByText("Отметки и история изменений").click()
      await page.getByRole("button", { name: /Исправить № 1/ }).click()
      await page.getByLabel(/Время отметки/).fill("2026-06-02T06:15")
      await page.getByLabel("Причина").fill("Сверка")
      await button("Подтвердить").click()
      await expect(page.getByRole("dialog")).toHaveCount(0)
      expect(calls[0]).toMatchObject({ action: "correct", at: "2026-06-02T06:15:00.000Z", target: 1, reason: "Сверка" })
    } else {
      await expect(page.getByText(/Начислено 75.00 RUB/)).toBeVisible()
      await button("Согласовать условия").click()
      await page.getByLabel("Процент от выработки").fill("25,25")
      await page.getByLabel("Цель, минут работы").fill("60")
      await page.getByLabel("Основание согласования").fill("Договор")
      await button("Зафиксировать условия").click()
      await expect(page.getByRole("dialog")).toHaveCount(0)
      expect(calls[0]).toMatchObject({ action: "agree", percentBp: 2525, targetMinutes: 60 })
    }
    expect(errors).toEqual([])
  })
}
