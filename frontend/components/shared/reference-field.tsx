"use client"

import { Button } from "@/components/ui/button"
import {
  Command,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@/components/ui/command"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { useCompactMode } from "@/hooks/useCompactMode"
import { onScopeReset } from "@/lib/auth-scope"
import { findHTTPContract } from "@/lib/http-contracts"
import type { LookupResponse } from "@/types/generated/http-contracts"
import { apiFetch } from "@/lib/api"
import {
  getRecentSelections,
  offeredRecents,
  pushRecentSelection,
  storeRecentSelections,
  referenceRequestFilter,
  type ReferenceOption,
} from "@/lib/reference-recents"
import { resolveReferenceUrl, withReferenceListParams } from "@/lib/reference-utils"
import { resolveTitleFromUrl } from "@/lib/tab-utils"
import { advanceToNextField } from "@/lib/table-field-navigation"
import { cn } from "@/lib/utils"
import { useAuthStore } from "@/stores/useAuthStore"
import { useTabsStore } from "@/stores/useTabsStore"
import type { AdvancedFilterItem, CursorListResponse } from "@/types/common"
import { ChevronsUpDown, ExternalLink, Loader2, X } from "lucide-react"
import { useRouter } from "next/navigation"
import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { ReferenceCreateItem } from "./reference-create"
import { ReferencePickerDialog } from "./reference-picker-dialog"

export type { ReferenceOption }

/** Returns display text for a reference option: name ?? number ?? id */
function getOptionDisplay(opt: ReferenceOption): string {
  return opt.name || opt.number || opt.id
}

interface ReferenceFieldProps {
  /** Associates a visible label with the combobox trigger. */
  id?: string
  /** Currently selected ID */
  value: string
  /** Display name for the currently selected value (from resolved refs) */
  displayName?: string
  /** True while an external resolver (e.g. CompoundReferenceField) is still loading displayName. */
  externalLoading?: boolean
  /** True when the external resolver confirmed the target cannot be read (renders fallback without caching). */
  unavailable?: boolean
  /** Called when user selects an item */
  onChange: (id: string, display: string) => void
  /** API endpoint path to search (e.g. "/catalog/counterparties") */
  apiEndpoint: string
  /** Editable search text for the first lookup of an empty field. */
  initialSearch?: string
  /** Optional list filters, applied only to search/list requests */
  filter?: AdvancedFilterItem[]
  /**
   * A record of the same catalog whose subtree is not offered: a record's own
   * parent cannot be the record or its descendant. Not part of the key of
   * recent selections.
   */
  excludeSubtreeOf?: string
  /** Placeholder text */
  placeholder?: string
  /** Additional CSS classes for the trigger button */
  className?: string
  /** Compact mode for table cells */
  compact?: boolean
  /** Disabled state */
  disabled?: boolean
  /** Prevents selection and clearing while keeping reference navigation available. */
  readOnly?: boolean
  /** Error message to display and style the field with a red border */
  error?: string
  /**
   * When true, after user selects a value from the dropdown, automatically
   * advance to the next editable field in the same table row.
   * Combobox → clicks to open, input → focuses.
   * Use in document line rows for fluid data entry.
   */
  autoAdvance?: boolean
  /** Called when the field loses focus (popover closes without selection). Used for M15 on-blur validation. */
  onBlur?: () => void
  /**
   * Offers «Создать» in the picker, with the text typed in its search. The form
   * opens the new record and puts it into this field (lib/reference-create);
   * without it the picker only selects.
   */
  onCreate?: (name: string) => void
}

// ── Module-level cache: endpoint:id → name ─────────────────────────────
// Shared across all ReferenceField instances on the page.
// Avoids duplicate fetches when the same reference appears in multiple rows.
const _refNameCache = new Map<string, string>()
onScopeReset(() => _refNameCache.clear())

function cacheKey(endpoint: string, id: string): string {
  return `${endpoint}:${id}`
}

/** A record known to the form before its field shows it: the field needs no request for its name. */
export function rememberReference(endpoint: string, option: ReferenceOption): void {
  _refNameCache.set(cacheKey(endpoint, option.id), getOptionDisplay(option))
  pushRecentSelection(endpoint, option)
}

/**
 * ReferenceField — combobox with search for selecting catalog references.
 *
 * Self-resolving: the component internally remembers selected names and
 * auto-resolves unknown IDs from the API, so parent components never need
 * to manage display names manually.
 *
 * Analogous to:
 * - 1С: "Поле ввода" with type restriction to a catalog
 * - ERPNext: Link field with search
 * - SAP Fiori: ValueHelp dialog
 *
 * Features:
 * - Type-ahead search against the catalog API
 * - Displays name (not UUID) for selected value
 * - Self-resolving: remembers name after selection + auto-fetches on mount
 * - Clear button
 * - Keyboard navigable (Enter to open, type to search)
 */
export function ReferenceField({
  id,
  value,
  displayName,
  externalLoading = false,
  unavailable = false,
  onChange,
  apiEndpoint,
  initialSearch,
  filter,
  excludeSubtreeOf,
  placeholder = "Выберите…",
  className,
  compact = false,
  disabled = false,
  readOnly = false,
  error,
  autoAdvance = false,
  onBlur,
  onCreate,
}: ReferenceFieldProps) {
  const triggerRef = useRef<HTMLButtonElement>(null)
  const [open, setOpen] = useState(false)
  const [pickerOpen, setPickerOpen] = useState(false)
  const [search, setSearch] = useState(() => value ? "" : initialSearch ?? "")
  const [suggestions, setSuggestions] = useState<{ key: string; items: ReferenceOption[] }>()
  const [loading, setLoading] = useState(false)
  const requestFilter = useMemo(() => referenceRequestFilter(filter, excludeSubtreeOf), [filter, excludeSubtreeOf])
  // The debounce window must never offer a result from another owner or query.
  const generation = useAuthStore((s) => s.generation)
  const suggestionKey = JSON.stringify([generation, apiEndpoint, requestFilter, search.trim()])
  const options = suggestions?.key === suggestionKey ? suggestions.items : []

  // ── Reference navigation ──────────────────────────────────────────────
  const router = useRouter()
  const openTab = useTabsStore((s) => s.openTab)

  const referenceUrl = useMemo(
    () => resolveReferenceUrl(apiEndpoint, value),
    [apiEndpoint, value],
  )

  const handleOpenReference = useCallback(
    (e: React.MouseEvent | React.KeyboardEvent) => {
      e.stopPropagation()
      e.preventDefault()
      if (!referenceUrl) return

      if ("ctrlKey" in e && (e.ctrlKey || e.metaKey)) {
        window.open(referenceUrl, "_blank")
      } else {
        openTab({
          id: referenceUrl,
          title: resolveTitleFromUrl(referenceUrl),
          url: referenceUrl,
        })
        router.push(referenceUrl)
      }
    },
    [referenceUrl, openTab, router],
  )

  // ── Self-resolution: internal name tracking ──────────────────────────
  // Stores the display name for the currently selected value.
  // Priority: displayName prop > internalName > auto-resolve > truncated UUID.
  const [internalName, setInternalName] = useState<string>(() => {
    if (value) {
      const cached = _refNameCache.get(cacheKey(apiEndpoint, value))
      if (cached) return cached
    }
    return ""
  })
  const [resolving, setResolving] = useState(false)

  // Auto-resolve: when value is present but no name is known, fetch from API
  useEffect(() => {
    if (!value || displayName || internalName || externalLoading || unavailable) return

    const key = cacheKey(apiEndpoint, value)
    const cached = _refNameCache.get(key)
    if (cached) {
      setInternalName(cached)
      return
    }

    let cancelled = false
    setResolving(true)

    apiFetch<{ name?: string; number?: string }>(`${apiEndpoint}/${value}`)
      .then((data) => {
        if (cancelled) return
        const resolved = data?.name || data?.number
        if (resolved) {
          _refNameCache.set(key, resolved)
          setInternalName(resolved)
        }
      })
      .catch((err) => {
        if (!cancelled && err?.status === 404) {
          // Clearing the value reruns this effect and cancels this run, so
          // the spinner is stopped here rather than in finally.
          setResolving(false)
          onChange("", "")
          const recent = getRecentSelections(apiEndpoint, filter)
          const cleaned = recent.filter((r) => r.id !== value)
          storeRecentSelections(apiEndpoint, cleaned, filter)
        }
      })
      .finally(() => { if (!cancelled) setResolving(false) })

    return () => { cancelled = true }
  }, [value, apiEndpoint, displayName, internalName, externalLoading, unavailable, onChange, filter])

  // Self-heal localStorage recent cache when a fresh displayName arrives for the same value
  // (e.g. after save, server returns updated names that differ from what's cached)
  useEffect(() => {
    if (!value || !displayName) return
    // Update module-level cache
    _refNameCache.set(cacheKey(apiEndpoint, value), displayName)
    // Update localStorage recent entries if the name changed
    const recent = getRecentSelections(apiEndpoint, filter)
    const existing = recent.find((r) => r.id === value)
    if (existing && existing.name !== displayName) {
      const updated = recent.map((r) => r.id === value ? { ...r, name: displayName } : r)
      storeRecentSelections(apiEndpoint, updated, filter)
    }
  }, [value, displayName, apiEndpoint, filter])

  // If an external error is provided (e.g. backend FK violation) for a specific value,
  // it indicates the value was likely deleted or invalid on the backend.
  // Remove it from recents so it doesn't get suggested again.
  useEffect(() => {
    if (error && value) {
      const recent = getRecentSelections(apiEndpoint, filter)
      if (recent.some((r) => r.id === value)) {
        const cleaned = recent.filter((r) => r.id !== value)
        storeRecentSelections(apiEndpoint, cleaned, filter)
      }
    }
  }, [error, value, apiEndpoint, filter])

  // Reset internal name when value changes to a different ID
  const prevValueRef = useRef(value)
  useEffect(() => {
    if (prevValueRef.current !== value) {
      prevValueRef.current = value
      if (!value) {
        setInternalName("")
      } else {
        // Check cache for new value
        const cached = _refNameCache.get(cacheKey(apiEndpoint, value))
        setInternalName(cached ?? "")
      }
    }
  }, [value, apiEndpoint])

  // Display text: displayName prop > internalName > resolving spinner > unavailable fallback > truncated ID
  const resolvedName = displayName || internalName
  const isResolving = resolving || (externalLoading && !resolvedName)
  const displayText = resolvedName || (isResolving ? "" : unavailable ? "Объект недоступен" : (value ? `${value.slice(0, 8)}…` : ""))

  // One signal per search also guards callbacks after a response has arrived.
  const wasOpenRef = useRef(false)
  useEffect(() => {
    if (!open) {
      wasOpenRef.current = false
      return
    }
    const controller = new AbortController()
    const { signal } = controller
    const query = search.trim()
    const setOptions = (items: ReferenceOption[]) => {
      if (!signal.aborted) setSuggestions({ key: suggestionKey, items })
    }
    const fetchOptions = async () => {
      if (!query && offeredRecents(getRecentSelections(apiEndpoint, filter), excludeSubtreeOf).length) {
        setOptions([])
        setLoading(false)
        return
      }
      setLoading(true)
      try {
        const params = { limit: query ? 20 : 5, search: query, filter: requestFilter }
        const path = apiEndpoint + "/lookup"
        // A dynamic /:id contract also matches "lookup". Require the literal route.
        if (findHTTPContract("api", "GET", path)?.path === path) {
          const data = await apiFetch<LookupResponse>(withReferenceListParams(path, params), { signal })
          setOptions(data.items.map(({ id, name, number, code }) => ({
            id, name: name || number || code || id, number, code: name || number ? code : undefined,
          })))
        } else {
          const data = await apiFetch<CursorListResponse<ReferenceOption>>(
            withReferenceListParams(apiEndpoint, { ...params, skipCount: true }), { signal },
          )
          setOptions(data.items ?? [])
        }
      } catch {
        setOptions([])
      } finally {
        if (!signal.aborted) setLoading(false)
      }
    }
    const timer = wasOpenRef.current ? setTimeout(fetchOptions, 200) : undefined
    wasOpenRef.current = true
    if (timer === undefined) void fetchOptions()
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  }, [search, open, apiEndpoint, filter, requestFilter, excludeSubtreeOf, suggestionKey])

  const handleSelect = (option: ReferenceOption) => {
    // Store in internal state + module cache so name is never lost
    const display = getOptionDisplay(option)
    setInternalName(display)
    _refNameCache.set(cacheKey(apiEndpoint, option.id), display)
    // Save to recent selections history (like 1C)
    pushRecentSelection(apiEndpoint, option, filter)
    onChange(option.id, getOptionDisplay(option))
    setOpen(false)
    setSearch("")

    // Auto-advance: after popover closes, move to next editable field in the row
    if (autoAdvance && triggerRef.current) {
      requestAnimationFrame(() => {
        if (triggerRef.current) {
          advanceToNextField(triggerRef.current)
        }
      })
    }
  }

  const handleCreate = onCreate && ((name: string) => {
    setOpen(false)
    setPickerOpen(false)
    onCreate(name)
  })

  const handleClear = (e: React.MouseEvent) => {
    e.stopPropagation()
    setInternalName("")
    onChange("", "")
  }

  const globalCompact = useCompactMode()
  // compact prop = table cell context; globalCompact = user preference.
  // Table cell: h-7 normal → h-6 compact. Form field: h-8 normal, as the other inputs → h-7 compact.
  const triggerHeight = compact
    ? (globalCompact ? "h-6" : "h-7")
    : (globalCompact ? "h-7" : "h-8")
  const textSize = compact ? "text-xs" : "text-sm"

  return (
    <>
    <Popover open={open} onOpenChange={(isOpen) => {
      if (readOnly && isOpen) return
      setOpen(isOpen)
      // When popover closes, trigger on-blur validation (M15)
      if (!isOpen && onBlur) onBlur()
    }}>
      <PopoverTrigger asChild>
        <Button
          id={id}
          ref={triggerRef}
          variant="outline"
          role="combobox"
          aria-expanded={open}
          disabled={disabled}
          aria-readonly={readOnly}
          data-has-value={value ? "true" : undefined}
          className={cn(
            "group/reference relative w-full justify-between font-normal overflow-hidden",
            triggerHeight,
            textSize,
            !value && "text-muted-foreground",
            error && "border-destructive focus-visible:ring-destructive",
            className,
          )}
        >
          <span className="truncate flex-1 text-left" title={displayText || undefined}>
            {isResolving && !resolvedName ? (
              <span className="inline-flex items-center gap-1 text-muted-foreground">
                <Loader2 className="h-3 w-3 animate-spin" />
              </span>
            ) : (
              displayText || placeholder
            )}
          </span>
          <span className="flex items-center gap-0.5 shrink-0 ml-1 bg-inherit">
            {/* A form field gives its width to the value: the commands lie over its
                end while the pointer is on it. A touch screen has no hover, so they stay. */}
            <span className={compact ? "contents" : "absolute inset-y-0 right-6 flex items-center gap-0.5 bg-inherit px-1 opacity-0 transition-opacity group-hover/reference:opacity-100 [@media(hover:none)]:static [@media(hover:none)]:opacity-100"}>
            {value && !disabled && referenceUrl && (
              <div
                role="button"
                tabIndex={-1}
                className={cn(
                  "flex items-center justify-center p-1 rounded-sm hover:bg-muted/50 cursor-pointer transition-opacity",
                  compact && "opacity-0 group-hover:opacity-100",
                )}
                onClick={handleOpenReference}
                onPointerDown={(e) => e.stopPropagation()}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    handleOpenReference(e)
                  }
                }}
                title="Открыть в новой вкладке"
              >
                <ExternalLink className="h-3 w-3 text-muted-foreground/60 hover:text-primary" />
              </div>
            )}
            {value && !disabled && !readOnly && (
              <div
                role="button"
                aria-label="Очистить"
                tabIndex={-1}
                className="flex items-center justify-center p-1 -mr-1 rounded-sm hover:bg-muted/50 cursor-pointer"
                onClick={handleClear}
                onPointerDown={(e) => e.stopPropagation()}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.stopPropagation()
                    onChange("", "")
                  }
                }}
              >
                <X className="h-3.5 w-3.5 text-muted-foreground/60 hover:text-destructive" />
              </div>
            )}
            </span>
            {!readOnly && <ChevronsUpDown className="h-3 w-3 text-muted-foreground/60" />}
          </span>
        </Button>
      </PopoverTrigger>
      <PopoverContent className="w-[--radix-popover-trigger-width] p-0" align="start">
        <Command shouldFilter={false}>
          <CommandInput
            placeholder="Поиск…"
            value={search}
            onValueChange={setSearch}
            className="h-8 text-xs"
          />
          <CommandList>
            {loading ? (
              <div className="flex items-center justify-center py-4 text-xs text-muted-foreground">
                <Loader2 className="mr-2 h-3 w-3 animate-spin" />
                Загрузка…
              </div>
            ) : !search.trim() ? (
              /* No search text — show recent selections or initial suggestions */
              (() => {
                const recent = offeredRecents(getRecentSelections(apiEndpoint, filter), excludeSubtreeOf)
                if (recent.length > 0) {
                  return (
                    <CommandGroup heading="Недавние">
                      {recent.map((opt) => (
                        <CommandItem
                          key={opt.id}
                          value={opt.id}
                          onSelect={() => handleSelect(opt)}
                          className="text-xs cursor-pointer"
                        >
                          <div className="flex items-center gap-2 w-full min-w-0">
                            {opt.code && (
                              <span className="shrink-0 font-mono text-[10px] text-muted-foreground">
                                {opt.code}
                              </span>
                            )}
                            <span className="truncate">{getOptionDisplay(opt)}</span>
                          </div>
                        </CommandItem>
                      ))}
                    </CommandGroup>
                  )
                }
                // No recent history — show initial suggestions from API
                if (options.length > 0) {
                  return (
                    <CommandGroup>
                      {options.map((opt) => (
                        <CommandItem
                          key={opt.id}
                          value={opt.id}
                          onSelect={() => handleSelect(opt)}
                          className="text-xs cursor-pointer"
                        >
                          <div className="flex items-center gap-2 w-full min-w-0">
                            {opt.code && (
                              <span className="shrink-0 font-mono text-[10px] text-muted-foreground">
                                {opt.code}
                              </span>
                            )}
                            <span className="truncate">{getOptionDisplay(opt)}</span>
                          </div>
                        </CommandItem>
                      ))}
                    </CommandGroup>
                  )
                }
                return (
                  <div className="py-4 text-center text-xs text-muted-foreground">
                    Ничего не найдено.
                  </div>
                )
              })()
            ) : options.length === 0 ? (
              /* Not CommandEmpty: «Создать» below counts as an item of the list. */
              <div className="py-4 text-center text-xs text-muted-foreground">
                Ничего не найдено
              </div>
            ) : (
              <CommandGroup>
                {options.map((opt) => (
                  <CommandItem
                    key={opt.id}
                    value={opt.id}
                    onSelect={() => handleSelect(opt)}
                    className="text-xs cursor-pointer"
                  >
                    <div className="flex items-center gap-2 w-full min-w-0">
                      {opt.code && (
                        <span className="shrink-0 font-mono text-[10px] text-muted-foreground">
                          {opt.code}
                        </span>
                      )}
                      <span className="truncate">{getOptionDisplay(opt)}</span>
                    </div>
                  </CommandItem>
                ))}
              </CommandGroup>
            )}
            {handleCreate && (
              <div className="border-t p-1 empty:hidden">
                <ReferenceCreateItem endpoint={apiEndpoint} search={search} onCreate={handleCreate}
                  ready={!loading && suggestions?.key === suggestionKey} />
              </div>
            )}
            {/* "Show All" link — opens full picker dialog */}
            <div className="border-t px-2 py-1.5">
              <button
                type="button"
                className="w-full text-xs text-primary hover:underline text-left cursor-pointer"
                onPointerDown={(e) => e.preventDefault()}
                onClick={() => { setPickerOpen(true); setOpen(false) }}
              >
                Показать все…
              </button>
            </div>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
    {error && (
      <div className="text-[0.8rem] font-medium text-destructive mt-1">
        {error}
      </div>
    )}

    {/* Picker dialog — metadata-driven full list with search, sort, pagination */}
    <ReferencePickerDialog
      open={pickerOpen}
      onOpenChange={setPickerOpen}
      apiEndpoint={apiEndpoint}
      filter={requestFilter}
      onSelect={(id, name) => {
        handleSelect({ id, name })
        setPickerOpen(false)
      }}
      onCreate={handleCreate}
    />
    </>
  )
}
