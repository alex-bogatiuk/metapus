import type * as Wire from "@/types/generated/http-contracts"
/** Single worker job execution run from API */
export type WorkerJob = Wire.WorkerJobResponse & { status: WorkerJobStatus }

export type WorkerJobStatus = "success" | "error" | "skipped"

/** Aggregated KPI stats for the last 24 hours */
export type WorkerJobStats = Wire.WorkerJobStatsResponse

/** Paginated list response */
export type WorkerJobListResponse = Omit<Wire.WorkerJobListResponse, "items"> & { items: WorkerJob[] }

/** Filter options for the list UI */
export interface WorkerJobFilter {
  jobName?: string
  jobCategory?: string
  status?: string
  dateFrom?: string
  dateTo?: string
  after?: string
  limit?: number
}

// ── UI Constants ──────────────────────────────────────────────────────────

export const JOB_STATUSES: { value: WorkerJobStatus; label: string; color: string }[] = [
  { value: "success", label: "Успешно", color: "text-green-600" },
  { value: "skipped", label: "Пропущено", color: "text-muted-foreground" },
  { value: "error", label: "Ошибка", color: "text-red-600" },
]

export const JOB_CATEGORIES: { value: string; label: string }[] = [
  { value: "outbox", label: "Outbox" },
  { value: "cleanup", label: "Очистка" },
  { value: "automation", label: "Автоматизация" },
  { value: "registers", label: "Регистры" },
]

export const KNOWN_JOB_NAMES: { value: string; label: string }[] = [
  { value: "outbox.relay", label: "Outbox: отправка" },
  { value: "outbox.recover_stuck", label: "Outbox: восстановление" },
  { value: "cleanup.sessions", label: "Очистка: сессии" },
  { value: "cleanup.idempotency", label: "Очистка: идемпотентность" },
  { value: "cleanup.automation_history", label: "Очистка: история автоматизации" },
  { value: "cleanup.automation_files", label: "Очистка: файлы автоматизации" },
  { value: "cleanup.notifications", label: "Очистка: уведомления" },
  { value: "cleanup.attachments", label: "Очистка: удалённые файлы" },
  { value: "cleanup.worker_jobs", label: "Очистка: логи задач" },
]

/** Adds a configuration's worker job categories and job names to the filters. */
export function registerWorkerJobs(jobs: { categories?: { value: string; label: string }[]; names?: { value: string; label: string }[] }): void {
  JOB_CATEGORIES.push(...(jobs.categories ?? []))
  KNOWN_JOB_NAMES.push(...(jobs.names ?? []))
}
