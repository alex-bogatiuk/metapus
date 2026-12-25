"use client"

import { endOfMonth, isBefore, isSameDay, startOfMonth } from "date-fns"
import { CalendarIcon, ChevronLeftIcon, ChevronRightIcon, XIcon } from "lucide-react"
import * as React from "react"

import { useUserPrefsStore } from "@/stores/useUserPrefsStore"

import { Button } from "@/components/ui/button"
import { DateInput } from "@/components/ui/date-input"
import { useIsMobile } from "@/hooks/use-mobile"
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover"
import { RELATIVE_PERIODS, relativePeriods, type RelativePeriod } from "@/lib/relative-period"
import { cn } from "@/lib/utils"

// ---------------------------------------------------------------------------
// Types
// ---------------------------------------------------------------------------

export interface DateRangeValue {
  from?: Date
  to?: Date
}

export interface AccountingPeriodPickerProps {
  /** Current selected period */
  value?: DateRangeValue
  /** Callback when the period is confirmed via "Select" button */
  onChange?: (value: DateRangeValue) => void
  /** The period the value's dates stand for today; the trigger names it. */
  preset?: RelativePeriod
  /** Takes a quick period by its meaning; without it onChange gets its dates. */
  onPreset?: (preset: RelativePeriod) => void
  /** Placeholder text shown on the trigger button when no dates are selected */
  placeholder?: string
  className?: string
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

const MONTH_LABELS = [
  "Янв", "Фев", "Мар",
  "Апр", "Май", "Июн",
  "Июл", "Авг", "Сен",
  "Окт", "Ноя", "Дек",
]

import { fmtDateStr, parseSmartDate, tryParse } from "@/lib/date-parser"
import { isImeComposing } from "@/lib/keyboard-utils"

/** Convert year + monthIndex to a comparable number (e.g. 2026*12 + 1 = 24313) */
function monthKey(year: number, monthIndex: number): number {
  return year * 12 + monthIndex
}

/** Get the month key from a Date */
function monthKeyFromDate(d: Date): number {
  return d.getFullYear() * 12 + d.getMonth()
}

type MonthRole = "start" | "end" | "middle" | "single" | null

/** Determine the role of a month cell in the current range selection */
function getMonthRole(
  year: number,
  monthIndex: number,
  from: Date | undefined,
  to: Date | undefined,
): MonthRole {
  if (!from) return null
  const cellKey = monthKey(year, monthIndex)
  const fromKey = monthKeyFromDate(from)

  if (!to) {
    // Only "from" is set (first click done, waiting for second)
    if (cellKey === fromKey) return "single"
    return null
  }

  const toKey = monthKeyFromDate(to)

  if (fromKey === toKey && cellKey === fromKey) return "single"
  if (cellKey === fromKey) return "start"
  if (cellKey === toKey) return "end"
  if (cellKey > fromKey && cellKey < toKey) return "middle"
  return null
}

// ---------------------------------------------------------------------------
// Sub-components
// ---------------------------------------------------------------------------

interface DateInputFieldProps {
  value: string
  onChange: (v: string) => void
  onClear: () => void
  placeholder?: string
  dateFormat: string
}

function DateInputField({ value, onChange, onClear, placeholder, dateFormat }: DateInputFieldProps) {
  // Local state for the input field to allow partial typing
  const [localValue, setLocalValue] = React.useState(value)

  // Sync with external value when it changes (e.g., cleared by parent or picked from grid)
  React.useEffect(() => {
    setLocalValue(value)
  }, [value])

  const handleCommit = () => {
    const rawDigits = localValue.replace(/\D/g, "")

    // If empty, just clear
    if (!rawDigits) {
      setLocalValue("")
      onChange("")
      return
    }

    // Try to smart parse
    const smartParsed = parseSmartDate(localValue, dateFormat)
    if (smartParsed) {
      setLocalValue(smartParsed)
      onChange(smartParsed)
    } else {
      // Invalid date -> revert to last known good value
      setLocalValue(value)
    }
  }

  const handleKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter" && !isImeComposing(e)) {
      e.preventDefault()
      handleCommit()
    }
  }

  return (
    <div className="relative flex items-center">
      <CalendarIcon className="absolute left-2.5 size-4 text-muted-foreground pointer-events-none" />
      <DateInput
        value={localValue}
        onChange={setLocalValue}
        dateFormat={dateFormat}
        onBlur={handleCommit}
        onKeyDown={handleKeyDown}
        placeholder={placeholder}
        className="pl-8 pr-8 w-[160px]"
      />
      {localValue && (
        <button
          type="button"
          onClick={() => {
            setLocalValue("")
            onClear()
          }}
          className="absolute right-2 text-muted-foreground hover:text-foreground transition-colors"
          aria-label="Очистить"
        >
          <XIcon className="size-4" />
        </button>
      )}
    </div>
  )
}

interface YearColumnProps {
  year: number
  draftFrom: Date | undefined
  draftTo: Date | undefined
  onMonthClick: (year: number, monthIndex: number) => void
  onPrevYear?: () => void
  onNextYear?: () => void
  isFirst?: boolean
  isLast?: boolean
}

function YearColumn({
  year,
  draftFrom,
  draftTo,
  onMonthClick,
  onPrevYear,
  onNextYear,
  isFirst,
  isLast,
}: YearColumnProps) {
  return (
    <div className="flex flex-col items-center gap-2">
      {/* Year header with navigation */}
      <div className="flex items-center justify-center w-full relative h-7">
        {isFirst && (
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-7 absolute left-0"
            onClick={onPrevYear}
          >
            <ChevronLeftIcon className="size-4" />
          </Button>
        )}
        <span className="text-sm font-semibold select-none">
          {year}
        </span>
        {isLast && (
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-7 absolute right-0"
            onClick={onNextYear}
          >
            <ChevronRightIcon className="size-4" />
          </Button>
        )}
      </div>

      {/* 4×3 month grid */}
      <div className="grid grid-cols-3 gap-0">
        {MONTH_LABELS.map((label, idx) => {
          const role = getMonthRole(year, idx, draftFrom, draftTo)
          const isEdge = role === "start" || role === "end" || role === "single"
          const isMiddle = role === "middle"

          return (
            <div
              key={idx}
              className={cn(
                "relative flex items-center justify-center",
                // Range background band behind the cell
                isMiddle && "bg-accent",
                role === "start" && "bg-gradient-to-l from-accent to-transparent",
                role === "end" && "bg-gradient-to-r from-accent to-transparent",
              )}
            >
              <button
                type="button"
                onClick={() => onMonthClick(year, idx)}
                className={cn(
                  "relative z-10 rounded-md px-2.5 py-1.5 text-sm font-normal transition-colors select-none w-full",
                  "hover:bg-accent hover:text-accent-foreground",
                  "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2",
                  isEdge
                    ? "bg-primary text-primary-foreground hover:bg-primary/90"
                    : isMiddle
                      ? "bg-accent text-accent-foreground rounded-none"
                      : "text-foreground"
                )}
              >
                {label}
              </button>
            </div>
          )
        })}
      </div>
    </div>
  )
}

// ---------------------------------------------------------------------------
// Main component
// ---------------------------------------------------------------------------

function AccountingPeriodPicker({
  value,
  onChange,
  preset,
  onPreset,
  placeholder,
  className,
}: AccountingPeriodPickerProps) {
  const [open, setOpen] = React.useState(false)
  // Three years side by side do not fit a phone.
  const isPhone = useIsMobile()

  // React hydration safety for persisted Zustand store
  const dateFormat = useUserPrefsStore((s) => s.interface.dateFormat) ?? "dd.MM.yyyy"

  // Draft string values for the inputs (only committed on "Выбрать")
  const [draftFromText, setDraftFromText] = React.useState("")
  const [draftToText, setDraftToText] = React.useState("")

  // The named period the draft still is: any date changed by hand makes it plain dates.
  const [keptPreset, setKeptPreset] = React.useState(preset)

  // Track range selection step: "start" = next click picks from, "end" = next click picks to
  const [rangeStep, setRangeStep] = React.useState<"start" | "end">("start")

  // Central year of the grid, the only one on a phone
  const currentYear = new Date().getFullYear()
  const [baseYear, setBaseYear] = React.useState(currentYear)

  // Sync draft from value when popover opens
  const resetDraft = React.useEffectEvent(() => {
      setKeptPreset(preset)
      setDraftFromText(fmtDateStr(value?.from, dateFormat))
      setDraftToText(fmtDateStr(value?.to, dateFormat))
      // If we already have a complete range, next click starts fresh
      setRangeStep(value?.from && value?.to ? "start" : value?.from ? "end" : "start")
      // Reset baseYear to current year (or year of selected "from" date)
      if (value?.from) {
        setBaseYear(value.from.getFullYear())
      } else {
        setBaseYear(currentYear)
      }
  })
  React.useEffect(() => {
    if (open) resetDraft()
  }, [open])

  // Derived parsed dates from draft text
  const draftFrom = tryParse(draftFromText, dateFormat)
  const draftTo = tryParse(draftToText, dateFormat)

  // Handlers
  const handleMonthClick = (year: number, monthIndex: number) => {
    const clickedStart = startOfMonth(new Date(year, monthIndex, 1))
    const clickedEnd = endOfMonth(new Date(year, monthIndex, 1))
    setKeptPreset(undefined)

    if (rangeStep === "start") {
      // First click: set "from", clear "to", move to step "end"
      setDraftFromText(fmtDateStr(clickedStart, dateFormat))
      setDraftToText("")
      setRangeStep("end")
    } else {
      // Second click: set "to"
      // If the clicked month is before the current "from", swap them
      if (draftFrom && isBefore(clickedStart, draftFrom)) {
        setDraftToText(fmtDateStr(endOfMonth(draftFrom), dateFormat))
        setDraftFromText(fmtDateStr(clickedStart, dateFormat))
      } else if (draftFrom && isSameDay(clickedStart, startOfMonth(draftFrom))) {
        // Same month clicked again — select just that one month
        setDraftToText(fmtDateStr(clickedEnd, dateFormat))
      } else {
        setDraftToText(fmtDateStr(clickedEnd, dateFormat))
      }
      setRangeStep("start")
    }
  }

  const handleClearPeriod = () => {
    setKeptPreset(undefined)
    setDraftFromText("")
    setDraftToText("")
    setRangeStep("start")
  }

  const handleConfirm = () => {
    if (!keptPreset) onChange?.({ from: draftFrom, to: draftTo })
    setOpen(false)
  }

  const handleCancel = () => {
    setOpen(false)
  }

  const handlePresetClick = (chosen: RelativePeriod) => {
    if (onPreset) {
      onPreset(chosen)
    } else {
      const [from, to] = RELATIVE_PERIODS[chosen].days(new Date())
      onChange?.({ from, to })
    }
    setOpen(false)
  }

  // Build trigger label
  const triggerLabel = React.useMemo(() => {
    if (preset && value?.from && value.to) {
      // The name tells the year.
      const day = (date: Date) => fmtDateStr(date, dateFormat.replace(/^y+\W|\Wy+$/, ""))
      const days = isSameDay(value.from, value.to) ? day(value.from) : `${day(value.from)} – ${day(value.to)}`
      return `${RELATIVE_PERIODS[preset].label}: ${days}`
    }
    if (value?.from && value?.to) {
      return `${fmtDateStr(value.from, dateFormat)} – ${fmtDateStr(value.to, dateFormat)}`
    }
    if (value?.from) return `с ${fmtDateStr(value.from, dateFormat)}`
    if (value?.to) return `по ${fmtDateStr(value.to, dateFormat)}`
    return placeholder ?? "Выберите период"
  }, [value, preset, placeholder, dateFormat])

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="outline"
          className={cn(
            "justify-start text-left font-normal",
            !value?.from && !value?.to && "text-muted-foreground",
            className
          )}
        >
          <CalendarIcon className="mr-2 size-4" />
          {triggerLabel}
        </Button>
      </PopoverTrigger>

      <PopoverContent
        className="w-auto max-w-[calc(100vw-1rem)] p-0"
        align="start"
        sideOffset={4}
        collisionPadding={8}
      >
        <div className="flex flex-col gap-4 p-4">
          {/* ── Top block: manual inputs + clear ── */}
          <div className="flex items-center gap-2 flex-wrap">
            <DateInputField
              value={draftFromText}
              onChange={(v) => { if (v !== draftFromText) setKeptPreset(undefined); setDraftFromText(v); setRangeStep("start") }}
              onClear={() => { setKeptPreset(undefined); setDraftFromText(""); setRangeStep("start") }}
              dateFormat={dateFormat}
            />
            <span className="text-muted-foreground text-sm select-none">–</span>
            <DateInputField
              value={draftToText}
              onChange={(v) => { if (v !== draftToText) setKeptPreset(undefined); setDraftToText(v); setRangeStep("start") }}
              onClear={() => { setKeptPreset(undefined); setDraftToText(""); setRangeStep("start") }}
              dateFormat={dateFormat}
            />
            <Button
              type="button"
              variant="link"
              size="sm"
              className="text-muted-foreground px-1"
              onClick={handleClearPeriod}
            >
              Очистить период
            </Button>
          </div>

          {/* ── Quick Presets ── */}
          <div className="flex flex-wrap gap-2">
            {relativePeriods.map((period) => (
              <Button
                key={period}
                type="button"
                variant={period === keptPreset ? "default" : "secondary"}
                size="sm"
                aria-pressed={onPreset && period === keptPreset}
                onClick={() => handlePresetClick(period)}
              >
                {RELATIVE_PERIODS[period].label}
              </Button>
            ))}
          </div>

          {/* ── Middle block: months by year ── */}
          <div className="border border-border rounded-md p-3">
            <div className={cn("grid gap-4", !isPhone && "grid-cols-3")}>
              {(isPhone ? [baseYear] : [baseYear - 1, baseYear, baseYear + 1]).map((year, idx, years) => (
                <YearColumn
                  key={year}
                  year={year}
                  draftFrom={draftFrom}
                  draftTo={draftTo}
                  onMonthClick={handleMonthClick}
                  onPrevYear={() => setBaseYear((y) => y - 1)}
                  onNextYear={() => setBaseYear((y) => y + 1)}
                  isFirst={idx === 0}
                  isLast={idx === years.length - 1}
                />
              ))}
            </div>
          </div>

          {/* ── Bottom block: actions ── */}
          <div className="flex items-center justify-end">
            <div className="flex items-center gap-2">
              <Button type="button" size="sm" onClick={handleConfirm}>
                Выбрать
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={handleCancel}
              >
                Отменить
              </Button>
            </div>
          </div>
        </div>
      </PopoverContent>
    </Popover>
  )
}

export { AccountingPeriodPicker }
