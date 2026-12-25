import { toast, type ExternalToast } from "sonner"

/**
 * What a notification about an error has and the other ones do not: it stays
 * long enough to read a sentence or two, and its button closes it sooner. The
 * button takes the pointer also over a modal dialog, which switches the
 * pointer off for the rest of the page.
 */
export const ERROR_TOAST = {
    duration: 6000,
    closeButton: true,
    classNames: { closeButton: "pointer-events-auto" },
} satisfies ExternalToast

const showError = toast.error

/**
 * sonner has one set of options for every type, so the errors get theirs here,
 * for every `toast.error` of the application. A call's own options win. An
 * error that replaces a shown notification (`id`) keeps the time of that one:
 * the failure of a long operation stays until it is dismissed.
 */
toast.error = (message, data) => {
    const { duration, ...options } = ERROR_TOAST
    return showError(message, { ...options, ...(data?.id === undefined && { duration }), ...data })
}
