"use client"

import { useCallback, useEffect, type MouseEvent as ReactMouseEvent } from "react"
import { useUserPrefsStore } from "@/stores/useUserPrefsStore"

/**
 * A press this soon after the release before it is a worn button bouncing, not
 * a finger: a bouncing mouse gave 8-21 ms. Counted from the release, because
 * the time between the presses themselves (28-88 ms) is near a quick double click.
 * A mouse with a double-click button may be as fast, so a person can turn this off.
 */
const BOUNCE_MS = 30

const isCheckbox = (target: EventTarget) => target instanceof Element && target.getAttribute("role") === "checkbox"

// The current click sequence, one for the page: there is one pointer.
/** What its first press went through, from the target up. Taken at the press: a re-render between the clicks may replace the cell, not the row. */
let firstPath: EventTarget[] = []
/** Presses made by a person, without the bounces. */
let presses = 0
let lastBounced = false
let releasedAt = -Infinity
/** The `dblclick` sent in place of the one the browser did not send. */
let resent: Event | null = null
let browserSentDoubleClick = false

function onMouseDown(event: MouseEvent) {
    browserSentDoubleClick = false
    if (event.detail <= 1) {
        firstPath = event.composedPath()
        presses = 1
        lastBounced = false
        return
    }
    lastBounced = event.timeStamp - releasedAt < BOUNCE_MS
        && (useUserPrefsStore.getState().interface.ignoreMouseBounce ?? true)
    if (!lastBounced) presses++
}

function onMouseUp(event: MouseEvent) {
    releasedAt = event.timeStamp
}

function onDoubleClick(event: MouseEvent) {
    if (event !== resent) browserSentDoubleClick = true
}

/**
 * The browser sends `dblclick` with the second press it counts. When that was a
 * bounce, the person's second press is the third one and brings none, so a
 * bouncing mouse could hardly open anything: send it here.
 */
function onClick(event: MouseEvent) {
    if (event.detail <= 2 || presses !== 2 || lastBounced) return
    // After the click is handled, which is when the browser sends its own.
    setTimeout(() => {
        if (browserSentDoubleClick) return
        const { target } = event
        const element = target instanceof Element && target.isConnected
            ? target
            : document.elementFromPoint(event.clientX, event.clientY)
        resent = new MouseEvent("dblclick", event)
        element?.dispatchEvent(resent)
        resent = null
    })
}

// The click that activates a window may not reach the page, which then
// gets the second one alone: a press made before leaving is not its first.
function onBlur() {
    firstPath = []
    presses = 0
}

let users = 0

function watchPresses() {
    if (users++ === 0) {
        window.addEventListener("mousedown", onMouseDown, true)
        window.addEventListener("mouseup", onMouseUp, true)
        window.addEventListener("click", onClick, true)
        window.addEventListener("dblclick", onDoubleClick, true)
        window.addEventListener("blur", onBlur)
    }
    return () => {
        if (--users > 0) return
        window.removeEventListener("mousedown", onMouseDown, true)
        window.removeEventListener("mouseup", onMouseUp, true)
        window.removeEventListener("click", onClick, true)
        window.removeEventListener("dblclick", onDoubleClick, true)
        window.removeEventListener("blur", onBlur)
        onBlur()
    }
}

/**
 * Tells whether a `dblclick` is two presses of a person on the element that handles it.
 *
 * The system counts clicks by time and pointer position alone, and the browser
 * sends `dblclick` to whatever took the second one. So a single click on a
 * record looks like a double one right after a click on something else: the
 * list scrolled under the pointer, a menu closed over it, the pointer crossed
 * the border of two rows. A worn mouse button also sends one press as two.
 * Ticking and clearing a checkbox is not opening either.
 *
 * @param identity Attribute that names the element, for one that a re-render
 * may replace between the clicks: elements with the same value are the same.
 *
 * @example
 * const isDoubleClick = useSameTargetDoubleClick()
 * <tr onDoubleClick={(event) => { if (isDoubleClick(event)) open(item) }}>
 */
export function useSameTargetDoubleClick(identity?: string): (event: ReactMouseEvent) => boolean {
    useEffect(watchPresses, [])

    return useCallback((event) => {
        if (event.nativeEvent !== resent && (lastBounced || presses % 2 !== 0)) return false
        const target = event.currentTarget
        const name = identity ? target.getAttribute(identity) : null
        const isSame = (first: EventTarget) => first === target
            || (identity !== undefined && name !== null && first instanceof Element && first.getAttribute(identity) === name)
        return firstPath.some(isSame)
            && !firstPath.some(isCheckbox)
            && !event.nativeEvent.composedPath().some(isCheckbox)
    }, [identity])
}
