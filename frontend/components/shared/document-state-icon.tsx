import { Ban, Circle, CircleCheck } from "lucide-react"
import type { JsonObject } from "@/lib/json-value"
import { cn } from "@/lib/utils"

export type DocumentState = "posted" | "marked" | "draft"

const STATES = {
  posted: { label: "Проведён", icon: CircleCheck, color: "text-success" },
  marked: { label: "Помечен на удаление", icon: Ban, color: "text-destructive" },
  draft: { label: "Черновик", icon: Circle, color: "text-muted-foreground" },
} as const

/** Whether a document is posted. One that is kept only for the record (no `finishable`) is never a draft. */
export function documentState(item: JsonObject, finishable: boolean): DocumentState | undefined {
  if (item.deletionMark) return "marked"
  if (item.posted) return "posted"
  return finishable ? "draft" : undefined
}

/** The state of a document, drawn alike in the lists and beside the title of its form. */
export function DocumentStateIcon({ state }: { state: DocumentState }) {
  const { icon: Icon, color } = STATES[state]
  return <Icon className={cn("h-4 w-4 shrink-0", color)} aria-hidden />
}

/** The icon where nothing else tells what it means: with its name in a hint and for a screen reader. */
export function NamedDocumentStateIcon({ state }: { state: DocumentState }) {
  const { label } = STATES[state]
  return (
    <span key={state} role="img" aria-label={label} title={label} data-document-state={state} className="inline-flex animate-badge-in p-1">
      <DocumentStateIcon state={state} />
    </span>
  )
}
