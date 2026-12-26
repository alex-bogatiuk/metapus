"use client"

import { useState } from "react"
import { Eye, Loader2, Printer, RotateCcw, Save } from "lucide-react"

import { PermissionGate } from "@/components/auth/permission-gate"
import { formatCombo } from "@/lib/keyboard-utils"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible"
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Skeleton } from "@/components/ui/skeleton"
import { Textarea } from "@/components/ui/textarea"
import { usePrintTemplates, type PrintTemplateForm } from "@/hooks/usePrintTemplates"
import { formatDateTime } from "@/lib/format"
import { SYSTEM_ADMIN } from "@/lib/system-permissions"
import { cn } from "@/lib/utils"
import { isSystemAdmin, useAuthStore } from "@/stores/useAuthStore"

// What a template sees and may write, as the server checks it.
const variables: [string, string][] = [
  [".FormLabel", "название формы"],
  [".Table.Title, .Table.Subtitle", "заголовок и «№ … от …»"],
  [".Table.HeaderRows", "строки реквизитов: {{range .}}{{.Label}} {{.Value}}{{end}}"],
  [".Table.Columns", "колонки: .Label — заголовок, .Number — колонка с числами"],
  [".Table.Rows", "строки: {{range .Rows}}{{range .Values}}…{{end}}{{end}}"],
  ["$.Table.NumberColumn $i", "значение номер $i в строке — число: {{range $i, $v := .Values}}"],
  [".Table.Totals", "итоги: .Label, .Value, .Grand"],
  [".Table.SignatureBlock.Entries", "подписи: .Role, .Hint"],
]

function FormList({ forms, selected, onOpen }: { forms: PrintTemplateForm[]; selected: PrintTemplateForm | null; onOpen: (f: PrintTemplateForm) => void }) {
  if (forms.length === 0) {
    return (
      <Empty>
        <EmptyHeader>
          <EmptyTitle>Печатных форм нет</EmptyTitle>
          <EmptyDescription>Документы конфигурации не объявляют печатных форм.</EmptyDescription>
        </EmptyHeader>
      </Empty>
    )
  }
  return (
    <ul className="space-y-1" aria-label="Печатные формы">
      {forms.map((form) => {
        const active = selected?.entityKey === form.entityKey && selected.formName === form.formName
        return (
          <li key={`${form.entityKey}/${form.formName}`}>
            <button
              type="button"
              aria-current={active ? "true" : undefined}
              onClick={() => onOpen(form)}
              className={cn(
                "flex w-full items-start justify-between gap-2 rounded-md px-3 py-2 text-left text-sm outline-none transition-colors hover:bg-muted/60 focus-visible:ring-[3px] focus-visible:ring-ring/40",
                active && "bg-muted",
              )}
            >
              <span className="min-w-0">
                <span className="block truncate font-medium">{form.label}</span>
                {form.entityLabel !== form.label && <span className="block truncate text-xs text-muted-foreground">{form.entityLabel}</span>}
              </span>
              {form.customized ? <Badge variant="secondary">Свой шаблон</Badge> : <Badge variant="outline">Стандартный</Badge>}
            </button>
          </li>
        )
      })}
    </ul>
  )
}

function PrintTemplatesContent() {
  const t = usePrintTemplates()
  const [documentId, setDocumentId] = useState("")
  const [confirmReset, setConfirmReset] = useState(false)
  const form = t.selected

  return (
    <div className="flex h-full flex-col">
      <div className="flex items-center gap-2.5 border-b border-border px-6 py-4">
        <Printer className="h-5 w-5 text-primary" />
        <div>
          <h1 className="text-base font-semibold tracking-tight">Шаблоны печатных форм</h1>
          <p className="text-xs text-muted-foreground">Свой шаблон заменяет страницу формы в HTML и PDF для всех пользователей. DOCX остаётся стандартным</p>
        </div>
      </div>
      <ScrollArea fitWidth className="flex-1">
        <div className="mx-auto grid max-w-7xl gap-6 p-6 lg:grid-cols-[18rem_minmax(0,1fr)]">
          <section aria-label="Список форм">
            {t.listError ? (
              <div role="alert" className="space-y-2 text-sm text-destructive">
                <p>{t.listError}</p>
                <Button size="sm" variant="outline" onClick={() => void t.reload()}>Повторить</Button>
              </div>
            ) : t.forms === null ? (
              <Skeleton className="h-40 w-full" />
            ) : (
              <FormList forms={t.forms} selected={form} onOpen={(f) => { setDocumentId(""); void t.open(f) }} />
            )}
          </section>

          <section aria-label="Шаблон формы" className="min-w-0 space-y-4">
            {!form ? (
              t.loading ? <Skeleton className="h-96 w-full" /> : (
                <Empty>
                  <EmptyHeader>
                    <EmptyTitle>Выберите печатную форму</EmptyTitle>
                    <EmptyDescription>Шаблон формы откроется здесь. Без своего шаблона показана стандартная страница.</EmptyDescription>
                  </EmptyHeader>
                </Empty>
              )
            ) : (
              <>
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div>
                    <h2 className="text-sm font-semibold">{form.entityLabel === form.label ? form.label : `${form.label} · ${form.entityLabel}`}</h2>
                    <p className="text-xs text-muted-foreground">
                      {form.customized
                        ? `Свой шаблон, версия ${form.version}${form.updatedAt ? `, изменён ${formatDateTime(form.updatedAt)}` : ""}`
                        : "Печатается по стандартному шаблону"}
                    </p>
                  </div>
                  <div className="flex flex-wrap items-center gap-2">
                    {form.customized && (
                      <Button size="sm" variant="outline" disabled={t.busy !== null} onClick={() => setConfirmReset(true)}>
                        <RotateCcw data-icon="inline-start" />Вернуть стандартный
                      </Button>
                    )}
                    <Button size="sm" disabled={t.busy !== null || !t.dirty} onClick={() => void t.save()}>
                      {t.busy === "save" ? <Loader2 data-icon="inline-start" className="animate-spin" /> : <Save data-icon="inline-start" />}
                      Сохранить шаблон
                    </Button>
                  </div>
                </div>

                <Field>
                  <FieldLabel htmlFor="print-template-body">Шаблон (Go html/template)</FieldLabel>
                  <Textarea
                    id="print-template-body"
                    value={t.body}
                    spellCheck={false}
                    onChange={(e) => t.setBody(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
                        e.preventDefault()
                        void t.preview(documentId)
                      }
                    }}
                    className="min-h-72 font-mono text-xs leading-relaxed"
                  />
                  <FieldDescription>
                    Шаблон пишет содержимое страницы. {formatCombo("mod+enter")} — показать. Ссылки, скрипты, формы, фреймы и внешние ресурсы запрещены: изображения только встроенные (data:).
                  </FieldDescription>
                </Field>

                {t.error && (
                  <div role="alert" className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
                    {t.error}
                  </div>
                )}

                <Collapsible>
                  <CollapsibleTrigger className="text-xs font-medium text-primary underline-offset-4 hover:underline">
                    Что доступно в шаблоне
                  </CollapsibleTrigger>
                  <CollapsibleContent className="mt-2 space-y-2 text-xs text-muted-foreground">
                    <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1">
                      {variables.map(([name, hint]) => (
                        <div key={name} className="contents">
                          <dt className="font-mono text-foreground">{name}</dt>
                          <dd>{hint}</dd>
                        </div>
                      ))}
                    </dl>
                    <p>
                      Шаблоны платформы: <code>{`{{template "styles"}}`}</code> и <code>{`{{template "table_form" .}}`}</code>.
                      Функции: eq, ne, lt, le, gt, ge, and, or, not, len, index, add. {"{{range}}"} перебирает поле текущего значения, не больше 32 циклов.
                    </p>
                  </CollapsibleContent>
                </Collapsible>

                <div className="flex flex-wrap items-end gap-2">
                  <Field className="w-full max-w-sm">
                    <FieldLabel htmlFor="print-template-document">Документ для предпросмотра</FieldLabel>
                    <Input
                      id="print-template-document"
                      value={documentId}
                      placeholder="ID документа из адреса его формы"
                      onChange={(e) => setDocumentId(e.target.value)}
                    />
                  </Field>
                  <Button size="sm" variant="outline" disabled={t.busy !== null} onClick={() => void t.preview(documentId)}>
                    {t.busy === "preview" ? <Loader2 data-icon="inline-start" className="animate-spin" /> : <Eye data-icon="inline-start" />}
                    {documentId.trim() ? "Показать на документе" : "Показать на образце"}
                  </Button>
                </div>

                {t.previewHTML !== null && (
                  // No scripts, no origin: the page shows, nothing in it runs.
                  <iframe
                    title="Предпросмотр печатной формы"
                    sandbox=""
                    srcDoc={t.previewHTML}
                    className="h-[36rem] w-full rounded-md border bg-white"
                  />
                )}
              </>
            )}
          </section>
        </div>
      </ScrollArea>

      <AlertDialog open={confirmReset} onOpenChange={setConfirmReset}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Вернуть стандартный шаблон?</AlertDialogTitle>
            <AlertDialogDescription>
              Свой шаблон формы «{form?.label}» будет удалён, и все пользователи будут печатать её по стандартному шаблону.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Отмена</AlertDialogCancel>
            <AlertDialogAction onClick={() => void t.reset()}>Вернуть стандартный</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}

// The server lets the administrator's role change what everyone prints, not
// a granted system:admin.
function AdminOnly() {
  const admin = useAuthStore((s) => isSystemAdmin(s.user))
  if (!admin) {
    return (
      <Empty>
        <EmptyHeader>
          <EmptyTitle>Шаблоны печатных форм меняет администратор системы</EmptyTitle>
          <EmptyDescription>Обратитесь к администратору, чтобы изменить печатную форму.</EmptyDescription>
        </EmptyHeader>
      </Empty>
    )
  }
  return <PrintTemplatesContent />
}

export default function PrintTemplatesPage() {
  return (
    <PermissionGate permission={SYSTEM_ADMIN} subject="шаблонам печатных форм">
      <AdminOnly />
    </PermissionGate>
  )
}
