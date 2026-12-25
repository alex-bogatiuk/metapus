"use client"

import { useState } from "react"
import { fieldToInput } from "@/components/shared/auto-form"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { useCurrencyScale } from "@/hooks/useCurrencyScale"
import { registersApi, type RegisterRow } from "@/lib/api/registers"
import type { JsonObject, JsonValue } from "@/lib/json-value"
import { missingFields, recordPayload, recordText } from "@/lib/register-records"
import type { EntityMetadata, MetadataField } from "@/lib/schemas/metadata"

interface RegisterRecordDialogProps {
    register: EntityMetadata
    /** The stored record; without one a new record is entered. */
    row?: RegisterRow
    editable: boolean
    onClose: () => void
    onSaved: () => void
}

/** One record of a register: read, or entered by hand where the register is open to it. */
export function RegisterRecordDialog({ register, row, editable, onClose, onSaved }: RegisterRecordDialogProps) {
    const { fields, key, presentation } = register
    const [values, setValues] = useState<JsonObject>(() => (row ? recordPayload(row, fields) : {}))
    const [saving, setSaving] = useState(false)
    const [error, setError] = useState<string | null>(null)

    async function save() {
        const missing = missingFields(values, fields)
        if (missing.length) {
            setError(`Заполните: ${missing.join(", ")}`)
            return
        }
        setSaving(true)
        setError(null)
        try {
            await registersApi.change(key, {
                original: row && recordPayload(row, fields),
                record: recordPayload(values, fields),
            })
            onSaved()
        } catch (cause) {
            setError(cause instanceof Error ? cause.message : "Не удалось сохранить запись")
            setSaving(false)
        }
    }

    const change = (name: string, value: JsonValue) => setValues((current) => ({ ...current, [name]: value }))
    return (
        <Dialog open onOpenChange={(open) => { if (!open && !saving) onClose() }}>
            <DialogContent className="max-h-[85vh] overflow-y-auto"
                // A click past the dialog must not lose what is entered.
                onInteractOutside={(event) => { if (editable) event.preventDefault() }}>
                <DialogHeader>
                    <DialogTitle>{!row ? "Новая запись" : editable ? "Изменение записи" : "Запись регистра"}</DialogTitle>
                    <DialogDescription>{presentation.plural}</DialogDescription>
                </DialogHeader>
                {editable ? (
                    <form className="space-y-4" onSubmit={(event) => { event.preventDefault(); void save() }}>
                        {fields.map((field) => (
                            <div key={field.name} className="space-y-1.5">
                                <label htmlFor={field.name} className="text-sm font-medium">
                                    {field.label || field.name}{field.required && <span className="text-destructive"> *</span>}
                                </label>
                                <RecordInput field={field} values={values} disabled={saving} onChange={change} />
                            </div>
                        ))}
                        {error && <Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert>}
                        <DialogFooter>
                            <Button type="button" variant="outline" disabled={saving} onClick={onClose}>Отмена</Button>
                            <Button type="submit" disabled={saving}>{saving ? "Сохранение…" : "Сохранить"}</Button>
                        </DialogFooter>
                    </form>
                ) : (
                    <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
                        {fields.map((field) => (
                            <div key={field.name} className="contents">
                                <dt className="text-muted-foreground">{field.label || field.name}</dt>
                                <dd className="break-words">{recordText(field, row ?? {}, fields)}</dd>
                            </div>
                        ))}
                    </dl>
                )}
            </DialogContent>
        </Dialog>
    )
}

/** An amount is entered in its currency, which is another field of the record. */
function RecordInput({ field, values, disabled, onChange }: {
    field: MetadataField
    values: JsonObject
    disabled: boolean
    onChange: (name: string, value: JsonValue) => void
}) {
    const unit = field.unitField ? values[field.unitField] : undefined
    const { decimalPlaces, symbol, loading } = useCurrencyScale(typeof unit === "string" && unit ? unit : undefined)
    if (field.type === "money" && decimalPlaces === null) {
        return <p className="text-sm text-muted-foreground">{loading ? "Загрузка валюты…" : "Сначала выберите валюту"}</p>
    }
    return fieldToInput(field, values[field.name], onChange, disabled, false, false, false,
        decimalPlaces === null ? null : { scale: decimalPlaces, code: symbol })
}
