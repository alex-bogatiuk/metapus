import { test, expect } from "@playwright/test"
import { commonAPIResponse, erpUser, installSession, json } from "./helpers"

const PROCESSING_PATH = "/processings/closing_documents"
const GI_ID = "01960000-0000-7000-8000-000000000801"
const INV_ID = "01960000-0000-7000-8000-000000000802"
const ORG_ID = "01960000-0000-7000-8000-000000000803"
const REV0_ID = "01960000-0000-7000-8000-000000000804"
const REV1_ID = "01960000-0000-7000-8000-000000000805"
const TR_ID = "01960000-0000-7000-8000-000000000806"

type RoleMode = "manager" | "accountant" | "restricted"

test("R04 closing documents UI: roles, requisite check, issuance, revision, print preview and EDO lifecycle", async ({ page }) => {
  const user = { ...erpUser, isAdmin: false }
  const errors: string[] = []
  page.on("pageerror", (err) => errors.push(err.message))

  let role: RoleMode = "accountant"
  let requisitesFilled = false
  let issued = false
  let revisionNo = 0
  let edoState: "ready" | "prepared" | "unknown" | "accepted" = "ready"
  let signingMode: "none" | "staging_test_signature" = "none"
  const edoEvents: {
    id: string
    eventType: string
    stateBefore: string
    stateAfter: string
    message: string
    createdAt: string
  }[] = []

  const buildState = () => ({
    basisType: "GoodsIssue",
    basisId: GI_ID,
    basisNumber: "РН-2026-00088",
    basisDate: "25.04.2026",
    basisLabel: "Расходная накладная",
    basisPosted: true,
    basisEligible: true,
    isCorrection: false,
    recommendedFunction: "upd_1",
    sourceChanged: false,
    requisitesValid: requisitesFilled,
    issues: requisitesFilled
      ? []
      : [
          {
            entity: "organization",
            entityId: ORG_ID,
            field: "inn",
            message: "Продавец: укажите 10-значный ИНН организации",
          },
        ],
    edoReady: true,
    edoIssues: [],
    edoProvider: "edo_emulator",
    edoProviderLabel: "Эмулятор ЭДО (локальный стенд)",
    edoIsStaging: false,
    edoIsEmulator: true,
    existing: issued
      ? {
          docKind: "tax_invoice",
          id: INV_ID,
          number: "СФ-2026-00088",
          date: "25.04.2026",
          posted: true,
          version: revisionNo + 1,
          docFunction: "upd_1",
          docFunctionLabel: "УПД (статус 1 — СФ и передаточный)",
          revisionNo,
          correctionDate: revisionNo > 0 ? "26.04.2026" : undefined,
          correctionReason: revisionNo > 0 ? "Уточнён адрес покупателя" : undefined,
          edoStatus: edoState,
          amountWithoutVat: "300000",
          vatAmount: "66000",
          totalAmount: "366000",
          currencyCode: "RUB",
          currencyDecimals: 2,
        }
      : null,
    revisions: issued
      ? [
          {
            id: REV0_ID,
            revisionNo: 0,
            revisionDate: "25.04.2026",
            docFunction: "upd_1",
            docFunctionLabel: "УПД (статус 1 — СФ и передаточный)",
            xmlFormat: "5.03",
            xmlFileId: "ON_NSCHFDOPPR_REV0",
            snapshotSha256: "sha-snap-0",
            xmlSha256: "sha-xml-0",
            issuedAt: "2026-04-25T10:00:00Z",
            issuedByName: "Бухгалтер Тест",
          },
          ...(revisionNo > 0
            ? [
                {
                  id: REV1_ID,
                  revisionNo: 1,
                  revisionDate: "26.04.2026",
                  docFunction: "upd_1",
                  docFunctionLabel: "УПД (статус 1 — СФ и передаточный)",
                  reason: "Уточнён адрес покупателя",
                  xmlFormat: "5.03",
                  xmlFileId: "ON_NSCHFDOPPR_REV1",
                  snapshotSha256: "sha-snap-1",
                  xmlSha256: "sha-xml-1",
                  issuedAt: "2026-04-26T10:00:00Z",
                  issuedByName: "Бухгалтер Тест",
                },
              ]
            : []),
        ]
      : [],
    transmission:
      issued && signingMode !== "none"
        ? {
            id: TR_ID,
            revisionNo,
            provider: "edo_emulator",
            providerLabel: "Эмулятор ЭДО (локальный стенд)",
            senderEdoId: "2BM-7701234567",
            recipientEdoId: "2BM-7801234568",
            clientMessageId: "01960000-0000-7000-8000-000000000899",
            operatorMessageId: edoState === "accepted" ? "emu-msg-001" : "",
            state: edoState,
            signingMode,
            attemptCount: edoState === "prepared" ? 0 : 1,
            updatedAt: "2026-04-26T10:05:00Z",
            canSend: edoState === "prepared",
            canSign: edoState === "prepared",
            canSync: edoState === "unknown",
            lastError:
              edoState === "unknown"
                ? "Ответ оператора не получен (таймаут). Выполните сверку"
                : undefined,
            events: edoEvents,
          }
        : null,
    permissions: {
      canIssue: role === "accountant" || role === "manager",
      canRevise: role === "accountant",
      canPrint: role === "accountant" || role === "manager",
      canDownloadXml: role === "accountant" || role === "manager",
      canSignEdo: role === "accountant",
      canSendEdo: role === "accountant",
      canSyncEdo: role === "accountant",
    },
  })

  await installSession(page, user)
  await page.route("**/api/v1/**", async (route) => {
    const req = route.request()
    const { pathname } = new URL(req.url())
    if (pathname === "/api/v1/auth/me/permissions") {
      if (role === "restricted") {
        return json(route, { items: ["document:goods_issue:read"] })
      }
      if (role === "manager") {
        return json(route, {
          items: [
            "processing:closing_documents:run",
            "processing:closing_documents:issue",
            "document:goods_issue:read",
            "document:tax_invoice:read",
            "document:tax_invoice:create",
            "document:tax_invoice:post",
          ],
        })
      }
      return json(route, {
        items: [
          "processing:closing_documents:run",
          "processing:closing_documents:issue",
          "processing:closing_documents:revise",
          "processing:closing_documents:edo_sign",
          "processing:closing_documents:edo_send",
          "processing:closing_documents:edo_sync",
          "document:goods_issue:read",
          "document:tax_invoice:read",
          "document:tax_invoice:create",
          "document:tax_invoice:update",
          "document:tax_invoice:post",
        ],
      })
    }
    if (pathname === "/api/v1/processings/closing_documents") {
      return json(route, {
        key: "closing_documents",
        label: "Закрывающие документы и ЭДО",
        subsystem: "Продажи",
        description: "Выпуск СФ/УПД, исправления, печать и ЭДО.",
        url: PROCESSING_PATH,
        permission: "processing:closing_documents:run",
        type: "processing",
        fields: [],
        tableParts: [],
        commands: [],
      })
    }
    if (pathname.startsWith("/api/v1/document/goods-issue")) {
      const gi = { id: GI_ID, number: "РН-2026-00088", date: "2026-04-25T10:00:00Z", posted: true }
      return json(route, pathname.endsWith(GI_ID) ? gi : { items: [gi], hasMore: false })
    }
    if (pathname === `/api/v1/document/tax-invoices/print-forms`) {
      return json(route, {
        standard: [
          { name: "upd", label: "УПД (универсальный передаточный документ)" },
          { name: "sf", label: "Счёт-фактура" },
        ],
        custom: [],
      })
    }
    if (pathname === "/api/v1/processings/closing_documents/commands/state/preview") {
      return json(route, { message: "Состояние", data: buildState() })
    }
    if (pathname === "/api/v1/processings/closing_documents/commands/issue/run") {
      issued = true
      return json(route, {
        result: {
          message: "Закрывающий документ оформлен",
          data: {
            docKind: "tax_invoice",
            id: INV_ID,
            number: "СФ-2026-00088",
            docFunction: "upd_1",
            revisionNo: 0,
            alreadyExisted: false,
          },
        },
      })
    }
    if (pathname === "/api/v1/processings/closing_documents/commands/revise/run") {
      revisionNo = 1
      edoState = "ready"
      signingMode = "none"
      return json(route, {
        result: {
          message: "Оформлено исправление № 1",
          data: {
            docKind: "tax_invoice",
            id: INV_ID,
            number: "СФ-2026-00088",
            docFunction: "upd_1",
            revisionNo: 1,
            alreadyExisted: false,
          },
        },
      })
    }
    if (pathname === "/api/v1/processings/closing_documents/commands/print_revision/preview") {
      const body = JSON.parse(req.postData() || "{}") as { revisionNo?: number }
      const rev = body.revisionNo ?? revisionNo
      return json(route, {
        message: "Печатная форма",
        page: `<!DOCTYPE html><html lang="ru"><body><h1>Универсальный передаточный документ</h1><p>Редакция № ${rev} · № СФ-2026-00088</p></body></html>`,
      })
    }
    if (pathname === "/api/v1/processings/closing_documents/commands/edo_sign/run") {
      signingMode = "staging_test_signature"
      edoState = "prepared"
      edoEvents.push({
        id: "ev-sign",
        eventType: "signed",
        stateBefore: "ready",
        stateAfter: "prepared",
        message: "Подтверждена тестовая подпись стейджинга (не является действительной УКЭП)",
        createdAt: "2026-04-26T10:01:00Z",
      })
      return json(route, { result: { message: "Подпись подготовлена" } })
    }
    if (pathname === "/api/v1/processings/closing_documents/commands/edo_send/run") {
      edoState = "unknown"
      edoEvents.push({
        id: "ev-send",
        eventType: "send_finished",
        stateBefore: "sending",
        stateAfter: "unknown",
        message: "Ответ оператора не получен (таймаут). Выполните сверку",
        createdAt: "2026-04-26T10:02:00Z",
      })
      return json(route, { jobId: "job-send-1" }, 202)
    }
    if (pathname === "/api/v1/processings/closing_documents/commands/edo_send/jobs/job-send-1") {
      return json(route, { status: "completed", result: { message: "Требуется сверка статуса" } })
    }
    if (pathname === "/api/v1/processings/closing_documents/commands/edo_sync/run") {
      edoState = "accepted"
      edoEvents.push({
        id: "ev-sync",
        eventType: "operator_status",
        stateBefore: "unknown",
        stateAfter: "accepted",
        message: "Документ найден у оператора и подписан контрагентом",
        createdAt: "2026-04-26T10:03:00Z",
      })
      return json(route, { jobId: "job-sync-1" }, 202)
    }
    if (pathname === "/api/v1/processings/closing_documents/commands/edo_sync/jobs/job-sync-1") {
      return json(route, { status: "completed", result: { message: "Статус ЭДО обновлён" } })
    }
    return json(route, commonAPIResponse(pathname, user) ?? [])
  })

  // 1. Open closing_documents processing and pick GoodsIssue
  await page.goto(PROCESSING_PATH)
  await page.locator("#closing-basis-ref").click({ timeout: 25000 })
  await page.getByText("РН-2026-00088", { exact: false }).first().click()

  // Missing requisite warning blocks issuance button and links directly to organization card
  await expect(page.getByText("Продавец: укажите 10-значный ИНН организации")).toBeVisible()
  await expect(page.getByRole("link", { name: "открыть карточку" })).toHaveAttribute("href", `/catalogs/organizations/${ORG_ID}`)
  await expect(page.getByRole("button", { name: "Оформить закрывающий документ" })).toBeDisabled()

  // 2. Fill requisites, refresh, and issue UPD-1 as manager (no EDO send/revise buttons!)
  requisitesFilled = true
  role = "manager"
  await page.reload()
  await page.locator("#closing-basis-ref").click({ timeout: 25000 })
  await page.getByText("РН-2026-00088", { exact: false }).first().click()
  await page.getByRole("button", { name: "Оформить закрывающий документ" }).click()
  await expect(page.getByRole("link", { name: /№ СФ-2026-00088/ })).toBeVisible()
  // Manager does NOT see Revise or Sign EDO buttons
  await expect(page.getByRole("button", { name: "Исправление" })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Подготовить подпись" })).toHaveCount(0)

  // 3. Switch to accountant: preview rev #0, create revision #1, then preview rev #0 again
  role = "accountant"
  await page.reload()
  await page.locator("#closing-basis-ref").click({ timeout: 25000 })
  await page.getByText("РН-2026-00088", { exact: false }).first().click()

  await page.getByRole("button", { name: "Исправление" }).click()
  await page.getByLabel("Причина исправления").fill("Уточнён адрес покупателя")
  await page.getByRole("button", { name: "Зафиксировать исправление" }).click()
  await expect(page.getByText("Исправление № 1").first()).toBeVisible()

  // Preview rev #0 in modal iframe
  await page.getByRole("button", { name: "Просмотр редакции 0" }).click()
  const previewFrame = page.frameLocator('iframe[title*="Редакция № 0"]')
  await expect(previewFrame.getByText("Редакция № 0 · № СФ-2026-00088")).toBeVisible()
  await page.getByRole("dialog").getByRole("button", { name: "Закрыть", exact: true }).first().click()

  // 4. EDO lifecycle: prepare staging test signature -> send (timeout -> unknown blocks resend) -> reconcile -> accepted!
  await page.getByRole("button", { name: "Подготовить подпись" }).click()
  await expect(page.getByText("не имеет юридической силы УКЭП")).toBeVisible()
  await page.getByRole("button", { name: "Сохранить подпись" }).click()
  await expect(page.getByRole("button", { name: "Отправить в ЭДО" })).toBeVisible()

  await page.getByRole("button", { name: "Отправить в ЭДО" }).click()
  await expect(page.getByText("Требуется сверка").first()).toBeVisible()
  // Resend button is hidden while state is unknown!
  await expect(page.getByRole("button", { name: "Отправить в ЭДО" })).toHaveCount(0)

  await page.getByRole("button", { name: "Сверить результат у оператора" }).click()
  await expect(page.getByText("Подписан контрагентом").first()).toBeVisible()
  await expect(page.getByText("Документ найден у оператора и подписан контрагентом")).toBeVisible()

  expect(errors).toEqual([])
})
