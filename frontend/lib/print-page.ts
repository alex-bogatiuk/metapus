import { assertCurrentSession, getSessionGeneration, onScopeReset } from "@/lib/auth-scope"

/**
 * Prints a self-contained HTML page from the server. It loads in a sandboxed
 * iframe without scripts, not document.write: user data in print templates
 * cannot run. The frame stays invisible, since only the print dialog shows it,
 * and leaves once printing ends.
 */
export function printPage(html: string): void {
  const generation = getSessionGeneration()
  const iframe = document.createElement("iframe")
  iframe.title = "Печатная форма"
  iframe.style.cssText = "position: fixed; width: 0; height: 0; border: 0; visibility: hidden"
  iframe.setAttribute("sandbox", "allow-same-origin allow-modals")
  iframe.srcdoc = html
  document.body.appendChild(iframe)

  let disposeReset = () => {}
  const cleanup = () => {
    iframe.remove()
    window.removeEventListener("focus", cleanup)
    disposeReset()
  }
  disposeReset = onScopeReset(cleanup)
  iframe.onload = () => {
    assertCurrentSession(generation)
    const frame = iframe.contentWindow
    if (!frame) return cleanup()
    frame.addEventListener("afterprint", cleanup, { once: true })
    // Browsers that skip afterprint still hand focus back to the page.
    window.addEventListener("focus", cleanup)
    frame.print()
  }
}
