import type { ComponentType } from "react"
import type { ProcessingMetadata } from "@/lib/api/processings"
import type { JsonObject } from "@/lib/json-value"
import type { ProcessingResultResponse } from "@/types/generated/http-contracts"
import { createTabStateKey } from "@/stores/useTabStateStore"

/** The parameters a processing's tab holds. */
export const processingValuesKey = createTabStateKey<JsonObject>("processing.values")

export interface ProcessingFormProps {
    meta: ProcessingMetadata
    values: JsonObject
    onChange: (values: JsonObject) => void
    disabled: boolean
    /** Runs the command with the form's values, or with `params` where the form sends other ones. */
    execute: (command: string, preview?: boolean, params?: JsonObject) => Promise<void>
    result?: ProcessingResultResponse
}

const forms = new Map<string, ComponentType<ProcessingFormProps>>()

/** Called once by the owning configuration at startup. */
export function registerProcessingForm(key: string, form: ComponentType<ProcessingFormProps>) {
    if (forms.has(key)) throw new Error(`Duplicate processing form: ${key}`)
    forms.set(key, form)
}

export function processingForm(key: string) {
    return forms.get(key)
}
