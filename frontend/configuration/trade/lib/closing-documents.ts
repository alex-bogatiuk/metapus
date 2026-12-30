import { useState } from "react"
import useSWR from "swr"
import { toast } from "sonner"
import { z } from "zod"
import { processingsApi } from "@/lib/api/processings"
import { downloadBlob } from "@/lib/download"
import type { JsonObject } from "@/lib/json-value"
import { useAuthStore } from "@/stores/useAuthStore"

export const CLOSING_DOCUMENTS_KEY = "closing_documents"

export const docKindSchema = z.enum(["tax_invoice", "tax_correction"])
export type ClosingDocKind = z.infer<typeof docKindSchema>

export const docFunctionSchema = z.enum(["sf", "upd_1", "upd_2", "ksf", "ukd_1", "ukd_2"])
export type ClosingDocFunction = z.infer<typeof docFunctionSchema>

export const edoStateSchema = z.enum([
  "draft",
  "ready",
  "prepared",
  "signature_required",
  "sending",
  "unknown",
  "sent",
  "delivered",
  "accepted",
  "clarification_requested",
  "rejected",
  "error",
])
export type ClosingEDOState = z.infer<typeof edoStateSchema>

export const signingModeSchema = z.enum(["none", "external_detached", "staging_test_signature"])
export type ClosingSigningMode = z.infer<typeof signingModeSchema>

const requisiteIssueSchema = z.object({
  entity: z.string(),
  entityId: z.string().optional(),
  field: z.string(),
  message: z.string(),
})

const revisionSchema = z.object({
  id: z.string(),
  revisionNo: z.number().int(),
  revisionDate: z.string(),
  docFunction: docFunctionSchema,
  docFunctionLabel: z.string(),
  reason: z.string().optional(),
  xmlFormat: z.string(),
  xmlFileId: z.string(),
  snapshotSha256: z.string(),
  xmlSha256: z.string(),
  issuedAt: z.string(),
  issuedByName: z.string().optional(),
})

const edoEventSchema = z.object({
  id: z.string(),
  eventType: z.string(),
  externalEventId: z.string().optional(),
  stateBefore: z.string(),
  stateAfter: z.string(),
  message: z.string(),
  createdAt: z.string(),
})

const transmissionSchema = z.object({
  id: z.string(),
  revisionNo: z.number().int(),
  provider: z.string(),
  providerLabel: z.string(),
  senderEdoId: z.string(),
  recipientEdoId: z.string(),
  clientMessageId: z.string(),
  operatorMessageId: z.string().optional(),
  operatorEntityId: z.string().optional(),
  state: edoStateSchema,
  signingMode: signingModeSchema,
  signatureSha256: z.string().optional(),
  lastError: z.string().optional(),
  clarificationText: z.string().optional(),
  attemptCount: z.number().int(),
  updatedAt: z.string(),
  canSend: z.boolean(),
  canSign: z.boolean(),
  canSync: z.boolean(),
  events: z.array(edoEventSchema),
})

const existingClosingSchema = z.object({
  docKind: docKindSchema,
  id: z.string(),
  number: z.string(),
  date: z.string(),
  posted: z.boolean(),
  version: z.number().int(),
  docFunction: docFunctionSchema,
  docFunctionLabel: z.string(),
  revisionNo: z.number().int(),
  correctionDate: z.string().optional(),
  correctionReason: z.string().optional(),
  edoStatus: edoStateSchema,
  amountWithoutVat: z.string().optional(),
  vatAmount: z.string().optional(),
  totalAmount: z.string().optional(),
  increaseTotal: z.string().optional(),
  decreaseTotal: z.string().optional(),
  currencyCode: z.string(),
  currencyDecimals: z.number().int(),
  shipperId: z.string().nullable().optional(),
  consigneeId: z.string().nullable().optional(),
  paymentDocRef: z.string().optional(),
  advanceInvoiceRef: z.string().optional(),
  stateContractId: z.string().optional(),
})

const permissionsSchema = z.object({
  canIssue: z.boolean(),
  canRevise: z.boolean(),
  canPrint: z.boolean(),
  canDownloadXml: z.boolean(),
  canSignEdo: z.boolean(),
  canSendEdo: z.boolean(),
  canSyncEdo: z.boolean(),
})

export const closingStateSchema = z.object({
  basisType: z.string(),
  basisId: z.string(),
  basisNumber: z.string(),
  basisDate: z.string(),
  basisLabel: z.string(),
  basisPosted: z.boolean(),
  basisEligible: z.boolean(),
  basisReason: z.string().optional(),
  isCorrection: z.boolean(),
  originalInvoice: z.object({
    id: z.string(),
    number: z.string(),
    date: z.string(),
    function: docFunctionSchema,
    revisionNo: z.number().int(),
  }).nullable().optional(),
  existing: existingClosingSchema.nullable().optional(),
  recommendedFunction: docFunctionSchema,
  sourceChanged: z.boolean(),
  requisitesValid: z.boolean(),
  issues: z.array(requisiteIssueSchema),
  edoReady: z.boolean(),
  edoIssues: z.array(requisiteIssueSchema),
  edoProvider: z.string().optional(),
  edoProviderLabel: z.string().optional(),
  edoIsStaging: z.boolean(),
  edoIsEmulator: z.boolean(),
  revisions: z.array(revisionSchema),
  transmission: transmissionSchema.nullable().optional(),
  permissions: permissionsSchema,
})

export type ClosingState = z.infer<typeof closingStateSchema>
export type ClosingRevision = z.infer<typeof revisionSchema>
export type ClosingTransmission = z.infer<typeof transmissionSchema>
export type RequisiteIssue = z.infer<typeof requisiteIssueSchema>

const issueResultSchema = z.object({
  docKind: docKindSchema,
  id: z.string(),
  number: z.string(),
  docFunction: docFunctionSchema,
  revisionNo: z.number().int(),
  alreadyExisted: z.boolean(),
})

const xmlDownloadSchema = z.object({
  fileName: z.string(),
  format: z.string(),
  sha256: z.string(),
  xmlBase64: z.string(),
  xsdValidated: z.boolean(),
})

export const PRIMARY_FUNCTION_OPTIONS: { value: ClosingDocFunction; label: string }[] = [
  { value: "upd_1", label: "УПД (статус 1 — СФ и передаточный)" },
  { value: "sf", label: "Счёт-фактура" },
  { value: "upd_2", label: "УПД (статус 2 — передаточный без СФ)" },
]

export const CORRECTIVE_FUNCTION_OPTIONS: { value: ClosingDocFunction; label: string }[] = [
  { value: "ukd_1", label: "УКД (статус 1 — КСФ и изменение стоимости)" },
  { value: "ksf", label: "Корректировочный счёт-фактура" },
  { value: "ukd_2", label: "УКД (статус 2 — изменение стоимости без КСФ)" },
]

export const EDO_STATE_LABELS: Record<ClosingEDOState, string> = {
  draft: "Черновик",
  ready: "Готов к ЭДО",
  prepared: "Подписан, готов к отправке",
  signature_required: "Требуется подпись",
  sending: "Отправляется...",
  unknown: "Требуется сверка",
  sent: "Отправлен оператору",
  delivered: "Доставлен контрагенту",
  accepted: "Подписан контрагентом",
  clarification_requested: "Запрошено уточнение",
  rejected: "Отклонён контрагентом",
  error: "Ошибка отправки",
}

export const SIGNING_MODE_LABELS: Record<ClosingSigningMode, string> = {
  none: "Не подписан",
  external_detached: "Внешняя откреплённая подпись (УКЭП)",
  staging_test_signature: "Тестовая подпись стейджинга (не УКЭП)",
}

export type ClosingTarget =
  | { basisType: string; basisId: string }
  | { docKind: ClosingDocKind; documentId: string }

function targetParams(target: ClosingTarget): JsonObject {
  if ("basisId" in target) {
    return { basisType: target.basisType, basisId: target.basisId }
  }
  return { docKind: target.docKind, documentId: target.documentId }
}

function targetKey(target: ClosingTarget): string {
  return "basisId" in target
    ? `basis:${target.basisType}:${target.basisId}`
    : `doc:${target.docKind}:${target.documentId}`
}

export function formatClosingMinor(minorText: string | undefined, decimals: number, currency: string): string {
  if (!minorText) return "0,00"
  const value = Number(minorText)
  if (!Number.isFinite(value)) return minorText
  const scale = 10 ** Math.max(0, decimals)
  const formatted = (value / scale).toLocaleString("ru-RU", {
    minimumFractionDigits: decimals,
    maximumFractionDigits: decimals,
  })
  return currency ? `${formatted} ${currency}` : formatted
}

function decodeBase64Bytes(b64: string): Uint8Array<ArrayBuffer> {
  const binary = atob(b64)
  const buffer = new ArrayBuffer(binary.length)
  const bytes = new Uint8Array(buffer)
  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i)
  }
  return bytes
}

export interface IssueClosingOptions {
  docFunction?: ClosingDocFunction
  shipperId?: string
  consigneeId?: string
  paymentDocRef?: string
  advanceInvoiceRef?: string
  stateContractId?: string
}

export interface ReviseClosingOptions {
  correctionReason: string
  correctionDate?: string
  docFunction?: ClosingDocFunction
  paymentDocRef?: string
  advanceInvoiceRef?: string
  stateContractId?: string
}

export function useClosingDocuments(target: ClosingTarget | null) {
  const scope = useAuthStore((s) => s.cacheScope)
  const [busy, setBusy] = useState(false)
  const [actionError, setActionError] = useState("")
  const [previewHtml, setPreviewHtml] = useState<string | null>(null)
  const [previewTitle, setPreviewTitle] = useState("")

  const swrKey = target ? [CLOSING_DOCUMENTS_KEY, scope, targetKey(target)] : null
  const { data, error, isLoading, mutate } = useSWR(
    swrKey,
    async () => {
      if (!target) return null
      const res = await processingsApi.preview(CLOSING_DOCUMENTS_KEY, "state", targetParams(target))
      return closingStateSchema.parse(res.data)
    },
    { shouldRetryOnError: false },
  )

  async function perform<T>(task: () => Promise<T>): Promise<T | undefined> {
    if (busy) return undefined
    setBusy(true)
    setActionError("")
    try {
      return await task()
    } catch (e) {
      const msg = e instanceof Error && !(e instanceof z.ZodError) ? e.message : "Не удалось выполнить операцию"
      setActionError(msg)
      toast.error(msg)
      return undefined
    } finally {
      setBusy(false)
    }
  }

  async function pollBackground(command: string, jobId: string): Promise<string> {
    for (let i = 0; i < 40; i++) {
      const st = await processingsApi.status(CLOSING_DOCUMENTS_KEY, command, jobId)
      if (st.status === "completed") {
        return st.result?.message || "Операция завершена"
      }
      if (st.status === "failed" || st.status === "cancelled") {
        throw new Error(st.errorMessage || "Операция не выполнена")
      }
      await new Promise((resolve) => setTimeout(resolve, 400))
    }
    throw new Error("Операция выполняется в фоне. Обновите состояние через несколько секунд")
  }

  const refresh = () => perform(async () => {
    await mutate()
  })

  const issue = (opts: IssueClosingOptions) => perform(async () => {
    if (!target || !("basisId" in target)) return
    const params: JsonObject = {
      basisType: target.basisType,
      basisId: target.basisId,
    }
    if (opts.docFunction) params.docFunction = opts.docFunction
    if (opts.shipperId) params.shipperId = opts.shipperId
    if (opts.consigneeId) params.consigneeId = opts.consigneeId
    if (opts.paymentDocRef?.trim()) params.paymentDocRef = opts.paymentDocRef.trim()
    if (opts.advanceInvoiceRef?.trim()) params.advanceInvoiceRef = opts.advanceInvoiceRef.trim()
    if (opts.stateContractId?.trim()) params.stateContractId = opts.stateContractId.trim()

    const res = await processingsApi.run(CLOSING_DOCUMENTS_KEY, "issue", params)
    const parsed = issueResultSchema.parse(res.result?.data)
    toast.success(
      parsed.alreadyExisted
        ? `Закрывающий документ № ${parsed.number} уже был оформлен ранее`
        : `Оформлен закрывающий документ № ${parsed.number}`,
    )
    await mutate()
    return parsed
  })

  const revise = (opts: ReviseClosingOptions) => perform(async () => {
    if (!data?.existing) return
    const params: JsonObject = {
      docKind: data.existing.docKind,
      documentId: data.existing.id,
      correctionReason: opts.correctionReason.trim(),
    }
    if (opts.correctionDate) params.correctionDate = opts.correctionDate
    if (opts.docFunction) params.docFunction = opts.docFunction
    if (opts.paymentDocRef?.trim()) params.paymentDocRef = opts.paymentDocRef.trim()
    if (opts.advanceInvoiceRef?.trim()) params.advanceInvoiceRef = opts.advanceInvoiceRef.trim()
    if (opts.stateContractId?.trim()) params.stateContractId = opts.stateContractId.trim()

    const res = await processingsApi.run(CLOSING_DOCUMENTS_KEY, "revise", params)
    const parsed = issueResultSchema.parse(res.result?.data)
    toast.success(`Оформлено исправление № ${parsed.revisionNo}`)
    await mutate()
    return parsed
  })

  const fetchPrintHTML = (revisionNo: number, variant: string) => perform(async () => {
    if (!data?.existing) return undefined
    const res = await processingsApi.preview(CLOSING_DOCUMENTS_KEY, "print_revision", {
      docKind: data.existing.docKind,
      documentId: data.existing.id,
      revisionNo,
      printVariant: variant,
    })
    if (!res.page) {
      throw new Error("Сервер не вернул печатную форму")
    }
    return res.page
  })

  const openPreview = async (revisionNo: number, variant: string, title: string) => {
    const html = await fetchPrintHTML(revisionNo, variant)
    if (html) {
      setPreviewTitle(title)
      setPreviewHtml(html)
    }
  }

  const downloadXML = (revisionNo: number) => perform(async () => {
    if (!data?.existing) return
    const res = await processingsApi.preview(CLOSING_DOCUMENTS_KEY, "download_xml", {
      docKind: data.existing.docKind,
      documentId: data.existing.id,
      revisionNo,
    })
    const parsed = xmlDownloadSchema.parse(res.data)
    const bytes = decodeBase64Bytes(parsed.xmlBase64)
    const blob = new Blob([bytes], { type: "application/xml; charset=windows-1251" })
    downloadBlob(blob, parsed.fileName)
    toast.success(`Выгружен XML ФНС ${parsed.format}: ${parsed.fileName}`)
    return parsed
  })

  const signEDO = (revisionNo: number, signingMode: ClosingSigningMode, signatureBase64?: string) => perform(async () => {
    if (!data?.existing) return
    const params: JsonObject = {
      docKind: data.existing.docKind,
      documentId: data.existing.id,
      revisionNo,
      signingMode,
    }
    if (signatureBase64?.trim()) {
      params.signatureBase64 = signatureBase64.trim()
    }
    const res = await processingsApi.run(CLOSING_DOCUMENTS_KEY, "edo_sign", params)
    toast.success(res.result?.message || "Подпись подготовлена")
    await mutate()
  })

  const sendEDO = (revisionNo: number) => perform(async () => {
    if (!data?.existing) return
    const run = await processingsApi.run(CLOSING_DOCUMENTS_KEY, "edo_send", {
      docKind: data.existing.docKind,
      documentId: data.existing.id,
      revisionNo,
    })
    if (!run.jobId) throw new Error("Не удалось поставить отправку в ЭДО в очередь")
    try {
      const msg = await pollBackground("edo_send", run.jobId)
      toast.success(msg)
    } finally {
      await mutate()
    }
  })

  const syncEDO = (revisionNo: number) => perform(async () => {
    if (!data?.existing) return
    const run = await processingsApi.run(CLOSING_DOCUMENTS_KEY, "edo_sync", {
      docKind: data.existing.docKind,
      documentId: data.existing.id,
      revisionNo,
    })
    if (!run.jobId) throw new Error("Не удалось поставить сверку ЭДО в очередь")
    try {
      const msg = await pollBackground("edo_sync", run.jobId)
      toast.success(msg)
    } finally {
      await mutate()
    }
  })

  const loadError = error instanceof Error ? error.message : ""

  return {
    data: error ? undefined : data,
    loading: isLoading,
    busy,
    error: actionError || loadError,
    previewHtml,
    previewTitle,
    closePreview: () => setPreviewHtml(null),
    refresh,
    issue,
    revise,
    fetchPrintHTML,
    openPreview,
    downloadXML,
    signEDO,
    sendEDO,
    syncEDO,
  }
}
