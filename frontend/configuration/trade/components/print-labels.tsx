"use client"

import { useRouter } from "next/navigation"
import { useState } from "react"
import { z } from "zod"
import { StandardProcessingForm, processingParameters } from "@/components/shared/standard-processing-form"
import { showApiError } from "@/components/shared/show-api-error"
import { Button } from "@/components/ui/button"
import { usePermissions } from "@/hooks/use-permissions"
import { processingsApi } from "@/lib/api/processings"
import { jsonObjectSchema, type JsonObject } from "@/lib/json-value"
import { processingValuesKey, type ProcessingFormProps } from "@/lib/processing-forms"
import { useTabStateStore } from "@/stores/useTabStateStore"

export const LABELS_KEY = "print_labels"
const LABELS_URL = `/processings/${LABELS_KEY}`
const FILL = "fill"

const fillSchema = z.object({ items: z.array(jsonObjectSchema), receipts: z.array(jsonObjectSchema) })

/** As many labels as the receipts accepted (content.fillLabels). */
async function accepted(params: JsonObject) {
  const { data } = await processingsApi.preview(LABELS_KEY, FILL, params)
  return fillSchema.parse(data)
}

/** The goods are picked by hand or filled from goods receipts. */
export function LabelsForm(props: ProcessingFormProps) {
  const { meta, values } = props
  const command = meta.commands.find(({ key }) => key === FILL)
  return (
    <StandardProcessingForm {...props} meta={{ ...meta, commands: meta.commands.filter(({ key }) => key !== FILL) }}
      fills={command && {
        items: { label: command.label, load: async () => (await accepted(processingParameters(meta, values))).items },
      }} />
  )
}

/** Opens the label printing filled with what this receipt accepted. */
export function ReceiptLabels({ id }: { id: string }) {
  const { has } = usePermissions()
  const router = useRouter()
  const [loading, setLoading] = useState(false)
  if (!has(`processing:${LABELS_KEY}:run`)) return null
  const open = async () => {
    setLoading(true)
    try {
      const fill = await accepted({ template: "item_label", receipts: [{ receiptId: id }], items: [] })
      const tabs = useTabStateStore.getState()
      tabs.clearTab(LABELS_URL)
      tabs.set(LABELS_URL, processingValuesKey, { template: "item_label", ...fill })
      router.push(LABELS_URL)
    } catch (error) {
      showApiError(error instanceof Error ? error : null, "Не удалось заполнить этикетки")
    } finally {
      setLoading(false)
    }
  }
  return (
    <Button type="button" variant="outline" size="sm" disabled={loading} onClick={() => void open()}>
      Напечатать этикетки на принятый товар
    </Button>
  )
}
