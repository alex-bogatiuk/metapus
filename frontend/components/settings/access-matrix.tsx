"use client"

import React, { useCallback, useEffect, useMemo, useState } from "react"
import {
  Loader2,
  Search,
  ChevronRight,
} from "lucide-react"
import { Input } from "@/components/ui/input"
import { Badge } from "@/components/ui/badge"
import { ScrollArea, ScrollBar } from "@/components/ui/scroll-area"
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from "@/components/ui/tooltip"
// NOTE: Collapsible is NOT used here because Radix renders <div> wrappers
// which are invalid inside <tbody>. We use state-driven show/hide instead.
import { cn } from "@/lib/utils"
import { api } from "@/lib/api"
import { useMetadataStore } from "@/stores/useMetadataStore"
import { LoadError } from "@/components/shared/load-error"
import { RoleEditorSheet } from "@/components/settings/role-editor-sheet"
import type { RoleResponse, PermissionResponse } from "@/types/security"
import { groupEntities, permissionGroupId, type EntityGroup, type EntityGroupId } from "@/lib/entity-groups"
import { comparePermissionActions, permissionActionLabel, permissionResourceLabel } from "@/lib/permission-actions"

// ── Types ────────────────────────────────────────────────────────────

interface MatrixData {
  roles: RoleResponse[]
  permissions: PermissionResponse[]
  /** roleId → Set<permissionCode>; a role whose permissions failed to load has no entry */
  rolePerms: Map<string, Set<string>>
}

/** One row in the matrix = one entity (or admin resource) */
interface EntityRow {
  /** Unique key for this row, e.g. "catalog:token" or "admin" */
  id: string
  /** Human-readable label */
  label: string
  group: EntityGroupId
  /** Available actions with their permission codes */
  actions: { action: string; code: string; label: string }[]
}

// ── Action config ────────────────────────────────────────────────────

/** Actions with a letter of their own. Any other is a special right of the
 *  configuration: its first letter would repeat one of these. */
const ACTION_SHORT: Record<string, string> = {
  create: "C",
  read: "R",
  update: "U",
  delete: "D",
  list: "L",
  post: "P",
  unpost: "X",
  manage: "M",
}

const ACTION_STYLE: Record<string, string> = {
  create: "bg-emerald-500/15 text-emerald-700 border-emerald-500/25",
  read: "bg-blue-500/15 text-blue-700 border-blue-500/25",
  update: "bg-amber-500/15 text-amber-700 border-amber-500/25",
  delete: "bg-red-500/15 text-red-700 border-red-500/25",
  list: "bg-sky-500/15 text-sky-700 border-sky-500/25",
  post: "bg-violet-500/15 text-violet-700 border-violet-500/25",
  unpost: "bg-orange-500/15 text-orange-700 border-orange-500/25",
  manage: "bg-pink-500/15 text-pink-700 border-pink-500/25",
}

/**
 * Hints of neighbouring badges replace each other at once. A hint that is
 * still fading out would close itself when the pointer comes back to its badge.
 */
const HINT = "text-[10px] data-[state=closed]:!animate-none"

const SPECIAL_SHORT = "+"
const SPECIAL_STYLE = "bg-foreground/10 text-foreground border-foreground/25"

const INACTIVE_BADGE = "bg-muted/40 text-muted-foreground/40 border-transparent"

/** The groups open until the user searches or folds them. */
const OPEN_GROUPS: EntityGroupId[] = ["catalog", "document"]

// ── Component ────────────────────────────────────────────────────────

export function AccessMatrix() {
  const [data, setData] = useState<MatrixData | null>(null)
  const [loading, setLoading] = useState(true)
  const [search, setSearch] = useState("")
  const [openCategories, setOpenCategories] = useState<Set<string>>(new Set(OPEN_GROUPS))
  const [selectedRole, setSelectedRole] = useState<RoleResponse | null>(null)

  const getLabel = useMetadataStore((s) => s.getLabel)
  const getEntity = useMetadataStore((s) => s.getEntity)
  const metaLoaded = useMetadataStore((s) => s.loaded)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const [rolesRes, permsRes] = await Promise.all([
        api.roles.list(),
        api.permissions.list(),
      ])

      const roles = rolesRes.items ?? []
      const permissions = permsRes.items ?? []

      const rolePerms = new Map<string, Set<string>>()
      await Promise.all(
        roles.map(async (role) => {
          try {
            const res = await api.roles.getPermissions(role.id)
            const perms = (res.items ?? []).map((p) => p.code)
            rolePerms.set(role.id, new Set(perms))
          } catch {
            // Left out: an empty set would read as "no access" and, saved from
            // the role editor, would take the role's permissions away.
          }
        })
      )

      setData({ roles, permissions, rolePerms })
    } catch {
      setData(null)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => { load() }, [load])

  // ── Build category groups from permissions ──
  // Uses `resource` and `action` fields from PermissionResponse directly
  // (NOT parsing the `code` field, which uses dot notation e.g. "token.read").

  const categories: EntityGroup<EntityRow>[] = useMemo(() => {
    if (!data) return []

    // Group permissions by resource (e.g. "currency", "counterparty", "admin")
    const entityMap = new Map<string, { resource: string; actions: Map<string, PermissionResponse> }>()

    for (const perm of data.permissions) {
      const resource = perm.resource  // e.g. "currency", "counterparty", "admin"
      const action = perm.action      // e.g. "read", "create", "users"

      if (!entityMap.has(resource)) {
        entityMap.set(resource, { resource, actions: new Map() })
      }
      // Deduplicate by action — first code wins
      const entry = entityMap.get(resource)!
      if (!entry.actions.has(action)) {
        entry.actions.set(action, perm)
      }
    }

    return groupEntities([...entityMap].map(([resource, { actions }]) => {
      const label = permissionResourceLabel(resource, actions.values(), metaLoaded ? getLabel : undefined)
      return {
        id: resource,
        label,
        group: permissionGroupId([...actions.values()][0].code, getEntity(resource)),
        actions: [...actions.values()]
          .map((perm) => ({ action: perm.action, code: perm.code, label: permissionActionLabel(perm, label) }))
          .sort(comparePermissionActions),
      }
    }))
  }, [data, metaLoaded, getLabel, getEntity])

  // The legend explains the badges of this table, whichever groups are open.
  const usedActions = useMemo(
    () => new Set(categories.flatMap((cat) => cat.items.flatMap((e) => e.actions.map((a) => a.action)))),
    [categories],
  )
  const hasSpecial = [...usedActions].some((action) => !ACTION_SHORT[action])

  // ── Search filtering ──

  const filteredCategories = useMemo(() => {
    if (!search.trim()) return categories
    const q = search.toLowerCase().trim()
    return categories
      .map((cat) => ({
        ...cat,
        items: cat.items.filter((e) => e.label.toLowerCase().includes(q)),
      }))
      .filter((cat) => cat.items.length > 0)
  }, [categories, search])

  // When searching, expand all matching groups; when cleared, restore defaults
  useEffect(() => {
    if (search.trim()) {
      setOpenCategories(new Set(filteredCategories.map((c) => c.id)))
    } else {
      setOpenCategories(new Set(OPEN_GROUPS))
    }
  }, [search, filteredCategories])

  const toggleCategory = (id: string) => {
    setOpenCategories((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  // ── Loading / Error states ──

  if (loading) {
    return (
      <div className="flex items-center gap-2 py-8 justify-center text-xs text-muted-foreground">
        <Loader2 className="h-4 w-4 animate-spin" />
        Загрузка матрицы доступа…
      </div>
    )
  }

  if (!data) {
    return <LoadError message="Не удалось загрузить матрицу доступа." retry={load} />
  }

  const roles = data.roles
  const failedRoles = roles.filter((role) => !data.rolePerms.has(role.id))

  return (
    <TooltipProvider delayDuration={150} disableHoverableContent>
      <div className="space-y-3">
        {failedRoles.length > 0 && (
          <LoadError
            message={`Не удалось загрузить права ролей: ${failedRoles.map((role) => role.name).join(", ")}. В таблице вместо них прочерки.`}
            retry={load}
          />
        )}

        {/* Search */}
        <div className="relative">
          <Search className="absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Поиск по сущности…"
            className="h-8 pl-8 text-xs"
          />
        </div>

        {/* Matrix */}
        <ScrollArea className="rounded-md border h-[calc(100vh-260px)] min-h-[400px] w-full">
          <table className="w-full text-xs border-collapse min-w-[max-content]">
            {/* Sticky header */}
            <thead className="sticky top-0 z-40 bg-muted/70 backdrop-blur-sm shadow-sm">
              <tr className="bg-muted/60 backdrop-blur-sm border-b">
                <th className="px-3 py-2.5 text-left text-[11px] font-medium text-muted-foreground sticky left-0 z-30 bg-muted min-w-[200px] border-r">
                  Сущность
                </th>
                {roles.map((role) => {
                  const loaded = data.rolePerms.has(role.id)
                  return (
                    <th
                      key={role.id}
                      className={cn(
                        "px-2 py-2 text-center min-w-[90px]",
                        loaded && "cursor-pointer hover:bg-muted/80 transition-colors",
                      )}
                      onClick={loaded ? () => setSelectedRole(role) : undefined}
                    >
                      <Tooltip>
                        <TooltipTrigger asChild>
                          <div className="flex flex-col items-center gap-0.5">
                            <Badge variant="outline" className="text-[9px] h-4 font-normal whitespace-nowrap">
                              {role.name}
                            </Badge>
                            <span className="text-[9px] text-muted-foreground/60 font-mono">{role.code}</span>
                          </div>
                        </TooltipTrigger>
                        <TooltipContent side="bottom" className={HINT}>
                          {loaded ? "Нажмите для настройки роли" : "Права роли не загрузились"}
                        </TooltipContent>
                      </Tooltip>
                    </th>
                  )
                })}
              </tr>
            </thead>

            <tbody>
              {filteredCategories.length === 0 && (
                <tr>
                  <td colSpan={roles.length + 1} className="px-3 py-8 text-center text-sm text-muted-foreground">
                    Ничего не найдено
                  </td>
                </tr>
              )}

              {filteredCategories.map((category) => {
                const Icon = category.icon
                const isOpen = openCategories.has(category.id)

                return (
                  <React.Fragment key={category.id}>
                    {/* Category header row */}
                    <tr
                      className="bg-muted/30 border-b cursor-pointer hover:bg-muted/50 transition-colors"
                      onClick={() => toggleCategory(category.id)}
                    >
                      <td
                        colSpan={roles.length + 1}
                        className="px-3 py-2"
                      >
                        {/* Stays at the left edge like the entity names; left-3 is the cell's padding. */}
                        <div className="sticky left-3 flex w-max items-center gap-2">
                          <ChevronRight
                            className={cn(
                              "h-3.5 w-3.5 text-muted-foreground transition-transform duration-200",
                              isOpen && "rotate-90"
                            )}
                          />
                          <Icon className="h-3.5 w-3.5 text-muted-foreground" />
                          <span className="text-xs font-semibold text-foreground">
                            {category.label}
                          </span>
                          <Badge variant="secondary" className="text-[9px] h-4 font-normal">
                            {category.items.length}
                          </Badge>
                        </div>
                      </td>
                    </tr>

                    {/* Entity rows — conditionally rendered */}
                    {isOpen && category.items.map((entity) => (
                      <tr
                        key={entity.id}
                        className="border-b last:border-b-0 hover:bg-muted/15 transition-colors"
                      >
                        {/* Sticky entity name */}
                        <td className="px-3 py-2 sticky left-0 z-10 bg-workspace-surface border-r">
                          <span className="text-xs font-medium text-foreground pl-5">
                            {entity.label}
                          </span>
                        </td>

                        {/* Role cells — CRUD badges */}
                        {roles.map((role) => {
                          const rolePermSet = data.rolePerms.get(role.id)
                          if (!rolePermSet) {
                            return (
                              <td key={role.id} className="px-1.5 py-1.5 text-center text-muted-foreground">
                                <span aria-hidden>—</span>
                                <span className="sr-only">Нет данных</span>
                              </td>
                            )
                          }
                          return (
                            <td key={role.id} className="px-1.5 py-1.5 text-center">
                              <div className="flex items-center justify-center gap-0.5 flex-wrap">
                                {entity.actions.map(({ action, code, label }) => {
                                  const hasAccess = rolePermSet.has(code)
                                  const short = ACTION_SHORT[action] ?? SPECIAL_SHORT
                                  return (
                                    <Tooltip key={action}>
                                      <TooltipTrigger asChild>
                                        <span
                                          className={cn(
                                            "inline-flex items-center justify-center h-5 min-w-5 px-1 rounded text-[9px] font-semibold border transition-colors",
                                            hasAccess
                                              ? ACTION_STYLE[action] ?? SPECIAL_STYLE
                                              : INACTIVE_BADGE
                                          )}
                                        >
                                          {short}
                                        </span>
                                      </TooltipTrigger>
                                      <TooltipContent side="top" className={HINT}>
                                        <span className={hasAccess ? "text-emerald-600 font-medium" : "text-muted-foreground"}>
                                          {label}: {hasAccess ? "Разрешено" : "Запрещено"}
                                        </span>
                                      </TooltipContent>
                                    </Tooltip>
                                  )
                                })}
                              </div>
                            </td>
                          )
                        })}
                      </tr>
                    ))}
                  </React.Fragment>
                )
              })}
            </tbody>
          </table>
          <ScrollBar orientation="horizontal" />
        </ScrollArea>

        {/* Legend */}
        <div className="flex flex-wrap items-center gap-3 text-[10px] text-muted-foreground">
          {Object.entries(ACTION_SHORT).filter(([action]) => usedActions.has(action)).map(([action, short]) => (
            <span key={action} className="flex items-center gap-1">
              <span className={cn(
                "inline-flex items-center justify-center h-4 min-w-4 px-0.5 rounded text-[8px] font-semibold border",
                ACTION_STYLE[action]
              )}>
                {short}
              </span>
              {permissionActionLabel({ action, name: "" })}
            </span>
          ))}
          {hasSpecial && (
            <span className="flex items-center gap-1">
              <span className={cn(
                "inline-flex items-center justify-center h-4 min-w-4 px-0.5 rounded text-[8px] font-semibold border",
                SPECIAL_STYLE
              )}>
                {SPECIAL_SHORT}
              </span>
              Особое право, название — при наведении
            </span>
          )}
        </div>

        {/* Role Editor Sheet */}
        <RoleEditorSheet
          role={selectedRole}
          permissions={data.permissions}
          rolePerms={selectedRole ? data.rolePerms.get(selectedRole.id) ?? new Set() : new Set()}
          onClose={(saved) => {
            setSelectedRole(null)
            if (saved) load()
          }}
        />
      </div>
    </TooltipProvider>
  )
}
