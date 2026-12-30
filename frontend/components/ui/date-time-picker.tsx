"use client"

import * as React from "react"
import { ru } from "date-fns/locale"
import { Calendar as CalendarIcon, X } from "lucide-react"

import { cn } from "@/lib/utils"
import { useTenantTimezone } from "@/hooks/useTenantTimezone"
import {
  browserTimeZone,
  formatDateTimeInZone,
  fromZonedParts,
  validTimezone,
  zonedParts,
} from "@/lib/timezones"
import { Button } from "@/components/ui/button"
import { Calendar } from "@/components/ui/calendar"
import { Input } from "@/components/ui/input"
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover"

interface DateTimePickerProps {
  /** Associates a visible label with the trigger. */
  id?: string
  /** Currently selected date+time */
  value?: Date
  /** Called when user selects/changes date or time */
  onChange?: (date: Date | undefined) => void
  /** Explicit IANA timezone; defaults to the tenant's configured timezone. */
  timeZone?: string
  /** Placeholder text when no date selected */
  placeholder?: string
  /** Additional CSS classes for the trigger button */
  className?: string
  /** Disabled state */
  disabled?: boolean
}

/**
 * DateTimePicker — calendar + HH:mm time input.
 *
 * Displays and edits wall-clock date/time in the tenant's IANA timezone
 * (not the browser's local offset), so entering 00:00 on the 1st of a month
 * never shifts the document into the previous day or month when the browser
 * timezone differs from the tenant timezone.
 */
export function DateTimePicker({
  id,
  value,
  onChange,
  timeZone,
  placeholder = "Дата и время",
  className,
  disabled = false,
}: DateTimePickerProps) {
  const [open, setOpen] = React.useState(false)
  const tenantTimezone = useTenantTimezone()
  const rawTz = timeZone ?? tenantTimezone
  const activeTz = rawTz && validTimezone(rawTz) ? rawTz : undefined
  const localTz = browserTimeZone()
  const showZoneHint = Boolean(activeTz && localTz && activeTz !== localTz)

  const parts = React.useMemo(() => {
    if (!value) return undefined
    if (activeTz) return zonedParts(value, activeTz)
    return {
      year: value.getFullYear(),
      month: value.getMonth() + 1,
      day: value.getDate(),
      hour: value.getHours(),
      minute: value.getMinutes(),
      second: value.getSeconds(),
    }
  }, [value, activeTz])

  // Surrogate local-midnight Date representing the calendar day in activeTz so
  // react-day-picker highlights the exact tenant calendar day regardless of
  // browser timezone offset.
  const calendarDate = React.useMemo(
    () => (parts ? new Date(parts.year, parts.month - 1, parts.day) : undefined),
    [parts],
  )

  const hours = parts ? String(parts.hour).padStart(2, "0") : "00"
  const minutes = parts ? String(parts.minute).padStart(2, "0") : "00"

  const buildInstant = (year: number, month: number, day: number, hour: number, minute: number) =>
    activeTz
      ? fromZonedParts({ year, month, day, hour, minute, second: 0 }, activeTz)
      : new Date(year, month - 1, day, hour, minute, 0, 0)

  const handleDateSelect = (date: Date | undefined) => {
    if (!date) {
      onChange?.(undefined)
      return
    }
    const hour = parts?.hour ?? 0
    const minute = parts?.minute ?? 0
    onChange?.(buildInstant(date.getFullYear(), date.getMonth() + 1, date.getDate(), hour, minute))
  }

  const handleTimeChange = (type: "hours" | "minutes", raw: string) => {
    if (!parts) return
    const num = parseInt(raw, 10)
    if (isNaN(num)) return
    const nextHour = type === "hours" ? Math.min(23, Math.max(0, num)) : parts.hour
    const nextMinute = type === "minutes" ? Math.min(59, Math.max(0, num)) : parts.minute
    onChange?.(buildInstant(parts.year, parts.month, parts.day, nextHour, nextMinute))
  }

  const handleClear = (e: React.MouseEvent) => {
    e.stopPropagation()
    onChange?.(undefined)
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          id={id}
          // A label replaces the button text as its name; keep the value announced.
          aria-describedby={id ? `${id}-value` : undefined}
          variant="outline"
          disabled={disabled}
          data-empty={!value}
          className={cn(
            "data-[empty=true]:text-muted-foreground w-full justify-start text-left font-normal",
            className
          )}
        >
          <CalendarIcon className="mr-2 h-4 w-4 shrink-0" />
          {value ? (
            <span id={id ? `${id}-value` : undefined} className="truncate tabular-nums">
              {formatDateTimeInZone(value, activeTz, { shortYear: true, separator: " " })}
            </span>
          ) : (
            <span id={id ? `${id}-value` : undefined}>{placeholder}</span>
          )}
          {value && (
            <div
              role="button"
              tabIndex={0}
              className="ml-auto flex items-center justify-center p-0.5 rounded-sm hover:bg-muted/50 cursor-pointer"
              onClick={handleClear}
              onPointerDown={(e) => {
                // Prevent Radix PopoverTrigger from opening the popover
                e.preventDefault()
                e.stopPropagation()
                onChange?.(undefined)
              }}
              onKeyDown={(e) => {
                if (e.key === "Enter" || e.key === " ") {
                  e.stopPropagation()
                  onChange?.(undefined)
                }
              }}
            >
              <X className="h-3.5 w-3.5 shrink-0 text-muted-foreground/50 hover:text-destructive" />
            </div>
          )}
        </Button>
      </PopoverTrigger>
      <PopoverContent className="w-auto p-0" align="start">
        <Calendar
          mode="single"
          selected={calendarDate}
          defaultMonth={calendarDate}
          onSelect={handleDateSelect}
          locale={ru}
        />
        <div className="border-t px-3 py-2 flex items-center gap-2">
          <span className="text-xs text-muted-foreground shrink-0">Время:</span>
          <Input
            type="number"
            aria-label="Часы"
            min={0}
            max={23}
            value={hours}
            onChange={(e) => handleTimeChange("hours", e.target.value)}
            className="h-8 w-14 text-center text-sm tabular-nums [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none"
            disabled={!value}
          />
          <span className="text-sm font-medium">:</span>
          <Input
            type="number"
            aria-label="Минуты"
            min={0}
            max={59}
            value={minutes}
            onChange={(e) => handleTimeChange("minutes", e.target.value)}
            className="h-8 w-14 text-center text-sm tabular-nums [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none"
            disabled={!value}
          />
          {showZoneHint && (
            <span className="ml-auto text-xs text-muted-foreground shrink-0" title="Часовой пояс системы">
              {activeTz}
            </span>
          )}
        </div>
      </PopoverContent>
    </Popover>
  )
}
