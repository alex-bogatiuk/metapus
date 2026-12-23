import type { ComponentType } from "react"
import type { ProcessingMetadata } from "@/lib/api/processings"
import type { JsonObject } from "@/lib/json-value"
import type { ProcessingCommandInfo, ProcessingJobResponse, ProcessingResultResponse } from "@/types/generated/http-contracts"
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

/** What a background run's screen shows of its result, in place of the raw data. */
export interface ProcessingOutcomeProps {
    meta: ProcessingMetadata
    command: ProcessingCommandInfo
    job: ProcessingJobResponse
    /** A command is being submitted. */
    disabled: boolean
    /** Runs a command with these parameters and leaves them in the form. */
    execute: (command: string, params: JsonObject) => Promise<void>
}

interface ProcessingScreens {
    form: ComponentType<ProcessingFormProps>
    outcome?: ComponentType<ProcessingOutcomeProps>
}

const screens = new Map<string, ProcessingScreens>()

/** Called once by the owning configuration at startup. */
export function registerProcessingForm(key: string, form: ProcessingScreens["form"], outcome?: ProcessingScreens["outcome"]) {
    if (screens.has(key)) throw new Error(`Duplicate processing form: ${key}`)
    screens.set(key, { form, outcome })
}

export function processingForm(key: string) {
    return screens.get(key)?.form
}

export function processingOutcome(key: string) {
    return screens.get(key)?.outcome
}
