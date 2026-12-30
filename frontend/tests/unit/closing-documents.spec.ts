import { test, expect } from "@playwright/test"
import {
  CLOSING_DOCUMENTS_KEY,
  EDO_STATE_LABELS,
  SIGNING_MODE_LABELS,
  closingStateSchema,
  formatClosingMinor,
} from "../../configuration/trade/lib/closing-documents"

test("closingStateSchema validates a full closing & EDO payload", () => {
  const parsed = closingStateSchema.parse({
    basisType: "WorkOrder",
    basisId: "01960000-0000-7000-8000-000000000001",
    basisNumber: "ЗН-2026-00010",
    basisDate: "25.04.2026",
    basisLabel: "Заказ-наряд",
    basisPosted: true,
    basisEligible: true,
    isCorrection: false,
    recommendedFunction: "upd_1",
    sourceChanged: false,
    requisitesValid: true,
    issues: [],
    edoReady: true,
    edoIssues: [],
    edoProvider: "diadoc_staging",
    edoProviderLabel: "Контур.Диадок (тестовый контур)",
    edoIsStaging: true,
    edoIsEmulator: false,
    existing: {
      docKind: "tax_invoice",
      id: "01960000-0000-7000-8000-000000000002",
      number: "СФ-2026-00010",
      date: "25.04.2026",
      posted: true,
      version: 1,
      docFunction: "upd_1",
      docFunctionLabel: "УПД (статус 1 — СФ и передаточный)",
      revisionNo: 0,
      edoStatus: "sent",
      amountWithoutVat: "300000",
      vatAmount: "66000",
      totalAmount: "366000",
      currencyCode: "RUB",
      currencyDecimals: 2,
    },
    revisions: [
      {
        id: "01960000-0000-7000-8000-000000000003",
        revisionNo: 0,
        revisionDate: "25.04.2026",
        docFunction: "upd_1",
        docFunctionLabel: "УПД (статус 1 — СФ и передаточный)",
        xmlFormat: "5.03",
        xmlFileId: "ON_NSCHFDOPPR_TEST",
        snapshotSha256: "abc",
        xmlSha256: "def",
        issuedAt: "2026-04-25T10:00:00Z",
      },
    ],
    transmission: {
      id: "01960000-0000-7000-8000-000000000004",
      revisionNo: 0,
      provider: "diadoc_staging",
      providerLabel: "Контур.Диадок (тестовый контур)",
      senderEdoId: "2BM-1",
      recipientEdoId: "2BM-2",
      clientMessageId: "01960000-0000-7000-8000-000000000005",
      state: "unknown",
      signingMode: "staging_test_signature",
      attemptCount: 1,
      updatedAt: "2026-04-25T10:05:00Z",
      canSend: false,
      canSign: false,
      canSync: true,
      events: [],
    },
    permissions: {
      canIssue: true,
      canRevise: true,
      canPrint: true,
      canDownloadXml: true,
      canSignEdo: true,
      canSendEdo: true,
      canSyncEdo: true,
    },
  })

  expect(CLOSING_DOCUMENTS_KEY).toBe("closing_documents")
  expect(parsed.existing?.number).toBe("СФ-2026-00010")
  expect(parsed.transmission?.canSend).toBe(false)
  expect(parsed.transmission?.canSync).toBe(true)
  expect(EDO_STATE_LABELS.unknown).toContain("сверка")
  expect(SIGNING_MODE_LABELS.staging_test_signature).toContain("не УКЭП")
  expect(formatClosingMinor("366000", 2, "RUB")).toContain("660,00 RUB")
})
