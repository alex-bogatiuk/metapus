// frontend/lib/equipment.ts
/**
 * Pure domain helpers for the Equipment (Metapus Agent) UI:
 * - Russian labels & guidance for agent connectivity, devices, jobs, and result codes
 * - Safe agent CLI instructions (never placing one-time pairing codes into argv/URL/storage)
 * - Scoped per-(tenant, user) workplace selection preference (cleared on scope reset)
 * - Idempotency key tracking for POST /equipment/devices/{id}/check
 * - Polling interval and Retry-After / backoff calculations
 */

import { ApiError, API_BASE, shouldRetainMutationKey } from "@/lib/api/core"
import { SCOPED_STORAGE_PREFIX } from "@/lib/auth-scope"
import type {
  EquipmentDevice,
  EquipmentJob,
  EquipmentWorkplace,
  EquipmentWorkplaceUpdate,
} from "@/types/generated/http-contracts"

export const EQUIPMENT_OPTION_KEY = "equipment"

export type EquipmentBadgeTone = "default" | "secondary" | "destructive" | "outline"

export const TERMINAL_JOB_STATUSES = new Set(["succeeded", "failed", "expired", "cancelled"])

export function isTerminalJobStatus(status: string | undefined): boolean {
  return Boolean(status && TERMINAL_JOB_STATUSES.has(status))
}

export function isActiveJobStatus(status: string | undefined): boolean {
  return status === "queued" || status === "claimed" || status === "running"
}

export function resolvePostCancelTerminalNotice(status: string): string | null {
  if (status === "cancelled") {
    return "Задание отменено до выполнения на устройстве."
  }
  if (status === "succeeded") {
    return "Запрос отмены поступил во время выполнения, но устройство успело вернуть подтверждённый результат."
  }
  return null
}

// ── Agent connectivity (strictly separate from device state) ─────────────

export interface AgentConnectivityView {
  kind: "unpaired" | "pending" | "never_seen" | "online" | "offline"
  label: string
  description: string
  tone: EquipmentBadgeTone
}

export function describeAgentConnectivity(
  workplace: EquipmentWorkplace,
  canManage: boolean,
): AgentConnectivityView {
  if (canManage && !workplace.agentId) {
    if (workplace.pending) {
      return {
        kind: "pending",
        label: "Ожидает подтверждения",
        description: `Заявка зарегистрирована агентом. Сверьте код ${workplace.pending.checkId} с терминалом и подтвердите привязку.`,
        tone: "secondary",
      }
    }
    return {
      kind: "unpaired",
      label: "Агент не привязан",
      description: "Выпустите одноразовый код и выполните команду привязки на компьютере с оборудованием.",
      tone: "outline",
    }
  }

  if (!workplace.lastSeen) {
    return {
      kind: "never_seen",
      label: canManage ? "Контакта ещё не было" : "Агент недоступен",
      description: canManage
        ? "Установка подтверждена, но агент ещё не выходил на связь. Запустите Metapus Agent на компьютере рабочего места."
        : "Агент этого рабочего места ещё не выходил на связь или не привязан. Обратитесь к администратору.",
      tone: "outline",
    }
  }

  if (workplace.online) {
    return {
      kind: "online",
      label: "Агент на связи",
      description: "Сервер получает регулярные сигналы установки. Состояние подключённых устройств проверяется отдельно.",
      tone: "default",
    }
  }

  return {
    kind: "offline",
    label: "Агент недоступен",
    description: "Агент давно не выходил на связь с сервером. Проверьте питание, сеть и службу Metapus Agent.",
    tone: "destructive",
  }
}

// ── Device adapters, states, capabilities ────────────────────────────────

const ADAPTER_LABELS: Record<string, string> = {
  "emulator.printer@1": "Эмулятор принтера этикеток (v1)",
  "emulator.register@1": "Эмулятор ККТ (v1)",
}

export function formatAdapterLabel(adapter: string): string {
  return ADAPTER_LABELS[adapter] ?? adapter
}

const CAPABILITY_LABELS: Record<string, string> = {
  "device.status@1": "Проверка состояния",
  "label.print@1": "Печать этикетки",
  "marking.check@1": "Стендовая проверка маркировки",
}

export function formatCapabilityLabel(capability: string): string {
  return CAPABILITY_LABELS[capability] ?? capability
}

export function canCheckDeviceStatus(device: EquipmentDevice): boolean {
  return device.state === "active" && device.capabilities.includes("device.status@1")
}

export function describeDeviceBindingState(state: string): { label: string; tone: EquipmentBadgeTone } {
  switch (state) {
    case "active":
      return { label: "Подтверждено", tone: "default" }
    case "candidate":
      return { label: "Кандидат", tone: "secondary" }
    case "disabled":
      return { label: "Отключено", tone: "outline" }
    default:
      return { label: state, tone: "outline" }
  }
}

export function formatPhysicalKeyPreview(physicalKey: string): string {
  if (physicalKey.length <= 20) return physicalKey
  return `${physicalKey.slice(0, 12)}…${physicalKey.slice(-8)}`
}

// ── Operations, job statuses, result codes, and device states ────────────

const OPERATION_LABELS: Record<string, string> = {
  "device.status": "Проверка состояния устройства",
  "label.print": "Пробная этикетка",
  "marking.check": "Проверка маркировки (стенд)",
}

export function formatOperationLabel(operation: string): string {
  return OPERATION_LABELS[operation] ?? operation
}

export interface JobStatusView {
  label: string
  tone: EquipmentBadgeTone
  summary: string
  nextStep?: string
}

export function describeJobStatus(
  job: Pick<EquipmentJob, "status" | "resultCode" | "deviceState" | "marking"> & { cancelRequested?: boolean },
): JobStatusView {
  switch (job.status) {
    case "queued":
      return {
        label: "В очереди",
        tone: "secondary",
        summary: "Задание принято сервером и ожидает получения агентом.",
        nextStep: "Если агент долго не забирает задание, проверьте статус связи агента или дождитесь истечения срока запуска.",
      }
    case "claimed":
      return {
        label: "Принято агентом",
        tone: "secondary",
        summary: "Агент получил задание и запрашивает разрешение на выполнение проверки.",
      }
    case "running":
      if (job.cancelRequested) {
        return {
          label: "Запрошена отмена",
          tone: "secondary",
          summary: "Запрос отмены передан серверу. Окончательный статус определит ответ агента.",
          nextStep: "Если проверка уже завершилась на устройстве, будет сохранён фактический результат драйвера.",
        }
      }
      return {
        label: "Выполняется",
        tone: "secondary",
        summary: "Агент выполняет проверку устройства. Закрытие вкладки не прервёт задание.",
      }
    case "succeeded":
      return describeSucceededJob(job)
    case "failed":
      return describeFailedJob(job)
    case "expired":
      return {
        label: "Срок запуска истёк",
        tone: "destructive",
        summary: job.resultCode === "start_deadline"
          ? "Срок запуска истёк до получения разрешения агентом."
          : "Задание не успело запуститься в отведённое время.",
        nextStep: "Убедитесь, что агент на связи и устройство не занято другой операцией, затем запустите новую проверку.",
      }
    case "cancelled":
      return {
        label: "Отменено",
        tone: "outline",
        summary: "Задание отменено до выполнения на устройстве (пользователем или из-за изменения настроек/привязки).",
        nextStep: "При необходимости проверьте актуальность рабочего места и запустите новую проверку.",
      }
    case "uncertain":
      return {
        label: "Требуется сверка",
        tone: "destructive",
        summary: "Итог операции не подтверждён однозначно.",
        nextStep: "Проверьте фактическое состояние устройства и обратитесь к ответственному за сверку.",
      }
    default:
      return {
        label: job.status,
        tone: "outline",
        summary: "Состояние задания получено от сервера.",
      }
  }
}

function describeSucceededJob(job: Pick<EquipmentJob, "resultCode" | "deviceState" | "marking">): JobStatusView {
  if (job.resultCode === "status_read") {
    switch (job.deviceState) {
      case "ready":
        return {
          label: "Выполнено · Готово",
          tone: "default",
          summary: "Состояние устройства прочитано: устройство готово к работе.",
        }
      case "busy":
        return {
          label: "Выполнено · Занято",
          tone: "secondary",
          summary: "Состояние устройства прочитано: устройство занято другой операцией.",
          nextStep: "Дождитесь завершения текущей операции на устройстве и повторите проверку.",
        }
      case "offline":
        return {
          label: "Выполнено · Не в сети",
          tone: "secondary",
          summary: "Состояние устройства достоверно прочитано адаптером: устройство находится в состоянии «не в сети» (offline).",
          nextStep: "Это не ошибка связи с агентом — проверьте питание и подключение самого устройства к компьютеру.",
        }
      default:
        return {
          label: "Выполнено",
          tone: "default",
          summary: "Состояние устройства успешно прочитано.",
        }
    }
  }

  if (job.resultCode === "marking_checked" && job.marking) {
    const decisionLabel = job.marking.decision === "allow" ? "разрешено (стенд)" : "отклонено"
    const sourceLabel = job.marking.source === "emulator.local" ? "локальный модуль эмулятора" : "онлайн-эмулятор"
    return {
      label: job.marking.decision === "allow" ? "Выполнено · Тестовое разрешение" : "Выполнено · Отказ проверки",
      tone: job.marking.decision === "allow" ? "default" : "secondary",
      summary: `Стендовая проверка маркировки завершена (${sourceLabel}): ${decisionLabel}.`,
    }
  }

  if (job.resultCode === "spool_accepted") {
    return {
      label: "Выполнено · В очереди печати",
      tone: "default",
      summary: "Задание передано в очередь печати устройства.",
    }
  }

  return {
    label: "Выполнено",
    tone: "default",
    summary: "Задание успешно завершено.",
  }
}

function describeFailedJob(job: Pick<EquipmentJob, "resultCode">): JobStatusView {
  switch (job.resultCode) {
    case "unavailable":
      return {
        label: "Устройство не отвечает",
        tone: "destructive",
        summary: "Агент получил задание, но устройство отклонило проверку или недоступно.",
        nextStep: "Проверьте подключение устройства к компьютеру, его питание и состояние драйвера, затем повторите проверку.",
      }
    case "timeout":
      return {
        label: "Тайм-аут устройства",
        tone: "destructive",
        summary: "Устройство не ответило в отведённое время вызова.",
        nextStep: "Проверьте, не зависло ли устройство и свободно ли оно, затем запустите новую проверку.",
      }
    case "lease_expired":
      return {
        label: "Потеряна попытка",
        tone: "destructive",
        summary: "Истекла аренда выполнения без принятого результата, допустимые повторы исчерпаны.",
        nextStep: "Проверьте стабильность связи между агентом и сервером, затем запустите новую проверку.",
      }
    case "rejected_before_effect":
      return {
        label: "Отклонено до выполнения",
        tone: "destructive",
        summary: "Устройство отклонило команду до выполнения действия.",
      }
    case "lost_reply":
      return {
        label: "Ответ потерян",
        tone: "destructive",
        summary: "Ответ устройства после вызова не был получен.",
      }
    case "incomplete":
      return {
        label: "Неполный результат",
        tone: "destructive",
        summary: "Агент получил неполное подтверждение от устройства.",
      }
    default:
      return {
        label: "Ошибка проверки",
        tone: "destructive",
        summary: "Выполнение проверки завершилось ошибкой.",
        nextStep: "Проверьте доступность агента и устройства, затем запустите новую проверку.",
      }
  }
}

export function describeDeviceStateLabel(deviceState: string | undefined): string | null {
  switch (deviceState) {
    case "ready":
      return "Готово к работе (ready)"
    case "busy":
      return "Устройство занято (busy)"
    case "offline":
      return "Устройство не в сети (offline)"
    default:
      return deviceState || null
  }
}

export function describeResultCodeLabel(resultCode: string | undefined): string | null {
  switch (resultCode) {
    case "status_read":
      return "Состояние прочитано (status_read)"
    case "marking_checked":
      return "Маркировка проверена на стенде (marking_checked)"
    case "spool_accepted":
      return "Передано в очередь печати (spool_accepted)"
    case "unavailable":
      return "Устройство недоступно (unavailable)"
    case "timeout":
      return "Превышено время ответа устройства (timeout)"
    case "start_deadline":
      return "Истёк срок запуска (start_deadline)"
    case "lease_expired":
      return "Потеряна попытка / аренда истекла (lease_expired)"
    case "rejected_before_effect":
      return "Отклонено до выполнения (rejected_before_effect)"
    case "lost_reply":
      return "Ответ потерян (lost_reply)"
    case "incomplete":
      return "Неполное подтверждение (incomplete)"
    default:
      return resultCode || null
  }
}

// ── Trusted HTTPS origin & safe CLI instructions ─────────────────────────

/**
 * Resolves the trusted HTTPS origin displayed in pairing instructions.
 * Falls back to a placeholder if API_BASE is relative over plain HTTP in dev,
 * so we never recommend an insecure http:// origin to metapus-agent.
 */
export function resolveTrustedAgentServerOrigin(apiBase = API_BASE, locationOrigin?: string): {
  origin: string
  isPlaceholder: boolean
} {
  const candidates = [apiBase, locationOrigin].filter((v): v is string => Boolean(v && v.trim()))
  for (const raw of candidates) {
    try {
      const parsed = raw.startsWith("/") && locationOrigin
        ? new URL(raw, locationOrigin)
        : new URL(raw)
      if (parsed.protocol === "https:") {
        return { origin: `https://${parsed.host}`, isPlaceholder: false }
      }
    } catch {
      // ignore unparseable candidate
    }
  }
  return { origin: "https://<доверенный-адрес-сервера>", isPlaceholder: true }
}

/**
 * Builds safe terminal commands for metapus-agent.
 * The one-time pairing code is NEVER placed into command-line arguments:
 * metapus-agent reads it interactively from stdin without echoing.
 */
export function buildAgentPairingCommands(params: {
  serverOrigin: string
  tenantId: string
  pairingId: string
}): { pair: string; status: string; console: string } {
  const server = params.serverOrigin.replace(/\/+$/, "")
  return {
    pair: `metapus-agent pair -server "${server}" -tenant "${params.tenantId}" -pairing "${params.pairingId}"`,
    status: `metapus-agent status -server "${server}" -tenant "${params.tenantId}"`,
    console: `metapus-agent console -server "${server}" -tenant "${params.tenantId}" -emulator`,
  }
}

// ── Scoped workplace preference (cleared automatically on scope change) ──

function workplacePreferenceKey(tenantId: string, principalId: string): string {
  return `${SCOPED_STORAGE_PREFIX}equipment-workplace:${tenantId}:${principalId}`
}

export function readSavedWorkplaceId(tenantId: string | undefined, principalId: string | undefined): string | null {
  if (!tenantId || !principalId || typeof localStorage === "undefined") return null
  try {
    const raw = localStorage.getItem(workplacePreferenceKey(tenantId, principalId))
    return raw && raw.trim() ? raw.trim() : null
  } catch {
    return null
  }
}

export function writeSavedWorkplaceId(
  tenantId: string | undefined,
  principalId: string | undefined,
  workplaceId: string | null,
): void {
  if (!tenantId || !principalId || typeof localStorage === "undefined") return
  try {
    const key = workplacePreferenceKey(tenantId, principalId)
    if (workplaceId) localStorage.setItem(key, workplaceId)
    else localStorage.removeItem(key)
  } catch {
    // ignore storage errors
  }
}

// ── Workplace PUT payload safety ─────────────────────────────────────────

/**
 * Builds a strict PUT /equipment/workplaces/{id} payload:
 * - organizationId is always taken from the existing workplace (immutable)
 * - userIds is always a complete deduplicated array (never undefined)
 */
export function buildWorkplaceUpdatePayload(
  existing: EquipmentWorkplace,
  draft: { code: string; name: string; enabled: boolean; userIds: readonly string[] },
): EquipmentWorkplaceUpdate {
  const seen = new Set<string>()
  const userIds: string[] = []
  for (const uid of draft.userIds) {
    if (!uid || seen.has(uid)) continue
    seen.add(uid)
    userIds.push(uid)
  }
  return {
    organizationId: existing.organizationId,
    code: draft.code.trim(),
    name: draft.name.trim(),
    enabled: draft.enabled,
    version: existing.version,
    userIds,
  }
}

// ── Idempotency tracker for POST /devices/{id}/check ─────────────────────

export interface CheckTargetSignature {
  workplaceId: string
  deviceId: string
  bindingVersion: number
  settingsVersion: number
}

function signatureKey(target: CheckTargetSignature): string {
  return `${target.workplaceId}:${target.deviceId}:${target.bindingVersion}:${target.settingsVersion}`
}

function generateIdempotencyKey(): string {
  if (typeof globalThis.crypto?.randomUUID === "function") {
    return globalThis.crypto.randomUUID()
  }
  return `eq-${Date.now()}-${Math.random().toString(16).slice(2)}`
}

/**
 * Manages client-side Idempotency-Key reuse for a pending check attempt:
 * - Retains the same key if the exact same check fails due to network loss, 5xx, 429, or 409 IDEMPOTENCY_IN_PROGRESS.
 * - Releases the key on acceptance (HTTP 202), version conflict (409), 4xx rejection, or target change.
 * - Guarantees each deliberate new check gets a fresh key.
 */
export class CheckIdempotencyTracker {
  private pending: { signature: string; key: string } | null = null
  private readonly makeKey: () => string

  constructor(makeKey: () => string = generateIdempotencyKey) {
    this.makeKey = makeKey
  }

  acquire(target: CheckTargetSignature): string {
    const signature = signatureKey(target)
    if (this.pending && this.pending.signature === signature) {
      return this.pending.key
    }
    const key = this.makeKey()
    this.pending = { signature, key }
    return key
  }

  onAccepted(): void {
    this.pending = null
  }

  onError<T>(error: T): { retained: boolean; versionConflict: boolean } {
    const isConflict = error instanceof ApiError && error.status === 409 && error.parsedBody?.code !== "IDEMPOTENCY_IN_PROGRESS"
    const retain = !isConflict && shouldRetainMutationKey(error)
    if (!retain) {
      this.pending = null
    }
    return { retained: retain, versionConflict: isConflict }
  }

  reset(): void {
    this.pending = null
  }

  hasPendingFor(target: CheckTargetSignature): boolean {
    return this.pending?.signature === signatureKey(target)
  }
}

// ── Polling delay & error classification ─────────────────────────────────

export const DEFAULT_JOB_POLL_MS = 1_500
export const DEFAULT_PAIRING_POLL_MS = 2_000
export const DEFAULT_WORKPLACE_POLL_MS = 10_000
export const MAX_POLL_BACKOFF_MS = 30_000

export function computeNextPollDelayMs<T>(
  baseMs: number,
  consecutiveErrors: number,
  error?: T,
): number {
  if (error instanceof ApiError && (error.status === 429 || error.status === 503)) {
    if (typeof error.retryAfterMs === "number" && error.retryAfterMs > 0) {
      return Math.min(Math.max(error.retryAfterMs, baseMs), 60_000)
    }
  }
  if (consecutiveErrors <= 0) return baseMs
  const exp = Math.min(baseMs * 2 ** Math.min(consecutiveErrors, 5), MAX_POLL_BACKOFF_MS)
  return exp
}

export type ClassifiedErrorKind =
  | "option_disabled"
  | "dispatch_disabled"
  | "forbidden"
  | "not_found"
  | "conflict"
  | "rate_limited"
  | "validation"
  | "unauthorized"
  | "network"
  | "server"

export interface ClassifiedEquipmentError {
  kind: ClassifiedErrorKind
  message: string
  hint?: string
  retryAfterMs?: number
}

export function classifyEquipmentError<T>(error: T, fallback = "Не удалось выполнить запрос оборудования"): ClassifiedEquipmentError {
  if (error instanceof ApiError) {
    const code = error.parsedBody?.code
    const raw = error.message?.trim()
    if (code === "OPTION_DISABLED") {
      return {
        kind: "option_disabled",
        message: raw || "Функциональная опция «Подключаемое оборудование» выключена.",
        hint: "Включите опцию в «Настройки системы → Функциональные опции». Просмотр существующих данных и отзыв установок остаются доступны.",
      }
    }
    if (error.status === 401) {
      return {
        kind: "unauthorized",
        message: "Сессия истекла или требуется повторный вход.",
        hint: "Войдите в систему заново.",
      }
    }
    if (code === "STEP_UP_REQUIRED" || code === "MFA_ENROLLMENT_REQUIRED") {
      return {
        kind: "forbidden",
        message: "Подтверждение действия (step-up MFA) не завершено или отменено.",
        hint: "Для подтверждения установки и отзыва агента требуется настроенная MFA и ввод пароля с кодом TOTP.",
      }
    }
    if (error.status === 403) {
      return {
        kind: "forbidden",
        message: raw || "Недостаточно прав для этого действия.",
        hint: "Проверьте назначенные роли, доступ к организации и назначение на рабочее место.",
      }
    }
    if (error.status === 404) {
      return {
        kind: "not_found",
        message: "Объект не найден или стал недоступен.",
        hint: "Возможно, рабочее место было отключено, снято назначение или объект принадлежит другому тенанту.",
      }
    }
    if (error.status === 409) {
      if (raw && /выдача заданий.*отключена/i.test(raw)) {
        return {
          kind: "dispatch_disabled",
          message: raw,
          hint: "Настройка привязок и просмотр истории остаются доступны. Для запуска проверок администратор сервера должен включить выдачу заданий.",
        }
      }
      return {
        kind: "conflict",
        message: raw || "Данные изменились на сервере (конфликт версий).",
        hint: "Обновите данные, сверьте актуальное состояние и повторите осознанное действие.",
      }
    }
    if (error.status === 429) {
      const waitSec = error.retryAfterMs ? Math.ceil(error.retryAfterMs / 1000) : null
      return {
        kind: "rate_limited",
        message: "Слишком много запросов к серверу.",
        hint: waitSec ? `Подождите ${waitSec} с перед повторной попыткой.` : "Подождите несколько секунд перед повтором.",
        retryAfterMs: error.retryAfterMs,
      }
    }
    if (error.status === 400 || error.status === 422) {
      return {
        kind: "validation",
        message: raw || "Проверьте заполнение полей запроса.",
      }
    }
    if (error.status >= 500) {
      return {
        kind: "server",
        message: "Сервер временно недоступен.",
        hint: "Попробуйте обновить данные чуть позже. Уже принятые задания продолжат выполняться независимо от браузера.",
        retryAfterMs: error.retryAfterMs,
      }
    }
    return {
      kind: "server",
      message: raw || fallback,
    }
  }

  return {
    kind: "network",
    message: "Нет связи с сервером API.",
    hint: "Проверьте сеть и доступность сервера. Уже запущенные задания продолжают выполняться независимо от браузера.",
  }
}

export function isAbortError<T>(error: T): boolean {
  return (error instanceof DOMException && error.name === "AbortError")
    || (error instanceof Error && error.name === "AbortError")
}
