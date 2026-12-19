"use client"

import type { ConfigField } from "@/lib/automation-helpers"
import type { JsonObject, JsonValue } from "@/lib/json-value"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"

const emptyOption = "__empty_option__"

function displayValue(value: JsonValue | undefined): string {
  if (Array.isArray(value)) return value.join(", ")
  return value == null ? "" : String(value)
}

export function requiredFieldErrors(fields: ConfigField[], values: JsonObject): Record<string, string> {
  const errors: Record<string, string> = {}
  for (const field of fields) {
    if (field.required && !displayValue(values[field.key]).trim()) {
      errors[field.key] = "Заполните обязательное поле"
    }
  }
  return errors
}

export function updateConfigField(values: JsonObject, key: string, value: string): JsonObject {
  const next = { ...values }
  if (value === "") delete next[key]
  else next[key] = value
  return next
}

export function cleanConfigFields(fields: ConfigField[], values: JsonObject): JsonObject {
  const next = { ...values }
  for (const field of fields) {
    if (next[field.key] === "" || next[field.key] === null) delete next[field.key]
  }
  return next
}

interface ConfigFieldsProps {
  prefix: string
  fields: ConfigField[]
  values: JsonObject
  errors: Record<string, string>
  onChange: (key: string, value: string) => void
}

export function ConfigFields({ prefix, fields, values, errors, onChange }: ConfigFieldsProps) {
  if (fields.length === 0) return null
  return (
    <div className="space-y-3 rounded-md border p-3">
      {fields.map(field => {
        const id = `${prefix}-${field.key}`
        const value = displayValue(values[field.key])
        const error = errors[field.key]
        const describedBy = error ? `${id}-error` : undefined
        return (
          <div key={field.key} className="space-y-1.5">
            <Label htmlFor={id} className="text-sm">
              {field.label}
              {field.required && <span aria-hidden="true" className="text-destructive ml-0.5">*</span>}
            </Label>
            {field.type === "select" && field.options ? (
              <Select
                value={value || (field.options.some(option => option.value === "") ? emptyOption : "")}
                onValueChange={v => onChange(field.key, v === emptyOption ? "" : v)}
              >
                <SelectTrigger id={id} aria-required={field.required} aria-invalid={!!error} aria-describedby={describedBy}>
                  <SelectValue placeholder={field.placeholder} />
                </SelectTrigger>
                <SelectContent>
                  {field.options.map(option => (
                    <SelectItem key={option.value} value={option.value || emptyOption}>{option.label}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            ) : (
              <Input
                id={id}
                placeholder={field.placeholder}
                value={value}
                onChange={event => onChange(field.key, event.target.value)}
                type={field.type === "password" ? "password" : "text"}
                aria-required={field.required}
                aria-invalid={!!error}
                aria-describedby={describedBy}
              />
            )}
            {error && <p id={describedBy} className="text-xs text-destructive">{error}</p>}
          </div>
        )
      })}
    </div>
  )
}
