"use client"

import { useState } from "react"
import { usePermissions } from "@/hooks/use-permissions"
import { optionState } from "@/lib/option-access"
import { useOptionAccess } from "@/stores/useOptionsStore"

import { ClosingDocumentsPanel } from "./closing-documents"
import { WorkOrderHistory } from "./order-state-history"
import { DocumentBatchesPanel } from "./series-trace"
import { SUPPLY_KEY, SupplyPanel } from "./supply-panel"
import { WorkshopDocuments, type WorkshopColumn } from "./workshop-documents"

/** Counted when it is opened: most who open a work order do not issue goods. */
function Supply({ id }: { id: string }) {
  const [open, setOpen] = useState(false)
  return (
    <details className="rounded-md border p-3 text-sm" onToggle={event => setOpen(event.currentTarget.open)}>
      <summary className="cursor-pointer font-medium">Обеспечение товарами и материалами</summary>
      {open && <div className="mt-2"><SupplyPanel id={id} /></div>}
    </details>
  )
}

/** What a stored work order shows under its lines: how they are supplied, for
 * those who may see it, what the workshop was given, closing documents & EDO,
 * and the history of its states. An add-on may show more of the documents of
 * the workshop. */
export function WorkOrderDetails({ id, workshopColumns }: { id: string; workshopColumns?: WorkshopColumn[] }) {
  const { has } = usePermissions()
  const workshop = optionState("workshop_stock", useOptionAccess()) === "enabled"
  return (
    <div className="space-y-2">
      <ClosingDocumentsPanel key={`closing-${id}`} target={{ basisType: "WorkOrder", basisId: id }} />
      {has(`processing:${SUPPLY_KEY}:run`) && <Supply key={`supply-${id}`} id={id} />}
      {workshop && <WorkshopDocuments key={`workshop-${id}`} id={id} columns={workshopColumns} />}
      <DocumentBatchesPanel key={`batches-${id}`} documentType="WorkOrder" id={id} />
      <WorkOrderHistory id={id} />
    </div>
  )
}
