import { expect, test } from "@playwright/test"
import { commonAPIResponse, erpUser, installSession, json } from "./helpers"
import type {
  EquipmentDevice,
  EquipmentJob,
  EquipmentProbeRequest,
  EquipmentUser,
  EquipmentWorkplace,
} from "../types/generated/http-contracts"

const ORG_1 = "10000000-0000-4000-8000-000000000101"
const ORG_2 = "10000000-0000-4000-8000-000000000102"
const USER_ADMIN = "10000000-0000-4000-8000-000000000001"
const USER_OP_1 = "10000000-0000-4000-8000-000000000201"
const USER_OP_2 = "10000000-0000-4000-8000-000000000202"
const WP_1 = "10000000-0000-4000-8000-000000000301"
const WP_2 = "10000000-0000-4000-8000-000000000302"
const AGENT_1 = "10000000-0000-4000-8000-000000000401"
const PAIR_1 = "10000000-0000-4000-8000-000000000501"
const PAIR_2 = "10000000-0000-4000-8000-000000000502"
const DEV_1 = "10000000-0000-4000-8000-000000000601"
const DEV_2 = "10000000-0000-4000-8000-000000000602"
const JOB_1 = "10000000-0000-4000-8000-000000000701"
const JOB_2 = "10000000-0000-4000-8000-000000000702"
const JOB_FOREIGN = "10000000-0000-4000-8000-000000000799"
const PHYSICAL_KEY_1 = "a".repeat(64)
const PHYSICAL_KEY_2 = "b".repeat(64)

const eqUsers: EquipmentUser[] = [
  { id: USER_OP_1, email: "op1@example.test", displayName: "Иван Оператор", active: true },
  { id: USER_OP_2, email: "op2@example.test", displayName: "Мария Кассир", active: true },
]

const orgRows = [
  { id: ORG_1, code: "ORG-1", name: "ООО Альфа", isFolder: false, deletionMark: false, version: 1, attributes: {} },
  { id: ORG_2, code: "ORG-2", name: "ООО Бета", isFolder: false, deletionMark: false, version: 1, attributes: {} },
]

function equipmentOption(enabled: boolean) {
  return [{
    key: "equipment",
    label: "Подключаемое оборудование",
    layer: "platform",
    enabled,
    enabledByDefault: false,
    dependsOn: [],
  }]
}

test("admin creates workplace preserving users across search, resolves 409 conflict, pairs with checkId & step-up, approves device and revokes even when option disabled", async ({ page }) => {
  const adminUser = { ...erpUser, id: USER_ADMIN, isAdmin: true, mfaEnabled: true }
  await installSession(page, adminUser)

  let optionEnabled = true
  let workplaces: EquipmentWorkplace[] = []
  let devices: EquipmentDevice[] = []
  let stepUpApprovedActions = new Set<string>()
  let putCalls = 0
  let pairingSeq = 0
  let lastSavedUserIds: string[] = []

  await page.route("**/api/v1/**", async (route) => {
    const req = route.request()
    const url = new URL(req.url())
    const path = url.pathname
    const method = req.method()

    if (path === "/api/v1/auth/me/permissions") {
      return json(route, { items: ["system:admin", "equipment:read", "equipment:manage", "equipment:diagnose", "catalog:organization:read"] })
    }
    if (path === "/api/v1/options") return json(route, equipmentOption(optionEnabled))
    if (path === "/api/v1/catalog/organizations") {
      return json(route, { items: orgRows, hasMore: false, hasPrev: false, totalCount: orgRows.length })
    }
    if (path === "/api/v1/equipment/users") {
      const search = (url.searchParams.get("search") ?? "").toLowerCase()
      const ids = (url.searchParams.get("ids") ?? "").split(",").filter(Boolean)
      const list = eqUsers.filter((u) =>
        ids.includes(u.id) ||
        !search ||
        u.displayName.toLowerCase().includes(search) ||
        u.email.toLowerCase().includes(search),
      )
      return json(route, list)
    }
    if (path === "/api/v1/equipment/workplaces" && method === "GET") {
      return json(route, workplaces)
    }
    if (path === "/api/v1/equipment/workplaces" && method === "POST") {
      const body = JSON.parse(req.postData() || "{}") as { organizationId: string; code: string; name: string; userIds: string[] }
      lastSavedUserIds = body.userIds
      const created: EquipmentWorkplace = {
        id: WP_1,
        organizationId: body.organizationId,
        code: body.code,
        name: body.name,
        version: 1,
        enabled: true,
        online: false,
        userIds: body.userIds,
      }
      workplaces = [created]
      return json(route, created, 201)
    }
    if (path === `/api/v1/equipment/workplaces/${WP_1}` && method === "GET") {
      return json(route, workplaces[0])
    }
    if (path === `/api/v1/equipment/workplaces/${WP_1}` && method === "PUT") {
      putCalls++
      const body = JSON.parse(req.postData() || "{}") as { organizationId: string; code: string; name: string; enabled: boolean; version: number; userIds: string[] }
      // Simulate concurrent modification on first PUT
      if (putCalls === 1) {
        workplaces[0] = { ...workplaces[0], version: 2 }
        return json(route, { code: "CONFLICT", message: "Конфликт версий" }, 409)
      }
      lastSavedUserIds = body.userIds
      workplaces[0] = {
        ...workplaces[0],
        code: body.code,
        name: body.name,
        enabled: body.enabled,
        version: body.version + 1,
        userIds: body.userIds,
      }
      return json(route, workplaces[0], 200)
    }
    if (path === `/api/v1/equipment/workplaces/${WP_1}/pairings` && method === "POST") {
      pairingSeq++
      const pairingId = pairingSeq === 1 ? PAIR_1 : PAIR_2
      // Simulate agent registering right after issuance
      workplaces[0] = {
        ...workplaces[0],
        pending: {
          pairingId,
          agentId: AGENT_1,
          checkId: pairingSeq === 1 ? "0000000401" : "1111110401",
          status: "pending",
        },
      }
      return json(route, {
        pairingId,
        code: "ONE_TIME_SECRET_CODE_43_CHARS_NEVER_STORAGE",
        expiresAt: new Date(Date.now() + 5 * 60 * 1000).toISOString(),
      }, 201)
    }
    if (path === `/api/v1/equipment/pairings/${PAIR_1}/approve` && method === "POST") {
      if (!stepUpApprovedActions.has("equipment.approve")) {
        return json(route, { code: "STEP_UP_REQUIRED", message: "Требуется подтверждение", details: { actionCode: "equipment.approve" } }, 403)
      }
      workplaces[0] = {
        ...workplaces[0],
        pending: undefined,
        agentId: AGENT_1,
        online: true,
        agentVersion: "0.2.0",
        lastSeen: "2026-12-30T10:00:00Z",
      }
      devices = [{
        id: DEV_1,
        physicalKey: PHYSICAL_KEY_1,
        adapter: "emulator.printer@1",
        version: 1,
        capabilities: ["device.status@1", "label.print@1"],
        state: "candidate",
      }]
      return route.fulfill({ status: 204 })
    }
    if (path === `/api/v1/equipment/agents/${AGENT_1}/revoke` && method === "POST") {
      if (!stepUpApprovedActions.has("equipment.revoke")) {
        return json(route, { code: "STEP_UP_REQUIRED", message: "Требуется подтверждение", details: { actionCode: "equipment.revoke" } }, 403)
      }
      workplaces[0] = {
        ...workplaces[0],
        agentId: undefined,
        online: false,
        lastSeen: undefined,
        agentVersion: undefined,
        version: workplaces[0].version + 1,
      }
      devices = []
      return route.fulfill({ status: 204 })
    }
    if (path === "/api/v1/auth/step-up" && method === "POST") {
      const body = JSON.parse(req.postData() || "{}") as { actionCode: string }
      stepUpApprovedActions.add(body.actionCode)
      return json(route, { actionCode: body.actionCode, expiresAt: new Date(Date.now() + 5 * 60 * 1000).toISOString() })
    }
    if (path === `/api/v1/equipment/workplaces/${WP_1}/devices` && method === "GET") {
      return json(route, devices)
    }
    if (path === `/api/v1/equipment/devices/${DEV_1}/approve` && method === "POST") {
      devices = [{ ...devices[0], state: "active", version: 2 }]
      return route.fulfill({ status: 204 })
    }
    if (path === "/api/v1/equipment/jobs" && method === "GET") {
      return json(route, { items: [] })
    }
    return json(route, commonAPIResponse(path, adminUser) ?? { items: [] })
  })

  await page.goto("/admin/equipment")
  await expect(page.getByTestId("equipment-empty-workplaces")).toBeVisible()

  // 1. Create workplace, select user 1, search for user 2 (must NOT drop user 1!), select user 2
  await page.getByTestId("create-workplace-button").click()
  await page.getByLabel("Организация").click()
  await page.getByRole("option", { name: "ООО Альфа (ORG-1)" }).click()
  await page.getByLabel("Код").fill("KASSA-01")
  await page.getByLabel("Наименование").fill("Касса № 1")
  await page.getByLabel(/Иван Оператор/).check()
  await page.getByLabel("Назначенные пользователи").fill("Мария")
  await expect(page.getByTestId("selected-users-chips")).toContainText("Иван Оператор")
  await page.getByLabel(/Мария Кассир/).check()
  await page.getByTestId("workplace-save-button").click()

  expect(lastSavedUserIds).toEqual([USER_OP_1, USER_OP_2])
  await expect(page.getByTestId("selected-workplace-card")).toContainText("Касса № 1")

  // 2. Edit workplace → hit 409 version conflict → reload fresh version → save cleanly
  await page.getByTestId("edit-workplace-button").click()
  await expect(page.getByLabel("Организация")).toBeDisabled()
  await page.getByLabel("Наименование").fill("Касса № 1 · Главная")
  await page.getByTestId("workplace-save-button").click()
  await expect(page.getByTestId("workplace-version-conflict")).toBeVisible()
  await page.getByRole("button", { name: "Загрузить актуальную версию" }).click()
  await expect(page.getByTestId("workplace-version-conflict")).toBeHidden()
  await page.getByLabel("Наименование").fill("Касса № 1 · Главная")
  await page.getByTestId("workplace-save-button").click()
  await expect(page.getByTestId("selected-workplace-card")).toContainText("Касса № 1 · Главная")

  // 3. Pairing wizard: code masked by default, never in localStorage/sessionStorage, checkId verified, step-up cancel then approve
  await page.getByTestId("open-pairing-wizard-button").click()
  await page.getByTestId("issue-pairing-button").click()
  // Either waiting step appears with masked code, or poll transitions straight to checkId verify
  const storageSnapshot = await page.evaluate(() => ({
    local: JSON.stringify(localStorage),
    session: JSON.stringify(sessionStorage),
  }))
  expect(storageSnapshot.local).not.toContain("ONE_TIME_SECRET_CODE")
  expect(storageSnapshot.session).not.toContain("ONE_TIME_SECRET_CODE")

  await expect(page.getByTestId("pairing-check-id")).toHaveText("0000000401", { timeout: 5000 })
  await expect(page.getByTestId("approve-pairing-button")).toBeDisabled()
  await page.getByLabel(/Я сверил checkId/).check()
  await expect(page.getByTestId("approve-pairing-button")).toBeEnabled()

  // First click opens Step-Up dialog; cancel it and verify clean handling
  await page.getByTestId("approve-pairing-button").click()
  await expect(page.getByRole("heading", { name: "Подтверждение действия" })).toBeVisible()
  await page.getByRole("dialog", { name: "Подтверждение действия" }).getByRole("button", { name: "Отмена" }).click()
  await expect(page.getByTestId("pairing-wizard-error")).toContainText("step-up MFA")

  // Second click completes Step-Up and approves installation
  await page.getByTestId("approve-pairing-button").click()
  await page.getByLabel("Пароль").fill("Admin123!")
  await page.getByLabel("Код TOTP").fill("123456")
  await page.getByRole("dialog", { name: "Подтверждение действия" }).getByRole("button", { name: "Подтвердить" }).click()

  await expect(page.getByRole("heading", { name: "Установка агента подтверждена" })).toBeVisible()
  await page.getByRole("button", { name: "Готово" }).click()

  // 4. Separate device confirmation step (candidate -> active)
  await expect(page.getByTestId("agent-status-badge")).toHaveText("Агент на связи")
  await expect(page.getByTestId("agent-version")).toHaveText("0.2.0")
  await expect(page.getByTestId(`candidate-device-${DEV_1}`)).toBeVisible()
  await page.getByTestId(`approve-device-button-${DEV_1}`).click()
  await expect(page.getByTestId(`active-device-${DEV_1}`)).toBeVisible()

  // 5. Disable equipment option -> banner visible, create/edit disabled, BUT lawful revoke remains available!
  optionEnabled = false
  await page.reload()
  await expect(page.getByTestId("equipment-option-disabled-banner")).toBeVisible()
  await expect(page.getByTestId("create-workplace-button")).toBeDisabled()
  await expect(page.getByTestId("revoke-agent-button")).toBeEnabled()

  await page.getByTestId("revoke-agent-button").click()
  await page.getByTestId("confirm-revoke-agent-button").click()
  await page.getByLabel("Пароль").fill("Admin123!")
  await page.getByLabel("Код TOTP").fill("654321")
  await page.getByRole("dialog", { name: "Подтверждение действия" }).getByRole("button", { name: "Подтвердить" }).click()

  await expect(page.getByTestId("agent-status-badge")).toHaveText("Агент не привязан")
})

test("operator runs check with idempotency retry, distinguishes offline device read from agent outage, handles dispatch disabled & D01 card, stops polling on terminal/hidden", async ({ page }) => {
  const operatorUser = { ...erpUser, id: USER_OP_1, isAdmin: false, email: "op1@example.test", fullName: "Иван Оператор" }
  await installSession(page, operatorUser)

  const workplaces: EquipmentWorkplace[] = [{
    id: WP_1,
    organizationId: ORG_1,
    code: "POS-01",
    name: "Магазин № 1 · Касса № 1",
    version: 2,
    enabled: true,
    online: true,
    agentVersion: "0.2.0",
    lastSeen: "2026-12-30T10:00:00Z",
    // Operator projection intentionally omits userIds, agentId, pending!
  }]
  const devices: EquipmentDevice[] = [{
    id: DEV_1,
    adapter: "emulator.printer@1",
    version: 4,
    capabilities: ["device.status@1", "label.print@1"],
    state: "active",
  }]

  const seenKeys: string[] = []
  let checkAttempts = 0
  let jobPolls = 0
  let dispatchDisabled = false
  let currentJob: EquipmentJob = {
    id: JOB_1,
    workplaceId: WP_1,
    operation: "device.status",
    status: "queued",
    cancelRequested: false,
    version: 1,
    createdAt: "2026-12-30T10:01:00Z",
  }
  const markingJob: EquipmentJob = {
    id: JOB_2,
    workplaceId: WP_1,
    operation: "marking.check",
    status: "succeeded",
    cancelRequested: false,
    version: 4,
    createdAt: "2026-12-30T09:50:00Z",
    resultCode: "marking_checked",
    marking: {
      source: "emulator.local",
      decision: "allow",
      reference: "20000000-0000-4000-8000-000000000099",
      checkedAt: "2026-12-30T09:50:02Z",
    },
  }

  await page.route("**/api/v1/**", async (route) => {
    const req = route.request()
    const url = new URL(req.url())
    const path = url.pathname
    const method = req.method()

    if (path === "/api/v1/auth/me/permissions") {
      return json(route, { items: ["equipment:read", "equipment:diagnose", "catalog:organization:read"] })
    }
    if (path === "/api/v1/options") return json(route, equipmentOption(true))
    if (path === "/api/v1/catalog/organizations") {
      return json(route, { items: [orgRows[0]], hasMore: false, hasPrev: false, totalCount: 1 })
    }
    if (path === "/api/v1/equipment/workplaces") return json(route, workplaces)
    if (path === `/api/v1/equipment/workplaces/${WP_1}/devices`) return json(route, devices)
    if (path === `/api/v1/equipment/devices/${DEV_1}/check` && method === "POST") {
      const body = JSON.parse(req.postData() || "{}") as EquipmentProbeRequest
      expect(body.marking).toBeUndefined()
      expect(body).toEqual({ workplaceId: WP_1, bindingVersion: 2, settingsVersion: 4 })
      if (dispatchDisabled) {
        return json(route, { code: "CONFLICT", message: "Выдача заданий оборудования отключена на сервере" }, 409)
      }
      const key = req.headers()["idempotency-key"] ?? ""
      seenKeys.push(key)
      checkAttempts++
      // First attempt loses reply (503) — retry MUST reuse the exact same Idempotency-Key!
      if (checkAttempts === 1) {
        return json(route, { message: "Временная ошибка" }, 503)
      }
      return json(route, { jobId: JOB_1 }, 202)
    }
    if (path === "/api/v1/equipment/jobs" && method === "GET") {
      return json(route, { items: [currentJob, markingJob] })
    }
    if (path === `/api/v1/equipment/jobs/${JOB_1}` && method === "GET") {
      jobPolls++
      if (jobPolls === 1) {
        currentJob = { ...currentJob, status: "running", version: 3 }
      } else {
        // Succeeded status_read with deviceState=offline (reliable read, NOT transport error!)
        currentJob = { ...currentJob, status: "succeeded", version: 4, resultCode: "status_read", deviceState: "offline" }
      }
      return json(route, currentJob)
    }
    if (path === `/api/v1/equipment/jobs/${JOB_2}` && method === "GET") {
      return json(route, markingJob)
    }
    return json(route, commonAPIResponse(path, operatorUser) ?? { items: [] })
  })

  await page.goto("/admin/equipment")
  await expect(page.getByTestId("create-workplace-button")).toHaveCount(0)
  await expect(page.getByTestId("edit-workplace-button")).toHaveCount(0)
  await expect(page.getByTestId(`active-device-${DEV_1}`)).toBeVisible()

  // Launch check: first attempt gets 503, UI keeps same Idempotency-Key and lets operator retry cleanly
  await page.getByTestId(`check-device-button-${DEV_1}`).click()
  const confirmDialog = page.getByRole("dialog", { name: "Подтверждение проверки устройства" })
  await expect(confirmDialog.getByText("ООО Альфа (ORG-1)")).toBeVisible()
  await expect(confirmDialog.getByText("Проверка состояния (device.status@1)")).toBeVisible()
  await page.getByTestId("confirm-device-check-button").click()
  await expect(page.getByText("Повтор той же операции")).toBeVisible()

  await page.getByTestId("confirm-device-check-button").click()
  expect(seenKeys).toHaveLength(2)
  expect(seenKeys[0]).toBeTruthy()
  expect(seenKeys[1]).toBe(seenKeys[0])

  // Job card opens, polls until terminal, shows reliable offline read, then STOPS polling
  await expect(page.getByTestId("equipment-job-card")).toBeVisible()
  await expect(page.getByTestId("equipment-job-status-badge")).toContainText("Не в сети", { timeout: 6000 })
  await expect(page.getByTestId("equipment-job-device-state")).toContainText("offline")
  await expect(page.getByText("достоверно прочитано адаптером")).toBeVisible()

  const pollsAfterTerminal = jobPolls
  await page.waitForTimeout(2200)
  expect(jobPolls).toBe(pollsAfterTerminal)

  // Close sheet and open D01 marking job from history — verify safe projection
  await page.keyboard.press("Escape")
  await page.getByTestId(`job-history-row-${JOB_2}`).click()
  await expect(page.getByText("Стендовая проверка маркировки (D01)")).toBeVisible()
  await expect(page.getByText("Локальный модуль эмулятора", { exact: true })).toBeVisible()
  await page.keyboard.press("Escape")

  // Simulate EQUIPMENT_DISPATCH_ENABLED=false -> shows server message without fake job confirmation
  dispatchDisabled = true
  await page.getByTestId(`check-device-button-${DEV_1}`).click()
  await page.getByTestId("confirm-device-check-button").click()
  await expect(page.getByText("Выдача заданий оборудования отключена на сервере")).toBeVisible()
  await expect(page.getByTestId("equipment-job-card")).toHaveCount(0)
})

test("job card distinguishes cancel request from completion race, pauses polling when hidden, and clears workplace on assignment loss", async ({ page }) => {
  const opUser = { ...erpUser, id: USER_OP_1, isAdmin: false }
  await installSession(page, opUser)

  let assigned = true
  let jobPolls = 0
  let cancelCalled = false
  let jobState: EquipmentJob = {
    id: JOB_1,
    workplaceId: WP_1,
    operation: "device.status",
    status: "running",
    cancelRequested: false,
    version: 3,
    createdAt: "2026-12-30T10:01:00Z",
  }

  await page.route("**/api/v1/**", async (route) => {
    const url = new URL(route.request().url())
    const path = url.pathname
    const method = route.request().method()

    if (path === "/api/v1/auth/me/permissions") {
      return json(route, { items: ["equipment:read", "equipment:diagnose", "catalog:organization:read"] })
    }
    if (path === "/api/v1/options") return json(route, equipmentOption(true))
    if (path === "/api/v1/catalog/organizations") {
      return json(route, { items: [orgRows[0]], hasMore: false, hasPrev: false, totalCount: 1 })
    }
    if (path === "/api/v1/equipment/workplaces") {
      return json(route, assigned ? [{
        id: WP_1, organizationId: ORG_1, code: "POS-01", name: "Касса № 1", version: 1, enabled: true, online: true, agentVersion: "0.2.0", lastSeen: "2026-12-30T10:00:00Z",
      }] : [])
    }
    if (path === `/api/v1/equipment/workplaces/${WP_1}/devices`) {
      if (!assigned) return json(route, { code: "NOT_FOUND", message: "Not found" }, 404)
      return json(route, [{ id: DEV_1, adapter: "emulator.printer@1", version: 1, capabilities: ["device.status@1"], state: "active" }])
    }
    if (path === "/api/v1/equipment/jobs") {
      if (!assigned) return json(route, { code: "NOT_FOUND", message: "Not found" }, 404)
      return json(route, { items: [jobState] })
    }
    if (path === `/api/v1/equipment/jobs/${JOB_1}` && method === "GET") {
      jobPolls++
      if (cancelCalled && jobPolls >= 4) {
        // Race with driver completion: confirmed server result wins!
        jobState = { ...jobState, status: "succeeded", version: 5, resultCode: "status_read", deviceState: "busy", cancelRequested: true }
      }
      return json(route, jobState)
    }
    if (path === `/api/v1/equipment/jobs/${JOB_1}/cancel` && method === "POST") {
      cancelCalled = true
      jobState = { ...jobState, status: "running", version: 4, cancelRequested: true }
      return route.fulfill({ status: 204 })
    }
    return json(route, commonAPIResponse(path, opUser) ?? { items: [] })
  })

  await page.goto(`/admin/equipment/jobs/${JOB_1}`)
  await expect(page.getByTestId("equipment-job-status-badge")).toHaveText("Выполняется")

  // Hide document -> polling must stop
  await page.evaluate(() => {
    Object.defineProperty(document, "visibilityState", { configurable: true, value: "hidden" })
    document.dispatchEvent(new Event("visibilitychange"))
  })
  const pollsWhileHiddenStart = jobPolls
  await page.waitForTimeout(2000)
  expect(jobPolls).toBe(pollsWhileHiddenStart)

  // Restore visibility -> polling resumes and refreshes immediately
  await page.evaluate(() => {
    Object.defineProperty(document, "visibilityState", { configurable: true, value: "visible" })
    document.dispatchEvent(new Event("visibilitychange"))
  })
  await expect.poll(() => jobPolls).toBeGreaterThan(pollsWhileHiddenStart)

  // Request cancel while running -> first shows "Запрошена отмена", then driver result ("Занято") wins on race
  await page.getByRole("button", { name: "Отменить задание" }).click()
  await expect(page.getByTestId("equipment-job-status-badge")).toContainText(/Запрошена отмена|Занято/, { timeout: 5000 })
  await expect(page.getByTestId("equipment-job-status-badge")).toContainText("Занято", { timeout: 6000 })
  // Regression: once terminal, no stale "waiting for confirmation" or "Запрошена отмена" banner stays on screen
  await expect(page.getByText("Ожидаем подтверждённый итог от агента")).toHaveCount(0)
  await expect(page.getByText("Запрошена отмена")).toHaveCount(0)
  await expect(page.getByText("устройство успело вернуть подтверждённый результат")).toBeVisible()

  // Navigate to /admin/equipment, then revoke operator assignment -> refresh clears selection & shows notice
  await page.goto("/admin/equipment")
  await expect(page.getByTestId("selected-workplace-card")).toBeVisible()
  assigned = false
  await page.getByRole("button", { name: "Обновить" }).click()
  await expect(page.getByTestId("equipment-selection-notice")).toBeVisible()
  await expect(page.getByTestId("selected-workplace-card")).toHaveCount(0)
})

test("reader-only, unauthorized user, stale workplace response, pagination and tablet second session", async ({ browser }) => {
  // 1. User without equipment:read is blocked by PermissionGate
  const noAccessCtx = await browser.newContext()
  const noAccessPage = await noAccessCtx.newPage()
  await installSession(noAccessPage, { ...erpUser, isAdmin: false })
  await noAccessPage.route("**/api/v1/**", (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/auth/me/permissions") return json(route, { items: [] })
    return json(route, commonAPIResponse(path, erpUser) ?? { items: [] })
  })
  await noAccessPage.goto("/admin/equipment")
  await expect(noAccessPage.getByText("Нет доступа к подключаемому оборудованию")).toBeVisible()
  await noAccessCtx.close()

  // 2. Reader-only user: cannot launch checks, rejects stale responses across workplace switches, paginates history, foreign job card gets 404
  const readerCtx = await browser.newContext()
  const page = await readerCtx.newPage()
  const readerUser = { ...erpUser, id: USER_OP_2, isAdmin: false }
  await installSession(page, readerUser)

  const workplaces: EquipmentWorkplace[] = [
    { id: WP_1, organizationId: ORG_1, code: "W-1", name: "Место 1", version: 1, enabled: true, online: true, agentVersion: "0.2.0", lastSeen: "2026-12-30T10:00:00Z" },
    { id: WP_2, organizationId: ORG_1, code: "W-2", name: "Место 2", version: 1, enabled: true, online: false, agentVersion: "0.2.0", lastSeen: "2026-12-30T08:00:00Z" },
  ]

  await page.route("**/api/v1/**", async (route) => {
    const url = new URL(route.request().url())
    const path = url.pathname
    if (path === "/api/v1/auth/me/permissions") {
      return json(route, { items: ["equipment:read", "catalog:organization:read"] })
    }
    if (path === "/api/v1/options") return json(route, equipmentOption(true))
    if (path === "/api/v1/catalog/organizations") {
      return json(route, { items: [orgRows[0]], hasMore: false, hasPrev: false, totalCount: 1 })
    }
    if (path === "/api/v1/equipment/workplaces") return json(route, workplaces)
    if (path === `/api/v1/equipment/workplaces/${WP_1}/devices`) {
      // Delay WP_1 response so WP_2 wins cleanly without stale overwrite
      await new Promise((r) => setTimeout(r, 250))
      return json(route, [{ id: DEV_1, adapter: "emulator.printer@1", version: 1, capabilities: ["device.status@1"], state: "active" }])
    }
    if (path === `/api/v1/equipment/workplaces/${WP_2}/devices`) {
      return json(route, [{ id: DEV_2, adapter: "emulator.register@1", version: 1, capabilities: ["device.status@1"], state: "active" }])
    }
    if (path === "/api/v1/equipment/jobs") {
      const wpId = url.searchParams.get("workplaceId")
      const after = url.searchParams.get("after")
      if (wpId === WP_2 && !after) {
        return json(route, {
          items: [{ id: JOB_1, workplaceId: WP_2, operation: "device.status", status: "succeeded", cancelRequested: false, version: 3, createdAt: "2026-12-30T10:05:00Z" }],
          nextCursor: JOB_1,
        })
      }
      if (wpId === WP_2 && after === JOB_1) {
        return json(route, {
          items: [{ id: JOB_2, workplaceId: WP_2, operation: "device.status", status: "failed", cancelRequested: false, version: 3, createdAt: "2026-12-30T09:05:00Z" }],
        })
      }
      return json(route, { items: [] })
    }
    if (path === `/api/v1/equipment/jobs/${JOB_FOREIGN}`) {
      return json(route, { code: "NOT_FOUND", message: "Not found" }, 404)
    }
    return json(route, commonAPIResponse(path, readerUser) ?? { items: [] })
  })

  await page.goto("/admin/equipment")
  await page.getByTestId("workplace-item-W-1").click()
  await page.getByTestId("workplace-item-W-2").click()
  // Wait longer than WP_1 delay and verify WP_2 device stays displayed (no stale overwrite!)
  await page.waitForTimeout(400)
  await expect(page.getByTestId(`active-device-${DEV_2}`)).toBeVisible()
  await expect(page.getByTestId(`active-device-${DEV_1}`)).toHaveCount(0)
  // Reader-only cannot start checks
  await expect(page.getByTestId(`check-device-button-${DEV_2}`)).toHaveCount(0)
  // Cursor pagination loads page 2
  await page.getByTestId("load-more-jobs-button").click()
  await expect(page.getByTestId(`job-history-row-${JOB_2}`)).toBeVisible()
  // Direct link to foreign job returns clear 404 card without leaking data
  await page.goto(`/admin/equipment/jobs/${JOB_FOREIGN}`)
  await expect(page.getByText("Задание недоступно или не найдено")).toBeVisible()
  await readerCtx.close()

  // 3. Second permitted user on a tablet (touch + portrait 768x1024 and landscape 1024x768)
  for (const viewport of [{ width: 768, height: 1024 }, { width: 1024, height: 768 }]) {
    const tabletCtx = await browser.newContext({ viewport, hasTouch: true, isMobile: false })
    const tabletPage = await tabletCtx.newPage()
    const secondUser = { ...erpUser, id: USER_OP_2, isAdmin: false, email: "tablet@example.test", fullName: "Второй Пользователь" }
    await installSession(tabletPage, secondUser)
    await tabletPage.route("**/api/v1/**", (route) => {
      const path = new URL(route.request().url()).pathname
      if (path === "/api/v1/auth/me/permissions") {
        return json(route, { items: ["equipment:read", "equipment:diagnose", "catalog:organization:read"] })
      }
      if (path === "/api/v1/options") return json(route, equipmentOption(true))
      if (path === `/api/v1/equipment/jobs/${JOB_1}`) {
        return json(route, {
          id: JOB_1,
          workplaceId: WP_1,
          operation: "device.status",
          status: "succeeded",
          cancelRequested: false,
          version: 4,
          createdAt: "2026-12-30T10:05:00Z",
          resultCode: "status_read",
          deviceState: "ready",
        })
      }
      return json(route, commonAPIResponse(path, secondUser) ?? { items: [] })
    })

    await tabletPage.goto(`/admin/equipment/jobs/${JOB_1}`)
    await expect(tabletPage.getByTestId("equipment-job-card")).toBeVisible()
    await expect(tabletPage.getByTestId("equipment-job-status-badge")).toContainText("Готово")
    // Verify no horizontal overflow at tablet viewport
    const overflow = await tabletPage.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
    expect(overflow).toBeLessThanOrEqual(1)
    await tabletCtx.close()
  }
})
