"use client"

import { format } from "date-fns"
import { PermissionGate } from "@/components/auth/permission-gate"
import { SYSTEM_ADMIN } from "@/lib/system-permissions"
import { FormToolbar } from "@/components/shared/form-toolbar"
import { AutomationRuleForm } from "@/components/settings/automation-rule-form"
import { useCatalogForm } from "@/hooks/useCatalogForm"
import { api } from "@/lib/api"
import { createTabStateKey } from "@/stores/useTabStateStore"
import { INITIAL_RULE_STATE, automationRuleFieldRules, mapRuleToUpdate, mapRuleFromResponse, webhookAddress, type RuleFormState } from "@/lib/automation-rule-form"
import type { JsonObject } from "@/lib/json-value"
import { Button } from "@/components/ui/button"
import { Play, Copy } from "lucide-react"
import type { AutomationRule, UpdateRuleRequest } from "@/types/automation"
import { useCallback, useId, useState } from "react"
import { API_BASE, TENANT_ID } from "@/lib/api/core"
import { useAuthStore } from "@/stores/useAuthStore"
import { isCurrentSession } from "@/lib/auth-scope"
import { formatDateTime } from "@/lib/format"
import { Input } from "@/components/ui/input"
import { Field, FieldLabel } from "@/components/ui/field"
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from "@/components/ui/alert-dialog"
import { toast } from "sonner"

const formKey = createTabStateKey<RuleFormState>("frontend/app/(main)/admin/automation-rules/[id]/page.tsx")

function EditAutomationRulePageContent() {
  const fieldId = useId()
  const tenantId = useAuthStore(s => s.cacheScope?.tenantId ?? TENANT_ID)
  const generation = useAuthStore(s => s.generation)
  const [saved, setSaved] = useState<Pick<AutomationRule, "id" | "triggerType" | "webhookTokenIssuedAt"> | null>(null)
  const [shownToken, setShownToken] = useState<{ token: string; ruleId: string; generation: number } | null>(null)
  const [issuing, setIssuing] = useState(false)
  const [confirmRotation, setConfirmRotation] = useState(false)
  const readRule = useCallback((rule: AutomationRule) => {
    setSaved({ id: rule.id, triggerType: rule.triggerType, webhookTokenIssuedAt: rule.webhookTokenIssuedAt })
    return mapRuleFromResponse(rule)
  }, [])
  const { f, update, handleChange, handleSave, saving, error, fieldErrors, fieldProps, loading, deletionMark, entityId } = useCatalogForm<RuleFormState, AutomationRule, never, UpdateRuleRequest>({
    draftKey: formKey,
    entityName: "Правило автоматизации",
    initialState: INITIAL_RULE_STATE,
    api: {
      get: api.automation.rules.get,
      update: async (id: string, data: UpdateRuleRequest) => {
        const rule = await api.automation.rules.update(id, data)
        setShownToken(null)
        setSaved({ id: rule.id, triggerType: rule.triggerType, webhookTokenIssuedAt: rule.webhookTokenIssuedAt })
        return rule
      },
    },
    listPath: "/admin/automation-rules",
    fieldRules: automationRuleFieldRules,
    mapFromResponse: readRule,
    checkDraftOnLoad: true,
    mapToUpdate: mapRuleToUpdate,
    getVersion: r => r.version,
    titleField: (s) => s.name || undefined,
  })

  const change = (patch: Partial<RuleFormState>) => {
    if (patch.triggerType && patch.triggerType !== f.triggerType) setShownToken(null)
    update(patch)
    handleChange()
  }
  const issue = async () => {
    if (!entityId || issuing || saving) return
    setIssuing(true)
    setShownToken(null)
    try {
      const result = await api.automation.rules.issueWebhookToken(entityId)
      if (!isCurrentSession(generation)) return
      setSaved(previous => previous?.id === entityId ? { ...previous, webhookTokenIssuedAt: result.issuedAt } : previous)
      setShownToken({ token: result.token, ruleId: entityId, generation })
    } catch (e) {
      if (!isCurrentSession(generation)) return
      toast.error(e instanceof Error ? e.message : "Не удалось выпустить токен")
    } finally {
      if (isCurrentSession(generation)) setIssuing(false)
    }
  }
  const copy = async (value: string) => {
    try {
      await navigator.clipboard.writeText(value)
      toast.success("Скопировано")
    } catch {
      toast.error("Не удалось скопировать")
    }
  }
  const savedWebhook = saved?.id === entityId && saved?.triggerType === "incoming_webhook"
  const address = savedWebhook && typeof window !== "undefined"
    ? webhookAddress(API_BASE, window.location.origin, tenantId, entityId)
    : null

  // ── Test ────────────────────────────────────────────────────────────────
  const [isTesting, setIsTesting] = useState(false)

  const handleTest = async () => {
    setIsTesting(true)
    try {
      const now = new Date()
      const payload: JsonObject = f.triggerType === "incoming_webhook" ? {
        action: "incoming_webhook", entityType: "automation_webhook", doc: { alert: "example", status: "firing" },
      } : {
        action: f.triggerType === "scheduled" ? "scheduled" : "posted",
        entityType: f.triggerType === "scheduled" ? "automation" : "document",
        doc: f.triggerType === "scheduled"
          ? { ruleName: f.name, ruleId: f.id || "test", date: format(now, "dd.MM.yyyy"), time: format(now, "HH:mm:ss") }
          : { id: "test-doc-123", number: "ПТ-000042", totalAmount: "150000", docTotal: "150000" },
      }
      const res = await api.automation.rules.test({
        conditionCel: f.conditionCel || undefined,
        actionTemplate: f.actionTemplate,
        payload,
      })

      if (f.triggerType !== "scheduled" && !res.conditionMatched) {
        toast.error(`Условие не выполнено. ${res.conditionError || "Результат: false"}`)
      } else if (res.renderError) {
        toast.error(`Ошибка шаблона: ${res.renderError}`)
      } else {
        toast.success("Шаблон отрендерен", {
          description: (
            <pre className="text-[10px] mt-2 bg-muted text-foreground p-2 rounded-md overflow-x-auto max-h-[200px]">
              {res.renderedPayload}
            </pre>
          ),
          duration: 10000,
        })
      }
    } catch (e) {
      const msg = e instanceof Error ? e.message : "Ошибка"
      toast.error("Ошибка тестирования: " + msg)
    } finally {
      setIsTesting(false)
    }
  }

  if (loading) {
    return <div className="p-4 text-sm text-muted-foreground">Загрузка...</div>
  }

  return (
    <div className="flex h-full flex-col">
      <FormToolbar
        title={f.name || "Новое"}
        status={deletionMark ? { label: "Удалён", variant: "destructive" } : undefined}
        primaryAction={{
          label: saving ? "Сохранение…" : "Записать и закрыть",
          variant: "default",
          onClick: () => handleSave(true),
          disabled: issuing || saving,
        }}
        secondaryActions={[
          { label: "Записать", onClick: () => handleSave(false), disabled: issuing || saving },
        ]}
        backHref="/admin/automation-rules"
        backTargetId={entityId}
      >
        <Button variant="outline" size="sm" onClick={handleTest} disabled={isTesting}>
          <Play className="h-4 w-4" />
          {isTesting ? "Тест…" : "Тест шаблона"}
        </Button>
      </FormToolbar>

      {error && (
        <div className="bg-destructive/10 border-b border-destructive/20 px-4 py-2 text-sm text-destructive">{error}</div>
      )}

      <AutomationRuleForm value={f} fieldErrors={fieldErrors} fieldProps={fieldProps} onChange={change}
        issuingWebhookToken={issuing || saving}
        webhookSettings={savedWebhook ? (
          <div className="space-y-3">
            {address && (
              <Field>
                <FieldLabel htmlFor={`${fieldId}-webhook-address`}>Адрес webhook</FieldLabel>
                <div className="flex gap-2">
                  <Input id={`${fieldId}-webhook-address`} readOnly value={address} />
                  <Button type="button" variant="outline" size="icon" aria-label="Копировать адрес" onClick={() => void copy(address)}><Copy /></Button>
                </div>
              </Field>
            )}
            <div className="flex flex-wrap items-center gap-3">
              <span className="text-sm text-muted-foreground">
                {saved.webhookTokenIssuedAt ? `Токен выпущен ${formatDateTime(saved.webhookTokenIssuedAt)}` : "Токен не выпущен"}
              </span>
              <Button type="button" variant="outline" disabled={issuing || saving}
                onClick={() => saved.webhookTokenIssuedAt ? setConfirmRotation(true) : void issue()}>
                {saved.webhookTokenIssuedAt ? "Выпустить новый токен" : "Выпустить токен"}
              </Button>
            </div>
            {shownToken?.generation === generation && shownToken.ruleId === entityId && (
              <Field>
                <FieldLabel htmlFor={`${fieldId}-webhook-token`}>Токен webhook</FieldLabel>
                <div className="flex gap-2">
                  <Input id={`${fieldId}-webhook-token`} readOnly value={shownToken.token} />
                  <Button type="button" variant="outline" size="icon" aria-label="Копировать токен" onClick={() => void copy(shownToken.token)}><Copy /></Button>
                </div>
                <p className="text-sm text-muted-foreground">Скопируйте токен сейчас. Он показывается один раз.</p>
              </Field>
            )}
          </div>
        ) : undefined}
      />
      <AlertDialog open={confirmRotation} onOpenChange={setConfirmRotation}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Выпустить новый токен?</AlertDialogTitle>
            <AlertDialogDescription>Отправитель будет получать 401, пока в нём не заменят токен.</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Отмена</AlertDialogCancel>
            <AlertDialogAction onClick={() => void issue()}>Выпустить новый токен</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}

export default function EditAutomationRulePage() {
  return (
    <PermissionGate permission={SYSTEM_ADMIN} subject="правилам автоматизации">
      <EditAutomationRulePageContent />
    </PermissionGate>
  )
}
