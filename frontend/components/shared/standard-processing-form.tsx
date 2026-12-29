"use client"

import { Button } from "@/components/ui/button"
import { fieldToInput } from "@/components/shared/auto-form"
import { FileInput } from "@/components/shared/file-input"
import { PROCESSING_FIELDS, ProcessingToolbar } from "@/components/shared/processing-toolbar"
import { TablePartEditor, type TablePartEditorProps } from "@/components/shared/table-part-editor"
import { processingsApi, type ProcessingMetadata } from "@/lib/api/processings"
import type { JsonObject, JsonValue } from "@/lib/json-value"
import type { ProcessingFormProps } from "@/lib/processing-forms"

const hidden = new Set<string>()
const cancellation: Record<string, string> = {
    atomic: "До фиксации результата задание можно отменить без сохранения изменений.",
    batched: "При отмене уже применённые изменения сохранятся.",
    external: "Отмена остановит дальнейшую работу. Уже отправленные внешние запросы могут выполниться.",
}

function rowsOf(value: JsonValue | undefined): JsonObject[] {
    return Array.isArray(value) ? value.filter((row): row is JsonObject =>
        !!row && typeof row === "object" && !Array.isArray(row)) : []
}

// The table editor keeps local row keys and reference captions alongside values.
// Only send the declared columns to the strict parameter decoder.
export function processingParameters(meta: Pick<ProcessingMetadata, "tableParts">, values: JsonObject): JsonObject {
    const body = { ...values }
    for (const part of meta.tableParts) {
        const names = new Set(part.columns.map(col => col.name))
        body[part.name] = rowsOf(values[part.name]).map(row =>
            Object.fromEntries(Object.entries(row).filter(([name]) => names.has(name))))
    }
    return body
}

interface StandardProcessingFormProps extends ProcessingFormProps {
    /** Commands of the server that fill a table part, by the part's name. */
    fills?: Record<string, TablePartEditorProps["serverFill"]>
}

/** The form of a processing by its metadata. */
export function StandardProcessingForm({ meta, values, onChange, disabled, execute, fills }: StandardProcessingFormProps) {
    const change = (key: string, value: JsonValue) => onChange({ ...values, [key]: value })
    const notes = [...new Set(meta.commands.flatMap(cmd => cancellation[cmd.mode] ?? []))]
    return (
        <div className="space-y-4">
            <ProcessingToolbar>
                {meta.commands.map((cmd, index) => (
                    <div key={cmd.key} className="flex items-center gap-2">
                        <Button size="sm" variant={index ? "outline" : "default"} disabled={disabled} onClick={() => execute(cmd.key, cmd.mode === "view")}>{cmd.label}</Button>
                        {cmd.preview && cmd.mode !== "view" && <Button size="sm" variant="outline" disabled={disabled}
                            aria-label={`Предпросмотр — ${cmd.label}`} onClick={() => execute(cmd.key, true)}>Предпросмотр</Button>}
                    </div>
                ))}
            </ProcessingToolbar>
            {notes.map(note => <p key={note} className="text-xs text-muted-foreground">{note}</p>)}
            <div className={PROCESSING_FIELDS}>
                {meta.fields.map(field => (
                    <div className="space-y-1.5" key={field.name}>
                        <label htmlFor={field.name} className="text-sm font-medium">
                            {field.label || field.name}{field.required && <span className="text-destructive"> *</span>}
                        </label>
                        {field.type === "file"
                            ? <FileInput id={field.name} label={field.label || field.name} value={String(values[field.name] ?? "")} disabled={disabled}
                                target={processingsApi.fileTarget(meta.key)} onChange={id => change(field.name, id)} />
                            : fieldToInput(field, values[field.name], change, disabled, false, false, false, null)}
                    </div>
                ))}
            </div>
            {meta.tableParts.map(part => (
                <TablePartEditor key={part.name} part={part} rows={rowsOf(values[part.name])}
                    writable={part.columns.map(col => col.name)} readOnly={false} disabled={disabled}
                    hiddenColumns={hidden} onChange={next => change(part.name, next)}
                    renderInput={(col, value, set) => fieldToInput(col, value, (_, next) => set(next), disabled, false)}
                    currencyId="" serverFill={fills?.[part.name]} />
            ))}
        </div>
    )
}
