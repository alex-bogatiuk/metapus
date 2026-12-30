import { test, expect, type Page } from "@playwright/test"
import { installSession, erpUser, commonAPIResponse, ids, json } from "./helpers"
import type { JsonObject } from "@/lib/json-value"
import type { ProcessingMetadataResponse } from "@/types/generated/http-contracts"

const dossierKey = "client_dossier"
const dossierPath = "/processings/" + dossierKey
const eventsKey = "customer_events"
const eventsPath = "/processings/" + eventsKey

const dossierMeta = (role: "manager" | "accountant"): ProcessingMetadataResponse => ({
  key: dossierKey,
  label: "Досье клиента и автомобиля",
  description: "Поиск, машины, доверенные лица, документы, работы, оборудование и следующее ТО.",
  subsystem: "Продажи",
  url: dossierPath,
  fields: [],
  tableParts: [],
  type: "processing",
  permission: `processing:${dossierKey}:run`,
  commands: [
    "search",
    "customer",
    "vehicle",
    "event_status",
    ...(role === "manager" ? ["create_request", "save_trustee", "save_vehicle_document", "save_equipment", "set_next_service"] : []),
  ].map((name) => ({
    key: name,
    label: name,
    mode: ["search", "customer", "vehicle", "event_status"].includes(name) ? "view" : "sync",
    preview: ["search", "customer", "vehicle", "event_status"].includes(name),
    sensitive: false,
    permission: `processing:${dossierKey}:${["search", "customer", "vehicle", "event_status"].includes(name) ? "run" : name}`,
  })),
})

const eventsMeta: ProcessingMetadataResponse = {
  key: eventsKey,
  label: "Обращения клиентов",
  description: "Регистрация",
  subsystem: "Продажи",
  url: eventsPath,
  fields: [],
  tableParts: [],
  type: "processing",
  permission: `processing:${eventsKey}:run`,
  commands: ["list", "open", "find", "change", "register", "contacts"].map((name) => ({
    key: name,
    label: name,
    mode: ["list", "open", "find"].includes(name) ? "view" : "sync",
    preview: name !== "register" && name !== "change",
    sensitive: false,
    permission: `processing:${eventsKey}:${["list", "open", "find"].includes(name) ? "run" : name}`,
  })),
}

async function setupDossierApp(page: Page, role: "manager" | "accountant") {
  const permissions = [
    `processing:${dossierKey}:run`,
    ...(role === "manager"
      ? [
          `processing:${dossierKey}:create_request`,
          `processing:${dossierKey}:save_trustee`,
          `processing:${dossierKey}:save_vehicle_document`,
          `processing:${dossierKey}:save_equipment`,
          `processing:${dossierKey}:set_next_service`,
          `processing:${eventsKey}:run`,
          `processing:${eventsKey}:register`,
          `processing:${eventsKey}:change`,
          `processing:${eventsKey}:contacts`,
          "document:repair_request:create",
          "document:repair_request:post",
          "document:repair_request:read",
        ]
      : []),
  ]
  const user = { ...erpUser, isAdmin: false, roles: [{ id: ids.user, name: role, isSystem: true, code: role }] }
  const writes: Array<{ cmd: string; body: JsonObject; idempotencyKey?: string }> = []
  const errors: string[] = []
  page.on("pageerror", (e) => errors.push(e.message))
  await installSession(page, user)

  const customerId = ids.merchant
  const vehicleId = ids.address
  const eventId = ids.wallet
  const createdReqId = "01960000-0000-7000-8000-000000009901"

  const trustees: JsonObject[] = []
  let nextServiceMileage = 60000
  let nextServiceNote = "ТО-60: масло и фильтры"
  let requestCreated = false

  const customerDossier = () => ({
    profile: {
      id: customerId,
      code: "CU-B",
      name: "Петров Новый",
      phone: "+7 900 999-88-77",
      email: "petrov@example.com",
    },
    vehicles: [
      {
        id: vehicleId,
        code: "VH-1",
        name: "VW Golf VII",
        vin: "WVWZZZ1JZXW000777",
        plate: "В888ВВ77",
        make: "Volkswagen",
        model: "Golf",
        mileage: 52000,
        warrantyUntil: "2028-01-15",
        nextServiceDate: "2027-03-01",
        nextServiceMileage,
        nextServiceNote,
        version: 2,
      },
    ],
    trustees,
    vehicleDocuments: [
      {
        id: "01960000-0000-7000-8000-000000009911",
        vehicleId,
        kind: "pts",
        kindLabel: "ПТС / ЭПТС",
        vehicleName: "VW Golf VII",
        number: "77 УЕ 777777",
        active: true,
        version: 1,
      },
    ],
    equipment: [
      {
        id: "01960000-0000-7000-8000-000000009912",
        vehicleId,
        vehicleName: "VW Golf VII",
        name: "Webasto Thermo Top",
        category: "Подогрев",
        serialNumber: "WB-999",
        active: true,
        version: 1,
      },
    ],
    contacts: [],
    interactions: [],
    documents: [],
    workHistory: [
      {
        date: "2026-03-10T10:00:00Z",
        vehicleId,
        vehicleName: "VW Golf VII",
        mileage: 45000,
        repairKind: "Техническое обслуживание",
        state: "Закрыт",
        previousOwner: true,
        works: [{ role: "work", itemId: ids.user, itemName: "Замена масла", quantity: "1", unit: "ч" }],
        parts: [{ role: "goods", itemId: ids.user, itemName: "Фильтр масляный", quantity: "1", unit: "шт" }],
      },
    ],
    recommendations: [],
    contracts: [],
    settlements: [],
    serviceEnabled: true,
    schedulingEnabled: true,
  })

  await page.route("**/api/v1/**", (route) => {
    const req = route.request()
    const { pathname } = new URL(req.url())
    if (pathname.endsWith("/auth/me/permissions")) return json(route, { items: permissions })
    if (pathname.endsWith("/options")) {
      return json(
        route,
        ["work_orders", "auto_service", "resource_scheduling"].map((k) => ({ key: k, label: k, enabled: true })),
      )
    }
    if (pathname === "/api/v1/processings") {
      return json(route, role === "manager" ? [dossierMeta(role), eventsMeta] : [dossierMeta(role)])
    }
    if (pathname === `/api/v1${dossierPath}`) return json(route, dossierMeta(role))
    if (pathname === `/api/v1${eventsPath}`) return json(route, eventsMeta)

    if (pathname.startsWith(`/api/v1${dossierPath}/commands/`)) {
      const parts = pathname.split("/")
      const cmd = parts[parts.length - 2]
      const mode = parts[parts.length - 1]
      const body: JsonObject = req.postDataJSON() ?? {}
      if (mode === "run") {
        writes.push({ cmd, body, idempotencyKey: req.headers()["idempotency-key"] })
        if (cmd === "save_trustee") {
          trustees.push({
            id: "01960000-0000-7000-8000-000000009921",
            counterpartyId: customerId,
            vehicleId,
            vehicleName: "VW Golf VII",
            fullName: String(body.fullName ?? ""),
            phone: String(body.phone ?? ""),
            relation: String(body.relation ?? ""),
            authorityDoc: String(body.authorityDoc ?? ""),
            active: true,
            version: 1,
          })
          return json(route, { result: { message: "Доверенное лицо сохранено", data: { id: "01960000-0000-7000-8000-000000009921" } } })
        }
        if (cmd === "set_next_service") {
          nextServiceMileage = Number(body.nextServiceMileage ?? 0)
          nextServiceNote = String(body.nextServiceNote ?? "")
          return json(route, { result: { message: "Следующее ТО обновлено", data: { id: vehicleId } } })
        }
        if (cmd === "create_request") {
          requestCreated = true
          return json(route, { result: { message: "Заявка на ремонт оформлена", data: { id: createdReqId, number: "ЗР-00042" } } })
        }
      }
      if (cmd === "search") {
        return json(route, {
          message: "Поиск в досье",
          data: {
            customers: [{ id: customerId, code: "CU-B", name: "Петров Новый", phone: "+7 900 999-88-77", matchedCar: "VW Golf VII В888ВВ77" }],
            vehicles: [{ id: vehicleId, code: "VH-1", name: "VW Golf VII", vin: "WVWZZZ1JZXW000777", plate: "В888ВВ77", ownerId: customerId, ownerName: "Петров Новый" }],
          },
        })
      }
      if (cmd === "customer") return json(route, { message: "Досье клиента", data: customerDossier() })
      if (cmd === "event_status") {
        return json(route, {
          message: "Переход из обращения",
          data: {
            eventId,
            state: "open",
            serviceEnabled: true,
            canCreate: !requestCreated,
            alreadyLinked: requestCreated,
            ...(requestCreated ? { repairRequestId: createdReqId, repairRequest: "ЗР-00042" } : {}),
            clientName: "Петров Новый",
            phone: "+7 900 999-88-77",
            subject: "Скрип тормозов",
            customerId,
            vehicles: customerDossier().vehicles,
          },
        })
      }
    }

    if (pathname.startsWith(`/api/v1${eventsPath}/commands/`)) {
      const cmd = pathname.split("/").at(-2)
      const eventRow = {
        id: eventId,
        version: 2,
        organizationId: ids.user,
        organization: "СТО-1",
        createdAt: "2026-06-02T06:00:00Z",
        customerId,
        customer: "Петров Новый",
        employee: "Мастер",
        person: "",
        channel: "phone",
        caller: "Петров Новый",
        phone: "+7 900 999-88-77",
        email: "",
        subject: "Скрип тормозов",
        goal: "",
        state: "open",
        result: "",
        refusal: "",
        history: [],
      }
      if (cmd === "open") return json(route, { message: "Обращение", data: eventRow })
      if (cmd === "contacts") return json(route, { message: "Контакты", data: [] })
      if (cmd === "list") return json(route, { message: "Обращения", data: { items: [eventRow] } })
    }

    return json(route, commonAPIResponse(pathname, user) ?? [])
  })

  return { writes, errors, customerId, eventId, createdReqId }
}

test("Досье клиента: поиск по госномеру, приватная история работ, доверенное лицо и следующее ТО", async ({ page }) => {
  test.setTimeout(120000)
  const { writes, errors } = await setupDossierApp(page, "manager")

  await page.goto(dossierPath)
  await page.getByLabel("Поиск клиента или автомобиля").fill("В888ВВ77")
  await page.getByRole("button", { name: "Найти", exact: true }).click()

  await expect(page.getByText("Петров Новый").first()).toBeVisible()
  await page.getByRole("button", { name: "Петров Новый", exact: true }).first().click()

  await expect(page.getByRole("heading", { name: "Петров Новый" })).toBeVisible()
  await expect(page.getByText("VW Golf VII")).toBeVisible()
  await expect(page.getByText("ТО-60: масло и фильтры")).toBeVisible()

  // Update Next ТО.
  await page.getByRole("button", { name: "Следующее ТО", exact: true }).click()
  await page.getByLabel("Пробег ТО (км)").fill("75000")
  await page.getByLabel("Примечание к следующему ТО").fill("ТО-75: ремень и масло")
  await page.getByRole("button", { name: "Сохранить", exact: true }).click()
  await expect(page.getByText("ТО-75: ремень и масло")).toBeVisible()

  // Add a trustee.
  await page.getByRole("tab", { name: /Доверенные лица/ }).click()
  await page.getByRole("button", { name: "Добавить доверенное лицо" }).click()
  await page.getByLabel("ФИО").fill("Смирнов Водитель")
  await page.getByLabel("Телефон").fill("+7 900 333-44-55")
  await page.getByRole("button", { name: "Сохранить", exact: true }).click()
  await expect(page.getByText("Смирнов Водитель")).toBeVisible()

  // Check Documents & Equipment tab.
  await page.getByRole("tab", { name: /Документы и оборудование/ }).click()
  await expect(page.getByText("77 УЕ 777777")).toBeVisible()
  await expect(page.getByText("Webasto Thermo Top")).toBeVisible()

  // Check Work History tab: previous owner's repair history preserved WITHOUT prices or contacts.
  await page.getByRole("tab", { name: /История работ/ }).click()
  await expect(page.getByText("Предыдущий владелец · без контактов и расчётов")).toBeVisible()
  await expect(page.getByText(/Замена масла/)).toBeVisible()
  await expect(page.getByText(/Фильтр масляный/)).toBeVisible()

  expect(writes).toHaveLength(2)
  expect(writes[0].cmd).toBe("set_next_service")
  expect(writes[0].idempotencyKey).toBeTruthy()
  expect(writes[1].cmd).toBe("save_trustee")
  expect(writes[1].idempotencyKey).toBeTruthy()
  expect(errors).toEqual([])
})

test("Переход из обращения в заявку на ремонт с автоподстановкой машины", async ({ page }) => {
  test.setTimeout(120000)
  const { writes, errors, eventId, createdReqId } = await setupDossierApp(page, "manager")

  await page.goto(`${eventsPath}?state=open&event=${eventId}`)
  await expect(page.getByRole("link", { name: "Досье клиента" })).toBeVisible()
  await page.getByRole("button", { name: "Оформить заявку на ремонт" }).click()

  await expect(page.getByLabel("Марка и модель")).toHaveValue("VW Golf VII")
  await expect(page.getByLabel("Причина обращения")).toHaveValue("Скрип тормозов")
  await page.getByRole("button", { name: "Создать заявку", exact: true }).click()

  await page.waitForURL(`**/documents/repair-requests/${createdReqId}`)
  expect(writes.some((w) => w.cmd === "create_request" && Boolean(w.idempotencyKey))).toBe(true)
  expect(errors).toEqual([])
})

test("Бухгалтер открывает досье только для чтения", async ({ page }) => {
  test.setTimeout(120000)
  const { errors, customerId } = await setupDossierApp(page, "accountant")

  await page.goto(`${dossierPath}?customer=${customerId}`)
  await expect(page.getByRole("heading", { name: "Петров Новый" })).toBeVisible()
  await expect(page.getByRole("button", { name: "Следующее ТО" })).toHaveCount(0)
  await page.getByRole("tab", { name: /Доверенные лица/ }).click()
  await expect(page.getByRole("button", { name: "Добавить доверенное лицо" })).toHaveCount(0)
  expect(errors).toEqual([])
})
