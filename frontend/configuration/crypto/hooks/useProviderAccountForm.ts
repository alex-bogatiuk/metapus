"use client"

import { useRef, useState } from "react"
import { toast } from "sonner"
import { ApiError } from "@/lib/api"
import { cryptoApi } from "@/configuration/crypto/lib/api"
import { providerAccountFields, providerAccountPayload } from "@/configuration/crypto/lib/provider-account"
import type { CryptoProviderAccountResponse } from "@/configuration/crypto/types/generated/http-contracts"

// Keep write-only credentials in the mounted editor, outside persisted tab drafts.
export function useProviderAccountForm(initial?: CryptoProviderAccountResponse, options: {
  networkId?: string
  defaultTokenId?: string
  onDirty?: () => void
} = {}) {
  const [record, setRecord] = useState(initial)
  const [draft, setDraft] = useState(() => providerAccountFields(initial, options.networkId))
  const [saving, setSaving] = useState(false)
  const inFlight = useRef(false)
  // An explicit clear must survive late token lookup and subsequent refreshes.
  const balanceTokenId = draft.balanceTokenId ?? options.defaultTokenId ?? ""

  function change(patch: Partial<typeof draft>) {
    if (inFlight.current) return
    setDraft(current => ({ ...current, ...patch }))
    options.onDirty?.()
  }

  async function save() {
    if (inFlight.current) return null
    const { credentials, ...fields } = draft
    const result = providerAccountPayload({ ...fields, balanceTokenId, ...credentials })
    if ("error" in result) {
      toast.error(result.error)
      return null
    }
    inFlight.current = true
    setSaving(true)
    try {
      const saved = record
        ? await cryptoApi.cryptoProviderAccounts.update(record.id, { ...result.payload, version: record.version })
        : await cryptoApi.cryptoProviderAccounts.create(result.payload)
      setRecord(saved)
      setDraft(providerAccountFields(saved))
      return saved
    } catch (error) {
      const message = error instanceof ApiError ? error.parsedBody?.message : undefined
      toast.error(message ?? "Не удалось сохранить аккаунт")
      return null
    } finally {
      inFlight.current = false
      setSaving(false)
    }
  }

  return { fields: { ...draft, balanceTokenId }, record, change, save, saving }
}
