"use client"

import { useState } from "react"
import {
    Select,
    SelectContent,
    SelectGroup,
    SelectItem,
    SelectTrigger,
    SelectValue,
} from "@/components/ui/select"
import { ReferenceField } from "@/components/shared/reference-field"
import { Button } from "@/components/ui/button"
import { useMetadataStore } from "@/stores/useMetadataStore"
import { useResolvedRef } from "@/lib/ref-resolver"
import { cn } from "@/lib/utils"
import type { TypedRef } from "@/types/common"
import type { EntityMeta } from "@/types/metadata"

export interface CompoundReferenceFieldProps {
    /** Associates a visible label with the first control: the type selector, or the entity picker when only one type is allowed. */
    id?: string
    /** Current TypedRef value */
    value: TypedRef | null
    /** Called when user selects type + entity */
    onChange: (ref: TypedRef | null, presentation: string) => void
    /** Allowed entity types (from metadata field.allowedRefTypes). Required. */
    allowedRefTypes?: string[]
    /** Compact mode for table cells */
    compact?: boolean
    /** Disabled state */
    disabled?: boolean
    /** Placeholder for the type selector */
    placeholder?: string
}

/**
 * Derive API endpoint from EntityMeta.
 * Catalog: /catalog/{routePrefix}  |  Document: /document/{routePrefix}
 */
function deriveApiEndpoint(entity: EntityMeta): string {
    const prefix = entity.routePrefix ?? entity.key
    return entity.type === "catalog"
        ? `/catalog/${prefix}`
        : `/document/${prefix}`
}

export function CompoundReferenceField({
    id,
    value,
    onChange,
    allowedRefTypes,
    compact = false,
    disabled = false,
    placeholder = "Выберите тип…",
}: CompoundReferenceFieldProps) {
    const entities = useMetadataStore((s) => s.entities)
    const [pending, setPending] = useState("")
    const types = allowedRefTypes ?? []
    const selected = value?.refType || (types.length === 1 ? types[0] : pending)
    const availableTypes = entities.filter(entity => types.includes(entity.name))
    const target = availableTypes.find(entity => entity.name === selected)
    const apiEndpoint = target ? deriveApiEndpoint(target) : ""
    const { presentation: fullName, error, retry, loading } = useResolvedRef(value)
    // The name of a document begins with its type, which already stands beside it.
    const typeName = types.length > 1 && target?.type === "document" ? `${target.presentation.singular} ` : ""
    const presentation = typeName && fullName?.startsWith(typeName) ? fullName.slice(typeName.length) : fullName
    if (!types.length) return <span role="alert">Не заданы допустимые типы ссылки</span>
    const handleTypeChange = (next: string) => {
        if (next === selected) return
        setPending(next)
        if (value) onChange(null, "")
    }
    const handleEntityChange = (id: string, display: string) => {
        setPending(selected)
        onChange(id ? { refType: selected, refId: id } : null, display)
    }

    const height = compact ? "h-7" : "h-8"
    const textSize = compact ? "text-xs" : "text-sm"

    return (
        <div className={cn("flex gap-1 items-center w-full", compact && "gap-0.5")}>
            {/* Step 1: Type selector */}
            {types.length > 1 && <Select
                value={selected || undefined}
                onValueChange={handleTypeChange}
                disabled={disabled}
            >
                <SelectTrigger
                    id={id}
                    className={cn(
                        "shrink-0",
                        compact ? "w-2/5 max-w-[190px]" : "w-[160px]",
                        height,
                        textSize,
                    )}
                >
                    <SelectValue placeholder={placeholder} />
                </SelectTrigger>
                <SelectContent>
                    <SelectGroup>
                    {availableTypes.map((entity) => (
                        <SelectItem key={entity.name} value={entity.name} className="text-xs">
                            {entity.presentation.singular}
                        </SelectItem>
                    ))}
                    </SelectGroup>
                </SelectContent>
            </Select>}

            {/* Step 2: Entity picker (only when type is selected) */}
            {selected && !target && value ? <span>Объект недоступен</span> : selected && apiEndpoint ? (
                <div className="flex-1 min-w-0">
                    <ReferenceField
                        id={types.length === 1 ? id : undefined}
                        compact={compact}
                        key={selected}
                        value={value?.refId ?? ""}
                        displayName={presentation || undefined}
                        externalLoading={loading}
                        unavailable={Boolean(value && !loading && !presentation)}
                        onChange={handleEntityChange}
                        apiEndpoint={apiEndpoint}
                        placeholder="Выберите…"
                        disabled={disabled}
                    />
                    {error && (
                        <div role="status" className="flex items-center gap-1 text-xs text-destructive">
                            <span>{error.message}</span>
                            <Button type="button" variant="ghost" size="sm" onClick={retry} disabled={loading}>
                                Повторить
                            </Button>
                        </div>
                    )}
                </div>
            ) : (
                <div
                    className={cn(
                        "flex-1 min-w-0 border rounded-md flex items-center px-3 text-muted-foreground",
                        height,
                        textSize,
                    )}
                >
                    <span className="truncate">Сначала выберите тип</span>
                </div>
            )}
        </div>
    )
}
