"use client"

import { Button } from "@/components/ui/button"
import { ReferenceField } from "./reference-field"
import { resolveRefEndpoint } from "@/lib/reference-endpoint"
import { X } from "lucide-react"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { cn } from "@/lib/utils"
import { useMetadataStore } from "@/stores/useMetadataStore"

interface EntityPickerProps {
  /** Currently selected entity type key (e.g. "goods_receipt") */
  entityType: string
  /** Currently selected entity ID */
  entityId: string
  /** Human-readable display name (auto-resolved; pass for initial state) */
  displayName?: string
  /** Callback when user selects/clears */
  onChange: (entityType: string, entityId: string, displayName: string) => void
  /** Placeholder for collapsed state */
  placeholder?: string
  /** Additional CSS classes */
  className?: string
}

export function EntityPicker({
  entityType,
  entityId,
  displayName,
  onChange,
  placeholder = "Выберите объект…",
  className,
}: EntityPickerProps) {
  const entities = useMetadataStore((s) => s.entities)
  const selected = entities.find(e => e.key === entityType)
  const endpoint = selected && (selected.type === "catalog" || selected.type === "document")
    ? resolveRefEndpoint(selected.key) : null

  return (
    <div className={cn("flex items-center gap-2 min-w-0", className)}>
      <Select value={entityType} onValueChange={type => onChange(type, "", "")}>
        <SelectTrigger aria-label="Тип объекта" className="min-w-0">
          <SelectValue placeholder={placeholder} />
        </SelectTrigger>
        <SelectContent>
          {entities.map(e => (
            <SelectItem key={e.key} value={e.key}>{e.presentation.singular}</SelectItem>
          ))}
        </SelectContent>
      </Select>
      {endpoint && (
        <ReferenceField
          key={entityType}
          apiEndpoint={endpoint}
          value={entityId}
          displayName={displayName}
          placeholder="Выберите запись…"
          onChange={(id, name) => onChange(entityType, id, name)}
        />
      )}
      {entityType && (
        <Button type="button" variant="ghost" size="icon" aria-label="Очистить фильтр объекта" onClick={() => onChange("", "", "")}>
          <X className="size-4" />
        </Button>
      )}
    </div>
  )
}
