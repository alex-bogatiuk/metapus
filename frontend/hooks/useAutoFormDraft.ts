import { useCallback } from "react"
import { useTabStateStore, createTabStateKey } from "@/stores/useTabStateStore"
import { useTabsStore } from "@/stores/useTabsStore"
import { assertCurrentSession, getSessionGeneration } from "@/lib/auth-scope"
import { beginRead, editForm, emptyForm, receiveRead, receiveSave, saveTicket, type FormDraft, type ReadTicket, type SaveTicket } from "@/lib/form-draft"
import type { JsonObject, JsonValue } from "@/lib/json-value"

export const AUTO_FORM_STATE_KEY = createTabStateKey<FormDraft>("autoFormState")
const EMPTY_FORM = emptyForm()

export function useAutoFormDraft(tabId: string, restoreDraft: boolean) {
  const generation = getSessionGeneration()
  const state = useTabStateStore(store => restoreDraft ? store.get(tabId, AUTO_FORM_STATE_KEY) : undefined) ?? EMPTY_FORM
  const current = useCallback(() => {
    assertCurrentSession(generation)
    return useTabStateStore.getState().get(tabId, AUTO_FORM_STATE_KEY) ?? emptyForm()
  }, [tabId, generation])
  const apply = useCallback((next: FormDraft) => {
    assertCurrentSession(generation)
    useTabStateStore.getState().set(tabId, AUTO_FORM_STATE_KEY, next)
    useTabsStore.getState().setTabDirty(tabId, next.dirty)
    return next
  }, [generation, tabId])
  const edit = useCallback((name: string, value: JsonValue) => apply(editForm(current(), name, value)), [apply, current])
  const startRead = useCallback(() => {
    const [next, ticket] = beginRead(current())
    useTabStateStore.getState().set(tabId, AUTO_FORM_STATE_KEY, next)
    return ticket
  }, [current, tabId])
  const finishRead = useCallback((data: JsonObject, ticket: ReadTicket, discard = false) => apply(receiveRead(current(), data, ticket, discard)), [apply, current])
  const startSave = useCallback(() => saveTicket(current()), [current])
  const finishSave = useCallback((data: JsonObject, ticket: SaveTicket) => apply(receiveSave(current(), data, ticket)), [apply, current])
  return { state, edit, startRead, finishRead, startSave, finishSave, current }
}
