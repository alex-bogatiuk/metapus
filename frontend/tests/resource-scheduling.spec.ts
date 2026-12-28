import { expect, test } from "@playwright/test"
import type { JsonObject } from "@/lib/json-value"
import type { ProcessingMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const manager = { ...erpUser, isAdmin: false }
const managerPermissions = [
  "catalog:resource:read",
  "catalog:qualification:read",
  "catalog:work_schedule:read",
  "document:resource_booking:read",
  "document:resource_booking:create",
  "document:resource_booking:update",
  "document:resource_booking:post",
  "processing:resource_schedule:run",
  "processing:resource_schedule:book",
  "processing:resource_schedule:reschedule",
]

const accountant = { ...erpUser, isAdmin: false }
const accountantPermissions = [
  "catalog:resource:read",
  "catalog:qualification:read",
  "document:resource_booking:read",
  "processing:resource_schedule:run",
]

const scheduleMeta: ProcessingMetadataResponse = {
  key: "resource_schedule",
  label: "Расписание и бронирование ресурсов",
  subsystem: "Продажи",
  description: "Доступность ресурсов, одновременная бронь нескольких ресурсов и перенос.",
  url: "/processings/resource_schedule",
  tableParts: [],
  permission: "processing:resource_schedule:run",
  type: "processing",
  fields: [],
  commands: [
    { key: "availability", label: "Показать доступность", mode: "view", preview: true, permission: "processing:resource_schedule:run", sensitive: false },
    { key: "book", label: "Забронировать ресурсы", mode: "sync", preview: false, permission: "processing:resource_schedule:book", sensitive: false },
    { key: "reschedule", label: "Перенести бронирование", mode: "sync", preview: false, permission: "processing:resource_schedule:reschedule", sensitive: false },
  ],
}

const resMasterId = ids.merchant
const resLiftId = ids.wallet
const qualDiagId = ids.token
const booking1Id = ids.adjustment
const booking1LineId = ids.network
const booking2Line1Id = ids.outflow
const booking2Line2Id = "01950000-0000-7000-8000-000000000099"

function buildAvailability(
  bookedSecond: boolean,
  overrides?: {
    booking1ResourceId?: string
    booking1StartsAt?: string
    booking1EndsAt?: string
    booking1Version?: number
    includeRestricted?: boolean
  },
) {
  const b1Res = overrides?.booking1ResourceId ?? resMasterId
  const b1Start = overrides?.booking1StartsAt ?? "2026-06-01T06:00:00Z" // 09:00 MSK
  const b1End = overrides?.booking1EndsAt ?? "2026-06-01T07:00:00Z" // 10:00 MSK
  const b1Ver = overrides?.booking1Version ?? 1

  const booking1Slot = {
    bookingId: booking1Id,
    lineId: booking1LineId,
    number: "БР-2026-00001",
    version: b1Ver,
    status: "confirmed",
    subject: "Диагностика Toyota",
    startsAt: b1Start,
    endsAt: b1End,
    units: 1,
  }

  const bookingsMaster = [
    ...(b1Res === resMasterId ? [booking1Slot] : []),
    ...(bookedSecond
      ? [{
          bookingId: ids.address,
          lineId: booking2Line1Id,
          number: "БР-2026-00002",
          version: 1,
          status: "confirmed",
          subject: "Комплексный осмотр",
          startsAt: "2026-06-01T07:00:00Z", // 10:00 MSK
          endsAt: "2026-06-01T08:00:00Z",   // 11:00 MSK
          units: 1,
        }]
      : []),
    ...(overrides?.includeRestricted
      ? [{
          startsAt: "2026-06-01T11:00:00Z", // 14:00 MSK
          endsAt: "2026-06-01T12:00:00Z",   // 15:00 MSK
          units: 1,
          restricted: true,
        }]
      : []),
  ]
  const bookingsLift = [
    ...(b1Res === resLiftId ? [booking1Slot] : []),
    ...(bookedSecond
      ? [{
          bookingId: ids.address,
          lineId: booking2Line2Id,
          number: "БР-2026-00002",
          version: 1,
          status: "confirmed",
          subject: "Комплексный осмотр",
          startsAt: "2026-06-01T07:00:00Z",
          endsAt: "2026-06-01T08:00:00Z",
          units: 1,
        }]
      : []),
  ]

  return {
    from: "2026-05-31T21:00:00Z",
    to: "2026-06-01T21:00:00Z",
    timeZone: "Europe/Moscow",
    resources: [
      {
        id: resMasterId,
        code: "RES-001",
        name: "Мастер Иванов",
        kind: "employee",
        color: "blue",
        timeZone: "Europe/Moscow",
        capacity: 1,
        qualifications: [{ qualificationId: qualDiagId, name: "Диагностика", level: 4, priority: 1 }],
        workingWindows: [
          { startsAt: "2026-06-01T06:00:00Z", endsAt: "2026-06-01T10:00:00Z" },
          { startsAt: "2026-06-01T11:00:00Z", endsAt: "2026-06-01T15:00:00Z" },
        ],
        bookings: bookingsMaster,
        freeWindows: bookedSecond
          ? [
              { startsAt: "2026-06-01T08:00:00Z", endsAt: "2026-06-01T10:00:00Z", availableUnits: 1 },
              { startsAt: "2026-06-01T11:00:00Z", endsAt: "2026-06-01T15:00:00Z", availableUnits: 1 },
            ]
          : [
              { startsAt: "2026-06-01T07:00:00Z", endsAt: "2026-06-01T10:00:00Z", availableUnits: 1 },
              { startsAt: "2026-06-01T11:00:00Z", endsAt: "2026-06-01T15:00:00Z", availableUnits: 1 },
            ],
      },
      {
        id: resLiftId,
        code: "RES-002",
        name: "Подъёмник №1",
        kind: "workplace",
        color: "emerald",
        timeZone: "Europe/Moscow",
        capacity: 1,
        qualifications: [{ qualificationId: qualDiagId, name: "Диагностика", level: 3, priority: 2 }],
        workingWindows: [
          { startsAt: "2026-06-01T06:00:00Z", endsAt: "2026-06-01T10:00:00Z" },
          { startsAt: "2026-06-01T11:00:00Z", endsAt: "2026-06-01T15:00:00Z" },
        ],
        bookings: bookingsLift,
        freeWindows: bookedSecond
          ? [
              { startsAt: "2026-06-01T06:00:00Z", endsAt: "2026-06-01T07:00:00Z", availableUnits: 1 },
              { startsAt: "2026-06-01T08:00:00Z", endsAt: "2026-06-01T10:00:00Z", availableUnits: 1 },
              { startsAt: "2026-06-01T11:00:00Z", endsAt: "2026-06-01T15:00:00Z", availableUnits: 1 },
            ]
          : [
              { startsAt: "2026-06-01T06:00:00Z", endsAt: "2026-06-01T10:00:00Z", availableUnits: 1 },
              { startsAt: "2026-06-01T11:00:00Z", endsAt: "2026-06-01T15:00:00Z", availableUnits: 1 },
            ],
      },
    ],
    commonFreeWindows: bookedSecond
      ? [
          { startsAt: "2026-06-01T08:00:00Z", endsAt: "2026-06-01T10:00:00Z" },
          { startsAt: "2026-06-01T11:00:00Z", endsAt: "2026-06-01T15:00:00Z" },
        ]
      : [
          { startsAt: "2026-06-01T07:00:00Z", endsAt: "2026-06-01T10:00:00Z" },
          { startsAt: "2026-06-01T11:00:00Z", endsAt: "2026-06-01T15:00:00Z" },
        ],
  }
}

test("multi-resource simultaneous booking and conflict-safe reschedule", async ({ page }) => {
  let bookedSecond = false
  let lastBookPayload: JsonObject | undefined

  await installSession(page, manager)
  await page.route("**/api/v1/**", (route) => {
    const req = route.request()
    const { pathname } = new URL(req.url())
    if (pathname === "/api/v1/auth/me/permissions") {
      return json(route, { items: managerPermissions })
    }
    if (pathname === "/api/v1/options") {
      return json(route, [{ key: "resource_scheduling", label: "Планирование ресурсов", enabled: true }])
    }
    if (pathname === "/api/v1/processings/resource_schedule") {
      return json(route, scheduleMeta)
    }
    if (pathname === "/api/v1/processings/resource_schedule/commands/availability/preview") {
      return json(route, { message: "Доступность ресурсов", data: buildAvailability(bookedSecond) })
    }
    if (pathname === "/api/v1/processings/resource_schedule/commands/book/run") {
      lastBookPayload = req.postDataJSON()
      bookedSecond = true
      return json(route, {
        mode: "sync",
        result: {
          message: "Бронирование создано",
          data: {
            bookingId: ids.address,
            number: "БР-2026-00002",
            version: 1,
            status: "confirmed",
            posted: true,
            subject: "Комплексный осмотр",
            startsAt: "2026-06-01T07:00:00Z",
            endsAt: "2026-06-01T08:00:00Z",
            timeZone: "Europe/Moscow",
            allocations: [
              { lineId: ids.network, lineNo: 1, resourceId: resMasterId, startsAt: "2026-06-01T07:00:00Z", endsAt: "2026-06-01T08:00:00Z", units: 1 },
              { lineId: ids.outflow, lineNo: 2, resourceId: resLiftId, startsAt: "2026-06-01T07:00:00Z", endsAt: "2026-06-01T08:00:00Z", units: 1 },
            ],
          },
        },
      })
    }
    if (pathname === "/api/v1/processings/resource_schedule/commands/reschedule/run") {
      return json(
        route,
        {
          code: "CONFLICT",
          message: "Ресурс «Мастер Иванов» уже занят в интервале 01.06.2026 10:00–11:00 (Europe/Moscow): занято 2 из 1",
          details: { code: "TRADE_RESOURCE_CONFLICT" },
        },
        409,
      )
    }
    return json(route, commonAPIResponse(pathname, manager) ?? [])
  })

  await page.goto("/processings/resource_schedule")

  // Both resources and existing booking render.
  await expect(page.getByText("Мастер Иванов")).toBeVisible()
  await expect(page.getByText("Подъёмник №1")).toBeVisible()
  await expect(page.getByText("БР-2026-00001")).toBeVisible()
  await expect(page.getByText("Диагностика · ур. 4")).toBeVisible()

  // Select both resources -> common free windows banner appears -> book both simultaneously.
  await page.getByRole("checkbox", { name: "Выбрать ресурс Мастер Иванов" }).click()
  await page.getByRole("checkbox", { name: "Выбрать ресурс Подъёмник №1" }).click()
  await expect(page.getByText("Выбрано ресурсов: 2")).toBeVisible()
  await expect(page.getByText(/Общие свободные окна/)).toBeVisible()

  await page.getByRole("button", { name: "Забронировать вместе" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByText("Бронирование ресурсов")).toBeVisible()
  await dialog.getByLabel("Назначение брони").fill("Комплексный осмотр")
  await dialog.getByRole("button", { name: "Подтвердить бронь" }).click()

  await expect(page.getByText(/Бронирование БР-2026-00002 создано/)).toBeVisible()
  expect(lastBookPayload).toBeDefined()
  expect(lastBookPayload?.resources).toEqual([{ resourceId: resMasterId }, { resourceId: resLiftId }])
  await expect(page.getByText("БР-2026-00002").first()).toBeVisible()

  // Attempt conflicting reschedule on БР-2026-00001 -> error shown, dialog preserved, original booking intact.
  await page.getByRole("button", { name: "Перенести" }).first().click()
  const moveDialog = page.getByRole("dialog")
  await expect(moveDialog.getByText(/Перенести бронирование БР-2026-00001/)).toBeVisible()
  await moveDialog.getByLabel("Новое начало").fill("2026-06-01T10:00")
  await moveDialog.getByLabel("Новое окончание").fill("2026-06-01T11:00")
  await moveDialog.getByRole("button", { name: "Перенести" }).click()

  await expect(moveDialog.getByRole("alert")).toContainText("Ресурс «Мастер Иванов» уже занят")
  await moveDialog.getByRole("button", { name: "Отмена" }).click()
  // Original booking БР-2026-00001 is still visible in its original slot.
  await expect(page.getByText("БР-2026-00001")).toBeVisible()
  await expect(page.getByText("Диагностика Toyota")).toBeVisible()
})

test("read-only user sees availability without booking or reschedule controls", async ({ page }) => {
  await installSession(page, accountant)
  await page.route("**/api/v1/**", (route) => {
    const { pathname } = new URL(route.request().url())
    if (pathname === "/api/v1/auth/me/permissions") {
      return json(route, { items: accountantPermissions })
    }
    if (pathname === "/api/v1/options") {
      return json(route, [{ key: "resource_scheduling", label: "Планирование ресурсов", enabled: true }])
    }
    if (pathname === "/api/v1/processings/resource_schedule") {
      return json(route, scheduleMeta)
    }
    if (pathname === "/api/v1/processings/resource_schedule/commands/availability/preview") {
      return json(route, { message: "Доступность ресурсов", data: buildAvailability(false) })
    }
    return json(route, commonAPIResponse(pathname, accountant) ?? [])
  })

  await page.goto("/processings/resource_schedule")
  await expect(page.getByText("Мастер Иванов")).toBeVisible()
  await expect(page.getByText("БР-2026-00001")).toBeVisible()
  await expect(page.getByRole("button", { name: "Забронировать" })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Перенести" })).toHaveCount(0)
  // Read-only user cannot drag/resize or trigger keyboard move mode.
  await expect(page.locator("[data-resize-handle]")).toHaveCount(0)
  const eventEl = page.locator(`[data-calendar-event-id="${booking1Id}:${booking1LineId}"]`)
  await eventEl.focus()
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("calendar-keyboard-bar")).toHaveCount(0)
  // View settings still work for read-only users without calling mutations.
  await page.getByRole("radio", { name: "Ресурсы по колонкам" }).click()
  await expect(page.getByTestId("resource-calendar")).toHaveAttribute("data-orientation", "vertical")
})

test("calendar view settings (scale, orientation, hours, density, legend) do not mutate schedule", async ({ page }) => {
  let availabilityCalls = 0
  let writeCalls = 0

  await installSession(page, manager)
  await page.route("**/api/v1/**", (route) => {
    const { pathname } = new URL(route.request().url())
    if (pathname === "/api/v1/auth/me/permissions") return json(route, { items: managerPermissions })
    if (pathname === "/api/v1/options") {
      return json(route, [{ key: "resource_scheduling", label: "Планирование ресурсов", enabled: true }])
    }
    if (pathname === "/api/v1/processings/resource_schedule") return json(route, scheduleMeta)
    if (pathname === "/api/v1/processings/resource_schedule/commands/availability/preview") {
      availabilityCalls++
      return json(route, { message: "Доступность ресурсов", data: buildAvailability(false, { includeRestricted: true }) })
    }
    if (pathname.endsWith("/book/run") || pathname.endsWith("/reschedule/run")) {
      writeCalls++
      return json(route, { mode: "sync", result: { message: "ok", data: {} } })
    }
    return json(route, commonAPIResponse(pathname, manager) ?? [])
  })

  await page.goto("/processings/resource_schedule")
  const cal = page.getByTestId("resource-calendar")
  await expect(cal).toBeVisible()
  const ev = page.locator(`[data-calendar-event-id="${booking1Id}:${booking1LineId}"]`)
  await expect(ev).toHaveAttribute("data-event-starts-at", "2026-06-01T06:00:00Z")
  await expect(ev).toHaveAttribute("data-event-ends-at", "2026-06-01T07:00:00Z")

  // Legend visible by default with surface + status items.
  const legend = page.getByTestId("calendar-legend")
  await expect(legend).toBeVisible()
  await expect(legend).toContainText("Рабочая смена")
  await expect(legend).toContainText("Нерабочее время")
  await expect(legend).toContainText("Подтверждена")

  const initialAvailCalls = availabilityCalls

  // Switch scale, orientation, hours, density, grouping, and legend.
  await page.getByRole("radio", { name: "15 минут" }).click()
  await expect(cal).toHaveAttribute("data-scale-minutes", "15")

  await page.getByRole("radio", { name: "60 минут" }).click()
  await expect(cal).toHaveAttribute("data-scale-minutes", "60")

  await page.getByRole("radio", { name: "Ресурсы по колонкам" }).click()
  await expect(cal).toHaveAttribute("data-orientation", "vertical")

  await page.getByRole("radio", { name: "24 ч" }).click()
  await expect(cal).toHaveAttribute("data-hours-mode", "full")

  await page.getByRole("radio", { name: "Компактный" }).click()
  await expect(cal).toHaveAttribute("data-density", "compact")

  await page.getByRole("button", { name: "Группы" }).click()
  await page.getByRole("button", { name: "Легенда" }).click()
  await expect(page.getByTestId("calendar-legend")).toHaveCount(0)

  await page.getByRole("button", { name: "Легенда" }).click()
  await expect(page.getByTestId("calendar-legend")).toBeVisible()

  // Schedule data & timestamps are completely untouched; zero write calls and zero refetch calls.
  expect(writeCalls).toBe(0)
  expect(availabilityCalls).toBe(initialAvailCalls)
  await expect(ev).toHaveAttribute("data-event-resource-id", resMasterId)
  await expect(ev).toHaveAttribute("data-event-starts-at", "2026-06-01T06:00:00Z")
  await expect(ev).toHaveAttribute("data-event-ends-at", "2026-06-01T07:00:00Z")

  // Restricted slot renders as "Занято" and cannot enter keyboard edit mode.
  const restrictedEl = page.locator(`[data-calendar-event-id^="restricted:"]`)
  await expect(restrictedEl).toBeVisible()
  await restrictedEl.focus()
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("calendar-keyboard-bar")).toHaveCount(0)
})

test("keyboard move/resize with server rejection rollback and successful commit", async ({ page }) => {
  let b1Res = resMasterId
  let b1Start = "2026-06-01T06:00:00Z"
  let b1End = "2026-06-01T07:00:00Z"
  let b1Ver = 1
  let shouldReject = true
  const reschedulePayloads: JsonObject[] = []

  await installSession(page, manager)
  await page.route("**/api/v1/**", (route) => {
    const req = route.request()
    const { pathname } = new URL(req.url())
    if (pathname === "/api/v1/auth/me/permissions") return json(route, { items: managerPermissions })
    if (pathname === "/api/v1/options") {
      return json(route, [{ key: "resource_scheduling", label: "Планирование ресурсов", enabled: true }])
    }
    if (pathname === "/api/v1/processings/resource_schedule") return json(route, scheduleMeta)
    if (pathname === "/api/v1/processings/resource_schedule/commands/availability/preview") {
      return json(route, {
        message: "Доступность ресурсов",
        data: buildAvailability(false, {
          booking1ResourceId: b1Res,
          booking1StartsAt: b1Start,
          booking1EndsAt: b1End,
          booking1Version: b1Ver,
        }),
      })
    }
    if (pathname === "/api/v1/processings/resource_schedule/commands/reschedule/run") {
      const payload = req.postDataJSON() as JsonObject
      reschedulePayloads.push(payload)
      if (shouldReject) {
        return json(
          route,
          {
            code: "CONFLICT",
            message: "Конфликт расписания: интервал занят другим клиентом",
            details: { code: "TRADE_RESOURCE_CONFLICT" },
          },
          409,
        )
      }
      b1Start = String(payload.startsAt)
      b1End = String(payload.endsAt)
      if (payload.targetResourceId) b1Res = String(payload.targetResourceId)
      b1Ver++
      return json(route, {
        mode: "sync",
        result: {
          message: "Бронирование перенесено",
          data: {
            bookingId: booking1Id,
            number: "БР-2026-00001",
            version: b1Ver,
            status: "confirmed",
            posted: true,
            subject: "Диагностика Toyota",
            startsAt: b1Start,
            endsAt: b1End,
            timeZone: "Europe/Moscow",
            allocations: [
              {
                lineId: booking1LineId,
                lineNo: 1,
                resourceId: b1Res,
                startsAt: b1Start,
                endsAt: b1End,
                units: 1,
              },
            ],
          },
        },
      })
    }
    return json(route, commonAPIResponse(pathname, manager) ?? [])
  })

  await page.goto("/processings/resource_schedule")
  const ev = page.locator(`[data-calendar-event-id="${booking1Id}:${booking1LineId}"]`)
  await expect(ev).toBeVisible()

  // 1. Escape cancels keyboard edit with zero server calls.
  await ev.focus()
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("calendar-keyboard-bar")).toBeVisible()
  await page.keyboard.press("ArrowRight")
  await expect(ev).toHaveAttribute("data-event-starts-at", "2026-06-01T06:30:00.000Z")
  await page.keyboard.press("Escape")
  await expect(page.getByTestId("calendar-keyboard-bar")).toHaveCount(0)
  expect(reschedulePayloads).toHaveLength(0)
  await expect(ev).toHaveAttribute("data-event-starts-at", "2026-06-01T06:00:00Z")

  // 2. Commit with server 409 rejection -> rolls back to exact original resource & interval!
  await ev.focus()
  await page.keyboard.press("Enter")
  await page.keyboard.press("ArrowRight") // +30m
  await page.keyboard.press("ArrowDown")  // move to Подъёмник №1
  await page.keyboard.press("Enter")      // commit -> 409

  await expect(page.getByTestId("calendar-change-error")).toContainText("Конфликт расписания")
  await expect(page.getByTestId("calendar-change-error")).toContainText("прежнее положение восстановлено")
  await expect(ev).toHaveAttribute("data-event-resource-id", resMasterId)
  await expect(ev).toHaveAttribute("data-event-starts-at", "2026-06-01T06:00:00Z")
  await expect(ev).toHaveAttribute("data-event-ends-at", "2026-06-01T07:00:00Z")

  // 3. Commit resize + cross-resource move when server accepts -> persists new resource & interval!
  shouldReject = false
  await ev.focus()
  await page.keyboard.press("Enter")
  await page.keyboard.press("ArrowRight")       // 09:30–10:30 MSK (06:30–07:30Z)
  await page.keyboard.press("Shift+ArrowRight") // resize end +30m -> 09:30–11:00 MSK (06:30–08:00Z)
  await page.keyboard.press("ArrowDown")        // move to Подъёмник №1
  await page.keyboard.press("Enter")

  await expect(page.getByText(/Бронирование БР-2026-00001 перенесено/)).toBeVisible()
  const lastPayload = reschedulePayloads[reschedulePayloads.length - 1]
  expect(lastPayload.lineId).toBe(booking1LineId)
  expect(lastPayload.targetResourceId).toBe(resLiftId)
  expect(lastPayload.startsAt).toBe("2026-06-01T06:30:00.000Z")
  expect(lastPayload.endsAt).toBe("2026-06-01T08:00:00.000Z")

  await expect(ev).toHaveAttribute("data-event-resource-id", resLiftId)
  await expect(ev).toHaveAttribute("data-event-starts-at", "2026-06-01T06:30:00.000Z")
  await expect(ev).toHaveAttribute("data-event-ends-at", "2026-06-01T08:00:00.000Z")
})

test("pointer drag resize and server rejection rollback on drag + slot click opens booking", async ({ page }) => {
  let rejectReschedule = true
  let lastPayload: JsonObject | undefined

  await installSession(page, manager)
  await page.route("**/api/v1/**", (route) => {
    const req = route.request()
    const { pathname } = new URL(req.url())
    if (pathname === "/api/v1/auth/me/permissions") return json(route, { items: managerPermissions })
    if (pathname === "/api/v1/options") {
      return json(route, [{ key: "resource_scheduling", label: "Планирование ресурсов", enabled: true }])
    }
    if (pathname === "/api/v1/processings/resource_schedule") return json(route, scheduleMeta)
    if (pathname === "/api/v1/processings/resource_schedule/commands/availability/preview") {
      return json(route, { message: "Доступность ресурсов", data: buildAvailability(false) })
    }
    if (pathname === "/api/v1/processings/resource_schedule/commands/reschedule/run") {
      lastPayload = req.postDataJSON() as JsonObject
      if (rejectReschedule) {
        return json(
          route,
          { code: "UNPROCESSABLE_ENTITY", message: "Интервал выходит за рабочие смены ресурса" },
          422,
        )
      }
      return json(route, {
        mode: "sync",
        result: {
          message: "Бронирование перенесено",
          data: {
            bookingId: booking1Id,
            number: "БР-2026-00001",
            version: 2,
            status: "confirmed",
            posted: true,
            subject: "Диагностика Toyota",
            startsAt: String(lastPayload.startsAt),
            endsAt: String(lastPayload.endsAt),
            timeZone: "Europe/Moscow",
            allocations: [
              {
                lineId: booking1LineId,
                lineNo: 1,
                resourceId: resMasterId,
                startsAt: String(lastPayload.startsAt),
                endsAt: String(lastPayload.endsAt),
                units: 1,
              },
            ],
          },
        },
      })
    }
    return json(route, commonAPIResponse(pathname, manager) ?? [])
  })

  await page.goto("/processings/resource_schedule")
  const ev = page.locator(`[data-calendar-event-id="${booking1Id}:${booking1LineId}"]`)
  await expect(ev).toBeVisible()

  // Drag the end resize handle right by 1 slot (72px at comfortable 30m horizontal).
  const endHandle = page.locator(`[data-resize-handle="end"][data-resize-event-id="${booking1Id}:${booking1LineId}"]`)
  const box = await endHandle.boundingBox()
  expect(box).not.toBeNull()
  await page.mouse.move(box!.x + box!.width / 2, box!.y + box!.height / 2)
  await page.mouse.down()
  await page.mouse.move(box!.x + box!.width / 2 + 72, box!.y + box!.height / 2, { steps: 5 })
  await page.mouse.up()

  // Server rejected with 422 -> rollback alert appears and original endsAt restored.
  await expect(page.getByTestId("calendar-change-error")).toContainText("выходит за рабочие смены")
  expect(lastPayload?.endsAt).toBe("2026-06-01T07:30:00.000Z")
  await expect(ev).toHaveAttribute("data-event-ends-at", "2026-06-01T07:00:00Z")

  // Clicking an empty slot opens the booking dialog prefilled for that resource.
  rejectReschedule = false
  await page.locator(`[data-calendar-slot="${resLiftId}:4"]`).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByText("Бронирование ресурсов")).toBeVisible()
  await expect(dialog).toContainText("Подъёмник №1")
  await dialog.getByRole("button", { name: "Отмена" }).click()
})
