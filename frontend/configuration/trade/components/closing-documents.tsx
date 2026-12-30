"use client"

import Link from "next/link"
import { useId, useState } from "react"
import {
  AlertTriangle,
  CheckCircle2,
  Eye,
  FileCode2,
  FileCheck2,
  FileEdit,
  FileStack,
  Printer,
  RefreshCw,
  Send,
  ShieldCheck,
} from "lucide-react"
import { PrintMenuButton } from "@/components/shared/print-menu-button"
import { ProcessingToolbar, ToolbarField } from "@/components/shared/processing-toolbar"
import { ReferenceField } from "@/components/shared/reference-field"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Textarea } from "@/components/ui/textarea"
import { usePermissions } from "@/hooks/use-permissions"
import { printPage } from "@/lib/print-page"
import type { ProcessingFormProps } from "@/lib/processing-forms"
import {
  CLOSING_DOCUMENTS_KEY,
  CORRECTIVE_FUNCTION_OPTIONS,
  EDO_STATE_LABELS,
  PRIMARY_FUNCTION_OPTIONS,
  SIGNING_MODE_LABELS,
  formatClosingMinor,
  useClosingDocuments,
  type ClosingDocFunction,
  type ClosingDocKind,
  type ClosingEDOState,
  type ClosingSigningMode,
  type ClosingTarget,
  type RequisiteIssue,
} from "../lib/closing-documents"

function entityIssueHref(issue: RequisiteIssue): string | null {
  if (!issue.entityId) return null
  if (issue.entity === "organization") return `/catalogs/organizations/${issue.entityId}`
  if (issue.entity === "counterparty") return `/catalogs/counterparties/${issue.entityId}`
  if (issue.entity === "currency") return `/catalogs/currencies/${issue.entityId}`
  return null
}

function edoBadgeVariant(state: ClosingEDOState): "default" | "secondary" | "destructive" | "outline" {
  if (state === "accepted") return "default"
  if (state === "rejected" || state === "error" || state === "unknown" || state === "clarification_requested") {
    return "destructive"
  }
  if (state === "sent" || state === "delivered" || state === "prepared") return "secondary"
  return "outline"
}

function docRoute(kind: ClosingDocKind, id: string): string {
  return kind === "tax_invoice" ? `/documents/tax-invoices/${id}` : `/documents/tax-corrections/${id}`
}

function printApiDocType(kind: ClosingDocKind): string {
  return kind === "tax_invoice" ? "tax-invoices" : "tax-corrections"
}

export function ClosingDocumentsPanel({ target }: { target: ClosingTarget }) {
  const { has } = usePermissions()
  const allowed = has(`processing:${CLOSING_DOCUMENTS_KEY}:run`)
  if (!allowed) return null
  return <ClosingPanelInner target={target} />
}

function ClosingPanelInner({ target }: { target: ClosingTarget }) {
  const {
    data,
    loading,
    busy,
    error,
    previewHtml,
    previewTitle,
    closePreview,
    refresh,
    issue,
    revise,
    fetchPrintHTML,
    openPreview,
    downloadXML,
    signEDO,
    sendEDO,
    syncEDO,
  } = useClosingDocuments(target)

  const [selectedFunc, setSelectedFunc] = useState<ClosingDocFunction | "">("")
  const [shipperId, setShipperId] = useState("")
  const [consigneeId, setConsigneeId] = useState("")
  const [paymentDocRef, setPaymentDocRef] = useState("")
  const [advanceInvoiceRef, setAdvanceInvoiceRef] = useState("")
  const [stateContractId, setStateContractId] = useState("")

  // Revise dialog state
  const [reviseOpen, setReviseOpen] = useState(false)
  const [reviseReason, setReviseReason] = useState("")
  const [reviseDate, setReviseDate] = useState("")
  const [reviseFunc, setReviseFunc] = useState<ClosingDocFunction | "">("")
  const [revisePaymentRef, setRevisePaymentRef] = useState("")
  const [reviseAdvanceRef, setReviseAdvanceRef] = useState("")

  // EDO signing dialog state
  const [signOpen, setSignOpen] = useState(false)
  const [signMode, setSignMode] = useState<ClosingSigningMode>("external_detached")
  const [sigBase64, setSigBase64] = useState("")

  const ids = {
    func: useId(),
    payRef: useId(),
    advRef: useId(),
    govRef: useId(),
    revReason: useId(),
    revDate: useId(),
    sigText: useId(),
  }

  const effectiveFunc = (selectedFunc || data?.recommendedFunction || "upd_1") as ClosingDocFunction
  const fnOptions = data?.isCorrection ? CORRECTIVE_FUNCTION_OPTIONS : PRIMARY_FUNCTION_OPTIONS
  const existing = data?.existing
  const latestRev = existing?.revisionNo ?? 0

  async function handleQuickPrint(revNo: number, variant: string) {
    const html = await fetchPrintHTML(revNo, variant)
    if (html) {
      printPage(html)
    }
  }

  async function handleSignatureFile(file: File) {
    if (file.size > 140 * 1024) {
      return
    }
    const bytes = new Uint8Array(await file.arrayBuffer())
    let raw = ""
    for (let i = 0; i < bytes.length; i += 8192) {
      raw += String.fromCharCode(...bytes.subarray(i, i + 8192))
    }
    setSigBase64(btoa(raw))
  }

  return (
    <section
      aria-label="Закрывающие документы и ЭДО"
      className="flex min-w-0 flex-col gap-3 rounded-md border bg-card p-4 text-sm"
    >
      <div className="flex flex-wrap items-center gap-2">
        <FileCheck2 className="h-4 w-4 text-muted-foreground" aria-hidden="true" />
        <h3 className="font-medium">Закрывающие документы и ЭДО</h3>
        {existing && (
          <>
            <Link
              href={docRoute(existing.docKind, existing.id)}
              className="font-medium underline underline-offset-4"
            >
              № {existing.number} от {existing.date}
            </Link>
            <Badge variant="outline">{existing.docFunctionLabel}</Badge>
            {existing.revisionNo > 0 && (
              <Badge variant="secondary">Исправление № {existing.revisionNo}</Badge>
            )}
            <Badge variant={edoBadgeVariant(existing.edoStatus)}>
              {EDO_STATE_LABELS[existing.edoStatus]}
            </Badge>
          </>
        )}
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="ml-auto"
          disabled={busy || loading}
          onClick={() => void refresh()}
        >
          <RefreshCw className="mr-1.5 h-3.5 w-3.5" aria-hidden="true" />
          Обновить
        </Button>
      </div>

      {error && (
        <Alert variant="destructive">
          <AlertTriangle className="h-4 w-4" aria-hidden="true" />
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}

      {loading && !data && (
        <p className="text-muted-foreground">Проверка готовности закрывающих документов…</p>
      )}

      {data && !data.basisEligible && data.basisReason && (
        <Alert>
          <AlertDescription>{data.basisReason}</AlertDescription>
        </Alert>
      )}

      {data && data.originalInvoice && (
        <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          <span>Первичный документ:</span>
          <Link
            href={docRoute("tax_invoice", data.originalInvoice.id)}
            className="font-medium text-foreground underline underline-offset-4"
          >
            № {data.originalInvoice.number} от {data.originalInvoice.date}
            {data.originalInvoice.revisionNo > 0 ? ` (испр. № ${data.originalInvoice.revisionNo})` : ""}
          </Link>
        </div>
      )}

      {/* Missing mandatory requisites */}
      {data && data.issues.length > 0 && (
        <Alert variant="destructive">
          <AlertTriangle className="h-4 w-4" aria-hidden="true" />
          <AlertTitle>Не заполнены обязательные реквизиты</AlertTitle>
          <AlertDescription>
            <ul className="mt-1 list-disc space-y-1 pl-4">
              {data.issues.map((is, idx) => {
                const href = entityIssueHref(is)
                return (
                  <li key={`${is.entity}-${is.field}-${idx}`}>
                    <span>{is.message}</span>
                    {href && (
                      <>
                        {" — "}
                        <Link href={href} className="font-medium underline underline-offset-4">
                          открыть карточку
                        </Link>
                      </>
                    )}
                  </li>
                )
              })}
            </ul>
          </AlertDescription>
        </Alert>
      )}

      {/* Source changed warning after issuance */}
      {data && existing && data.sourceChanged && (
        <Alert variant="destructive">
          <AlertTriangle className="h-4 w-4" aria-hidden="true" />
          <AlertTitle>Основание изменилось после выпуска редакции № {existing.revisionNo}</AlertTitle>
          <AlertDescription className="flex flex-wrap items-center gap-2">
            <span>
              Второй комплект не создаётся. Зафиксируйте изменения через исправление действующего документа
              (сохраняя историю выданных редакций).
            </span>
            {data.permissions.canRevise && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={busy}
                onClick={() => {
                  setReviseReason("Изменение исходного документа после повторного закрытия")
                  setReviseFunc(existing.docFunction)
                  setRevisePaymentRef(existing.paymentDocRef || "")
                  setReviseAdvanceRef(existing.advanceInvoiceRef || "")
                  setReviseOpen(true)
                }}
              >
                <FileEdit className="mr-1.5 h-3.5 w-3.5" aria-hidden="true" />
                Оформить исправление № {existing.revisionNo + 1}
              </Button>
            )}
          </AlertDescription>
        </Alert>
      )}

      {/* Issue block when closing doc is not yet issued */}
      {data && !existing && data.basisEligible && (
        <div className="flex flex-col gap-3 rounded-md border bg-muted/20 p-3">
          <div className="flex flex-wrap items-end gap-3">
            <Field className="min-w-64 flex-1">
              <FieldLabel htmlFor={ids.func}>Вид закрывающего документа</FieldLabel>
              <Select
                value={effectiveFunc}
                onValueChange={(v) => setSelectedFunc(v as ClosingDocFunction)}
                disabled={busy}
              >
                <SelectTrigger id={ids.func}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {fnOptions.map((opt) => (
                    <SelectItem key={opt.value} value={opt.value}>
                      {opt.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            {data.permissions.canIssue && (
              <Button
                type="button"
                disabled={busy || !data.requisitesValid}
                onClick={() =>
                  void issue({
                    docFunction: effectiveFunc,
                    shipperId: shipperId || undefined,
                    consigneeId: consigneeId || undefined,
                    paymentDocRef,
                    advanceInvoiceRef,
                    stateContractId,
                  })
                }
              >
                <FileCheck2 className="mr-1.5 h-4 w-4" aria-hidden="true" />
                {data.isCorrection ? "Оформить КСФ / УКД" : "Оформить закрывающий документ"}
              </Button>
            )}
          </div>

          {!data.isCorrection && (
            <details className="text-xs">
              <summary className="cursor-pointer font-medium text-muted-foreground hover:text-foreground">
                Дополнительные реквизиты СФ/УПД (строки 3, 4, 5, 5б, 8)
              </summary>
              <div className="mt-2 grid gap-3 sm:grid-cols-2">
                <Field>
                  <FieldLabel>Грузоотправитель (стр. 3)</FieldLabel>
                  <ReferenceField
                    apiEndpoint="/catalog/counterparties"
                    value={shipperId}
                    disabled={busy}
                    placeholder="По умолчанию: он же"
                    onChange={setShipperId}
                  />
                </Field>
                <Field>
                  <FieldLabel>Грузополучатель (стр. 4)</FieldLabel>
                  <ReferenceField
                    apiEndpoint="/catalog/counterparties"
                    value={consigneeId}
                    disabled={busy}
                    placeholder="По умолчанию: покупатель"
                    onChange={setConsigneeId}
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor={ids.payRef}>К платёжно-расчётному документу (стр. 5)</FieldLabel>
                  <Input
                    id={ids.payRef}
                    value={paymentDocRef}
                    disabled={busy}
                    placeholder="Заполняется автоматически по оплатам"
                    onChange={(e) => setPaymentDocRef(e.target.value)}
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor={ids.advRef}>К авансовому СФ (стр. 5б, ПП РФ № 26)</FieldLabel>
                  <Input
                    id={ids.advRef}
                    value={advanceInvoiceRef}
                    disabled={busy}
                    placeholder="№ АСФ-15 от 10.04.2026"
                    onChange={(e) => setAdvanceInvoiceRef(e.target.value)}
                  />
                </Field>
                <Field className="sm:col-span-2">
                  <FieldLabel htmlFor={ids.govRef}>Идентификатор госконтракта (стр. 8)</FieldLabel>
                  <Input
                    id={ids.govRef}
                    value={stateContractId}
                    disabled={busy}
                    placeholder="При наличии госконтракта"
                    onChange={(e) => setStateContractId(e.target.value)}
                  />
                </Field>
              </div>
            </details>
          )}
        </div>
      )}

      {/* Existing document summary, print actions, revision history, and EDO */}
      {data && existing && (
        <div className="flex flex-col gap-4">
          <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border bg-muted/20 p-3">
            <div className="flex flex-wrap items-center gap-4 tabular-nums">
              {existing.docKind === "tax_invoice" ? (
                <>
                  <span>
                    Без НДС:{" "}
                    <strong>
                      {formatClosingMinor(existing.amountWithoutVat, existing.currencyDecimals, existing.currencyCode)}
                    </strong>
                  </span>
                  <span>
                    НДС:{" "}
                    <strong>
                      {formatClosingMinor(existing.vatAmount, existing.currencyDecimals, existing.currencyCode)}
                    </strong>
                  </span>
                  <span>
                    Всего:{" "}
                    <strong>
                      {formatClosingMinor(existing.totalAmount, existing.currencyDecimals, existing.currencyCode)}
                    </strong>
                  </span>
                </>
              ) : (
                <>
                  <span>
                    Увеличение:{" "}
                    <strong>
                      {formatClosingMinor(existing.increaseTotal, existing.currencyDecimals, existing.currencyCode)}
                    </strong>
                  </span>
                  <span>
                    Уменьшение:{" "}
                    <strong>
                      {formatClosingMinor(existing.decreaseTotal, existing.currencyDecimals, existing.currencyCode)}
                    </strong>
                  </span>
                </>
              )}
            </div>

            <div className="flex flex-wrap items-center gap-2">
              {data.permissions.canPrint && existing.posted && (
                <>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={busy}
                    onClick={() =>
                      void openPreview(
                        latestRev,
                        existing.docKind === "tax_invoice"
                          ? existing.docFunction === "sf"
                            ? "sf"
                            : "upd"
                          : existing.docFunction === "ksf"
                            ? "ksf"
                            : "ukd",
                        `Предпросмотр № ${existing.number} (ред. ${latestRev})`,
                      )
                    }
                  >
                    <Eye className="mr-1.5 h-3.5 w-3.5" aria-hidden="true" />
                    Предпросмотр
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={busy}
                    onClick={() => void handleQuickPrint(latestRev, "pack")}
                  >
                    <FileStack className="mr-1.5 h-3.5 w-3.5" aria-hidden="true" />
                    Печать комплекта
                  </Button>
                  <PrintMenuButton
                    documentType={printApiDocType(existing.docKind)}
                    documentId={existing.id}
                  />
                </>
              )}
              {data.permissions.canDownloadXml && existing.posted && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={busy}
                  onClick={() => void downloadXML(latestRev)}
                >
                  <FileCode2 className="mr-1.5 h-3.5 w-3.5" aria-hidden="true" />
                  XML ФНС ({existing.docKind === "tax_invoice" ? "5.03" : "5.02"})
                </Button>
              )}
              {data.permissions.canRevise && existing.posted && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={busy}
                  onClick={() => {
                    setReviseReason("")
                    setReviseDate("")
                    setReviseFunc(existing.docFunction)
                    setRevisePaymentRef(existing.paymentDocRef || "")
                    setReviseAdvanceRef(existing.advanceInvoiceRef || "")
                    setReviseOpen(true)
                  }}
                >
                  <FileEdit className="mr-1.5 h-3.5 w-3.5" aria-hidden="true" />
                  Исправление
                </Button>
              )}
            </div>
          </div>

          {/* Revision history */}
          {data.revisions.length > 0 && (
            <div className="space-y-1.5">
              <h4 className="text-xs font-medium uppercase tracking-wide text-muted-foreground">
                История редакций (неизменяемые снимки)
              </h4>
              <div className="overflow-x-auto rounded-md border">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead scope="col">Редакция</TableHead>
                      <TableHead scope="col">Дата</TableHead>
                      <TableHead scope="col">Вид / XML</TableHead>
                      <TableHead scope="col">Причина</TableHead>
                      <TableHead scope="col">Выпустил</TableHead>
                      <TableHead scope="col" className="text-right">
                        Действия
                      </TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {data.revisions.map((rev) => {
                      const mainVar =
                        existing.docKind === "tax_invoice"
                          ? rev.docFunction === "sf"
                            ? "sf"
                            : "upd"
                          : rev.docFunction === "ksf"
                            ? "ksf"
                            : "ukd"
                      return (
                        <TableRow key={rev.id}>
                          <TableCell className="font-medium">
                            {rev.revisionNo === 0 ? "Первичная (№ 0)" : `Исправление № ${rev.revisionNo}`}
                          </TableCell>
                          <TableCell className="tabular-nums">{rev.revisionDate}</TableCell>
                          <TableCell>
                            <span>{rev.docFunctionLabel}</span>
                            <span className="ml-1.5 text-xs text-muted-foreground">ФНС {rev.xmlFormat}</span>
                          </TableCell>
                          <TableCell className="max-w-xs truncate">{rev.reason || "—"}</TableCell>
                          <TableCell>{rev.issuedByName || "—"}</TableCell>
                          <TableCell className="text-right">
                            <div className="inline-flex items-center gap-1">
                              {data.permissions.canPrint && (
                                <>
                                  <Button
                                    type="button"
                                    size="sm"
                                    variant="ghost"
                                    disabled={busy}
                                    aria-label={`Просмотр редакции ${rev.revisionNo}`}
                                    onClick={() =>
                                      void openPreview(
                                        rev.revisionNo,
                                        mainVar,
                                        `Редакция № ${rev.revisionNo} — № ${existing.number}`,
                                      )
                                    }
                                  >
                                    <Eye className="h-3.5 w-3.5" aria-hidden="true" />
                                  </Button>
                                  <Button
                                    type="button"
                                    size="sm"
                                    variant="ghost"
                                    disabled={busy}
                                    aria-label={`Печать редакции ${rev.revisionNo}`}
                                    onClick={() => void handleQuickPrint(rev.revisionNo, mainVar)}
                                  >
                                    <Printer className="h-3.5 w-3.5" aria-hidden="true" />
                                  </Button>
                                </>
                              )}
                              {data.permissions.canDownloadXml && (
                                <Button
                                  type="button"
                                  size="sm"
                                  variant="ghost"
                                  disabled={busy}
                                  aria-label={`Скачать XML редакции ${rev.revisionNo}`}
                                  onClick={() => void downloadXML(rev.revisionNo)}
                                >
                                  <FileCode2 className="h-3.5 w-3.5" aria-hidden="true" />
                                </Button>
                              )}
                            </div>
                          </TableCell>
                        </TableRow>
                      )
                    })}
                  </TableBody>
                </Table>
              </div>
            </div>
          )}

          {/* EDO exchange section */}
          {existing.posted && (
            <div className="flex flex-col gap-3 rounded-md border p-3">
              <div className="flex flex-wrap items-center gap-2">
                <ShieldCheck className="h-4 w-4 text-muted-foreground" aria-hidden="true" />
                <h4 className="font-medium">Электронный документооборот (ЭДО · редакция № {latestRev})</h4>
                {data.edoProviderLabel && (
                  <Badge variant={data.edoIsEmulator ? "outline" : "secondary"}>
                    {data.edoProviderLabel}
                  </Badge>
                )}
                {data.edoIsEmulator && (
                  <span className="text-xs text-muted-foreground">
                    Тестовый эмулятор (не промышленный оператор и не УКЭП)
                  </span>
                )}
                {data.edoIsStaging && (
                  <span className="text-xs text-muted-foreground">
                    Изолированный тестовый контур (diadoc-api-staging.kontur.ru)
                  </span>
                )}
              </div>

              {data.edoIssues.length > 0 && (
                <Alert>
                  <AlertDescription>
                    <span className="font-medium">Для отправки через ЭДО настройте:</span>
                    <ul className="mt-1 list-disc space-y-1 pl-4">
                      {data.edoIssues.map((is, idx) => {
                        const href = entityIssueHref(is)
                        return (
                          <li key={`edo-${is.entity}-${is.field}-${idx}`}>
                            {is.message}
                            {href && (
                              <>
                                {" — "}
                                <Link href={href} className="font-medium underline underline-offset-4">
                                  настроить
                                </Link>
                              </>
                            )}
                          </li>
                        )
                      })}
                    </ul>
                  </AlertDescription>
                </Alert>
              )}

              {data.transmission && (
                <div className="flex flex-col gap-2 text-xs">
                  <div className="flex flex-wrap items-center gap-3">
                    <span>
                      Статус:{" "}
                      <Badge variant={edoBadgeVariant(data.transmission.state)}>
                        {EDO_STATE_LABELS[data.transmission.state]}
                      </Badge>
                    </span>
                    <span>Подпись: {SIGNING_MODE_LABELS[data.transmission.signingMode]}</span>
                    {data.transmission.operatorMessageId && (
                      <span className="font-mono text-muted-foreground">
                        ID оператора: {data.transmission.operatorMessageId}
                      </span>
                    )}
                    <span className="tabular-nums text-muted-foreground">
                      Попыток: {data.transmission.attemptCount}
                    </span>
                  </div>
                  {data.transmission.lastError && (
                    <Alert variant="destructive">
                      <AlertDescription>{data.transmission.lastError}</AlertDescription>
                    </Alert>
                  )}
                  {data.transmission.clarificationText && (
                    <Alert>
                      <AlertTitle>Запрос уточнения от контрагента</AlertTitle>
                      <AlertDescription>{data.transmission.clarificationText}</AlertDescription>
                    </Alert>
                  )}
                </div>
              )}

              <div className="flex flex-wrap items-center gap-2">
                {data.permissions.canSignEdo &&
                  data.edoReady &&
                  (!data.transmission || data.transmission.canSign) && (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={busy}
                      onClick={() => {
                        setSignMode(
                          data.edoIsEmulator || data.edoIsStaging
                            ? "staging_test_signature"
                            : "external_detached",
                        )
                        setSigBase64("")
                        setSignOpen(true)
                      }}
                    >
                      <ShieldCheck className="mr-1.5 h-3.5 w-3.5" aria-hidden="true" />
                      {data.transmission?.signingMode && data.transmission.signingMode !== "none"
                        ? "Обновить подпись"
                        : "Подготовить подпись"}
                    </Button>
                  )}
                {data.permissions.canSendEdo &&
                  data.edoReady &&
                  data.transmission?.canSend && (
                    <Button
                      type="button"
                      size="sm"
                      disabled={busy}
                      onClick={() => void sendEDO(latestRev)}
                    >
                      <Send className="mr-1.5 h-3.5 w-3.5" aria-hidden="true" />
                      Отправить в ЭДО
                    </Button>
                  )}
                {data.permissions.canSyncEdo && data.transmission?.canSync && (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={busy}
                    onClick={() => void syncEDO(latestRev)}
                  >
                    <CheckCircle2 className="mr-1.5 h-3.5 w-3.5" aria-hidden="true" />
                    {data.transmission.state === "unknown"
                      ? "Сверить результат у оператора"
                      : "Обновить статус ЭДО"}
                  </Button>
                )}
              </div>

              {data.transmission && data.transmission.events.length > 0 && (
                <div className="overflow-x-auto rounded-md border">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead scope="col">Время</TableHead>
                        <TableHead scope="col">Переход</TableHead>
                        <TableHead scope="col">Сообщение</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {data.transmission.events.map((ev) => (
                        <TableRow key={ev.id}>
                          <TableCell className="whitespace-nowrap tabular-nums text-xs">
                            {new Date(ev.createdAt).toLocaleString("ru-RU")}
                          </TableCell>
                          <TableCell className="whitespace-nowrap text-xs">
                            {ev.stateBefore || "—"} → {ev.stateAfter}
                          </TableCell>
                          <TableCell className="text-xs">{ev.message}</TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </div>
              )}
            </div>
          )}
        </div>
      )}

      {/* Print preview modal dialog */}
      <Dialog open={previewHtml !== null} onOpenChange={(open) => { if (!open) closePreview() }}>
        <DialogContent className="max-w-5xl">
          <DialogHeader>
            <DialogTitle>{previewTitle || "Предпросмотр печатной формы"}</DialogTitle>
            <DialogDescription>
              Сформировано из неизменяемой сохранённой редакции документа.
            </DialogDescription>
          </DialogHeader>
          {previewHtml && (
            <iframe
              title={previewTitle || "Предпросмотр печатной формы"}
              sandbox="allow-same-origin"
              srcDoc={previewHtml}
              className="h-[68vh] w-full rounded-md border bg-white"
            />
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={closePreview}>
              Закрыть
            </Button>
            {previewHtml && (
              <Button type="button" onClick={() => printPage(previewHtml)}>
                <Printer className="mr-1.5 h-4 w-4" aria-hidden="true" />
                Печать
              </Button>
            )}
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Formal revision dialog */}
      <Dialog open={reviseOpen} onOpenChange={setReviseOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>
              Оформить исправление № {(existing?.revisionNo ?? 0) + 1}
            </DialogTitle>
            <DialogDescription>
              Исправление применяется для уточнения реквизитов (ст. 169 НК РФ, ПП РФ № 1137).
              Предыдущие редакции останутся доступными для повторной печати и выгрузки XML.
            </DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-3">
            <Field>
              <FieldLabel htmlFor={ids.revReason}>Причина исправления</FieldLabel>
              <Textarea
                id={ids.revReason}
                required
                value={reviseReason}
                placeholder="Например: уточнён адрес грузополучателя или реквизиты платёжного документа"
                onChange={(e) => setReviseReason(e.target.value)}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor={ids.revDate}>Дата исправления (необязательно)</FieldLabel>
              <Input
                id={ids.revDate}
                type="date"
                value={reviseDate}
                onChange={(e) => setReviseDate(e.target.value)}
              />
              <FieldDescription>Если не заполнена — используется текущая дата.</FieldDescription>
            </Field>
            {existing?.docKind === "tax_invoice" && (
              <>
                <Field>
                  <FieldLabel>К платёжно-расчётному документу (стр. 5)</FieldLabel>
                  <Input
                    value={revisePaymentRef}
                    onChange={(e) => setRevisePaymentRef(e.target.value)}
                  />
                </Field>
                <Field>
                  <FieldLabel>К авансовому СФ (стр. 5б)</FieldLabel>
                  <Input
                    value={reviseAdvanceRef}
                    onChange={(e) => setReviseAdvanceRef(e.target.value)}
                  />
                </Field>
              </>
            )}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setReviseOpen(false)}>
              Отмена
            </Button>
            <Button
              type="button"
              disabled={busy || !reviseReason.trim()}
              onClick={async () => {
                const res = await revise({
                  correctionReason: reviseReason,
                  correctionDate: reviseDate || undefined,
                  docFunction: (reviseFunc || undefined) as ClosingDocFunction | undefined,
                  paymentDocRef: revisePaymentRef || undefined,
                  advanceInvoiceRef: reviseAdvanceRef || undefined,
                })
                if (res) setReviseOpen(false)
              }}
            >
              Зафиксировать исправление
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* EDO signature preparation dialog */}
      <Dialog open={signOpen} onOpenChange={setSignOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Подготовка электронной подписи для ЭДО</DialogTitle>
            <DialogDescription>
              Прикрепите внешнюю откреплённую подпись (CMS/PKCS#7, .sig/.p7s) для XML-файла редакции №{" "}
              {latestRev} либо подтвердите тестовый режим стейджинга.
            </DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-3">
            <Field>
              <FieldLabel>Режим подписания</FieldLabel>
              <Select
                value={signMode}
                onValueChange={(v) => setSignMode(v as ClosingSigningMode)}
              >
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="external_detached">
                    Внешняя откреплённая подпись (УКЭП)
                  </SelectItem>
                  {(data?.edoIsStaging || data?.edoIsEmulator) && (
                    <SelectItem value="staging_test_signature">
                      Тестовая подпись стейджинга (не является УКЭП)
                    </SelectItem>
                  )}
                </SelectContent>
              </Select>
            </Field>

            {signMode === "external_detached" ? (
              <>
                <Field>
                  <FieldLabel>Загрузить файл откреплённой подписи (.sig / .p7s)</FieldLabel>
                  <Input
                    type="file"
                    accept=".sig,.p7s,.sgn"
                    onChange={(e) => {
                      const f = e.target.files?.[0]
                      e.target.value = ""
                      if (f) void handleSignatureFile(f)
                    }}
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor={ids.sigText}>Или вставьте подпись в Base64</FieldLabel>
                  <Textarea
                    id={ids.sigText}
                    value={sigBase64}
                    placeholder="Base64 откреплённой подписи"
                    onChange={(e) => setSigBase64(e.target.value)}
                  />
                </Field>
              </>
            ) : (
              <Alert>
                <AlertDescription>
                  Тестовая подпись работает только в изолированном тестовом контуре (Контур.Диадок
                  Staging или локальный эмулятор) и не имеет юридической силы УКЭП.
                </AlertDescription>
              </Alert>
            )}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setSignOpen(false)}>
              Отмена
            </Button>
            <Button
              type="button"
              disabled={busy || (signMode === "external_detached" && !sigBase64.trim())}
              onClick={async () => {
                await signEDO(latestRev, signMode, sigBase64)
                setSignOpen(false)
              }}
            >
              Сохранить подпись
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </section>
  )
}

export function GoodsIssueClosingDetails({ id }: { id: string }) {
  return <ClosingDocumentsPanel target={{ basisType: "GoodsIssue", basisId: id }} />
}

export function SalesCorrectionClosingDetails({ id }: { id: string }) {
  return <ClosingDocumentsPanel target={{ basisType: "SalesCorrection", basisId: id }} />
}

export function SalesReturnClosingDetails({ id }: { id: string }) {
  return <ClosingDocumentsPanel target={{ basisType: "SalesReturn", basisId: id }} />
}

export function TaxInvoiceClosingDetails({ id }: { id: string }) {
  return <ClosingDocumentsPanel target={{ docKind: "tax_invoice", documentId: id }} />
}

export function TaxCorrectionClosingDetails({ id }: { id: string }) {
  return <ClosingDocumentsPanel target={{ docKind: "tax_correction", documentId: id }} />
}

const BASIS_SOURCES: { value: string; label: string; endpoint: string }[] = [
  { value: "GoodsIssue", label: "Расходная накладная", endpoint: "/document/goods-issue" },
  { value: "WorkOrder", label: "Заказ-наряд", endpoint: "/document/work-order" },
  { value: "SalesCorrection", label: "Корректировка реализации", endpoint: "/document/sales-corrections" },
  { value: "SalesReturn", label: "Возврат от покупателя", endpoint: "/document/sales-returns" },
]

export function ClosingDocumentsForm({ values, onChange, disabled }: ProcessingFormProps) {
  const basisType = typeof values.basisType === "string" && values.basisType ? values.basisType : "GoodsIssue"
  const basisId = typeof values.basisId === "string" ? values.basisId : ""
  const current = BASIS_SOURCES.find((s) => s.value === basisType) ?? BASIS_SOURCES[0]

  return (
    <div className="flex flex-col gap-4">
      <ProcessingToolbar>
        <ToolbarField label="Тип основания" htmlFor="closing-basis-type" className="w-60">
          <Select
            value={basisType}
            disabled={disabled}
            onValueChange={(next) => onChange({ basisType: next, basisId: "" })}
          >
            <SelectTrigger id="closing-basis-type">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {BASIS_SOURCES.map((src) => (
                <SelectItem key={src.value} value={src.value}>
                  {src.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </ToolbarField>
        <ToolbarField label={current.label} htmlFor="closing-basis-ref" className="w-full max-w-sm">
          <ReferenceField
            id="closing-basis-ref"
            apiEndpoint={current.endpoint}
            value={basisId}
            disabled={disabled}
            placeholder="Выберите документ-основание"
            onChange={(nextId) => onChange({ basisType, basisId: nextId })}
          />
        </ToolbarField>
        <Button variant="outline" asChild>
          <Link href="/documents/tax-invoices">Все СФ / УПД</Link>
        </Button>
        <Button variant="outline" asChild>
          <Link href="/documents/tax-corrections">Все КСФ / УКД</Link>
        </Button>
      </ProcessingToolbar>

      {basisId && <ClosingDocumentsPanel key={`${basisType}:${basisId}`} target={{ basisType, basisId }} />}
    </div>
  )
}
