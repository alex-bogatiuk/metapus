import type { TableScrollAnchor, TableViewportHandle } from "@/components/shared/data-table"
import { createTabStateKey, useTabStateStore } from "@/stores/useTabStateStore"
import { usePathname } from "next/navigation"
import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react"

export interface SavedScrollPosition {
  scrollTop: number
  anchor?: TableScrollAnchor
}

const SCROLL_KEY = createTabStateKey<SavedScrollPosition>("scrollAnchor")

interface UseScrollRestoreOptions {
  /** Optional table handle providing row-based anchor capture and offset resolution. */
  viewportHandleRef?: RefObject<TableViewportHandle | null>
  /** When false, wait until cached items are mounted before restoring. */
  ready?: boolean
}

/**
 * Restores and saves scroll position (with row anchor when available) for list
 * pages on tab switch.
 *
 * Returns `true` while an initial scroll restore is pending so boundary
 * pagination (`loadPrev`) does not fire at `scrollTop = 0` before restoration.
 */
export function useScrollRestore(
  containerRef: RefObject<HTMLElement | null>,
  options: UseScrollRestoreOptions = {},
): boolean {
  const { viewportHandleRef, ready = true } = options
  const pathname = usePathname()

  const [restoring, setRestoring] = useState<boolean>(() => {
    const saved = useTabStateStore.getState().get(pathname, SCROLL_KEY)
    return Boolean(saved && (saved.scrollTop > 0 || saved.anchor))
  })
  const latestPositionRef = useRef<SavedScrollPosition | null>(null)

  // Restore saved scroll position as soon as the viewport and content are ready.
  useLayoutEffect(() => {
    if (!restoring || !ready) return
    const el = containerRef.current
    if (!el) return

    const saved = useTabStateStore.getState().get(pathname, SCROLL_KEY)
    const apply = () => {
      if (!saved || (saved.scrollTop <= 0 && !saved.anchor)) return
      const viewport = el.querySelector<HTMLElement>("[data-radix-scroll-area-viewport]") ?? el
      const resolved = saved.anchor ? viewportHandleRef?.current?.resolveAnchorTop(saved.anchor) : null
      const targetTop = resolved ?? saved.scrollTop
      viewport.scrollTop = targetTop
      latestPositionRef.current = {
        scrollTop: viewport.scrollTop,
        anchor: viewportHandleRef?.current?.getAnchor() ?? saved.anchor,
      }
    }

    apply()
    const frame = requestAnimationFrame(() => {
      apply()
      setRestoring(false)
    })
    return () => cancelAnimationFrame(frame)
  }, [pathname, containerRef, viewportHandleRef, ready, restoring])

  // Continuously capture scroll position + row anchor so tab unmount cleanup
  // does not depend on child-before-parent cleanup order.
  useEffect(() => {
    const el = containerRef.current
    if (!el) return
    const viewport = el.querySelector<HTMLElement>("[data-radix-scroll-area-viewport]") ?? el

    const capture = () => {
      const anchor = viewportHandleRef?.current?.getAnchor() ?? undefined
      latestPositionRef.current = { scrollTop: viewport.scrollTop, anchor }
    }
    viewport.addEventListener("scroll", capture, { passive: true })

    return () => {
      viewport.removeEventListener("scroll", capture)
      const saved = latestPositionRef.current ?? { scrollTop: viewport.scrollTop }
      useTabStateStore.getState().set(pathname, SCROLL_KEY, saved)
    }
  }, [pathname, containerRef, viewportHandleRef])

  return restoring
}
