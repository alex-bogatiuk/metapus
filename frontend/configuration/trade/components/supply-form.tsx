"use client"

import { ProcessingToolbar, ToolbarField } from "@/components/shared/processing-toolbar"
import { ReferenceField } from "@/components/shared/reference-field"
import { SupplyPanel } from "./supply-panel"
import type { ProcessingFormProps } from "@/lib/processing-forms"

/** The storekeeper starts from a work order and sees at once what to issue. */
export function SupplyForm({ values, onChange, disabled }: ProcessingFormProps) {
  const id = typeof values.workOrderId === "string" ? values.workOrderId : ""
  return (
    <div className="space-y-4">
      <ProcessingToolbar>
        <ToolbarField label="Заказ-наряд" htmlFor="supply-work-order" className="w-96">
          <ReferenceField id="supply-work-order" value={id} disabled={disabled} apiEndpoint="/document/work-order"
            placeholder="Выберите заказ-наряд" onChange={workOrderId => onChange({ workOrderId })} />
        </ToolbarField>
      </ProcessingToolbar>
      {id && <SupplyPanel key={id} id={id} />}
    </div>
  )
}
