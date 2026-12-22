"use client"

import type { SettingValue } from "@/lib/schemas/settings"

/**
 * SettingsSectionRenderer — generic metadata-driven renderer for settings sections.
 *
 * Renders groups of fields from a SettingSectionDef definition.
 * Values and edits live in the tab's draft (useSettingsForm).
 * Includes a sticky save footer.
 *
 * Usage:
 *   <SettingsSectionRenderer section={sectionDef} />
 */

import { ReferenceField } from "@/components/shared/reference-field"
import { TimezonePicker } from "@/components/shared/timezone-picker"
import { Input } from "@/components/ui/input"
import { DatePicker } from "@/components/ui/date-picker"
import { Switch } from "@/components/ui/switch"
import { Button } from "@/components/ui/button"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Skeleton } from "@/components/ui/skeleton"
import { useSettingsForm } from "@/hooks/useSettingsForm"
import type { JsonValue } from "@/lib/json-value"
import type { SettingSectionDef, SettingFieldDef } from "@/lib/settings-registry"

interface SettingsSectionRendererProps {
  section: SettingSectionDef
}

export function SettingsSectionRenderer({ section }: SettingsSectionRendererProps) {
  const { loaded, conflict, loadError, saving, sectionValues, change, save, load } = useSettingsForm()

  if (!loaded) {
    if (!loadError) return <Skeleton className="h-24 w-full" aria-label="Загрузка настроек" />
    return (
      <Alert variant="destructive">
        <AlertTitle>Настройки не загружены</AlertTitle>
        <AlertDescription className="flex flex-col items-start gap-3">
          {loadError}
          <Button variant="outline" size="sm" onClick={() => void load()}>Повторить</Button>
        </AlertDescription>
      </Alert>
    )
  }

  const values = sectionValues(section.id)

  return (
    <div className="space-y-6">
      {conflict && (
        <Alert variant="destructive">
          <AlertTitle>Настройки изменил другой пользователь</AlertTitle>
          <AlertDescription className="flex flex-col items-start gap-3">
            Ваши правки пока на экране, но сохранить их нельзя. Загрузите новые настройки и внесите правки заново.
            <Button variant="outline" size="sm" onClick={() => void load(true)}>Загрузить без моих правок</Button>
          </AlertDescription>
        </Alert>
      )}
      {section.groups.map((group, gi) => (
        <div key={gi} className="space-y-4">
          <h3 className="text-sm font-semibold text-foreground">
            {group.label}
          </h3>
          <div className="space-y-3">
            {group.fields.map((field) => (
              <FieldRow
                key={field.key}
                field={field}
                value={values[field.key]}
                onChange={(key, value) => change(section.id, key, value)}
              />
            ))}
          </div>
        </div>
      ))}

      {/* Spacer */}
      <div className="h-16" />

      {/* Sticky Save footer */}
      <div data-material="workspace" className="sticky bottom-0 -mx-6 flex flex-wrap items-center gap-x-3 gap-y-2 border-t px-6 py-3">
        <Button onClick={() => void save(section.id)} disabled={saving || conflict}>
          {saving ? "Сохранение…" : "Сохранить"}
        </Button>
        {section.saveHint && (
          <p className="text-xs text-muted-foreground">
            {section.saveHint}
          </p>
        )}
      </div>
    </div>
  )
}

// ── Field renderers ─────────────────────────────────────────────────────

interface FieldRowProps {
  field: SettingFieldDef
  value: JsonValue | undefined
  onChange: (key: string, value: SettingValue) => void
}

function FieldRow({ field, value, onChange }: FieldRowProps) {
  switch (field.type) {
    case "reference":
      return <div className="grid grid-cols-1 items-center gap-3 sm:grid-cols-[minmax(0,1fr)_280px]"><FieldLabel field={field} /><ReferenceField value={typeof value === "string" ? value : ""} apiEndpoint={field.apiEndpoint!} onChange={id => onChange(field.key, id || null)} /></div>

    case "timezone":
      return (
        <div className="grid grid-cols-1 items-start gap-3 sm:grid-cols-[minmax(0,1fr)_280px] sm:gap-4">
          <FieldLabel field={field} />
          <TimezonePicker
            value={typeof value === "string" ? value : ""}
            onChange={zone => onChange(field.key, zone)}
            aria-label={field.label}
          />
        </div>
      )

    case "switch":
      return (
        <div className="grid grid-cols-1 items-center gap-3 sm:grid-cols-[minmax(0,1fr)_280px] sm:gap-4">
          <FieldLabel field={field} />
          <div className="flex justify-end">
            <Switch
              checked={Boolean(value)}
              onCheckedChange={(v) => onChange(field.key, v)}
            />
          </div>
        </div>
      )

    case "select":
      return (
        <div className="grid grid-cols-1 items-center gap-3 sm:grid-cols-[minmax(0,1fr)_280px] sm:gap-4">
          <FieldLabel field={field} />
          <Select
            value={String(value ?? "")}
            onValueChange={(v) => onChange(field.key, v)}
          >
            <SelectTrigger className="h-9 text-sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {field.options?.map((opt) => (
                <SelectItem key={opt.value} value={opt.value}>
                  {opt.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      )

    case "number":
      return (
        <div className="grid grid-cols-1 items-center gap-3 sm:grid-cols-[minmax(0,1fr)_280px] sm:gap-4">
          <FieldLabel field={field} />
          <div className="flex items-center gap-2">
            <Input
              type="number"
              value={String(value ?? "")}
              onChange={(e) => onChange(field.key, Number(e.target.value))}
              min={field.min}
              max={field.max}
              step={field.step}
              className="h-9 text-sm tabular-nums"
            />
            {field.suffix && (
              <span className="text-xs text-muted-foreground shrink-0">
                {field.suffix}
              </span>
            )}
          </div>
        </div>
      )

    case "date":
      return (
        <div className="grid grid-cols-1 items-start gap-3 sm:grid-cols-[minmax(0,1fr)_280px] sm:gap-4">
          <FieldLabel field={field} />
          <div className="flex items-center gap-2">
            <DatePicker
              value={typeof value === "string" && value ? parseCalendarDay(value) : null}
              onChange={(date) => onChange(field.key, date ? formatCalendarDay(date) : "")}
              placeholder="Не задана"
              className="flex-1"
            />
            {typeof value === "string" && value && (
              <Button variant="ghost" size="sm" onClick={() => onChange(field.key, "")}>
                Снять
              </Button>
            )}
          </div>
        </div>
      )

    case "text":
      return (
        <div className="grid grid-cols-1 items-start gap-3 sm:grid-cols-[minmax(0,1fr)_280px] sm:gap-4">
          <FieldLabel field={field} />
          <Input
            value={String(value ?? "")}
            onChange={(e) => onChange(field.key, e.target.value)}
            className="h-9 text-sm"
          />
        </div>
      )
  }
}

function FieldLabel({ field }: { field: SettingFieldDef }) {
  return (
    <div>
      <p className="text-sm font-medium text-foreground">{field.label}</p>
      <p className="text-xs text-muted-foreground">{field.description}</p>
    </div>
  )
}

/** A YYYY-MM-DD day as a local date, so the picker shows that day. */
function parseCalendarDay(day: string): Date {
  const [year, month, date] = day.split("-").map(Number)
  return new Date(year, month - 1, date)
}

/** The picked local day as YYYY-MM-DD. */
function formatCalendarDay(date: Date): string {
  const pad = (n: number) => String(n).padStart(2, "0")
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`
}
