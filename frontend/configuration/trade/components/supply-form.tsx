"use client"

import { ReferenceField } from "@/components/shared/reference-field"
import { Label } from "@/components/ui/label"
import { SupplyPanel } from "./supply-panel"
import type { ProcessingFormProps } from "@/lib/processing-forms"

/** The storekeeper starts from a work order and sees at once what to issue. */
export function SupplyForm({ values, onChange, disabled }: ProcessingFormProps) {
  const id = typeof values.workOrderId === "string" ? values.workOrderId : ""
  return (
    <div className="space-y-5">
      <div className="max-w-md space-y-1.5">
        <Label htmlFor="supply-work-order">Заказ-наряд</Label>
        <ReferenceField id="supply-work-order" value={id} disabled={disabled} apiEndpoint="/document/work-order"
          placeholder="Выберите заказ-наряд" onChange={workOrderId => onChange({ workOrderId })} />
      </div>
      {id && <SupplyPanel key={id} id={id} />}
    </div>
  )
}
