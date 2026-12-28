import { expect, test } from "@playwright/test"
import type { JsonObject } from "@/lib/json-value"
import type { ProcessingMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const manager = { ...erpUser, isAdmin: false }
const managerPermissions = [
  "catalog:resource:read",
  "catalog:department:read",
  "catalog:workshop:read",
  "catalog:service_bay:read",
  "catalog:vehicle:read",
  "catalog:counterparty:read",
  "catalog:employee:read",
  "document:resource_booking:read",
  "document:resource_booking:create",
  "document:resource_booking:update",
  "document:resource_booking:post",
  "document:repair_request:read",
  "document:repair_request:create",
  "document:work_order:read",
  "document:work_order:create",
  "processing:service_appointments:run",
  "processing:service_appointments:book",
  "processing:service_appointments:reschedule",
  "processing:service_appointments:fit_norm",
  "processing:service_appointments:cancel",
  "processing:service_appointments:no_show",
  "processing:service_appointments:receive",
  "processing:service_appointments:estimate",
]

const accountant = { ...erpUser, isAdmin: false }
const accountantPermissions = [
  "catalog:resource:read",
  "catalog:department:read",
  "catalog:workshop:read",
  "catalog:service_bay:read",
  "document:resource_booking:read",
  "processing:service_appointments:run",
]

const appointmentsMeta: ProcessingMetadataResponse = {
  key: "service_appointments",
  label: "Запись в сервис",
  subsystem: "Продажи",
  description: "Занятость постов и оборудования на день, запись, перенос, отмена, неявка и переход в приёмку.",
  url: "/processings/service_appointments",
  tableParts: [],
  permission: "processing:service_appointments:run",
  type: "processing",
  fields: [],
  commands: [
    { key: "day", label: "Показать день", mode: "view", preview: true, permission: "processing:service_appointments:run", sensitive: false },
    { key: "prefill", label: "Заполнить по заявке или наряду", mode: "view", preview: true, permission: "processing:service_appointments:run", sensitive: false },
    { key: "book", label: "Записать", mode: "sync", preview: false, permission: "processing:service_appointments:book", sensitive: false },
    { key: "reschedule", label: "Перенести", mode: "sync", preview: false, permission: "processing:service_appointments:reschedule", sensitive: false },
    { key: "fit_norm", label: "Привести к нормативу", mode: "sync", preview: false, permission: "processing:service_appointments:fit_norm", sensitive: false },
    { key: "cancel", label: "Отменить запись", mode: "sync", preview: false, permission: "processing:service_appointments:cancel", sensitive: false },
    { key: "no_show", label: "Отметить неявку", mode: "sync", preview: false, permission: "processing:service_appointments:no_show", sensitive: false },
    { key: "receive", label: "Принять автомобиль", mode: "sync", preview: false, permission: "processing:service_appointments:receive", sensitive: false },
    { key: "estimate", label: "Оформить заявку", mode: "sync", preview: false, permission: "processing:service_appointments:estimate", sensitive: false },
  ],
}

const deptId = "01950000-0000-7000-8000-000000000501"
const shopId = "01950000-0000-7000-8000-000000000502"
const bay1Id = "01950000-0000-7000-8000-000000000503"
const resPost1Id = ids.merchant
const resLiftId = ids.wallet
const booking1Id = ids.adjustment
const booking1LineId = ids.network
const booking2Id = ids.address
const booking2LineId = ids.outflow
const requestId = "01950000-0000-7000-8000-000000000601"
const workOrderId = "01950000-0000-7000-8000-000000000602"
const customerId = "01950000-0000-7000-8000-000000000603"
const vehicleId = "01950000-0000-7000-8000-000000000604"

interface VisitState {
  bookingId: string
  lineId: string
  resourceId: string
  number: string
  version: number
  status: string
  startsAt: string
  endsAt: string
  phone?: string
  model?: string
  plate?: string
  clientName?: string
  subject?: string
  cancelReason?: string
  repairRequestId?: string
  repairRequest?: string
  workOrderId?: string
  workOrder?: string
  normSource?: string
  normMinutes: number
  bookedMinutes: number
  fittedMinutes: number
  normDiffers: boolean
  restricted?: boolean
}

function buildDayResponse(date: string, visits: VisitState[]) {
  const post1Bookings = visits
    .filter(v => v.resourceId === resPost1Id && v.status !== "cancelled" && v.status !== "no_show")
    .map(v =>
      v.restricted
        ? { startsAt: v.startsAt, endsAt: v.endsAt, units: 1, restricted: true }
        : {
            bookingId: v.bookingId,
            lineId: v.lineId,
            number: v.number,
            version: v.version,
            status: v.status,
            subject: v.subject,
            startsAt: v.startsAt,
            endsAt: v.endsAt,
            units: 1,
          },
    )
  const liftBookings = visits
    .filter(v => v.resourceId === resLiftId && v.status !== "cancelled" && v.status !== "no_show")
    .map(v => ({
      bookingId: v.bookingId,
      lineId: v.lineId,
      number: v.number,
      version: v.version,
      status: v.status,
      subject: v.subject,
      startsAt: v.startsAt,
      endsAt: v.endsAt,
      units: 1,
    }))

  const post1Busy = post1Bookings.reduce(
    (sum, b) => sum + Math.round((Date.parse(b.endsAt) - Date.parse(b.startsAt)) / 60_000),
    0,
  )

  return {
    date,
    from: `${date}T00:00:00Z`,
    to: `${date}T21:00:00Z`,
    timeZone: "Europe/Moscow",
    resources: [
      {
        resource: {
          id: resPost1Id,
          code: "RES-P1",
          name: "Подъёмник поста 1",
          kind: "workplace",
          color: "blue",
          timeZone: "Europe/Moscow",
          capacity: 1,
          qualifications: [],
          workingWindows: [
            { startsAt: `${date}T06:00:00Z`, endsAt: `${date}T10:00:00Z` },
            { startsAt: `${date}T11:00:00Z`, endsAt: `${date}T15:00:00Z` },
          ],
          bookings: post1Bookings,
          freeWindows: [
            { startsAt: `${date}T07:00:00Z`, endsAt: `${date}T10:00:00Z`, availableUnits: 1 },
            { startsAt: `${date}T11:00:00Z`, endsAt: `${date}T15:00:00Z`, availableUnits: 1 },
          ],
        },
        departmentId: deptId,
        workshopId: shopId,
        workshop: "Слесарный цех",
        serviceBayId: bay1Id,
        serviceBay: "Пост 1",
        workMinutes: 480,
        busyMinutes: post1Busy,
      },
      {
        resource: {
          id: resLiftId,
          code: "RES-EQ1",
          name: "Стенд сход-развала",
          kind: "equipment",
          color: "emerald",
          timeZone: "Europe/Moscow",
          capacity: 1,
          qualifications: [],
          workingWindows: [
            { startsAt: `${date}T06:00:00Z`, endsAt: `${date}T10:00:00Z` },
            { startsAt: `${date}T11:00:00Z`, endsAt: `${date}T15:00:00Z` },
          ],
          bookings: liftBookings,
          freeWindows: [
            { startsAt: `${date}T06:00:00Z`, endsAt: `${date}T10:00:00Z`, availableUnits: 1 },
            { startsAt: `${date}T11:00:00Z`, endsAt: `${date}T15:00:00Z`, availableUnits: 1 },
          ],
        },
        departmentId: deptId,
        workshopId: shopId,
        workshop: "Слесарный цех",
        workMinutes: 480,
        busyMinutes: 0,
      },
    ],
    commonFreeWindows: [
      { startsAt: `${date}T07:00:00Z`, endsAt: `${date}T10:00:00Z` },
      { startsAt: `${date}T11:00:00Z`, endsAt: `${date}T15:00:00Z` },
    ],
    visits: visits
      .filter(v => !v.restricted)
      .map(v => ({
        bookingId: v.bookingId,
        number: v.number,
        version: v.version,
        posted: true,
        status: v.status,
        startsAt: v.startsAt,
        endsAt: v.endsAt,
        subject: v.subject,
        cancelReason: v.cancelReason,
        clientName: v.clientName,
        phone: v.phone,
        model: v.model,
        plate: v.plate,
        repairRequestId: v.repairRequestId,
        repairRequest: v.repairRequest,
        workOrderId: v.workOrderId,
        workOrder: v.workOrder,
        lines: [
          {
            lineId: v.lineId,
            resourceId: v.resourceId,
            resource: v.resourceId === resPost1Id ? "Подъёмник поста 1" : "Стенд сход-развала",
            startsAt: v.startsAt,
            endsAt: v.endsAt,
          },
        ],
        normSource: v.normSource,
        normMinutes: v.normMinutes,
        bookedMinutes: v.bookedMinutes,
        fittedMinutes: v.fittedMinutes,
        normDiffers: v.normDiffers,
      })),
    hidden: visits.filter(v => v.restricted).length,
  }
}

test.describe("A12: Запись в автосервис", () => {
  test("запись по телефону и модели без расчёта, уточнение норматива, отмена, неявка и приёмка", async ({ page }) => {
    await installSession(page, manager)
    const testDate = "2026-06-01"
    const visits: VisitState[] = [
      {
        bookingId: booking1Id,
        lineId: booking1LineId,
        resourceId: resPost1Id,
        number: "БР-2026-00001",
        version: 1,
        status: "confirmed",
        startsAt: `${testDate}T06:00:00Z`, // 09:00 MSK
        endsAt: `${testDate}T07:00:00Z`, // 10:00 MSK
        phone: "+7 900 111-22-33",
        model: "VW Golf",
        plate: "А001АА77",
        clientName: "Иван Петров",
        subject: "Замена амортизатора",
        repairRequestId: requestId,
        repairRequest: "ЗР-2026-0001",
        normSource: "repair_request",
        normMinutes: 120,
        bookedMinutes: 60,
        fittedMinutes: 120,
        normDiffers: true,
      },
    ]

    let lastBookPayload: JsonObject | null = null
    let lastCancelPayload: JsonObject | null = null
    let lastReceivePayload: JsonObject | null = null

    await page.route("**/api/v1/**", async route => {
      const url = new URL(route.request().url())
      const { pathname } = url

      if (pathname === "/api/v1/auth/me/permissions") {
        await json(route, { items: managerPermissions })
        return
      }
      if (pathname === "/api/v1/options") {
        await json(route, [
          { key: "work_orders", label: "Заказ-наряды", enabled: true },
          { key: "auto_service", label: "Автосервис", enabled: true },
          { key: "resource_scheduling", label: "Планирование ресурсов", enabled: true },
        ])
        return
      }
      if (pathname === "/api/v1/processings/service_appointments") {
        await json(route, appointmentsMeta)
        return
      }
      if (pathname === "/api/v1/processings/service_appointments/commands/day/preview") {
        await json(route, { message: "Запись в сервис", data: buildDayResponse(testDate, visits) })
        return
      }
      if (pathname === "/api/v1/processings/service_appointments/commands/book/run") {
        const body = route.request().postDataJSON() as JsonObject
        lastBookPayload = body
        const newVisit: VisitState = {
          bookingId: booking2Id,
          lineId: booking2LineId,
          resourceId: resPost1Id,
          number: "БР-2026-00002",
          version: 1,
          status: "confirmed",
          startsAt: String(body.startsAt),
          endsAt: String(body.endsAt),
          phone: String(body.phone || ""),
          model: String(body.model || ""),
          clientName: String(body.clientName || ""),
          subject: String(body.subject || ""),
          normMinutes: 0,
          bookedMinutes: 60,
          fittedMinutes: 0,
          normDiffers: false,
        }
        visits.push(newVisit)
        await json(route, {
          mode: "sync",
          result: {
            message: "Автомобиль записан",
            data: {
              bookingId: newVisit.bookingId,
              number: newVisit.number,
              version: 1,
              status: "confirmed",
              startsAt: newVisit.startsAt,
              endsAt: newVisit.endsAt,
            },
          },
        })
        return
      }
      if (pathname === "/api/v1/processings/service_appointments/commands/fit_norm/run") {
        const target = visits.find(v => v.bookingId === booking1Id)!
        target.endsAt = `${testDate}T08:00:00Z`
        target.bookedMinutes = 120
        target.normDiffers = false
        target.version += 1
        await json(route, {
          mode: "sync",
          result: {
            message: "Длительность записи приведена к нормативу",
            data: {
              bookingId: target.bookingId,
              number: target.number,
              version: target.version,
              status: target.status,
              startsAt: target.startsAt,
              endsAt: target.endsAt,
            },
          },
        })
        return
      }
      if (pathname === "/api/v1/processings/service_appointments/commands/cancel/run") {
        const body = route.request().postDataJSON() as JsonObject
        lastCancelPayload = body
        const target = visits.find(v => v.bookingId === String(body.bookingId))!
        target.status = "cancelled"
        target.cancelReason = String(body.reason)
        target.version += 1
        await json(route, {
          mode: "sync",
          result: {
            message: "Запись отменена",
            data: {
              bookingId: target.bookingId,
              number: target.number,
              version: target.version,
              status: "cancelled",
              startsAt: target.startsAt,
              endsAt: target.endsAt,
            },
          },
        })
        return
      }
      if (pathname === "/api/v1/processings/service_appointments/commands/receive/run") {
        const body = route.request().postDataJSON() as JsonObject
        lastReceivePayload = body
        const target = visits.find(v => v.bookingId === String(body.bookingId))!
        target.status = "in_progress"
        target.workOrderId = workOrderId
        target.workOrder = "ЗН-2026-0001"
        target.version += 1
        await json(route, {
          mode: "sync",
          result: {
            message: "Автомобиль принят",
            data: {
              bookingId: target.bookingId,
              number: target.number,
              version: target.version,
              status: "in_progress",
              startsAt: target.startsAt,
              endsAt: target.endsAt,
              workOrderId,
            },
          },
        })
        return
      }
      if (pathname === "/api/v1/catalog/counterparties/lookup") {
        await json(route, { items: [{ id: customerId, name: "Иван Петров" }], hasMore: false })
        return
      }
      if (pathname === "/api/v1/catalog/vehicles/lookup") {
        await json(route, { items: [{ id: vehicleId, name: "VW Golf А001АА77" }], hasMore: false })
        return
      }
      const common = commonAPIResponse(pathname, manager)
      if (common !== undefined) {
        await json(route, common)
        return
      }
      await json(route, { items: [], total: 0 })
    })

    await page.goto(`/processings/service_appointments?date=${testDate}`)

    // 1. Calendar renders bays, equipment, load, and existing visit with norm-mismatch indicator
    await expect(page.getByText("Подъёмник поста 1")).toBeVisible()
    await expect(page.getByText("Стенд сход-развала")).toBeVisible()
    await expect(page.getByText(/Уточнить бронь: 1/)).toBeVisible()
    await expect(page.getByText(/А001АА77 VW Golf/)).toBeVisible()

    // 2. Book a new visit with ONLY phone and model (without calculation)
    await page.getByRole("button", { name: "Новая запись" }).click()
    const dialog = page.getByRole("dialog", { name: "Запись автомобиля в сервис" })
    await expect(dialog).toBeVisible()
    await dialog.getByLabel("Телефон клиента").fill("+7 999 555-44-33")
    await dialog.getByLabel("Марка и модель").fill("Kia Rio")
    await dialog.getByLabel("Причина визита").fill("Стук спереди")
    await dialog.getByRole("button", { name: "Записать автомобиль" }).click()
    await expect(dialog).toBeHidden()
    expect(lastBookPayload).toMatchObject({
      phone: "+7 999 555-44-33",
      model: "Kia Rio",
      subject: "Стук спереди",
    })
    await expect(page.getByText(/Kia Rio/)).toBeVisible()

    // 3. Switch to day list view, inspect norm mismatch and explicitly fit norm
    await page.getByRole("radio", { name: /Список на день/ }).click()
    await expect(page.getByText("Список записей на 2026-06-01")).toBeVisible()
    await expect(page.getByText("Отличается от брони")).toBeVisible()
    await page.getByRole("button", { name: /Привести к нормативу/ }).click()
    await expect(page.getByText(/Длительность записи БР-2026-00001 приведена к нормативу/)).toBeVisible()

    // 4. Cancel the second visit with reason
    const kiaRow = page.getByRole("row", { name: /Kia Rio/ })
    await kiaRow.getByRole("button", { name: "Отменить" }).click()
    const cancelDialog = page.getByRole("dialog", { name: /Отменить запись БР-2026-00002/ })
    await cancelDialog.getByLabel("Причина отмены").fill("Клиент перенёс")
    await cancelDialog.getByRole("button", { name: "Подтвердить отмену" }).click()
    await expect(cancelDialog).toBeHidden()
    expect(lastCancelPayload).toMatchObject({ bookingId: booking2Id, reason: "Клиент перенёс" })
    await expect(page.getByText("Причина: Клиент перенёс")).toBeVisible()

    // 5. Handover first visit to reception (creates work order and navigates to it)
    const golfRow = page.getByRole("row", { name: /VW Golf/ })
    await golfRow.getByRole("button", { name: "Принять" }).click()
    const receiveDialog = page.getByRole("dialog", { name: /Приёмка автомобиля по записи БР-2026-00001/ })
    await expect(receiveDialog).toBeVisible()
    await receiveDialog.locator("#sa-receive-customer").click()
    await page.getByRole("option", { name: /Иван Петров/ }).click()
    await receiveDialog.locator("#sa-receive-vehicle").click()
    await page.getByRole("option", { name: /VW Golf/ }).click()
    await receiveDialog.getByRole("button", { name: "Оформить заказ-наряд" }).click()
    await expect.poll(() => lastReceivePayload).toMatchObject({
      bookingId: booking1Id,
      customerId,
      vehicleId,
    })
  })

  test("переход из заявки на ремонт с предзаполнением норматива и откат переноса при конфликте", async ({ page }) => {
    await installSession(page, manager)
    const testDate = "2026-06-01"
    const visits: VisitState[] = [
      {
        bookingId: booking1Id,
        lineId: booking1LineId,
        resourceId: resPost1Id,
        number: "БР-2026-00001",
        version: 1,
        status: "confirmed",
        startsAt: `${testDate}T06:00:00Z`,
        endsAt: `${testDate}T07:00:00Z`,
        phone: "+7 900 111-22-33",
        model: "VW Golf",
        normMinutes: 0,
        bookedMinutes: 60,
        fittedMinutes: 0,
        normDiffers: false,
      },
    ]

    await page.route("**/api/v1/**", async route => {
      const url = new URL(route.request().url())
      const { pathname } = url
      if (pathname === "/api/v1/auth/me/permissions") {
        await json(route, { items: managerPermissions })
        return
      }
      if (pathname === "/api/v1/options") {
        await json(route, [
          { key: "work_orders", label: "Заказ-наряды", enabled: true },
          { key: "auto_service", label: "Автосервис", enabled: true },
          { key: "resource_scheduling", label: "Планирование ресурсов", enabled: true },
        ])
        return
      }
      if (pathname === "/api/v1/processings/service_appointments") {
        await json(route, appointmentsMeta)
        return
      }
      if (pathname === "/api/v1/processings/service_appointments/commands/day/preview") {
        await json(route, { message: "Запись в сервис", data: buildDayResponse(testDate, visits) })
        return
      }
      if (pathname === "/api/v1/processings/service_appointments/commands/prefill/preview") {
        await json(route, {
          message: "Запись по документу",
          data: {
            repairRequestId: requestId,
            repairRequest: "ЗР-2026-0099",
            clientName: "Сергей",
            phone: "+7 900 888-77-66",
            model: "Skoda Octavia",
            subject: "Плановое ТО",
            normMinutes: 120,
            fittedMinutes: 120,
          },
        })
        return
      }
      if (pathname === "/api/v1/processings/service_appointments/commands/reschedule/run") {
        await route.fulfill({
          status: 409,
          contentType: "application/json",
          body: JSON.stringify({ code: "TRADE_RESOURCE_CONFLICT", message: "Слот уже занят другой записью" }),
        })
        return
      }
      const common = commonAPIResponse(pathname, manager)
      if (common !== undefined) {
        await json(route, common)
        return
      }
      await json(route, { items: [], total: 0 })
    })

    await page.goto(`/processings/service_appointments?date=${testDate}&repairRequestId=${requestId}`)

    // Prefill banner displays request number, model, phone and norm
    await expect(page.getByText(/Запись по заявке на ремонт № ЗР-2026-0099/)).toBeVisible()
    await expect(page.getByText(/Норматив работ: 2 ч/)).toBeVisible()

    // Clicking "Записать" opens prefilled booking form
    await page.getByRole("button", { name: "Записать", exact: true }).click()
    const dialog = page.getByRole("dialog", { name: "Запись автомобиля в сервис" })
    await expect(dialog.getByLabel("Телефон клиента")).toHaveValue("+7 900 888-77-66")
    await expect(dialog.getByLabel("Марка и модель")).toHaveValue("Skoda Octavia")
    await dialog.getByRole("button", { name: "Отмена" }).click()

    // Keyboard reschedule conflict rolls back cleanly and displays error
    const eventCard = page.locator(`[data-calendar-event-id="${booking1Id}:${booking1LineId}"]`)
    await expect(eventCard).toBeVisible()
    await eventCard.focus()
    await page.keyboard.press("Enter")
    await page.keyboard.press("ArrowRight")
    await page.keyboard.press("Enter")
    await expect(page.getByText(/Слот уже занят другой записью — прежнее положение восстановлено/)).toBeVisible()
  })

  test("бухгалтер видит расписание только для чтения и скрытые записи маскируются", async ({ page }) => {
    await installSession(page, accountant)
    const testDate = "2026-06-01"
    const visits: VisitState[] = [
      {
        bookingId: booking1Id,
        lineId: booking1LineId,
        resourceId: resPost1Id,
        number: "БР-2026-00001",
        version: 1,
        status: "confirmed",
        startsAt: `${testDate}T06:00:00Z`,
        endsAt: `${testDate}T07:00:00Z`,
        normMinutes: 0,
        bookedMinutes: 60,
        fittedMinutes: 0,
        normDiffers: false,
        restricted: true,
      },
    ]

    await page.route("**/api/v1/**", async route => {
      const url = new URL(route.request().url())
      const { pathname } = url
      if (pathname === "/api/v1/auth/me/permissions") {
        await json(route, { items: accountantPermissions })
        return
      }
      if (pathname === "/api/v1/options") {
        await json(route, [
          { key: "work_orders", label: "Заказ-наряды", enabled: true },
          { key: "auto_service", label: "Автосервис", enabled: true },
          { key: "resource_scheduling", label: "Планирование ресурсов", enabled: true },
        ])
        return
      }
      if (pathname === "/api/v1/processings/service_appointments") {
        await json(route, appointmentsMeta)
        return
      }
      if (pathname === "/api/v1/processings/service_appointments/commands/day/preview") {
        await json(route, { message: "Запись в сервис", data: buildDayResponse(testDate, visits) })
        return
      }
      const common = commonAPIResponse(pathname, accountant)
      if (common !== undefined) {
        await json(route, common)
        return
      }
      await json(route, { items: [], total: 0 })
    })

    await page.goto(`/processings/service_appointments?date=${testDate}`)

    await expect(page.getByText("Подъёмник поста 1")).toBeVisible()
    await expect(page.getByText("Скрыто по правам: 1")).toBeVisible()
    await expect(page.getByRole("button", { name: "Новая запись" })).toHaveCount(0)
    await expect(page.locator("[data-resize-handle]")).toHaveCount(0)
  })
})
