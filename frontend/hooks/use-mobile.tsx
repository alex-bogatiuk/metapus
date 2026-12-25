import * as React from "react"

function useMediaQuery(query: string) {
    const subscribe = React.useCallback((onChange: () => void) => {
        const mql = window.matchMedia(query)
        mql.addEventListener("change", onChange)
        return () => mql.removeEventListener("change", onChange)
    }, [query])
    return React.useSyncExternalStore(subscribe, () => window.matchMedia(query).matches, () => false)
}

/** A phone or a window as narrow; known from the first render in the browser. */
export function useIsMobile() {
    return useMediaQuery("(max-width: 767px)")
}

/** A window where a list keeps 700px beside the menu and a pinned section panel: its commands and search fit. */
export function useHasRoomForPanel(menuExpanded: boolean) {
    return useMediaQuery(menuExpanded ? "(min-width: 1280px)" : "(min-width: 1100px)")
}
