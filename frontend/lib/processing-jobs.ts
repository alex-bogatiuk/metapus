/** Background runs of processings, as the list of runs and a run's panel show them. */

const labels: Record<string, string> = {
    queued: "В очереди", running: "В работе", cancel_requested: "Отменяется",
    completed: "Завершено", cancelled: "Отменено", failed: "Ошибка", expired: "Срок хранения истёк",
}

export function jobStatusLabel(status: string): string {
    return labels[status] ?? status
}

/** A command that runs as a job; the others answer at once ("sync", or "view" that only shows). */
export function isBackground(command: { mode: string }): boolean {
    return command.mode !== "sync" && command.mode !== "view"
}

/** An active run still changes, so its screen keeps polling. */
export function isActiveJob(status: string): boolean {
    return status === "queued" || status === "running" || status === "cancel_requested"
}

export function jobStatusTone(status: string): "default" | "secondary" | "destructive" | "outline" {
    if (status === "failed") return "destructive"
    if (status === "completed") return "default"
    return isActiveJob(status) ? "outline" : "secondary"
}

export function jobUrl(processingUrl: string, command: string, id: string): string {
    return `${processingUrl}?${new URLSearchParams({ command, job: id })}`
}
