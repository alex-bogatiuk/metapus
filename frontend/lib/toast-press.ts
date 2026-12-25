/**
 * A dialog closes when the user presses outside it. A notification lies over
 * the dialog, so a press on it, such as the one that closes an error, is not a
 * press outside: the dialog and what is typed in it stay.
 */
export function ignoreToastPress<E extends Event>(handler?: (event: E) => void) {
    return (event: E) => {
        if (event.target instanceof Element && event.target.closest("[data-sonner-toaster]")) {
            event.preventDefault()
            return
        }
        handler?.(event)
    }
}
