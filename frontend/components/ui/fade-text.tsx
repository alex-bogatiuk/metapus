"use client"

import * as React from "react"
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip"
import { cn } from "@/lib/utils"

/** Tracks whether the element's text is wider than its box, so only clipped text fades. */
function useOverflowFlag<E extends HTMLElement>(measureKey: string) {
  const ref = React.useRef<E>(null)
  const [overflow, setOverflow] = React.useState(false)
  React.useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const measure = () => setOverflow(el.scrollWidth > el.clientWidth + 1)
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(el)
    // Web fonts can land after the first measure and change the text width.
    let alive = true
    void document.fonts?.ready.then(() => { if (alive) measure() })
    return () => {
      alive = false
      observer.disconnect()
    }
  }, [measureKey])
  return [ref, overflow] as const
}

/**
 * Starts and ends unnoticeably, with most of the fall near the end: a letter
 * stays readable for longer than under an even gradient, and no edge is seen.
 */
const FADE =
  "data-[overflow=true]:[--fade:linear-gradient(to_right,#000_calc(100%_-_1.75rem),rgb(0_0_0/0.93)_calc(100%_-_1.3rem),rgb(0_0_0/0.72)_calc(100%_-_0.9rem),rgb(0_0_0/0.42)_calc(100%_-_0.55rem),rgb(0_0_0/0.14)_calc(100%_-_0.25rem),transparent)] " +
  "data-[overflow=true]:[-webkit-mask-image:var(--fade)] data-[overflow=true]:[mask-image:var(--fade)]"

interface FadeTextProps extends React.HTMLAttributes<HTMLElement> {
  as?: "span" | "h2"
  /** The text itself, when `children` is more than a string. */
  text?: string
  /** The text turns heavier when active, which widens it without resizing the box. */
  active?: boolean
}

/**
 * One line of text that dissolves at its end when it does not fit, instead of
 * ending in an ellipsis. For navigation: tabs, the sidebar and its panels.
 */
export function FadeText({ as = "span", text, active = false, className, children, ...props }: FadeTextProps) {
  const content = text ?? (typeof children === "string" ? children : "")
  const [ref, overflow] = useOverflowFlag<HTMLHeadingElement>(`${active ? 1 : 0}${content}`)
  const Comp = as as "h2"
  return (
    <Comp
      ref={ref}
      data-overflow={overflow ? "true" : undefined}
      className={cn(
        // !text-clip: sidebar buttons put an ellipsis on their last span.
        "min-w-0 overflow-hidden whitespace-nowrap !text-clip",
        FADE,
        className,
      )}
      {...props}
    >
      {children}
    </Comp>
  )
}

interface ClippedTextTooltipProps {
  /** One element, the whole row: hovering or focusing any part of it shows the hint. */
  children: React.ReactElement
  side?: React.ComponentProps<typeof TooltipContent>["side"]
  /** Shown at once whether or not anything is clipped, as for an icon without its label. */
  label?: React.ComponentProps<typeof TooltipContent>
}

/**
 * Hint with the full text of every FadeText inside the row that does not fit.
 * A row whose text fits shows nothing.
 */
export function ClippedTextTooltip({ children, side = "right", label }: ClippedTextTooltipProps) {
  const rowRef = React.useRef<HTMLButtonElement>(null)
  const [open, setOpen] = React.useState(false)
  const [clipped, setClipped] = React.useState<string[]>([])

  const handleOpenChange = (next: boolean) => {
    const row = rowRef.current
    // A closing menu gives focus back to its row; that is not a request for a hint.
    if (!next || !row?.matches(":hover, :focus-visible")) return setOpen(false)
    const texts = Array.from(row.querySelectorAll('[data-overflow="true"]'), (el) => el.textContent ?? "")
    setClipped(texts)
    setOpen(label !== undefined || texts.length > 0)
  }

  return (
    // A provider per row: a row that refuses to open must not cancel its neighbours' delay.
    <TooltipProvider delayDuration={label ? 0 : 400} disableHoverableContent>
      <Tooltip open={open} onOpenChange={handleOpenChange}>
        <TooltipTrigger asChild ref={rowRef}>{children}</TooltipTrigger>
        {label
          ? <TooltipContent side={side} align="center" {...label} />
          : (
            <TooltipContent side={side} align="center" className="max-w-xs">
              {clipped.map((text) => <p key={text}>{text}</p>)}
            </TooltipContent>
          )}
      </Tooltip>
    </TooltipProvider>
  )
}
