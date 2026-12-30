"use client"

import { useCallback, useLayoutEffect, useRef, type RefObject } from "react"

/**
 * Motion of a form whose lines take the place of its requisites: the edge
 * between them moves, so the lines are seen to cover the block and to give it
 * back. The blocks marked data-covered inside the container close to nothing (or
 * open again); their content stands still, and the lines grow by exactly what
 * they free, their totals staying where they were.
 *
 * Call `remember` right before the state changes: it remembers what
 * is on screen, a motion in progress included, so pressing the button again
 * halfway turns the motion back from there. Nothing waits for it to end.
 */
const SETTLE: KeyframeAnimationOptions = { duration: 280, easing: "cubic-bezier(0.2, 0, 0, 1)" }

interface Seen {
    display: string
    box: Record<"height" | "marginTop" | "marginBottom" | "paddingTop" | "paddingBottom" | "opacity", string>
}

function look(element: HTMLElement, gap: string): Seen {
    const style = getComputedStyle(element)
    const { display, height, marginTop, marginBottom, paddingTop, paddingBottom, opacity } = style
    return display === "none"
        // The gap of the column goes together with the block. It dims, but stays
        // legible to the end: what is seen is that it is covered, not that it fades.
        ? { display, box: { height: "0px", marginTop: "0px", marginBottom: `-${gap}`, paddingTop: "0px", paddingBottom: "0px", opacity: "0.4" } }
        : { display, box: { height, marginTop, marginBottom, paddingTop, paddingBottom, opacity } }
}

/** Moves a block from what was seen to what is laid out; the result ends the motion at once. */
function play(element: HTMLElement, from: Seen, to: Seen, onEnd: () => void): () => void {
    const { style } = element
    // A block on its way out is still drawn, but takes neither focus nor clicks.
    if (to.display === "none") {
        style.display = from.display
        element.inert = true
    }
    style.overflow = "clip"
    style.flex = "none"
    const animation = element.animate([from.box, to.box], SETTLE)
    const stop = () => {
        animation.onfinish = null
        animation.cancel()
        style.display = style.overflow = style.flex = ""
        element.inert = false
        onEnd()
    }
    animation.onfinish = stop
    return stop
}

export function useCoverMotion<T extends HTMLElement>(covered: boolean): [container: RefObject<T | null>, remember: () => void] {
    const container = useRef<T>(null)
    const seen = useRef<Map<HTMLElement, Seen> | null>(null)
    const running = useRef(new Map<HTMLElement, () => void>())

    const remember = useCallback(() => {
        const root = container.current
        if (!root || matchMedia("(prefers-reduced-motion: reduce)").matches) return
        const gap = getComputedStyle(root).rowGap
        seen.current = new Map([...root.querySelectorAll<HTMLElement>("[data-covered]")].map((element) => [element, look(element, gap)]))
    }, [])

    useLayoutEffect(() => {
        const before = seen.current
        const root = container.current
        seen.current = null
        if (!before || !root) return
        const gap = getComputedStyle(root).rowGap
        for (const [element, from] of before) {
            running.current.get(element)?.()
            if (!element.isConnected) continue
            const to = look(element, gap)
            if (from.display === "none" && to.display === "none") continue
            const stop = play(element, from, to, () => running.current.delete(element))
            running.current.set(element, stop)
        }
    }, [covered])

    return [container, remember]
}
