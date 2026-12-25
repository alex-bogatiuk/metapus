"use client"

import { useState } from "react"
import { useResolvedRef } from "@/lib/ref-resolver"
import { selectTypedFilter, shortFieldLabel, typedFilterLabel } from "@/lib/filter-utils"
import { pairSchema } from "@/lib/schemas/filters"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import {
    Select,
    SelectContent,
    SelectItem,
    SelectTrigger,
    SelectValue,
} from "@/components/ui/select"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { parseISO } from "date-fns"
import { DatePicker } from "@/components/ui/date-picker"
import { ReferenceField, type ReferenceOption } from "@/components/shared/reference-field"
import { X } from "lucide-react"
import { cn } from "@/lib/utils"
import { exactFilterEntryError, isExactFilterField } from "@/lib/filter-numbers"
import { FOLDERS_ONLY } from "@/lib/group-tree"
import type { FilterFieldMeta } from "@/types/filter"
import { filterRangeSchema, filterReferenceSchema, type FilterValue } from "@/lib/schemas/filters"
import {
    formatLocalYYYYMMDD,
    isBetweenOperator,
    isGroupOperator,
    isListOperator,
    isNullaryOperator,
    type FilterEntry,
} from "@/lib/filter-utils"

export interface FilterValueControlProps {
    field: FilterFieldMeta
    entry: FilterEntry
    onChange: (entry: FilterEntry) => void
    className?: string
    autoFocus?: boolean
}

function setValue(entry: FilterEntry, value: FilterValue): FilterEntry {
    return { operator: entry.operator, value }
}

function BooleanValue({ entry, onChange, className }: {
    entry: FilterEntry
    onChange: (entry: FilterEntry) => void
    className?: string
}) {
    let stringValue = "null"
    if (entry.value === true || entry.value === "true") stringValue = "true"
    else if (entry.value === false || entry.value === "false") stringValue = "false"

    return (
        <ToggleGroup
            type="single"
            variant="outline"
            value={stringValue}
            onValueChange={(val) => {
                if (!val) val = "null"
                let nextValue: boolean | undefined
                if (val === "true") nextValue = true
                else if (val === "false") nextValue = false
                onChange({ operator: "eq", value: nextValue })
            }}
            className={cn("w-full gap-0 -space-x-px", className)}
        >
            <ToggleGroupItem value="null" className="h-7 text-[11px] px-2 flex-1 rounded-none rounded-l-md data-[state=on]:z-10">
                Не выбрано
            </ToggleGroupItem>
            <ToggleGroupItem value="true" className="h-7 text-[11px] px-2 flex-1 rounded-none data-[state=on]:z-10">
                Да
            </ToggleGroupItem>
            <ToggleGroupItem value="false" className="h-7 text-[11px] px-2 flex-1 rounded-none rounded-r-md data-[state=on]:z-10">
                Нет
            </ToggleGroupItem>
        </ToggleGroup>
    )
}

function StringValue({ field, entry, onChange, className, autoFocus }: {
    field: FilterFieldMeta
    entry: FilterEntry
    onChange: (entry: FilterEntry) => void
    className?: string
    autoFocus?: boolean
}) {
    return (
        <Input
            autoFocus={autoFocus}
            className={cn("h-7 text-xs", className)}
            placeholder={shortFieldLabel(field)}
            value={typeof entry.value === "string" ? entry.value : ""}
            onChange={(e) => onChange(setValue(entry, e.target.value || undefined))}
        />
    )
}

function NumberValue({ field, entry, onChange, className, autoFocus }: {
    field: FilterFieldMeta
    entry: FilterEntry
    onChange: (entry: FilterEntry) => void
    className?: string
    autoFocus?: boolean
}) {
    return (
        <Input
            autoFocus={autoFocus}
            className={cn("h-7 text-xs", className)}
            type={isExactFilterField(field) ? "text" : "number"}
            inputMode={field.fieldType === "money" ? "numeric" : "decimal"}
            aria-label={field.label}
            aria-invalid={!!exactFilterEntryError(field, entry)}
            placeholder={shortFieldLabel(field)}
            value={entry.value !== undefined && entry.value !== null ? String(entry.value) : ""}
            onChange={(e) => onChange(setValue(entry, e.target.value || undefined))}
        />
    )
}

function BetweenNumberValue({ field, entry, onChange, className }: {
    field: FilterFieldMeta
    entry: FilterEntry
    onChange: (entry: FilterEntry) => void
    className?: string
}) {
    const range = filterRangeSchema.safeParse(entry.value).data ?? {}
    return (
        <div className="flex items-center gap-1">
            <Input
                className={cn("h-7 text-xs flex-1", className)}
                type={isExactFilterField(field) ? "text" : "number"}
                inputMode={field.fieldType === "money" ? "numeric" : "decimal"}
                aria-label={`${field.label}: от`}
                aria-invalid={!!exactFilterEntryError(field, entry)}
                placeholder="от"
                value={range.from !== undefined && range.from !== null ? String(range.from) : ""}
                onChange={(e) => onChange(setValue(entry, { ...range, from: e.target.value || undefined }))}
            />
            <span className="text-[10px] text-muted-foreground shrink-0">—</span>
            <Input
                className={cn("h-7 text-xs flex-1", className)}
                type={isExactFilterField(field) ? "text" : "number"}
                inputMode={field.fieldType === "money" ? "numeric" : "decimal"}
                aria-label={`${field.label}: до`}
                aria-invalid={!!exactFilterEntryError(field, entry)}
                placeholder="до"
                value={range.to !== undefined && range.to !== null ? String(range.to) : ""}
                onChange={(e) => onChange(setValue(entry, { ...range, to: e.target.value || undefined }))}
            />
        </div>
    )
}

function DateValue({ entry, onChange, className }: {
    entry: FilterEntry
    onChange: (entry: FilterEntry) => void
    className?: string
}) {
    const dateStr = typeof entry.value === "string" ? entry.value : ""
    const dateObj = dateStr ? parseISO(dateStr) : undefined
    return (
        <DatePicker
            value={dateObj}
            onChange={(d) => onChange(setValue(entry, d ? formatLocalYYYYMMDD(d) : undefined))}
            className={cn("h-7 text-xs", className)}
        />
    )
}

function BetweenDateValue({ entry, onChange, className }: {
    entry: FilterEntry
    onChange: (entry: FilterEntry) => void
    className?: string
}) {
    const range = filterRangeSchema.safeParse(entry.value).data ?? {}
    const fromDate = typeof range.from === "string" && range.from ? parseISO(range.from) : undefined
    const toDate = typeof range.to === "string" && range.to ? parseISO(range.to) : undefined
    return (
        <div className="flex items-center gap-1">
            <DatePicker
                value={fromDate}
                onChange={(d) => onChange(setValue(entry, { ...range, from: d ? formatLocalYYYYMMDD(d) : undefined }))}
                className={cn("h-7 text-xs flex-1", className)}
            />
            <span className="text-[10px] text-muted-foreground shrink-0">—</span>
            <DatePicker
                value={toDate}
                onChange={(d) => onChange(setValue(entry, { ...range, to: d ? formatLocalYYYYMMDD(d) : undefined }))}
                className={cn("h-7 text-xs flex-1", className)}
            />
        </div>
    )
}

function ReferenceSingle({ field, entry, onChange, className }: {
    field: FilterFieldMeta
    entry: FilterEntry
    onChange: (entry: FilterEntry) => void
    className?: string
}) {
    const ref = filterReferenceSchema.safeParse(entry.value).data
    // Where only a group holds others, only a group is offered; elsewhere any item may be one.
    const groups = isGroupOperator(entry.operator) && !!field.refHierarchy?.folderParentOnly
    return (
        <ReferenceField
            key={groups ? "group" : "item"}
            value={ref?.id ?? ""}
            displayName={ref?.name ?? ""}
            apiEndpoint={field.refEndpoint ?? ""}
            filter={groups ? FOLDERS_ONLY : undefined}
            placeholder={groups ? "Выберите группу…" : shortFieldLabel(field)}
            compact
            className={className}
            onChange={(id, name) => onChange(setValue(entry, id ? { id, name } : undefined))}
        />
    )
}

function ReferenceList({ field, entry, onChange, className }: {
    field: FilterFieldMeta
    entry: FilterEntry
    onChange: (entry: FilterEntry) => void
    className?: string
}) {
    const items: ReferenceOption[] = filterReferenceSchema.array().safeParse(entry.value).data ?? []

    const addItem = (id: string, name: string) => {
        if (!id || items.some((i) => i.id === id)) return
        onChange(setValue(entry, [...items, { id, name }]))
    }

    const removeItem = (id: string) => {
        const next = items.filter((i) => i.id !== id)
        onChange(setValue(entry, next.length > 0 ? next : undefined))
    }

    return (
        <div className="flex flex-col gap-1">
            {items.map((item) => (
                <div key={item.id} className={cn("flex items-center gap-1 rounded border bg-muted/40 px-1.5 py-0.5", className)}>
                    <span className="text-[10px] truncate flex-1">{item.name || item.id.slice(0, 8)}</span>
                    <Button
                        variant="ghost"
                        size="icon"
                        className="h-3.5 w-3.5 shrink-0 text-muted-foreground/50 hover:text-destructive"
                        onClick={() => removeItem(item.id)}
                    >
                        <X className="h-2.5 w-2.5" />
                    </Button>
                </div>
            ))}
            <ReferenceField
                value=""
                apiEndpoint={field.refEndpoint ?? ""}
                placeholder="Добавить…"
                compact
                onChange={(id, name) => { addItem(id, name) }}
            />
        </div>
    )
}

function EnumValue({ field, entry, onChange, className }: {
    field: FilterFieldMeta
    entry: FilterEntry
    onChange: (entry: FilterEntry) => void
    className?: string
}) {
    if (!field.enumValues || field.enumValues.length === 0) {
        return <StringValue field={field} entry={entry} onChange={onChange} className={className} />
    }
    const valStr = typeof entry.value === "string" ? entry.value : "null"
    return (
        <Select
            value={valStr}
            onValueChange={(val) => onChange(setValue(entry, val === "null" ? undefined : val))}
        >
            <SelectTrigger aria-label={field.label} className={cn("h-7 text-xs", className)}>
                <SelectValue placeholder="Не выбрано" />
            </SelectTrigger>
            <SelectContent>
                <SelectItem value="null" className="text-xs text-muted-foreground">Не выбрано</SelectItem>
                {field.enumValues.map((ev) => (
                    <SelectItem key={ev.value} value={ev.value} className="text-xs">
                        {ev.label}
                    </SelectItem>
                ))}
            </SelectContent>
        </Select>
    )
}

export function FilterValueControl({
    field,
    entry,
    onChange,
    className,
    autoFocus,
}: FilterValueControlProps) {
    const op = entry.operator
    if (isNullaryOperator(op)) {
        return (
            <div className="text-[10px] italic text-muted-foreground/60 pl-0.5">
                {op === "null" ? "Поле не заполнено" : "Поле заполнено"}
            </div>
        )
    }

    const list = isListOperator(op)
    const between = isBetweenOperator(op)

    if (field.fieldType === "boolean") {
        return <BooleanValue entry={entry} onChange={onChange} className={className} />
    }
    if (field.fieldType === "string") {
        return <StringValue field={field} entry={entry} onChange={onChange} className={className} autoFocus={autoFocus} />
    }
    if (field.fieldType === "number" || field.fieldType === "money") {
        const error = exactFilterEntryError(field, entry)
        return <div className="grid gap-1">
            {between
                ? <BetweenNumberValue field={field} entry={entry} onChange={onChange} className={className} />
                : <NumberValue field={field} entry={entry} onChange={onChange} className={className} autoFocus={autoFocus} />}
            {field.fieldType === "money" && <p className="text-xs text-muted-foreground">В минимальных единицах валюты: например, 100 копеек = 1 рубль.</p>}
            {error && <p role="alert" className="text-xs text-destructive">{error}</p>}
        </div>
    }
    if (field.fieldType === "date") {
        return between
            ? <BetweenDateValue entry={entry} onChange={onChange} className={className} />
            : <DateValue entry={entry} onChange={onChange} className={className} />
    }
    if (field.fieldType === "typed_ref") {
        return <TypedFilter key={list ? "list" : "one"} field={field} entry={entry} onChange={onChange} />
    }
    if (field.fieldType === "reference") {
        return list
            ? <ReferenceList field={field} entry={entry} onChange={onChange} className={className} />
            : <ReferenceSingle field={field} entry={entry} onChange={onChange} className={className} />
    }
    if (field.fieldType === "enum") {
        return list
            ? <StringValue field={field} entry={entry} onChange={onChange} className={className} autoFocus={autoFocus} />
            : <EnumValue field={field} entry={entry} onChange={onChange} className={className} />
    }
    return <StringValue field={field} entry={entry} onChange={onChange} className={className} autoFocus={autoFocus} />
}

function TypedFilter({ field, entry, onChange }: FilterValueControlProps) {
    const options = field.allowedRefTypes ?? []
    const [pending, setPending] = useState("")
    const list = isListOperator(entry.operator)
    const pairs = pairSchema.array().safeParse(entry.value).data ?? []
    const pair = pairSchema.safeParse(entry.value).data
    const { presentation } = useResolvedRef(pair)
    const selected =
        pair?.refType ??
        (typeof entry.value === "string" ? entry.value : options.length === 1 ? options[0].name : pending)
    const target = options.find(option => option.name === selected)
    const change = (value: FilterValue) => onChange(setValue(entry, value))
    if (!options.length) return <span role="alert">Не заданы допустимые типы ссылки</span>
    return (
        <div className="flex flex-col gap-1">
            {list &&
                pairs.map((ref, index) => (
                    <PairChip
                        key={ref.refType + ref.refId}
                        pair={ref}
                        label={options.find(o => o.name === ref.refType)?.label ?? ref.refType}
                        remove={() => change(pairs.filter((_, i) => i !== index))}
                    />
                ))}
            {options.length > 1 && (
                <Select
                    value={selected}
                    onValueChange={name => {
                        setPending(name)
                        if (!list) change(selectTypedFilter(name))
                    }}
                >
                    <SelectTrigger aria-label="Вид объекта" className="w-full text-xs">
                        <SelectValue placeholder="Выберите вид" />
                    </SelectTrigger>
                    <SelectContent>
                        {options.map(o => (
                            <SelectItem key={o.name} value={o.name}>
                                {o.label}
                            </SelectItem>
                        ))}
                    </SelectContent>
                </Select>
            )}
            {target && (
                <ReferenceField
                    key={target.name}
                    compact
                    apiEndpoint={"/" + target.category + "/" + target.route}
                    value={pair?.refId ?? ""}
                    displayName={pair ? typedFilterLabel(target.label, presentation) : undefined}
                    placeholder={list ? "Добавить объект" : "Любой объект вида"}
                    onChange={id => {
                        if (!id) {
                            if (!list) {
                                setPending("")
                                change(undefined)
                            }
                            return
                        }
                        const next = { refType: target.name, refId: id }
                        if (!list) change(selectTypedFilter(target.name, id))
                        else if (!pairs.some(p => p.refType === next.refType && p.refId === id))
                            change([...pairs, next])
                    }}
                />
            )}
            {!list && target && !pair && (
                <Button
                    size="sm"
                    variant="ghost"
                    onClick={() => {
                        setPending("")
                        change(entry.value ? undefined : target.name)
                    }}
                >
                    {entry.value ? "Очистить" : "Любой объект вида"}
                </Button>
            )}
        </div>
    )
}

function PairChip({
    pair,
    label,
    remove,
}: {
    pair: { refType: string; refId: string }
    label: string
    remove: () => void
}) {
    const { presentation } = useResolvedRef(pair)
    return (
        <Button variant="secondary" size="sm" onClick={remove}>
            {typedFilterLabel(label, presentation)}
            <X />
        </Button>
    )
}
