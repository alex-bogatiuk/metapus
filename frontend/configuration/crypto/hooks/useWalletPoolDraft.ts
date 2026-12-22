import { useCallback } from "react"
import { usePathname } from "next/navigation"
import {
  draftAfterSave,
  editDraft,
  pruneDraft,
  toEditable,
  type EditablePolicy,
  type PoolDraft,
} from "@/configuration/crypto/lib/wallet-pool-draft"
import type { WalletPoolStateResponse as WalletPoolState } from "@/configuration/crypto/types/generated/http-contracts"
import { getSessionGeneration, isCurrentSession } from "@/lib/auth-scope"
import { createTabStateKey, useTabStateStore } from "@/stores/useTabStateStore"
import { useTabsStore } from "@/stores/useTabsStore"

interface PoolEntry {
  draft?: PoolDraft
  saving?: boolean
  /** The answer to the last save: a list read before it may arrive after it. */
  saved?: WalletPoolState
}

const poolsKey = createTabStateKey<Record<string, PoolEntry>>("walletPools")
const EMPTY: PoolEntry = {}

/**
 * The unsaved edits of one wallet pool, as a draft of the tab: they survive a
 * switch to another tab or section and go when the tab is closed.
 */
export function useWalletPoolDraft(loaded: WalletPoolState) {
  const tabId = usePathname()
  const generation = getSessionGeneration()
  const networkId = loaded.policy.networkId
  const entry = useTabStateStore((store) => store.get(tabId, poolsKey)?.[networkId]) ?? EMPTY

  const write = useCallback((change: (entry: PoolEntry) => PoolEntry) => {
    if (!isCurrentSession(generation)) return
    const store = useTabStateStore.getState()
    const pools = store.get(tabId, poolsKey) ?? {}
    const next = { ...pools, [networkId]: change(pools[networkId] ?? EMPTY) }
    store.set(tabId, poolsKey, next)
    useTabsStore.getState().setTabDirty(tabId, Object.values(next).some((pool) => pool.draft), "walletPools")
  }, [tabId, networkId, generation])

  const { draft, saving = false, saved } = entry
  const state = saved && saved.policy.version > loaded.policy.version ? saved : loaded

  return {
    state,
    form: draft?.form ?? toEditable(state.policy),
    isDirty: draft !== undefined,
    /** Someone else saved the pool after these edits were started. */
    conflict: draft !== undefined && !saving && draft.base.version !== state.policy.version,
    saving,
    edit: (patch: Partial<Omit<EditablePolicy, "version">>) => write((pool) => {
      const next = editDraft(pool.draft, state.policy, patch)
      // A value put back while it is being saved is an edit of what gets saved.
      return { ...pool, draft: pool.saving ? next : pruneDraft(next) }
    }),
    discard: () => write((pool) => ({ ...pool, draft: undefined })),
    /** Save the draft with the given request; fails as the request does. */
    save: async (request: (form: EditablePolicy) => Promise<WalletPoolState>) => {
      if (!draft) return null
      write((pool) => ({ ...pool, saving: true }))
      try {
        const updated = await request(draft.form)
        write((pool) => ({ draft: draftAfterSave(pool.draft, draft, updated.policy), saved: updated }))
        return updated
      } catch (error) {
        write((pool) => ({ ...pool, saving: false, draft: pruneDraft(pool.draft) }))
        throw error
      }
    },
  }
}
