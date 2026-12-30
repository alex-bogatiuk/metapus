"use client"

import { FormEvent, useCallback, useEffect, useMemo, useRef, useState } from "react"
import { AlertCircle, Loader2, RefreshCw, Search, UserCheck, X } from "lucide-react"

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Field, FieldDescription, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { ScrollArea } from "@/components/ui/scroll-area"
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { useDebouncedValue } from "@/hooks/useDebouncedValue"
import { useTabDirty } from "@/hooks/useTabDirty"
import { api } from "@/lib/api"
import { getSessionGeneration, isCurrentSession } from "@/lib/auth-scope"
import {
  buildWorkplaceUpdatePayload,
  classifyEquipmentError,
  isAbortError,
  type ClassifiedEquipmentError,
} from "@/lib/equipment"
import type { OrganizationSummary } from "@/hooks/useEquipmentPage"
import type {
  EquipmentUser,
  EquipmentWorkplace,
  EquipmentWorkplaceRequest,
  EquipmentWorkplaceUpdate,
} from "@/types/generated/http-contracts"

export interface WorkplaceEditorDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  mode: "create" | "edit"
  workplace: EquipmentWorkplace | null
  organizations: OrganizationSummary[]
  formatOrganization: (orgId: string) => string
  onCreate: (payload: EquipmentWorkplaceRequest) => Promise<EquipmentWorkplace>
  onUpdate: (id: string, payload: EquipmentWorkplaceUpdate) => Promise<EquipmentWorkplace>
  onReloadWorkplace: (id: string) => Promise<EquipmentWorkplace | null>
}

interface Snapshot {
  organizationId: string
  code: string
  name: string
  enabled: boolean
  userIds: string[]
}

function sameUserList(a: readonly string[], b: readonly string[]): boolean {
  if (a.length !== b.length) return false
  const sortedA = [...a].sort()
  const sortedB = [...b].sort()
  return sortedA.every((v, i) => v === sortedB[i])
}

export function WorkplaceEditorDialog({
  open,
  onOpenChange,
  mode,
  workplace,
  organizations,
  formatOrganization,
  onCreate,
  onUpdate,
  onReloadWorkplace,
}: WorkplaceEditorDialogProps) {
  const { markDirty, markClean } = useTabDirty()

  const [currentWorkplace, setCurrentWorkplace] = useState<EquipmentWorkplace | null>(workplace)
  const [organizationId, setOrganizationId] = useState("")
  const [code, setCode] = useState("")
  const [name, setName] = useState("")
  const [enabled, setEnabled] = useState(true)
  const [selectedUserIds, setSelectedUserIds] = useState<string[]>([])
  const [initialSnapshot, setInitialSnapshot] = useState<Snapshot | null>(null)

  const [userSearch, setUserSearch] = useState("")
  const debouncedSearch = useDebouncedValue(userSearch, 200)
  const [listedUsers, setListedUsers] = useState<EquipmentUser[]>([])
  const [knownUsers, setKnownUsers] = useState<Map<string, EquipmentUser>>(new Map())
  const [usersLoading, setUsersLoading] = useState(false)
  const [usersError, setUsersError] = useState<ClassifiedEquipmentError | null>(null)

  const [submitting, setSubmitting] = useState(false)
  const [reloadingConflict, setReloadingConflict] = useState(false)
  const [saveError, setSaveError] = useState<ClassifiedEquipmentError | null>(null)
  const [conflictDetected, setConflictDetected] = useState(false)
  const [confirmDiscardOpen, setConfirmDiscardOpen] = useState(false)
  const [confirmDisableOpen, setConfirmDisableOpen] = useState(false)

  const usersAbortRef = useRef<AbortController | null>(null)
  const usersSeqRef = useRef(0)

  const missingAssignmentsOnEdit = mode === "edit" && currentWorkplace !== null && currentWorkplace.userIds === undefined

  const hydrateFromWorkplace = useCallback((target: EquipmentWorkplace | null, targetMode: "create" | "edit") => {
    setCurrentWorkplace(target)
    setSaveError(null)
    setConflictDetected(false)
    setUserSearch("")
    if (targetMode === "edit" && target) {
      const ids = target.userIds ? [...target.userIds] : []
      setOrganizationId(target.organizationId)
      setCode(target.code)
      setName(target.name)
      setEnabled(target.enabled)
      setSelectedUserIds(ids)
      setInitialSnapshot({
        organizationId: target.organizationId,
        code: target.code,
        name: target.name,
        enabled: target.enabled,
        userIds: ids,
      })
    } else {
      const defaultOrg = organizations.length === 1 ? organizations[0].id : ""
      setOrganizationId(defaultOrg)
      setCode("")
      setName("")
      setEnabled(true)
      setSelectedUserIds([])
      setInitialSnapshot({
        organizationId: defaultOrg,
        code: "",
        name: "",
        enabled: true,
        userIds: [],
      })
    }
  }, [organizations])

  // Hydrate form when dialog opens
  useEffect(() => {
    if (!open) {
      markClean()
      setConfirmDiscardOpen(false)
      setConfirmDisableOpen(false)
      return
    }
    hydrateFromWorkplace(workplace, mode)
  }, [open, workplace, mode, hydrateFromWorkplace, markClean])

  const isDirty = useMemo(() => {
    if (!open || !initialSnapshot) return false
    return (
      organizationId !== initialSnapshot.organizationId ||
      code !== initialSnapshot.code ||
      name !== initialSnapshot.name ||
      enabled !== initialSnapshot.enabled ||
      !sameUserList(selectedUserIds, initialSnapshot.userIds)
    )
  }, [open, initialSnapshot, organizationId, code, name, enabled, selectedUserIds])

  useEffect(() => {
    if (isDirty) markDirty()
    else markClean()
  }, [isDirty, markDirty, markClean])

  useEffect(() => () => markClean(), [markClean])

  // Fetch assignable users while preserving labels for already-selected user IDs even across search queries
  const selectedIdsKey = useMemo(() => [...selectedUserIds].sort().join(","), [selectedUserIds])
  useEffect(() => {
    if (!open) return
    usersAbortRef.current?.abort()
    const controller = new AbortController()
    usersAbortRef.current = controller
    const seq = ++usersSeqRef.current
    const generation = getSessionGeneration()
    setUsersLoading(true)

    const ids = selectedIdsKey ? selectedIdsKey.split(",") : []
    api.equipment
      .listUsers({ search: debouncedSearch, ids }, { signal: controller.signal })
      .then((list) => {
        if (usersSeqRef.current !== seq || !isCurrentSession(generation)) return
        setListedUsers(list)
        setKnownUsers((prev) => {
          const next = new Map(prev)
          for (const item of list) next.set(item.id, item)
          return next
        })
        setUsersError(null)
      })
      .catch((err) => {
        if (isAbortError(err) || usersSeqRef.current !== seq || !isCurrentSession(generation)) return
        setUsersError(classifyEquipmentError(err, "Не удалось загрузить список пользователей"))
      })
      .finally(() => {
        if (usersSeqRef.current === seq && isCurrentSession(generation)) setUsersLoading(false)
      })

    return () => controller.abort()
  }, [open, debouncedSearch, selectedIdsKey])

  const selectedSet = useMemo(() => new Set(selectedUserIds), [selectedUserIds])

  const filteredUsers = useMemo(() => {
    const query = debouncedSearch.trim().toLowerCase()
    return listedUsers.filter((u) => {
      if (!u.active && !selectedSet.has(u.id)) return false
      if (!query) return true
      return (
        u.displayName.toLowerCase().includes(query) ||
        u.email.toLowerCase().includes(query)
      )
    })
  }, [listedUsers, debouncedSearch, selectedSet])

  const inactiveSelectedUsers = useMemo(
    () => selectedUserIds.filter((uid) => {
      const user = knownUsers.get(uid)
      return user !== undefined && !user.active
    }),
    [selectedUserIds, knownUsers],
  )

  const toggleUser = (userId: string) => {
    setSelectedUserIds((prev) =>
      prev.includes(userId) ? prev.filter((id) => id !== userId) : [...prev, userId],
    )
  }

  const requestClose = (nextOpen: boolean) => {
    if (nextOpen || submitting) return
    if (isDirty) {
      setConfirmDiscardOpen(true)
      return
    }
    onOpenChange(false)
  }

  const executeSave = async () => {
    const trimmedCode = code.trim()
    const trimmedName = name.trim()
    if (!organizationId || !trimmedCode || !trimmedName) {
      setSaveError({
        kind: "validation",
        message: "Заполните организацию, код и наименование рабочего места.",
      })
      return
    }
    if (missingAssignmentsOnEdit) {
      setSaveError({
        kind: "conflict",
        message: "Список назначенных пользователей не загружен — перечитайте рабочее место перед сохранением.",
      })
      return
    }

    setSubmitting(true)
    setSaveError(null)
    setConflictDetected(false)
    try {
      if (mode === "create") {
        await onCreate({
          organizationId,
          code: trimmedCode,
          name: trimmedName,
          userIds: [...selectedUserIds],
        })
      } else if (currentWorkplace) {
        const payload = buildWorkplaceUpdatePayload(currentWorkplace, {
          code: trimmedCode,
          name: trimmedName,
          enabled,
          userIds: selectedUserIds,
        })
        await onUpdate(currentWorkplace.id, payload)
      }
      markClean()
      onOpenChange(false)
    } catch (err) {
      const classified = classifyEquipmentError(err, "Не удалось сохранить рабочее место")
      setSaveError(classified)
      if (classified.kind === "conflict") {
        setConflictDetected(true)
      }
    } finally {
      setSubmitting(false)
    }
  }

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (mode === "edit" && initialSnapshot?.enabled && !enabled) {
      setConfirmDisableOpen(true)
      return
    }
    void executeSave()
  }

  const handleReloadConflict = async () => {
    if (!currentWorkplace) return
    setReloadingConflict(true)
    try {
      const fresh = await onReloadWorkplace(currentWorkplace.id)
      if (fresh) {
        hydrateFromWorkplace(fresh, "edit")
      }
    } finally {
      setReloadingConflict(false)
    }
  }

  return (
    <>
      <Dialog open={open} onOpenChange={requestClose}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>
              {mode === "create" ? "Новое рабочее место" : "Редактирование рабочего места"}
            </DialogTitle>
            <DialogDescription>
              {mode === "create"
                ? "Укажите организацию, код, наименование и назначьте пользователей, которым доступно это место."
                : `Версия привязки: ${currentWorkplace?.version ?? "—"}. Изменение рабочего места отзывает незавершённую заявку привязки.`}
            </DialogDescription>
          </DialogHeader>

          <form onSubmit={handleSubmit} className="flex flex-col gap-4">
            {missingAssignmentsOnEdit && (
              <Alert variant="destructive">
                <AlertCircle className="size-4" />
                <AlertTitle>Назначения пользователей не загружены</AlertTitle>
                <AlertDescription className="flex flex-col gap-2">
                  <p>
                    Чтобы случайно не снять существующие назначения, перечитайте актуальную карточку рабочего места с правами управляющего.
                  </p>
                  <div>
                    <Button type="button" size="sm" variant="outline" onClick={() => void handleReloadConflict()} disabled={reloadingConflict}>
                      <RefreshCw data-icon="inline-start" className={reloadingConflict ? "animate-spin" : undefined} />
                      Перечитать данные
                    </Button>
                  </div>
                </AlertDescription>
              </Alert>
            )}

            {conflictDetected && (
              <Alert variant="destructive" data-testid="workplace-version-conflict">
                <AlertCircle className="size-4" />
                <AlertTitle>Конфликт версий (409)</AlertTitle>
                <AlertDescription className="flex flex-col gap-2">
                  <p>
                    Рабочее место было изменено на сервере (другим пользователем, в другой вкладке или после отзыва установки). Перечитайте актуальную версию и повторите осознанное изменение.
                  </p>
                  <div>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={() => void handleReloadConflict()}
                      disabled={reloadingConflict}
                    >
                      <RefreshCw data-icon="inline-start" className={reloadingConflict ? "animate-spin" : undefined} />
                      Загрузить актуальную версию
                    </Button>
                  </div>
                </AlertDescription>
              </Alert>
            )}

            {saveError && !conflictDetected && (
              <Alert variant="destructive">
                <AlertCircle className="size-4" />
                <AlertTitle>{saveError.message}</AlertTitle>
                {saveError.hint && <AlertDescription>{saveError.hint}</AlertDescription>}
              </Alert>
            )}

            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="eq-wp-org">Организация</FieldLabel>
                {mode === "create" ? (
                  <Select value={organizationId} onValueChange={setOrganizationId} disabled={submitting}>
                    <SelectTrigger id="eq-wp-org" aria-label="Организация">
                      <SelectValue placeholder="Выберите организацию" />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectGroup>
                        {organizations.map((org) => (
                          <SelectItem key={org.id} value={org.id}>
                            {org.code ? `${org.name} (${org.code})` : org.name}
                          </SelectItem>
                        ))}
                      </SelectGroup>
                    </SelectContent>
                  </Select>
                ) : (
                  <>
                    <Input
                      id="eq-wp-org"
                      value={currentWorkplace ? formatOrganization(currentWorkplace.organizationId) : ""}
                      readOnly
                      disabled
                    />
                    <FieldDescription>Организацию существующего рабочего места изменить нельзя.</FieldDescription>
                  </>
                )}
              </Field>

              <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
                <Field>
                  <FieldLabel htmlFor="eq-wp-code">Код</FieldLabel>
                  <Input
                    id="eq-wp-code"
                    value={code}
                    onChange={(e) => setCode(e.target.value)}
                    placeholder="KASSA-01"
                    maxLength={128}
                    disabled={submitting}
                    required
                  />
                </Field>
                <Field className="sm:col-span-2">
                  <FieldLabel htmlFor="eq-wp-name">Наименование</FieldLabel>
                  <Input
                    id="eq-wp-name"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    placeholder="Например, Магазин № 1 · Касса № 1"
                    maxLength={512}
                    disabled={submitting}
                    required
                  />
                </Field>
              </div>

              {mode === "edit" && (
                <Field orientation="horizontal" className="rounded-lg border px-3 py-2.5">
                  <div className="flex flex-1 flex-col gap-0.5">
                    <FieldLabel htmlFor="eq-wp-enabled">Рабочее место включено</FieldLabel>
                    <FieldDescription>
                      Отключённое место скрыто от операторов, новые привязки и проверки на нём запрещены.
                    </FieldDescription>
                  </div>
                  <Switch
                    id="eq-wp-enabled"
                    checked={enabled}
                    onCheckedChange={setEnabled}
                    disabled={submitting}
                  />
                </Field>
              )}

              <Field>
                <div className="flex items-center justify-between gap-2">
                  <FieldLabel htmlFor="eq-wp-user-search">Назначенные пользователи</FieldLabel>
                  <span className="text-xs text-muted-foreground">
                    Выбрано: {selectedUserIds.length}
                  </span>
                </div>

                {selectedUserIds.length > 0 ? (
                  <div className="flex flex-wrap gap-1.5 rounded-md border bg-muted/30 p-2" data-testid="selected-users-chips">
                    {selectedUserIds.map((uid) => {
                      const info = knownUsers.get(uid)
                      const label = info ? `${info.displayName} (${info.email})` : `${uid.slice(0, 8)}…`
                      const inactive = info !== undefined && !info.active
                      return (
                        <Badge
                          key={uid}
                          variant={inactive ? "destructive" : "secondary"}
                          className="gap-1 pr-1 font-normal"
                        >
                          <span className="max-w-56 truncate">{label}</span>
                          {inactive && <span className="text-[10px]">(неактивен)</span>}
                          <button
                            type="button"
                            className="ml-0.5 rounded-sm p-0.5 hover:bg-foreground/10"
                            onClick={() => toggleUser(uid)}
                            disabled={submitting}
                            aria-label={`Снять назначение ${label}`}
                          >
                            <X className="size-3" />
                          </button>
                        </Badge>
                      )
                    })}
                  </div>
                ) : (
                  <p className="text-xs text-muted-foreground">
                    Никто не назначен. Сохранение с пустым списком снимет все назначения с этого рабочего места.
                  </p>
                )}

                {inactiveSelectedUsers.length > 0 && (
                  <Alert variant="destructive">
                    <AlertCircle className="size-4" />
                    <AlertDescription>
                      Среди назначенных есть неактивный пользователь — снимите его назначение перед сохранением.
                    </AlertDescription>
                  </Alert>
                )}

                <div className="relative">
                  <Search className="pointer-events-none absolute left-2.5 top-2.5 size-4 text-muted-foreground" aria-hidden />
                  <Input
                    id="eq-wp-user-search"
                    value={userSearch}
                    onChange={(e) => setUserSearch(e.target.value)}
                    placeholder="Поиск по имени или email (выбранные пользователи сохраняются)"
                    className="pl-8"
                    disabled={submitting}
                  />
                </div>

                {usersError && (
                  <Alert variant="destructive">
                    <AlertCircle className="size-4" />
                    <AlertDescription>{usersError.message}</AlertDescription>
                  </Alert>
                )}

                <ScrollArea className="h-44 rounded-md border">
                  <div className="flex flex-col divide-y p-1">
                    {usersLoading && filteredUsers.length === 0 ? (
                      <div className="flex items-center justify-center gap-2 py-8 text-xs text-muted-foreground">
                        <Loader2 className="size-4 animate-spin" aria-hidden />
                        Загрузка пользователей…
                      </div>
                    ) : filteredUsers.length === 0 ? (
                      <div className="py-8 text-center text-xs text-muted-foreground">
                        {debouncedSearch.trim()
                          ? "По фильтру пользователи не найдены. Ранее выбранные назначения сохранены выше."
                          : "Активные пользователи не найдены."}
                      </div>
                    ) : (
                      filteredUsers.map((user) => {
                        const checked = selectedSet.has(user.id)
                        const inputId = `eq-user-${user.id}`
                        return (
                          <label
                            key={user.id}
                            htmlFor={inputId}
                            className="flex min-h-10 cursor-pointer items-center gap-2.5 rounded px-2 py-1.5 text-sm hover:bg-muted/60"
                          >
                            <Checkbox
                              id={inputId}
                              checked={checked}
                              onCheckedChange={() => toggleUser(user.id)}
                              disabled={submitting}
                            />
                            <span className="min-w-0 flex-1">
                              <span className="block truncate font-medium">{user.displayName}</span>
                              <span className="block truncate text-xs text-muted-foreground">{user.email}</span>
                            </span>
                            {checked && <UserCheck className="size-4 shrink-0 text-primary" aria-hidden />}
                          </label>
                        )
                      })
                    )}
                  </div>
                </ScrollArea>
                <FieldDescription>
                  Поиск меняет только видимый список ниже и не сбрасывает ранее выбранные назначения.
                </FieldDescription>
              </Field>
            </FieldGroup>

            <DialogFooter className="gap-2">
              <Button
                type="button"
                variant="outline"
                className="min-h-10 sm:min-h-9"
                onClick={() => requestClose(false)}
                disabled={submitting}
              >
                Отмена
              </Button>
              <Button
                type="submit"
                className="min-h-10 sm:min-h-9"
                disabled={submitting || missingAssignmentsOnEdit || inactiveSelectedUsers.length > 0}
                data-testid="workplace-save-button"
              >
                {submitting && <Loader2 data-icon="inline-start" className="animate-spin" />}
                {mode === "create" ? "Создать место" : "Сохранить"}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <AlertDialog open={confirmDiscardOpen} onOpenChange={setConfirmDiscardOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Закрыть без сохранения?</AlertDialogTitle>
            <AlertDialogDescription>
              В карточке рабочего места есть несохранённые изменения. Если закрыть окно сейчас, они будут потеряны.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Вернуться к редактированию</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                markClean()
                setConfirmDiscardOpen(false)
                onOpenChange(false)
              }}
            >
              Закрыть без сохранения
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={confirmDisableOpen} onOpenChange={setConfirmDisableOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Отключить рабочее место «{name || workplace?.name}»?</AlertDialogTitle>
            <AlertDialogDescription>
              Операторы потеряют доступ к этому рабочему месту, а запуск новых проверок и привязок станет недоступен до повторного включения. История проверок сохранится.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Отмена</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                setConfirmDisableOpen(false)
                void executeSave()
              }}
            >
              Отключить место
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}
