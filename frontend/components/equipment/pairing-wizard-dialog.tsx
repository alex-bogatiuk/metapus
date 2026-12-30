"use client"

import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import {
  AlertCircle,
  CheckCircle2,
  Clock,
  Copy,
  Eye,
  EyeOff,
  KeyRound,
  Loader2,
  RefreshCw,
  ShieldCheck,
  Terminal,
} from "lucide-react"
import { toast } from "sonner"

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Field, FieldLabel } from "@/components/ui/field"
import { Separator } from "@/components/ui/separator"
import { api } from "@/lib/api"
import { getSessionGeneration, isCurrentSession } from "@/lib/auth-scope"
import {
  buildAgentPairingCommands,
  classifyEquipmentError,
  computeNextPollDelayMs,
  DEFAULT_PAIRING_POLL_MS,
  isAbortError,
  resolveTrustedAgentServerOrigin,
  type ClassifiedEquipmentError,
} from "@/lib/equipment"
import { copyToClipboard, formatDateTime } from "@/lib/format"
import type {
  EquipmentEnrollment,
  EquipmentPairingCode,
  EquipmentWorkplace,
} from "@/types/generated/http-contracts"

export interface PairingWizardDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  workplace: EquipmentWorkplace | null
  organizationLabel: string
  tenantId: string
  onCompleted: () => Promise<void>
}

type WizardStep = "prepare" | "waiting" | "verify" | "approved"

function formatRemaining(ms: number): string {
  const totalSec = Math.max(0, Math.ceil(ms / 1000))
  const min = Math.floor(totalSec / 60)
  const sec = totalSec % 60
  return `${min}:${String(sec).padStart(2, "0")}`
}

export function PairingWizardDialog({
  open,
  onOpenChange,
  workplace,
  organizationLabel,
  tenantId,
  onCompleted,
}: PairingWizardDialogProps) {
  const [step, setStep] = useState<WizardStep>("prepare")
  // One-time code lives strictly in React component state (never localStorage/sessionStorage/URL/logs).
  const [issued, setIssued] = useState<EquipmentPairingCode | null>(null)
  const [revealCode, setRevealCode] = useState(false)
  const [pending, setPending] = useState<EquipmentEnrollment | null>(null)
  const [checkVerified, setCheckVerified] = useState(false)
  const [nowMs, setNowMs] = useState(() => Date.now())

  const [issuing, setIssuing] = useState(false)
  const [approving, setApproving] = useState(false)
  const [error, setError] = useState<ClassifiedEquipmentError | null>(null)
  const [notice, setNotice] = useState<string | null>(null)

  const activePairingIdRef = useRef<string | null>(null)
  const pollAbortRef = useRef<AbortController | null>(null)
  const pollTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const pollErrorsRef = useRef(0)

  const clearPoll = useCallback(() => {
    if (pollTimerRef.current !== null) {
      clearTimeout(pollTimerRef.current)
      pollTimerRef.current = null
    }
    pollAbortRef.current?.abort()
    pollAbortRef.current = null
  }, [])

  // Initialize wizard state on open; wipe one-time code from memory immediately on close.
  useEffect(() => {
    clearPoll()
    if (!open || !workplace) {
      setIssued(null)
      setRevealCode(false)
      setPending(null)
      setCheckVerified(false)
      setError(null)
      setNotice(null)
      activePairingIdRef.current = null
      return
    }

    setIssued(null)
    setRevealCode(false)
    setCheckVerified(false)
    setError(null)
    setNotice(null)
    pollErrorsRef.current = 0

    if (workplace.pending) {
      // Recovery after page reload: move straight to checkId verification without trying to restore one-time code.
      setPending(workplace.pending)
      activePairingIdRef.current = workplace.pending.pairingId
      setStep("verify")
    } else {
      setPending(null)
      activePairingIdRef.current = null
      setStep("prepare")
    }
  }, [open, workplace?.id, clearPoll]) // eslint-disable-line react-hooks/exhaustive-deps

  // Countdown tick while waiting for pairing expiry
  const expiresAtMs = issued ? Date.parse(issued.expiresAt) : null
  const remainingMs = expiresAtMs !== null && !Number.isNaN(expiresAtMs) ? Math.max(0, expiresAtMs - nowMs) : null
  const isExpired = step === "waiting" && remainingMs !== null && remainingMs <= 0

  useEffect(() => {
    if (!open || step !== "waiting" || expiresAtMs === null) return
    setNowMs(Date.now())
    const timer = setInterval(() => setNowMs(Date.now()), 1000)
    return () => clearInterval(timer)
  }, [open, step, expiresAtMs])

  useEffect(() => {
    if (!isExpired) return
    // Discard expired one-time code from memory immediately
    setIssued((prev) => (prev && prev.code ? { ...prev, code: "" } : prev))
    setRevealCode(false)
  }, [isExpired])

  const trustedServer = useMemo(() => {
    const loc = typeof window !== "undefined" ? window.location.origin : undefined
    return resolveTrustedAgentServerOrigin(undefined, loc)
  }, [])

  const commands = useMemo(() => {
    const pid = issued?.pairingId ?? pending?.pairingId ?? "<UUID-заявки>"
    return buildAgentPairingCommands({
      serverOrigin: trustedServer.origin,
      tenantId: tenantId || "<UUID-тенанта>",
      pairingId: pid,
    })
  }, [trustedServer.origin, tenantId, issued?.pairingId, pending?.pairingId])

  // Visibility-aware polling while waiting for agent to complete `metapus-agent pair`
  useEffect(() => {
    clearPoll()
    if (!open || !workplace || step !== "waiting" || isExpired) return

    let cancelled = false

    const pollOnce = async () => {
      if (cancelled || document.visibilityState !== "visible") return
      const expectedPairingId = activePairingIdRef.current
      if (!expectedPairingId) return

      pollAbortRef.current?.abort()
      const controller = new AbortController()
      pollAbortRef.current = controller
      const generation = getSessionGeneration()

      let err: Error | undefined
      try {
        const fresh = await api.equipment.getWorkplace(workplace.id, { signal: controller.signal })
        if (cancelled || !isCurrentSession(generation)) return
        // Reject stale responses from a superseded pairing issuance!
        if (activePairingIdRef.current !== expectedPairingId) return
        pollErrorsRef.current = 0

        if (!fresh.enabled) {
          setIssued(null)
          setPending(null)
          setStep("prepare")
          setError({
            kind: "conflict",
            message: "Рабочее место было отключено — ожидание привязки остановлено.",
            hint: "Включите рабочее место и повторите привязку.",
          })
          return
        }
        if (fresh.agentId) {
          setIssued(null)
          setPending(null)
          setStep("approved")
          void onCompleted()
          return
        }
        if (fresh.pending) {
          if (fresh.pending.pairingId === expectedPairingId) {
            // Matching installation registered — discard one-time code from memory and move to checkId check.
            setIssued(null)
            setRevealCode(false)
            setPending(fresh.pending)
            setCheckVerified(false)
            setError(null)
            setStep("verify")
            return
          }
          // Another pairing replaced ours on server (e.g. from another tab)
          setIssued(null)
          setRevealCode(false)
          setPending(fresh.pending)
          activePairingIdRef.current = fresh.pending.pairingId
          setCheckVerified(false)
          setNotice("Обнаружена более новая заявка на этом рабочем месте — проверьте её идентификатор установки.")
          setStep("verify")
          return
        }
      } catch (e) {
        if (isAbortError(e) || cancelled || !isCurrentSession(generation)) return
        err = e instanceof Error ? e : undefined
        pollErrorsRef.current += 1
        const classified = classifyEquipmentError(e, "Не удалось проверить состояние заявки")
        if (classified.kind === "forbidden" || classified.kind === "not_found" || classified.kind === "unauthorized") {
          setError(classified)
          return
        }
      }

      if (!cancelled) {
        const delay = computeNextPollDelayMs(DEFAULT_PAIRING_POLL_MS, pollErrorsRef.current, err)
        pollTimerRef.current = setTimeout(() => {
          void pollOnce()
        }, delay)
      }
    }

    const onVisibility = () => {
      if (document.visibilityState === "visible" && !cancelled) {
        clearPoll()
        void pollOnce()
      }
    }

    document.addEventListener("visibilitychange", onVisibility)
    pollTimerRef.current = setTimeout(() => {
      void pollOnce()
    }, DEFAULT_PAIRING_POLL_MS)

    return () => {
      cancelled = true
      document.removeEventListener("visibilitychange", onVisibility)
      clearPoll()
    }
  }, [open, workplace, step, isExpired, clearPoll, onCompleted])

  const handleIssueCode = async () => {
    if (!workplace || issuing) return
    clearPoll()
    setIssuing(true)
    setError(null)
    setNotice(null)
    setCheckVerified(false)
    setPending(null)
    setIssued(null)
    setRevealCode(false)
    const generation = getSessionGeneration()
    try {
      const response = await api.equipment.issuePairing(workplace.id)
      if (!isCurrentSession(generation)) return
      activePairingIdRef.current = response.pairingId
      setIssued(response)
      setNowMs(Date.now())
      setStep("waiting")
      toast.success("Одноразовый код привязки выпущен")
    } catch (err) {
      if (!isCurrentSession(generation)) return
      setError(classifyEquipmentError(err, "Не удалось выпустить одноразовый код"))
    } finally {
      if (isCurrentSession(generation)) setIssuing(false)
    }
  }

  const handleApprove = async () => {
    if (!workplace || !pending || !checkVerified || approving) return
    setApproving(true)
    setError(null)
    setNotice(null)
    const targetPairingId = pending.pairingId
    const targetAgentId = pending.agentId
    const generation = getSessionGeneration()

    try {
      await api.equipment.approvePairing(targetPairingId, { agentId: targetAgentId })
      if (!isCurrentSession(generation)) return
      setIssued(null)
      setPending(null)
      setStep("approved")
      toast.success("Установка агента подтверждена")
      await onCompleted()
    } catch (err) {
      if (!isCurrentSession(generation)) return
      const classified = classifyEquipmentError(err, "Не удалось подтвердить установку")
      // Check if pending enrollment changed or expired while step-up dialog was open
      if (classified.kind === "conflict") {
        try {
          const fresh = await api.equipment.getWorkplace(workplace.id)
          if (!isCurrentSession(generation)) return
          if (!fresh.enabled) {
          setIssued(null)
          setPending(null)
          setStep("prepare")
          setError({
            kind: "conflict",
            message: "Рабочее место было отключено — ожидание привязки остановлено.",
            hint: "Включите рабочее место и повторите привязку.",
          })
          return
        }
        if (fresh.agentId) {
            setPending(null)
            setStep("approved")
            await onCompleted()
            return
          }
          if (fresh.pending && fresh.pending.pairingId !== targetPairingId) {
            setPending(fresh.pending)
            activePairingIdRef.current = fresh.pending.pairingId
            setCheckVerified(false)
            setNotice("Во время подтверждения заявка была заменена новой. Заново сверьте checkId с терминалом.")
            setError(null)
            return
          }
          if (!fresh.pending) {
            setPending(null)
            activePairingIdRef.current = null
            setCheckVerified(false)
            setStep("prepare")
            setError({
              kind: "conflict",
              message: "Заявка истекла или была отозвана до подтверждения.",
              hint: "Выпустите новый одноразовый код и повторите привязку.",
            })
            return
          }
        } catch {
          // fall through to display original conflict error
        }
      }
      if (classified.kind === "forbidden" && /step-up|подтвержд/i.test(classified.message)) {
        setError({
          kind: "forbidden",
          message: "Подтверждение действия (step-up MFA) не завершено или отменено.",
          hint: "Вы можете повторить подтверждение или закрыть мастер.",
        })
      } else {
        setError(classified)
      }
    } finally {
      if (isCurrentSession(generation)) setApproving(false)
    }
  }

  if (!workplace) return null

  const busy = issuing || approving

  return (
    <Dialog open={open} onOpenChange={(next) => !busy && onOpenChange(next)}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl" data-testid="pairing-wizard-dialog">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <KeyRound className="size-4 text-primary" aria-hidden />
            Привязка Metapus Agent
          </DialogTitle>
          <DialogDescription>
            {organizationLabel} · {workplace.name} ({workplace.code})
          </DialogDescription>
        </DialogHeader>

        <div className="flex flex-col gap-4">
          {notice && (
            <Alert>
              <AlertCircle className="size-4" />
              <AlertDescription>{notice}</AlertDescription>
            </Alert>
          )}

          {error && (
            <Alert variant="destructive" data-testid="pairing-wizard-error">
              <AlertCircle className="size-4" />
              <AlertTitle>{error.message}</AlertTitle>
              {error.hint && <AlertDescription>{error.hint}</AlertDescription>}
            </Alert>
          )}

          {step === "prepare" && (
            <div className="flex flex-col gap-4">
              <dl className="grid grid-cols-1 gap-3 rounded-lg border bg-muted/30 p-3 text-sm sm:grid-cols-2">
                <div className="flex flex-col gap-0.5">
                  <dt className="text-xs text-muted-foreground">Организация</dt>
                  <dd className="font-medium">{organizationLabel}</dd>
                </div>
                <div className="flex flex-col gap-0.5">
                  <dt className="text-xs text-muted-foreground">Рабочее место</dt>
                  <dd className="font-medium">{workplace.name} ({workplace.code})</dd>
                </div>
                <div className="flex flex-col gap-0.5">
                  <dt className="text-xs text-muted-foreground">Назначено пользователей</dt>
                  <dd className="font-medium">{workplace.userIds?.length ?? 0}</dd>
                </div>
                <div className="flex flex-col gap-0.5">
                  <dt className="text-xs text-muted-foreground">UUID тенанта</dt>
                  <dd className="break-all font-mono text-xs">{tenantId || "—"}</dd>
                </div>
              </dl>

              <p className="text-sm text-muted-foreground">
                Выпуск одноразового кода создаст заявку сроком действия 5 минут. Если на этом месте уже была незавершённая заявка, она будет автоматически отозвана.
              </p>
            </div>
          )}

          {step === "waiting" && issued && (
            <div className="flex flex-col gap-4">
              <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-muted/30 px-3 py-2.5">
                <div className="flex items-center gap-2 text-sm">
                  <Clock className="size-4 text-muted-foreground" aria-hidden />
                  <span>
                    {isExpired
                      ? "Срок действия кода истёк"
                      : `Действует до ${formatDateTime(issued.expiresAt)}`}
                  </span>
                </div>
                <Badge variant={isExpired ? "destructive" : "secondary"} className="tabular-nums">
                  {isExpired ? "Истёк" : remainingMs !== null ? `Осталось ${formatRemaining(remainingMs)}` : "Активна"}
                </Badge>
              </div>

              {isExpired ? (
                <Alert variant="destructive">
                  <AlertCircle className="size-4" />
                  <AlertTitle>Срок действия заявки истёк</AlertTitle>
                  <AlertDescription>
                    Выпустите новый одноразовый код — прежняя незавершённая заявка будет отозвана.
                  </AlertDescription>
                </Alert>
              ) : (
                <>
                  <div className="flex flex-col gap-2 rounded-lg border p-3">
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-xs font-medium text-muted-foreground">
                        Одноразовый код (введите в терминале по запросу; в аргументы не передаётся)
                      </span>
                      <div className="flex items-center gap-1">
                        <Button
                          type="button"
                          variant="ghost"
                          size="sm"
                          onClick={() => setRevealCode((v) => !v)}
                          aria-label={revealCode ? "Скрыть одноразовый код" : "Показать одноразовый код"}
                        >
                          {revealCode ? <EyeOff data-icon="inline-start" /> : <Eye data-icon="inline-start" />}
                          {revealCode ? "Скрыть" : "Показать"}
                        </Button>
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          onClick={() => {
                            copyToClipboard(issued.code)
                            toast.success("Одноразовый код скопирован в буфер обмена")
                          }}
                        >
                          <Copy data-icon="inline-start" />
                          Скопировать
                        </Button>
                      </div>
                    </div>
                    <div
                      className="rounded-md bg-muted px-3 py-2 font-mono text-xs break-all select-all"
                      data-testid="pairing-code-value"
                    >
                      {revealCode ? issued.code : "•••••••••••••••••••••••••••••••••••••••••••"}
                    </div>
                    <p className="text-xs text-muted-foreground">
                      Код хранится только в памяти этого окна и не сохраняется в браузере. После перезагрузки страницы его нельзя восстановить — потребуется выпуск нового кода.
                    </p>
                  </div>

                  <div className="flex flex-col gap-2 rounded-lg border p-3">
                    <div className="flex items-center justify-between gap-2">
                      <span className="flex items-center gap-1.5 text-xs font-medium text-muted-foreground">
                        <Terminal className="size-3.5" aria-hidden />
                        Команда на компьютере рабочего места
                      </span>
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        onClick={() => {
                          copyToClipboard(commands.pair)
                          toast.success("Команда привязки скопирована")
                        }}
                      >
                        <Copy data-icon="inline-start" />
                        Скопировать команду
                      </Button>
                    </div>
                    <pre className="overflow-x-auto rounded-md bg-muted p-2.5 font-mono text-xs whitespace-pre-wrap break-all">
                      {commands.pair}
                    </pre>
                    {trustedServer.isPlaceholder && (
                      <p className="text-xs text-muted-foreground">
                        Подставьте доверенный HTTPS-адрес сервера Metapus (агент принимает только HTTPS с проверкой сертификата).
                      </p>
                    )}
                    <dl className="grid grid-cols-1 gap-2 pt-1 text-xs sm:grid-cols-2">
                      <div className="flex flex-col gap-0.5">
                        <dt className="text-muted-foreground">ID заявки (pairingId)</dt>
                        <dd className="break-all font-mono" data-testid="pairing-id-value">{issued.pairingId}</dd>
                      </div>
                      <div className="flex flex-col gap-0.5">
                        <dt className="text-muted-foreground">UUID тенанта</dt>
                        <dd className="break-all font-mono">{tenantId || "—"}</dd>
                      </div>
                    </dl>
                  </div>

                  <div className="flex items-center gap-2 text-xs text-muted-foreground" role="status">
                    <Loader2 className="size-3.5 animate-spin shrink-0" aria-hidden />
                    <span>Ожидаем регистрацию установки агентом…</span>
                  </div>
                </>
              )}
            </div>
          )}

          {step === "verify" && pending && (
            <div className="flex flex-col gap-4">
              <Alert>
                <ShieldCheck className="size-4" />
                <AlertTitle>Сверьте идентификатор установки с терминалом</AlertTitle>
                <AlertDescription>
                  Агент зарегистрировал заявку. Убедитесь, что 10 символов ниже полностью совпадают с выводом команды <code>metapus-agent pair</code> на целевом компьютере.
                </AlertDescription>
              </Alert>

              <div className="flex flex-col items-center gap-2 rounded-lg border bg-muted/40 px-4 py-5 text-center">
                <span className="text-xs uppercase tracking-wider text-muted-foreground">
                  Идентификатор сверки (checkId)
                </span>
                <span
                  className="font-mono text-2xl font-bold tracking-[0.2em] text-foreground"
                  data-testid="pairing-check-id"
                >
                  {pending.checkId}
                </span>
                <div className="flex flex-wrap justify-center gap-x-4 gap-y-1 pt-1 font-mono text-[11px] text-muted-foreground">
                  <span>Заявка: {pending.pairingId.slice(0, 8)}…</span>
                  <span>Установка: {pending.agentId.slice(0, 8)}…</span>
                </div>
              </div>

              <Field orientation="horizontal" className="rounded-md border p-3">
                <Checkbox
                  id="pairing-checkid-confirm"
                  checked={checkVerified}
                  onCheckedChange={(v) => setCheckVerified(v === true)}
                  disabled={busy}
                />
                <FieldLabel htmlFor="pairing-checkid-confirm" className="cursor-pointer text-sm leading-snug">
                  Я сверил checkId ({pending.checkId}) с выводом терминала на целевом компьютере — значения совпадают
                </FieldLabel>
              </Field>

              <p className="text-xs text-muted-foreground">
                Подтверждение потребует повторной проверки входа (MFA step-up <code>equipment.approve</code>). После подтверждения установки нужно будет отдельно подтвердить обнаруженные устройства.
              </p>
            </div>
          )}

          {step === "approved" && (
            <div className="flex flex-col gap-4">
              <Alert>
                <CheckCircle2 className="size-4" />
                <AlertTitle>Установка агента подтверждена</AlertTitle>
                <AlertDescription>
                  Привязка рабочего места завершена. Запустите агент на целевом компьютере, затем подтвердите обнаруженные устройства в разделе «Устройства» (отдельный шаг).
                </AlertDescription>
              </Alert>

              <Separator />

              <div className="flex flex-col gap-2">
                <span className="text-xs font-medium text-muted-foreground">
                  Запуск агента в консольном режиме с эмулятором:
                </span>
                <div className="flex items-start gap-2">
                  <pre className="flex-1 overflow-x-auto rounded-md bg-muted p-2.5 font-mono text-xs whitespace-pre-wrap break-all">
                    {commands.console}
                  </pre>
                  <Button
                    type="button"
                    variant="outline"
                    size="icon"
                    className="shrink-0"
                    onClick={() => {
                      copyToClipboard(commands.console)
                      toast.success("Команда запуска скопирована")
                    }}
                    aria-label="Скопировать команду запуска"
                  >
                    <Copy />
                  </Button>
                </div>
              </div>
            </div>
          )}
        </div>

        <DialogFooter className="gap-2">
          {step === "prepare" && (
            <>
              <Button type="button" variant="outline" className="min-h-10 sm:min-h-9" onClick={() => onOpenChange(false)} disabled={busy}>
                Закрыть
              </Button>
              <Button type="button" className="min-h-10 sm:min-h-9" onClick={() => void handleIssueCode()} disabled={busy} data-testid="issue-pairing-button">
                {issuing ? <Loader2 data-icon="inline-start" className="animate-spin" /> : <KeyRound data-icon="inline-start" />}
                Выпустить одноразовый код
              </Button>
            </>
          )}

          {step === "waiting" && (
            <>
              <Button type="button" variant="outline" className="min-h-10 sm:min-h-9" onClick={() => onOpenChange(false)} disabled={busy}>
                Закрыть
              </Button>
              <Button type="button" variant={isExpired ? "default" : "secondary"} className="min-h-10 sm:min-h-9" onClick={() => void handleIssueCode()} disabled={busy} data-testid="reissue-pairing-button">
                {issuing ? <Loader2 data-icon="inline-start" className="animate-spin" /> : <RefreshCw data-icon="inline-start" />}
                Выпустить новый код
              </Button>
            </>
          )}

          {step === "verify" && (
            <>
              <Button type="button" variant="outline" className="min-h-10 sm:min-h-9" onClick={() => void handleIssueCode()} disabled={busy} data-testid="mismatch-reissue-button">
                {issuing ? <Loader2 data-icon="inline-start" className="animate-spin" /> : <RefreshCw data-icon="inline-start" />}
                Не совпадает — новый код
              </Button>
              <Button
                type="button"
                className="min-h-10 sm:min-h-9"
                onClick={() => void handleApprove()}
                disabled={busy || !checkVerified}
                data-testid="approve-pairing-button"
              >
                {approving ? <Loader2 data-icon="inline-start" className="animate-spin" /> : <ShieldCheck data-icon="inline-start" />}
                Подтвердить установку
              </Button>
            </>
          )}

          {step === "approved" && (
            <Button type="button" className="min-h-10 sm:min-h-9" onClick={() => onOpenChange(false)}>
              Готово
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
