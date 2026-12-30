import { onScopeReset } from "@/lib/auth-scope"

export const STEP_UP_EVENT = "metapus:step-up-required"

export interface StepUpEventDetail {
  actionCode: string
  resolve: () => void
  reject: (error: Error) => void
}

let upgradingSession = false

/**
 * Keeps a pending step-up promise alive across the synchronous auth-scope
 * transition caused by in-dialog MFA enrollment (which rotates sessionId
 * for the same principal before TOTP step-up confirmation completes).
 */
export function runWithSessionUpgrade<T>(fn: () => T): T {
  upgradingSession = true
  try {
    return fn()
  } finally {
    upgradingSession = false
  }
}

export function requestStepUp(actionCode: string): Promise<void> {
  if (typeof window === "undefined") {
    return Promise.reject(new Error("step-up is only available in the browser"))
  }

  return new Promise<void>((resolve, reject) => {
    const dispose = onScopeReset(() => {
      if (upgradingSession) return
      dispose()
      reject(new DOMException("Session scope changed", "AbortError"))
    })
    window.dispatchEvent(new CustomEvent<StepUpEventDetail>(STEP_UP_EVENT, {
      detail: { actionCode, resolve: () => { dispose(); resolve() }, reject: (error) => { dispose(); reject(error) } },
    }))
  })
}
