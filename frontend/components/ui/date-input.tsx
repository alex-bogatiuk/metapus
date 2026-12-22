import * as React from "react"

import { Input } from "@/components/ui/input"
import { dateMask, editDateText } from "@/lib/date-parser"
import { cn } from "@/lib/utils"

interface DateInputProps extends Omit<React.ComponentProps<typeof Input>, "value" | "onChange"> {
  value: string
  onChange: (text: string) => void
  dateFormat: string
}

/**
 * A date typed by a mask, as in 1C: with the focus in the field, what is left
 * to type stays in sight after the digits. The mask is only drawn, the value
 * holds what was typed.
 *
 * The mask lies over the whole parent, so that has to be positioned and hold
 * the input at its full width.
 */
export function DateInput({ value, onChange, dateFormat, placeholder, className, ...props }: DateInputProps) {
  const maskRef = React.useRef<HTMLSpanElement>(null)
  const mask = dateMask(dateFormat)

  const handleChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const input = e.target
    const next = editDateText(input.value, input.selectionStart ?? input.value.length, dateFormat)
    // Written here, or React puts the caret at the end once separators move.
    input.value = next.text
    input.setSelectionRange(next.caret, next.caret)
    onChange(next.text)
  }

  return (
    <>
      <Input
        inputMode="numeric"
        autoComplete="off"
        {...props}
        value={value}
        onChange={handleChange}
        // A field too narrow for the date scrolls; the mask goes with it.
        onScroll={(e) => { if (maskRef.current) maskRef.current.scrollLeft = e.currentTarget.scrollLeft }}
        placeholder={placeholder ?? mask}
        className={cn("peer font-mono text-sm focus:placeholder:text-transparent", className)}
      />
      <div
        aria-hidden
        data-date-mask
        className={cn("pointer-events-none absolute inset-0 hidden items-center border border-transparent px-2.5 font-mono text-sm text-muted-foreground peer-focus:flex", className)}
      >
        <span ref={maskRef} className="min-w-0 flex-1 overflow-hidden whitespace-pre">
          <span className="invisible">{value}</span>{mask.slice(value.length)}
        </span>
      </div>
    </>
  )
}
