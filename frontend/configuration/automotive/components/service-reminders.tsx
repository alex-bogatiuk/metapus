"use client"

import Link from "next/link"
import { useSearchParams } from "next/navigation"
import { useCallback, useEffect, useId, useState } from "react"
import {
  AlertTriangle,
  BarChart3,
  BellRing,
  CheckCircle2,
  FlaskConical,
  Plus,
  RefreshCw,
  RotateCcw,
  Settings2,
  ShieldBan,
  XCircle,
} from "lucide-react"
import { toast } from "sonner"
import { LoadError } from "@/components/shared/load-error"
import { ProcessingToolbar, ToolbarField } from "@/components/shared/processing-toolbar"
import { ReferenceField } from "@/components/shared/reference-field"
import { showApiError } from "@/components/shared/show-api-error"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { Switch } from "@/components/ui/switch"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Textarea } from "@/components/ui/textarea"
import { usePermissions } from "@/hooks/use-permissions"
import { useLatestRequest } from "@/hooks/useLatestRequest"
import type { JsonObject } from "@/lib/json-value"
import type { ProcessingFormProps } from "@/lib/processing-forms"
import {
  ANALYTICS_REPORTS,
  ATTEMPT_STATUS_LABELS,
  cancelReminderTask,
  canCancelTask,
  canCompleteTask,
  canResolveUnknown,
  canRetryTask,
  CHANNEL_LABELS,
  completeReminderTask,
  DELIVERY_MODE_LABELS,
  fetchReminderAttempts,
  fetchReminderEmailAccounts,
  fetchReminderRules,
  fetchRemindersOverview,
  fetchReminderTasks,
  formatDateTimeRu,
  isConsentBlocked,
  KIND_LABELS,
  resolveUnknownReminderTask,
  RESPONSIBLE_MODE_LABELS,
  retryReminderTask,
  saveReminderRule,
  syncRemindersQueue,
  taskStatusTone,
  testReminderRule,
  TRANSPORT_LABELS,
  TRIGGER_MODE_LABELS,
  type DeliveryMode,
  type EmailAccount,
  type ReminderAttempt,
  type ReminderChannel,
  type ReminderKind,
  type ReminderRule,
  type RemindersOverview,
  type ReminderTask,
  type ResponsibleMode,
  type RuleTestPreview,
  type TaskStatus,
  type TriggerMode,
} from "../lib/service-reminders"

const ANY = "__any"

const STATUS_FILTER_OPTIONS: { value: TaskStatus; label: string }[] = [
  { value: "scheduled", label: "Запланировано" },
  { value: "retry_scheduled", label: "Запланирован повтор" },
  { value: "task_created", label: "Задача сотруднику" },
  { value: "sent", label: "Передано в SMTP" },
  { value: "completed", label: "Обработано" },
  { value: "blocked_consent", label: "Запрещено согласием" },
  { value: "blocked_no_client", label: "Нет карточки клиента" },
  { value: "blocked_no_channel", label: "Нет канала связи" },
  { value: "blocked_transport", label: "Транспорт недоступен" },
  { value: "failed", label: "Сбой до отправки" },
  { value: "outcome_unknown", label: "Требует сверки" },
  { value: "superseded", label: "Заменено" },
  { value: "cancelled", label: "Отменено" },
]

export function ServiceRemindersPage({ meta }: ProcessingFormProps) {
  const url = useSearchParams()
  const { has } = usePermissions()
  const scope = useId()
  const canCmd = (key: string) => meta.commands.some((c) => c.key === key)

  const [tab, setTab] = useState<string>(() => url.get("tab") || "tasks")
  const [organizationId, setOrganizationId] = useState<string>(() => url.get("organizationId") || "")
  const [kind, setKind] = useState<string>(() => url.get("kind") || "")
  const [status, setStatus] = useState<string>(() => url.get("status") || "")
  const [customerId, setCustomerId] = useState<string>(() => url.get("customerId") || "")
  const [vehicleId, setVehicleId] = useState<string>(() => url.get("vehicleId") || "")
  const [bookingId, setBookingId] = useState<string>(() => url.get("bookingId") || "")
  const [recommendationId, setRecommendationId] = useState<string>(() => url.get("recommendationId") || "")
  const [overdueOnly, setOverdueOnly] = useState<boolean>(() => url.get("overdueOnly") === "true")
  const [attemptStatus, setAttemptStatus] = useState<string>("")

  const [overview, setOverview] = useState<RemindersOverview>()
  const [tasks, setTasks] = useState<ReminderTask[]>([])
  const [attempts, setAttempts] = useState<ReminderAttempt[]>([])
  const [rules, setRules] = useState<ReminderRule[]>([])
  const [emailAccounts, setEmailAccounts] = useState<EmailAccount[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  const [revision, setRevision] = useState(0)

  const [editingRule, setEditingRule] = useState<{ open: boolean; rule?: ReminderRule }>({ open: false })
  const [testingRule, setTestingRule] = useState<ReminderRule | null>(null)
  const [resolvingTask, setResolvingTask] = useState<ReminderTask | null>(null)

  const requests = useLatestRequest()

  const reload = useCallback(() => setRevision((n) => n + 1), [])

  useEffect(() => {
    const active = requests.begin()
    async function load() {
      setLoading(true)
      setError("")
      const [ov, taskRes, attRes, ruleList, accList] = await Promise.all([
        fetchRemindersOverview(organizationId || undefined),
        fetchReminderTasks({
          organizationId: organizationId || undefined,
          kind: kind || undefined,
          status: status || undefined,
          customerId: customerId || undefined,
          vehicleId: vehicleId || undefined,
          bookingId: bookingId || undefined,
          recommendationId: recommendationId || undefined,
          overdueOnly: overdueOnly || undefined,
          limit: 100,
        }),
        fetchReminderAttempts({
          organizationId: organizationId || undefined,
          attemptStatus: attemptStatus || undefined,
          limit: 100,
        }),
        fetchReminderRules(organizationId || undefined, kind || undefined),
        fetchReminderEmailAccounts().catch(() => [] as EmailAccount[]),
      ])
      if (!active()) return
      setOverview(ov)
      setTasks(taskRes.rows)
      setAttempts(attRes.rows)
      setRules(ruleList)
      setEmailAccounts(accList)
    }
    void load()
      .catch((err) => {
        if (active()) setError(err instanceof Error ? err.message : "Не удалось загрузить напоминания")
      })
      .finally(() => {
        if (active()) setLoading(false)
      })
    return requests.invalidate
  }, [organizationId, kind, status, customerId, vehicleId, bookingId, recommendationId, overdueOnly, attemptStatus, revision, requests])

  const runAction = async (work: () => Promise<void>, successMessage: string, fallbackError: string) => {
    setBusy(true)
    try {
      await work()
      toast.success(successMessage)
      reload()
    } catch (err) {
      showApiError(err instanceof Error ? err : null, fallbackError)
      reload()
    } finally {
      setBusy(false)
    }
  }

  const visibleReports = ANALYTICS_REPORTS.filter((r) => has(r.permission))
  const hasContextFilter = Boolean(organizationId || kind || status || customerId || vehicleId || bookingId || recommendationId || overdueOnly)

  const clearFilters = () => {
    setOrganizationId("")
    setKind("")
    setStatus("")
    setCustomerId("")
    setVehicleId("")
    setBookingId("")
    setRecommendationId("")
    setOverdueOnly(false)
  }

  return (
    <div className="flex min-w-0 flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="flex items-center gap-2 text-xl font-semibold">
            <BellRing className="h-5 w-5" />
            Напоминания сервиса
          </h1>
          <p className="text-sm text-muted-foreground">
            Визиты, следующее ТО и отложенные работы с проверкой согласий, журналом доставки и аналитикой СТО.
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {canCmd("sync") && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={busy}
              onClick={() => void runAction(() => syncRemindersQueue(organizationId || undefined), "Очередь напоминаний обновлена", "Не удалось обновить очередь")}
            >
              <RefreshCw className="mr-1.5 h-3.5 w-3.5" />
              Обновить очередь
            </Button>
          )}
          {canCmd("save_rule") && (
            <Button type="button" size="sm" onClick={() => setEditingRule({ open: true })}>
              <Plus className="mr-1.5 h-3.5 w-3.5" />
              Новое правило
            </Button>
          )}
          {has("system:admin") && (
            <Button asChild size="sm" variant="ghost">
              <Link href="/settings">
                <Settings2 className="mr-1.5 h-3.5 w-3.5" />
                Порог потери клиента
              </Link>
            </Button>
          )}
        </div>
      </div>

      {overview && (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-6">
          <KpiCard label="Запланировано" value={overview.counts.scheduled} tone="info" onClick={() => { setTab("tasks"); setStatus("scheduled"); setOverdueOnly(false) }} />
          <KpiCard label="Просрочено" value={overview.counts.overdue} tone={overview.counts.overdue > 0 ? "warning" : "secondary"} onClick={() => { setTab("tasks"); setStatus(""); setOverdueOnly(true) }} />
          <KpiCard label="Задачи сотрудникам" value={overview.counts.taskCreated} tone="info" onClick={() => { setTab("tasks"); setStatus("task_created"); setOverdueOnly(false) }} />
          <KpiCard label="Запрещено согласием" value={overview.counts.blockedConsent} tone={overview.counts.blockedConsent > 0 ? "destructive" : "secondary"} onClick={() => { setTab("tasks"); setStatus("blocked_consent"); setOverdueOnly(false) }} />
          <KpiCard label="Требует сверки" value={overview.counts.outcomeUnknown} tone={overview.counts.outcomeUnknown > 0 ? "warning" : "secondary"} onClick={() => { setTab("tasks"); setStatus("outcome_unknown"); setOverdueOnly(false) }} />
          <KpiCard label="Передано в SMTP" value={overview.counts.sent} tone="success" onClick={() => { setTab("tasks"); setStatus("sent"); setOverdueOnly(false) }} />
        </div>
      )}

      {overview && !overview.schedulingEnabled && (
        <Alert>
          <AlertDescription>
            Опция «Планирование ресурсов» отключена: напоминания о записи на визит не планируются, напоминания о ТО и отложенных работах продолжают работать.
          </AlertDescription>
        </Alert>
      )}

      {visibleReports.length > 0 && (
        <Card>
          <CardHeader className="pb-2">
            <CardTitle className="flex items-center gap-2 text-sm font-medium">
              <BarChart3 className="h-4 w-4" />
              Аналитика автосервиса
            </CardTitle>
            <CardDescription className="text-xs">
              Все показатели строятся в системе отчётов с фильтрами, вариантами, сводной таблицей, экспортом XLSX и расшифровкой до документов.
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-wrap gap-2">
            {visibleReports.map((r) => (
              <Button key={r.key} asChild size="sm" variant="outline">
                <Link href={`/reports/${r.key}`} title={r.description}>
                  {r.label}
                </Link>
              </Button>
            ))}
          </CardContent>
        </Card>
      )}

      <Tabs value={tab} onValueChange={setTab} className="w-full">
        <TabsList>
          <TabsTrigger value="tasks">Очередь напоминаний ({tasks.length})</TabsTrigger>
          <TabsTrigger value="attempts">Журнал доставки ({attempts.length})</TabsTrigger>
          <TabsTrigger value="rules">Правила и проверка ({rules.length})</TabsTrigger>
        </TabsList>

        <TabsContent value="tasks" className="mt-3 flex flex-col gap-3">
          <ProcessingToolbar
            actions={
              hasContextFilter ? (
                <Button type="button" size="sm" variant="ghost" onClick={clearFilters}>
                  Сбросить отборы
                </Button>
              ) : undefined
            }
          >
            <ToolbarField label="Организация" htmlFor={scope + "org"} className="w-48">
              <ReferenceField
                id={scope + "org"}
                value={organizationId}
                apiEndpoint="/catalog/organizations"
                placeholder="Все организации"
                onChange={(v) => setOrganizationId(v || "")}
              />
            </ToolbarField>
            <ToolbarField label="Вид" htmlFor={scope + "kind"} className="w-40">
              <Select value={kind || ANY} onValueChange={(v) => setKind(v === ANY ? "" : v)}>
                <SelectTrigger id={scope + "kind"} className="w-full"><SelectValue /></SelectTrigger>
                <SelectContent>
                  <SelectItem value={ANY}>Все виды</SelectItem>
                  {(Object.keys(KIND_LABELS) as ReminderKind[]).map((k) => (
                    <SelectItem key={k} value={k}>{KIND_LABELS[k]}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </ToolbarField>
            <ToolbarField label="Статус" htmlFor={scope + "status"} className="w-44">
              <Select value={status || ANY} onValueChange={(v) => setStatus(v === ANY ? "" : v)}>
                <SelectTrigger id={scope + "status"} className="w-full"><SelectValue /></SelectTrigger>
                <SelectContent>
                  <SelectItem value={ANY}>Все статусы</SelectItem>
                  {STATUS_FILTER_OPTIONS.map((opt) => (
                    <SelectItem key={opt.value} value={opt.value}>{opt.label}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </ToolbarField>
            <ToolbarField label="Клиент" htmlFor={scope + "cust"} className="w-48">
              <ReferenceField
                id={scope + "cust"}
                value={customerId}
                apiEndpoint="/catalog/counterparties"
                placeholder="Все клиенты"
                onChange={(v) => setCustomerId(v || "")}
              />
            </ToolbarField>
            <ToolbarField label="Автомобиль" htmlFor={scope + "veh"} className="w-48">
              <ReferenceField
                id={scope + "veh"}
                value={vehicleId}
                apiEndpoint="/catalog/vehicles"
                placeholder="Все автомобили"
                onChange={(v) => setVehicleId(v || "")}
              />
            </ToolbarField>
            <div className="flex h-9 items-center gap-2">
              <Checkbox
                id={scope + "overdue"}
                checked={overdueOnly}
                onCheckedChange={(v) => setOverdueOnly(v === true)}
              />
              <Label htmlFor={scope + "overdue"}>Только просроченные</Label>
            </div>
          </ProcessingToolbar>

          {(bookingId || recommendationId) && (
            <Alert>
              <AlertDescription className="flex flex-wrap items-center justify-between gap-2 text-xs">
                <span>
                  {bookingId ? "Показаны напоминания по выбранной записи на визит." : "Показаны напоминания по выбранной рекомендации."}
                </span>
                <Button type="button" size="sm" variant="ghost" className="h-6 px-2 text-xs" onClick={clearFilters}>
                  Показать все напоминания
                </Button>
              </AlertDescription>
            </Alert>
          )}

          {error ? (
            <LoadError message={error} retry={async () => { reload() }} />
          ) : loading ? (
            <div className="space-y-2">
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-10 w-full" />
            </div>
          ) : tasks.length === 0 ? (
            <Empty>
              <EmptyHeader>
                <EmptyTitle>Напоминаний по отбору нет</EmptyTitle>
                <EmptyDescription>
                  Настройте правила на вкладке «Правила и проверка» и нажмите «Обновить очередь» либо измените фильтры.
                </EmptyDescription>
              </EmptyHeader>
            </Empty>
          ) : (
            <div className="overflow-x-auto rounded-md border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Срок</TableHead>
                    <TableHead>Вид и основание</TableHead>
                    <TableHead>Клиент / авто</TableHead>
                    <TableHead>Канал</TableHead>
                    <TableHead>Статус и причина</TableHead>
                    <TableHead className="text-right">Действия</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {tasks.map((t) => (
                    <TableRow key={t.id}>
                      <TableCell className="whitespace-nowrap align-top text-sm tabular-nums">
                        <div>{formatDateTimeRu(t.scheduledFor)}</div>
                        {t.overdue && (
                          <Badge variant="warning" className="mt-1">Просрочено</Badge>
                        )}
                        {t.sentAt && (
                          <div className="mt-1 text-xs text-muted-foreground">
                            Отпр.: {formatDateTimeRu(t.sentAt)}
                          </div>
                        )}
                      </TableCell>
                      <TableCell className="align-top text-sm">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <Badge variant="outline">{t.kindLabel}</Badge>
                          <span className="text-xs text-muted-foreground">{t.ruleName}</span>
                        </div>
                        <div className="mt-1 font-medium">
                          {t.basisUrl ? (
                            <Link className="underline underline-offset-4" href={t.basisUrl}>
                              {t.snapshotSummary || t.kindLabel}
                            </Link>
                          ) : (
                            t.snapshotSummary || t.kindLabel
                          )}
                        </div>
                        {t.organization && (
                          <div className="text-xs text-muted-foreground">{t.organization}</div>
                        )}
                      </TableCell>
                      <TableCell className="align-top text-sm">
                        {t.customer ? (
                          t.dossierUrl ? (
                            <Link className="font-medium underline underline-offset-4" href={t.dossierUrl}>
                              {t.customer}
                            </Link>
                          ) : (
                            <span className="font-medium">{t.customer}</span>
                          )
                        ) : (
                          <span className="text-muted-foreground">Без карточки клиента</span>
                        )}
                        {t.vehicle && <div className="text-xs text-muted-foreground">{t.vehicle}</div>}
                        {t.responsibleEmployee && (
                          <div className="text-xs text-muted-foreground">Отв.: {t.responsibleEmployee}</div>
                        )}
                      </TableCell>
                      <TableCell className="whitespace-nowrap align-top text-sm">
                        <div>{t.channelLabel}</div>
                        {t.recipientMask && (
                          <div className="font-mono text-xs text-muted-foreground">{t.recipientMask}</div>
                        )}
                        <div className="text-xs text-muted-foreground">Попытка {t.attemptNo}</div>
                      </TableCell>
                      <TableCell className="max-w-xs align-top text-sm">
                        <Badge variant={taskStatusTone(t.status)}>{t.statusLabel}</Badge>
                        {t.reasonMessage && (
                          <p className="mt-1 text-xs text-foreground">{t.reasonMessage}</p>
                        )}
                        {t.nextStep && (
                          <p className="mt-0.5 text-xs text-muted-foreground">{t.nextStep}</p>
                        )}
                        {isConsentBlocked(t.status) && t.dossierUrl && (
                          <div className="mt-1">
                            <Link className="inline-flex items-center gap-1 text-xs text-destructive underline underline-offset-4" href={t.dossierUrl}>
                              <ShieldBan className="h-3 w-3" />
                              Проверить согласия в досье
                            </Link>
                          </div>
                        )}
                      </TableCell>
                      <TableCell className="align-top text-right">
                        <div className="flex flex-col items-end gap-1">
                          {canResolveUnknown(t.status) && canCmd("resolve_unknown") && (
                            <Button
                              type="button"
                              size="sm"
                              variant="outline"
                              disabled={busy}
                              onClick={() => setResolvingTask(t)}
                            >
                              <AlertTriangle className="mr-1 h-3.5 w-3.5" />
                              Сверить
                            </Button>
                          )}
                          {canRetryTask(t.status) && canCmd("retry") && (
                            <Button
                              type="button"
                              size="sm"
                              variant="outline"
                              disabled={busy}
                              onClick={() =>
                                void runAction(
                                  () => retryReminderTask(t.id, t.version),
                                  "Повторная отправка запланирована",
                                  "Не удалось повторить отправку",
                                )
                              }
                            >
                              <RotateCcw className="mr-1 h-3.5 w-3.5" />
                              Повторить
                            </Button>
                          )}
                          {canCompleteTask(t.status) && canCmd("complete") && (
                            <Button
                              type="button"
                              size="sm"
                              variant="ghost"
                              disabled={busy}
                              onClick={() =>
                                void runAction(
                                  () => completeReminderTask(t.id, t.version),
                                  "Напоминание отмечено обработанным",
                                  "Не удалось отметить обработанным",
                                )
                              }
                            >
                              <CheckCircle2 className="mr-1 h-3.5 w-3.5" />
                              Обработано
                            </Button>
                          )}
                          {canCancelTask(t.status) && canCmd("cancel") && (
                            <Button
                              type="button"
                              size="sm"
                              variant="ghost"
                              disabled={busy}
                              onClick={() =>
                                void runAction(
                                  () => cancelReminderTask(t.id, t.version),
                                  "Напоминание отменено",
                                  "Не удалось отменить напоминание",
                                )
                              }
                            >
                              <XCircle className="mr-1 h-3.5 w-3.5" />
                              Отменить
                            </Button>
                          )}
                        </div>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </TabsContent>

        <TabsContent value="attempts" className="mt-3 flex flex-col gap-3">
          <ProcessingToolbar>
            <ToolbarField label="Организация" htmlFor={scope + "att-org"} className="w-48">
              <ReferenceField
                id={scope + "att-org"}
                value={organizationId}
                apiEndpoint="/catalog/organizations"
                placeholder="Все организации"
                onChange={(v) => setOrganizationId(v || "")}
              />
            </ToolbarField>
            <ToolbarField label="Статус попытки" htmlFor={scope + "att-st"} className="w-48">
              <Select value={attemptStatus || ANY} onValueChange={(v) => setAttemptStatus(v === ANY ? "" : v)}>
                <SelectTrigger id={scope + "att-st"} className="w-full"><SelectValue /></SelectTrigger>
                <SelectContent>
                  <SelectItem value={ANY}>Все статусы</SelectItem>
                  {Object.entries(ATTEMPT_STATUS_LABELS).map(([k, label]) => (
                    <SelectItem key={k} value={k}>{label}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </ToolbarField>
          </ProcessingToolbar>

          {attempts.length === 0 ? (
            <Empty>
              <EmptyHeader>
                <EmptyTitle>Журнал доставки пуст</EmptyTitle>
                <EmptyDescription>Здесь фиксируются все проверки согласий, передачи в SMTP, внутренние задачи и сверки.</EmptyDescription>
              </EmptyHeader>
            </Empty>
          ) : (
            <div className="overflow-x-auto rounded-md border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Время</TableHead>
                    <TableHead>Основание</TableHead>
                    <TableHead>Транспорт / канал</TableHead>
                    <TableHead>Получатель (маска)</TableHead>
                    <TableHead>Результат и причина</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {attempts.map((a) => (
                    <TableRow key={a.id}>
                      <TableCell className="whitespace-nowrap text-sm tabular-nums">
                        <div>{formatDateTimeRu(a.startedAt)}</div>
                        <div className="text-xs text-muted-foreground">#{a.attemptSeq}{a.actor ? ` · ${a.actor}` : " · воркер"}</div>
                      </TableCell>
                      <TableCell className="text-sm">
                        <div className="font-medium">{a.taskSummary || a.taskId}</div>
                        {a.organization && <div className="text-xs text-muted-foreground">{a.organization}</div>}
                      </TableCell>
                      <TableCell className="whitespace-nowrap text-sm">
                        <div>{TRANSPORT_LABELS[a.transport] ?? a.transport}</div>
                        <div className="text-xs text-muted-foreground">{CHANNEL_LABELS[a.channel] ?? a.channel}</div>
                      </TableCell>
                      <TableCell className="font-mono text-xs text-muted-foreground">
                        {a.recipientMask || "—"}
                      </TableCell>
                      <TableCell className="text-sm">
                        <Badge variant={a.status === "sent" || a.status === "completed" ? "success" : a.status === "blocked" || a.status === "failed_before_send" ? "destructive" : a.status === "outcome_unknown" ? "warning" : "secondary"}>
                          {ATTEMPT_STATUS_LABELS[a.status] ?? a.status}
                        </Badge>
                        {a.reasonMessage && <p className="mt-1 text-xs">{a.reasonMessage}</p>}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </TabsContent>

        <TabsContent value="rules" className="mt-3 flex flex-col gap-3">
          {rules.length === 0 ? (
            <Empty>
              <EmptyHeader>
                <EmptyTitle>Правила напоминаний не настроены</EmptyTitle>
                <EmptyDescription>
                  Создайте правило для нужной организации и вида напоминания (визит, следующее ТО или отложенные работы).
                </EmptyDescription>
              </EmptyHeader>
            </Empty>
          ) : (
            <div className="overflow-x-auto rounded-md border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Правило</TableHead>
                    <TableHead>Организация</TableHead>
                    <TableHead>Условие и срок</TableHead>
                    <TableHead>Канал и доставка</TableHead>
                    <TableHead>Статус</TableHead>
                    <TableHead className="text-right">Действия</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {rules.map((r) => (
                    <TableRow key={r.id}>
                      <TableCell className="text-sm">
                        <div className="font-medium">{r.name}</div>
                        <div className="text-xs text-muted-foreground">
                          {KIND_LABELS[r.kind]} · v{r.version}
                        </div>
                      </TableCell>
                      <TableCell className="text-sm">{r.organization || r.organizationId}</TableCell>
                      <TableCell className="text-sm">
                        {r.kind === "visit" && (
                          <div>За {r.leadHours} ч до визита (мин. запас {r.minLeadMinutes} мин)</div>
                        )}
                        {r.kind === "next_service" && (
                          <div>
                            {TRIGGER_MODE_LABELS[r.triggerMode]} · {r.leadDays} дн. / {r.leadMileageKm} км · {r.sendHour}:00
                          </div>
                        )}
                        {r.kind === "deferred_work" && (
                          <div>
                            Через {r.deferIntervalDays} дн. (срочные {r.urgentIntervalDays} дн.) · {r.sendHour}:00
                          </div>
                        )}
                        <div className="text-xs text-muted-foreground">
                          Пояс: {r.timeZone || "часовой пояс тенанта"} · попыток: {r.maxAttempts}
                        </div>
                      </TableCell>
                      <TableCell className="text-sm">
                        <div>{CHANNEL_LABELS[r.channel]}</div>
                        <div className="text-xs text-muted-foreground">
                          {DELIVERY_MODE_LABELS[r.deliveryMode]}
                          {r.emailAccountName ? ` (${r.emailAccountName})` : ""}
                        </div>
                      </TableCell>
                      <TableCell>
                        <Badge variant={r.enabled ? "success" : "secondary"}>
                          {r.enabled ? "Включено" : "Выключено"}
                        </Badge>
                      </TableCell>
                      <TableCell className="whitespace-nowrap text-right">
                        <div className="flex justify-end gap-1">
                          <Button type="button" size="sm" variant="outline" onClick={() => setTestingRule(r)}>
                            <FlaskConical className="mr-1 h-3.5 w-3.5" />
                            Проверить
                          </Button>
                          {canCmd("save_rule") && (
                            <Button
                              type="button"
                              size="sm"
                              variant="ghost"
                              onClick={() => setEditingRule({ open: true, rule: r })}
                            >
                              Изменить
                            </Button>
                          )}
                        </div>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </TabsContent>
      </Tabs>

      {editingRule.open && (
        <RuleEditorDialog
          rule={editingRule.rule}
          emailAccounts={emailAccounts}
          onClose={() => setEditingRule({ open: false })}
          onSaved={() => {
            setEditingRule({ open: false })
            reload()
          }}
        />
      )}

      {testingRule && (
        <TestRuleDialog rule={testingRule} onClose={() => setTestingRule(null)} />
      )}

      {resolvingTask && (
        <ResolveUnknownDialog
          task={resolvingTask}
          onClose={() => setResolvingTask(null)}
          onResolved={() => {
            setResolvingTask(null)
            reload()
          }}
        />
      )}
    </div>
  )
}

function KpiCard({ label, value, tone, onClick }: { label: string; value: number; tone: string; onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="flex flex-col rounded-lg border bg-card p-3 text-left transition-colors hover:bg-accent/50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
    >
      <span className="text-xs text-muted-foreground">{label}</span>
      <span className={`mt-1 text-2xl font-semibold tabular-nums ${tone === "destructive" ? "text-destructive" : ""}`}>
        {value}
      </span>
    </button>
  )
}

function RuleEditorDialog({
  rule,
  emailAccounts,
  onClose,
  onSaved,
}: {
  rule?: ReminderRule
  emailAccounts: EmailAccount[]
  onClose: () => void
  onSaved: () => void
}) {
  const isNew = !rule
  const [organizationId, setOrganizationId] = useState(rule?.organizationId ?? "")
  const [kind, setKind] = useState<ReminderKind>(rule?.kind ?? "visit")
  const [name, setName] = useState(rule?.name ?? "Напоминание о визите за 24 ч")
  const [enabled, setEnabled] = useState(rule?.enabled ?? true)
  const [timeZone, setTimeZone] = useState(rule?.timeZone ?? "")
  const [leadHours, setLeadHours] = useState(String(rule?.leadHours ?? 24))
  const [minLeadMinutes, setMinLeadMinutes] = useState(String(rule?.minLeadMinutes ?? 0))
  const [leadDays, setLeadDays] = useState(String(rule?.leadDays ?? 14))
  const [leadMileageKm, setLeadMileageKm] = useState(String(rule?.leadMileageKm ?? 500))
  const [triggerMode, setTriggerMode] = useState<TriggerMode>(rule?.triggerMode ?? "either")
  const [deferIntervalDays, setDeferIntervalDays] = useState(String(rule?.deferIntervalDays ?? 30))
  const [urgentIntervalDays, setUrgentIntervalDays] = useState(String(rule?.urgentIntervalDays ?? 7))
  const [sendHour, setSendHour] = useState(String(rule?.sendHour ?? 10))
  const [channel, setChannel] = useState<ReminderChannel>(rule?.channel ?? "email")
  const [deliveryMode, setDeliveryMode] = useState<DeliveryMode>(rule?.deliveryMode ?? "internal_task")
  const [emailAccountId, setEmailAccountId] = useState(rule?.emailAccountId ?? "")
  const [maxAttempts, setMaxAttempts] = useState(String(rule?.maxAttempts ?? 1))
  const [repeatEveryDays, setRepeatEveryDays] = useState(String(rule?.repeatEveryDays ?? 7))
  const [maxTransportRetries, setMaxTransportRetries] = useState(String(rule?.maxTransportRetries ?? 3))
  const [stopOnBooked, setStopOnBooked] = useState(rule?.stopOnBooked ?? true)
  const [responsibleMode, setResponsibleMode] = useState<ResponsibleMode>(rule?.responsibleMode ?? "document_advisor")
  const [responsibleEmployeeId, setResponsibleEmployeeId] = useState(rule?.responsibleEmployeeId ?? "")
  const [subjectTemplate, setSubjectTemplate] = useState(rule?.subjectTemplate ?? "")
  const [bodyTemplate, setBodyTemplate] = useState(rule?.bodyTemplate ?? "")
  const [saving, setSaving] = useState(false)

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setSaving(true)
    try {
      const payload: JsonObject = {
        ...(rule ? { ruleId: rule.id, version: rule.version } : { organizationId, kind }),
        name: name.trim(),
        enabled,
        timeZone: timeZone.trim(),
        leadHours: Number(leadHours) || 0,
        minLeadMinutes: Number(minLeadMinutes) || 0,
        leadDays: Number(leadDays) || 0,
        leadMileageKm: Number(leadMileageKm) || 0,
        triggerMode,
        deferIntervalDays: Number(deferIntervalDays) || 30,
        urgentIntervalDays: Number(urgentIntervalDays) || 7,
        sendHour: Number(sendHour) || 0,
        channel,
        deliveryMode,
        ...(emailAccountId ? { emailAccountId } : {}),
        maxAttempts: Number(maxAttempts) || 1,
        repeatEveryDays: Number(repeatEveryDays) || 0,
        maxTransportRetries: Number(maxTransportRetries) || 0,
        stopOnBooked,
        responsibleMode,
        ...(responsibleEmployeeId ? { responsibleEmployeeId } : {}),
        ...(subjectTemplate.trim() ? { subjectTemplate: subjectTemplate.trim() } : {}),
        ...(bodyTemplate.trim() ? { bodyTemplate: bodyTemplate.trim() } : {}),
      }
      await saveReminderRule(payload)
      toast.success(isNew ? "Правило создано" : "Правило обновлено")
      onSaved()
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось сохранить правило")
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open onOpenChange={(open) => { if (!open && !saving) onClose() }}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{isNew ? "Новое правило напоминаний" : `Правило «${rule.name}»`}</DialogTitle>
          <DialogDescription>
            При изменении правила уже отправленные сообщения сохраняются в истории, а незавершённые задачи перепланируются.
          </DialogDescription>
        </DialogHeader>
        <form className="grid gap-3" onSubmit={(e) => void handleSubmit(e)}>
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="grid gap-1.5">
              <Label htmlFor="rule-org">Организация</Label>
              <ReferenceField
                id="rule-org"
                value={organizationId}
                disabled={!isNew || saving}
                apiEndpoint="/catalog/organizations"
                placeholder="Выберите организацию"
                onChange={(v) => setOrganizationId(v || "")}
              />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="rule-kind">Вид напоминания</Label>
              <Select value={kind} disabled={!isNew || saving} onValueChange={(v) => setKind(v as ReminderKind)}>
                <SelectTrigger id="rule-kind"><SelectValue /></SelectTrigger>
                <SelectContent>
                  {(Object.keys(KIND_LABELS) as ReminderKind[]).map((k) => (
                    <SelectItem key={k} value={k}>{KIND_LABELS[k]}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          <div className="grid gap-3 sm:grid-cols-3">
            <div className="grid gap-1.5 sm:col-span-2">
              <Label htmlFor="rule-name">Название правила</Label>
              <Input id="rule-name" value={name} disabled={saving} onChange={(e) => setName(e.target.value)} required />
            </div>
            <div className="flex items-end gap-2 pb-2">
              <Switch id="rule-enabled" checked={enabled} disabled={saving} onCheckedChange={setEnabled} />
              <Label htmlFor="rule-enabled">Включено</Label>
            </div>
          </div>

          <div className="grid gap-3 sm:grid-cols-3">
            <div className="grid gap-1.5">
              <Label htmlFor="rule-tz">Часовой пояс (IANA)</Label>
              <Input id="rule-tz" value={timeZone} disabled={saving} placeholder="Пояс тенанта (напр. Europe/Moscow)" onChange={(e) => setTimeZone(e.target.value)} />
            </div>
            {kind === "visit" && (
              <>
                <div className="grid gap-1.5">
                  <Label htmlFor="rule-lead-h">За сколько часов до визита</Label>
                  <Input id="rule-lead-h" type="number" min={0} max={720} value={leadHours} disabled={saving} onChange={(e) => setLeadHours(e.target.value)} />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="rule-min-m">Мин. запас до визита (мин)</Label>
                  <Input id="rule-min-m" type="number" min={0} max={1440} value={minLeadMinutes} disabled={saving} onChange={(e) => setMinLeadMinutes(e.target.value)} />
                </div>
              </>
            )}
            {kind === "next_service" && (
              <>
                <div className="grid gap-1.5">
                  <Label htmlFor="rule-lead-d">За сколько дней до ТО</Label>
                  <Input id="rule-lead-d" type="number" min={0} max={365} value={leadDays} disabled={saving} onChange={(e) => setLeadDays(e.target.value)} />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="rule-lead-km">За сколько км до ТО</Label>
                  <Input id="rule-lead-km" type="number" min={0} max={50000} value={leadMileageKm} disabled={saving} onChange={(e) => setLeadMileageKm(e.target.value)} />
                </div>
              </>
            )}
            {kind === "deferred_work" && (
              <>
                <div className="grid gap-1.5">
                  <Label htmlFor="rule-def-d">Обычный интервал (дн.)</Label>
                  <Input id="rule-def-d" type="number" min={1} max={365} value={deferIntervalDays} disabled={saving} onChange={(e) => setDeferIntervalDays(e.target.value)} />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="rule-urg-d">Срочный интервал (дн.)</Label>
                  <Input id="rule-urg-d" type="number" min={1} max={365} value={urgentIntervalDays} disabled={saving} onChange={(e) => setUrgentIntervalDays(e.target.value)} />
                </div>
              </>
            )}
          </div>

          {kind !== "visit" && (
            <div className="grid gap-3 sm:grid-cols-3">
              {kind === "next_service" && (
                <div className="grid gap-1.5">
                  <Label htmlFor="rule-tm">Условие срабатывания ТО</Label>
                  <Select value={triggerMode} disabled={saving} onValueChange={(v) => setTriggerMode(v as TriggerMode)}>
                    <SelectTrigger id="rule-tm"><SelectValue /></SelectTrigger>
                    <SelectContent>
                      {(Object.keys(TRIGGER_MODE_LABELS) as TriggerMode[]).map((m) => (
                        <SelectItem key={m} value={m}>{TRIGGER_MODE_LABELS[m]}</SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
              )}
              <div className="grid gap-1.5">
                <Label htmlFor="rule-hour">Час отправки (0–23)</Label>
                <Input id="rule-hour" type="number" min={0} max={23} value={sendHour} disabled={saving} onChange={(e) => setSendHour(e.target.value)} />
              </div>
              <div className="flex items-end gap-2 pb-2">
                <Switch id="rule-stop-booked" checked={stopOnBooked} disabled={saving} onCheckedChange={setStopOnBooked} />
                <Label htmlFor="rule-stop-booked">Прекращать при записи</Label>
              </div>
            </div>
          )}

          <div className="grid gap-3 sm:grid-cols-2">
            <div className="grid gap-1.5">
              <Label htmlFor="rule-ch">Проверяемый канал клиента</Label>
              <Select
                value={channel}
                disabled={saving}
                onValueChange={(v) => {
                  const next = v as ReminderChannel
                  setChannel(next)
                  if (next !== "email") setDeliveryMode("internal_task")
                }}
              >
                <SelectTrigger id="rule-ch"><SelectValue /></SelectTrigger>
                <SelectContent>
                  {(Object.keys(CHANNEL_LABELS) as ReminderChannel[]).map((c) => (
                    <SelectItem key={c} value={c}>{CHANNEL_LABELS[c]}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="rule-dm">Способ доставки</Label>
              <Select value={deliveryMode} disabled={saving} onValueChange={(v) => setDeliveryMode(v as DeliveryMode)}>
                <SelectTrigger id="rule-dm"><SelectValue /></SelectTrigger>
                <SelectContent>
                  {(Object.keys(DELIVERY_MODE_LABELS) as DeliveryMode[]).map((m) => (
                    <SelectItem key={m} value={m} disabled={channel !== "email" && m !== "internal_task"}>
                      {DELIVERY_MODE_LABELS[m]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          {(deliveryMode === "client_email" || deliveryMode === "client_email_and_internal") && (
            <div className="grid gap-1.5">
              <Label htmlFor="rule-acc">Почтовый аккаунт (SMTP автоматизации)</Label>
              <Select value={emailAccountId || ANY} disabled={saving} onValueChange={(v) => setEmailAccountId(v === ANY ? "" : v)}>
                <SelectTrigger id="rule-acc"><SelectValue placeholder="Выберите почтовый аккаунт" /></SelectTrigger>
                <SelectContent>
                  <SelectItem value={ANY}>Не выбран</SelectItem>
                  {emailAccounts.map((acc) => (
                    <SelectItem key={acc.id} value={acc.id}>
                      {acc.name} ({acc.from || "без адреса"}){!acc.isActive ? " — отключён" : ""}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}

          <div className="grid gap-3 sm:grid-cols-3">
            <div className="grid gap-1.5">
              <Label htmlFor="rule-att">Попыток контакта</Label>
              <Input id="rule-att" type="number" min={1} max={kind === "visit" ? 1 : 5} value={maxAttempts} disabled={saving || kind === "visit"} onChange={(e) => setMaxAttempts(e.target.value)} />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="rule-rep">Повтор через (дн.)</Label>
              <Input id="rule-rep" type="number" min={0} max={180} value={repeatEveryDays} disabled={saving || kind === "visit"} onChange={(e) => setRepeatEveryDays(e.target.value)} />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="rule-tr">Повторы сбоя SMTP</Label>
              <Input id="rule-tr" type="number" min={0} max={10} value={maxTransportRetries} disabled={saving} onChange={(e) => setMaxTransportRetries(e.target.value)} />
            </div>
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <div className="grid gap-1.5">
              <Label htmlFor="rule-resp-mode">Ответственный</Label>
              <Select value={responsibleMode} disabled={saving} onValueChange={(v) => setResponsibleMode(v as ResponsibleMode)}>
                <SelectTrigger id="rule-resp-mode"><SelectValue /></SelectTrigger>
                <SelectContent>
                  {(Object.keys(RESPONSIBLE_MODE_LABELS) as ResponsibleMode[]).map((m) => (
                    <SelectItem key={m} value={m}>{RESPONSIBLE_MODE_LABELS[m]}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="rule-resp-emp">Сотрудник (для фиксированного / резерва)</Label>
              <ReferenceField
                id="rule-resp-emp"
                value={responsibleEmployeeId}
                disabled={saving}
                apiEndpoint="/catalog/employees"
                placeholder="Не указан"
                onChange={(v) => setResponsibleEmployeeId(v || "")}
              />
            </div>
          </div>

          <div className="grid gap-1.5">
            <Label htmlFor="rule-subj">Шаблон темы (пусто — шаблон по умолчанию)</Label>
            <Input id="rule-subj" value={subjectTemplate} disabled={saving} onChange={(e) => setSubjectTemplate(e.target.value)} />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="rule-body">Шаблон сообщения (пусто — шаблон по умолчанию)</Label>
            <Textarea id="rule-body" rows={3} value={bodyTemplate} disabled={saving} onChange={(e) => setBodyTemplate(e.target.value)} />
          </div>

          <DialogFooter>
            <DialogClose asChild>
              <Button type="button" variant="outline" disabled={saving}>Отмена</Button>
            </DialogClose>
            <Button type="submit" disabled={saving || !organizationId || !name.trim()}>
              Сохранить правило
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function TestRuleDialog({ rule, onClose }: { rule: ReminderRule; onClose: () => void }) {
  const [vehicleId, setVehicleId] = useState("")
  const [bookingId, setBookingId] = useState("")
  const [preview, setPreview] = useState<RuleTestPreview | null>(null)
  const [busy, setBusy] = useState(false)

  const runPreview = useCallback(async () => {
    setBusy(true)
    try {
      const res = await testReminderRule({
        ruleId: rule.id,
        ...(vehicleId ? { vehicleId } : {}),
        ...(bookingId ? { bookingId } : {}),
      })
      setPreview(res)
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось проверить правило")
    } finally {
      setBusy(false)
    }
  }, [rule.id, vehicleId, bookingId])

  useEffect(() => {
    void runPreview()
  }, [runPreview])

  return (
    <Dialog open onOpenChange={(open) => { if (!open) onClose() }}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Проверка правила «{rule.name}»</DialogTitle>
          <DialogDescription>
            Предпросмотр расчёта срока, проверки согласий и текста сообщения без записи в очередь и без внешней отправки.
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-3">
          {rule.kind === "visit" && (
            <div className="grid gap-1.5">
              <Label htmlFor="test-booking">Запись на визит (пусто — синтетический пример)</Label>
              <ReferenceField
                id="test-booking"
                value={bookingId}
                apiEndpoint="/document/resource-booking"
                placeholder="Синтетический пример через 48 ч"
                onChange={(v) => setBookingId(v || "")}
              />
            </div>
          )}
          {rule.kind === "next_service" && (
            <div className="grid gap-1.5">
              <Label htmlFor="test-vehicle">Автомобиль (пусто — синтетический пример)</Label>
              <ReferenceField
                id="test-vehicle"
                value={vehicleId}
                apiEndpoint="/catalog/vehicles"
                placeholder="Синтетический пример ТО"
                onChange={(v) => setVehicleId(v || "")}
              />
            </div>
          )}
          <div className="flex justify-end">
            <Button type="button" size="sm" variant="outline" disabled={busy} onClick={() => void runPreview()}>
              <FlaskConical className="mr-1.5 h-3.5 w-3.5" />
              Пересчитать
            </Button>
          </div>
          {preview && (
            <div className="grid gap-3 rounded-md border bg-muted/30 p-3 text-sm">
              <div className="flex flex-wrap items-center gap-2">
                <Badge variant={preview.wouldSchedule ? "success" : "warning"}>
                  {preview.wouldSchedule ? "Сработает" : "Пропущено"}
                </Badge>
                <Badge variant="outline">Внешняя отправка не выполнялась</Badge>
                <span className="text-xs text-muted-foreground">Основание: {preview.basisLabel}</span>
              </div>
              <div className="grid gap-1 sm:grid-cols-2">
                <div><span className="text-muted-foreground">Срок ({preview.timeZone}):</span> <strong>{preview.scheduledLocal || "—"}</strong></div>
                <div><span className="text-muted-foreground">Канал:</span> <strong>{CHANNEL_LABELS[preview.effectiveChannel]}</strong></div>
                <div><span className="text-muted-foreground">Согласие:</span> <strong>{preview.consentStatus}</strong>{preview.recipientMask ? ` (${preview.recipientMask})` : ""}</div>
                <div><span className="text-muted-foreground">Транспорт:</span> <strong>{preview.transportReady ? "Готов" : "Недоступен"}</strong></div>
              </div>
              {preview.skipMessage && <p className="text-xs text-destructive">Причина пропуска: {preview.skipMessage}</p>}
              {preview.consentMessage && <p className="text-xs text-muted-foreground">Согласие: {preview.consentMessage}</p>}
              {preview.transportMessage && <p className="text-xs text-muted-foreground">Транспорт: {preview.transportMessage}</p>}
              <div className="rounded border bg-background p-2.5">
                <div className="text-xs text-muted-foreground">Тема</div>
                <div className="font-medium">{preview.subject}</div>
                <div className="mt-2 text-xs text-muted-foreground">Текст</div>
                <pre className="whitespace-pre-wrap font-sans text-sm">{preview.body}</pre>
              </div>
            </div>
          )}
        </div>
        <DialogFooter>
          <DialogClose asChild><Button type="button" variant="outline">Закрыть</Button></DialogClose>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function ResolveUnknownDialog({
  task,
  onClose,
  onResolved,
}: {
  task: ReminderTask
  onClose: () => void
  onResolved: () => void
}) {
  const [resolution, setResolution] = useState<"confirm_sent" | "cancel" | "requeue_after_check">("confirm_sent")
  const [note, setNote] = useState("")
  const [saving, setSaving] = useState(false)

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!note.trim()) return
    setSaving(true)
    try {
      await resolveUnknownReminderTask(task.id, task.version, resolution, note.trim())
      toast.success("Результат сверки зафиксирован")
      onResolved()
    } catch (err) {
      showApiError(err instanceof Error ? err : null, "Не удалось зафиксировать сверку")
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open onOpenChange={(open) => { if (!open && !saving) onClose() }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Сверка отправки с неизвестным исходом</DialogTitle>
          <DialogDescription>
            {task.snapshotSummary}. Автоматический повтор заблокирован во избежание дубля. Сверьте факт передачи на почтовом сервере и выберите итог.
          </DialogDescription>
        </DialogHeader>
        <form className="grid gap-3" onSubmit={(e) => void handleSubmit(e)}>
          <div className="grid gap-1.5">
            <Label htmlFor="resolve-kind">Итог сверки</Label>
            <Select value={resolution} disabled={saving} onValueChange={(v) => setResolution(v as "confirm_sent" | "cancel" | "requeue_after_check")}>
              <SelectTrigger id="resolve-kind"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="confirm_sent">Подтвердить: письмо фактически ушло</SelectItem>
                <SelectItem value="requeue_after_check">Письмо не ушло — поставить на повторную отправку</SelectItem>
                <SelectItem value="cancel">Отменить напоминание</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="resolve-note">Основание сверки *</Label>
            <Textarea
              id="resolve-note"
              rows={3}
              required
              disabled={saving}
              placeholder="Например: проверен журнал SMTP, сообщение доставлено / не принято"
              value={note}
              onChange={(e) => setNote(e.target.value)}
            />
          </div>
          <DialogFooter>
            <DialogClose asChild><Button type="button" variant="outline" disabled={saving}>Отмена</Button></DialogClose>
            <Button type="submit" disabled={saving || !note.trim()}>Зафиксировать сверку</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
