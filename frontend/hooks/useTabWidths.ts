import * as React from "react"
import { useIsMobile } from "@/hooks/use-mobile"
import { TAB_NARROWEST, TAB_NARROWEST_PHONE, tabWidths } from "@/lib/tab-widths"
import type { Tab } from "@/stores/useTabsStore"

/** Everything in a tab but its title: the paddings, the icon, the close button and the gaps, px. */
const TAB_FRAME = 60
/** Between tabs, px: `gap-0.5` of the strip. */
const TAB_GAP = 2
/** The size of the title, as in TabItem. */
const TITLE_SIZE = "13px"

let canvas: CanvasRenderingContext2D | null = null

/** Measured in the weight of the open tab and with room for the close button, so opening or pointing at a tab moves nothing. */
function neededWidth(tab: Tab, fontFamily: string) {
  canvas ??= document.createElement("canvas").getContext("2d")
  if (!canvas) return 0
  canvas.font = `500 ${TITLE_SIZE} ${fontFamily}`
  return Math.ceil(canvas.measureText(`${tab.isDirty ? "● " : ""}${tab.title}`).width) + TAB_FRAME
}

/**
 * The width of every tab by its id, once the strip is measured. `animated` is
 * false while the strip itself changes its size: the tabs follow it at once.
 */
export function useTabWidths(stripRef: React.RefObject<HTMLElement | null>, tabs: readonly Tab[], closingIds: readonly string[]) {
  const narrowest = useIsMobile() ? TAB_NARROWEST_PHONE : TAB_NARROWEST
  const [strip, setStrip] = React.useState<{ room: number; fontFamily: string; fonts: number }>()
  const [animated, setAnimated] = React.useState(false)

  React.useLayoutEffect(() => {
    const el = stripRef.current
    if (!el) return
    let timer: ReturnType<typeof setTimeout> | undefined
    const measure = (fonts = 0) => {
      const room = el.clientWidth
      const { fontFamily } = getComputedStyle(el)
      setStrip((prev) => prev?.room === room && !fonts ? prev : { room, fontFamily, fonts: (prev?.fonts ?? 0) + fonts })
      setAnimated(false)
      clearTimeout(timer)
      timer = setTimeout(() => setAnimated(true), 150)
    }
    measure()
    const observer = new ResizeObserver(() => measure())
    observer.observe(el)
    // A font that lands later changes the width of the titles.
    let alive = true
    void document.fonts?.ready.then(() => { if (alive) measure(1) })
    return () => {
      alive = false
      clearTimeout(timer)
      observer.disconnect()
    }
  }, [stripRef])

  const widths = React.useMemo(() => {
    if (!strip) return undefined
    const staying = tabs.filter((tab) => !closingIds.includes(tab.id))
    const fitted = tabWidths(
      staying.map((tab) => neededWidth(tab, strip.fontFamily)),
      strip.room - TAB_GAP * (staying.length - 1),
      narrowest,
    )
    return Object.fromEntries(staying.map((tab, i) => [tab.id, fitted[i]]))
  }, [strip, tabs, closingIds, narrowest])

  return { widths, narrowest, animated }
}
