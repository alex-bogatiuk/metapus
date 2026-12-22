"use client"

import { useEffect, useState } from "react"
import { usePathname, useRouter } from "next/navigation"
import { toast } from "sonner"
import {
  ShieldCheck,
  ShieldAlert,
  KeyRound,
  Lock,
  Server,
} from "lucide-react"

import { ApiError } from "@/lib/api"
import type { EntityFormProps } from "@/lib/entity-registry"
import { ProviderCredentialsFields } from "@/configuration/crypto/components/catalogs/provider-credentials-fields"
import { useProviderAccountForm } from "@/configuration/crypto/hooks/useProviderAccountForm"
import type { CryptoProviderAccountResponse } from "@/configuration/crypto/types/generated/http-contracts"
import { useTabTitle } from "@/hooks/useTabTitle"
import { useTabDirty } from "@/hooks/useTabDirty"
import { useCloseTab } from "@/hooks/useCloseTab"
import { useTabsStore } from "@/stores/useTabsStore"
import { FormToolbar } from "@/components/shared/form-toolbar"
import { ReferenceField } from "@/components/shared/reference-field"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Switch } from "@/components/ui/switch"
import { Badge } from "@/components/ui/badge"
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { ScrollArea } from "@/components/ui/scroll-area"

import { cryptoApi } from "@/configuration/crypto/lib/api"

export default function CryptoProviderAccountForm({ id }: EntityFormProps) {
  return !id || id === "new" ? <Editor key="new" /> : <ExistingAccount key={id} id={id} />
}

function ExistingAccount({ id }: { id: string }) {
  const [account, setAccount] = useState<CryptoProviderAccountResponse>()
  const [error, setError] = useState<string>()
  useEffect(() => {
    let cancelled = false
    cryptoApi.cryptoProviderAccounts.get(id).then(
      data => { if (!cancelled) setAccount(data) },
      err => {
        if (cancelled) return
        const message = err instanceof ApiError ? err.parsedBody?.message : undefined
        setError(message ?? "Не удалось загрузить данные аккаунта")
      },
    )
    return () => { cancelled = true }
  }, [id])

  if (error) return <p role="alert" className="p-6 text-destructive">{error}</p>
  if (!account) {
    return (
      <div className="relative flex h-full flex-col overflow-hidden bg-workspace-surface">
        <div className="flex flex-col gap-6 p-6 max-w-5xl mx-auto w-full">
          <Skeleton className="h-10 w-64" />
          <div className="grid gap-6 md:grid-cols-2">
            <Skeleton className="h-64 rounded-xl" />
            <Skeleton className="h-64 rounded-xl" />
          </div>
        </div>
      </div>
    )
  }

  return <Editor initial={account} />
}

function Editor({ initial }: { initial?: CryptoProviderAccountResponse }) {
  const id = initial?.id
  const isNew = !initial
  const router = useRouter()
  const pathname = usePathname()
  const { closeOne, closeAndShowInList } = useCloseTab()
  const { markDirty, markClean } = useTabDirty()

  const { fields, record, change, save, saving } = useProviderAccountForm(initial, { onDirty: markDirty })
  const { code, name, provider, networkId, balanceTokenId, externalAccountRef, isActive, credentials } = fields
  const { hasCredentials = false, maskedApiKey, credentialsVersion, credentialsUpdatedAt, version } = record ?? {}

  useTabTitle(name || (isNew ? undefined : "Аккаунт провайдера"), "Аккаунт провайдера", isNew ? "новый" : undefined)

  const handleClose = () => {
    if (!isNew && id) {
      closeAndShowInList(pathname, "/catalogs/crypto-provider-accounts", id)
      return
    }
    closeOne(pathname)
    router.push("/catalogs/crypto-provider-accounts")
  }

  const handleSave = async (andClose: boolean) => {
    const saved = await save()
    if (!saved) return
    markClean()
    toast.success(isNew ? "Аккаунт успешно создан" : "Данные аккаунта сохранены")
    if (andClose) {
      closeOne(pathname)
      router.push("/catalogs/crypto-provider-accounts")
    } else if (isNew) {
      const editUrl = "/catalogs/crypto-provider-accounts/" + saved.id
      useTabsStore.getState().openTab({ id: editUrl, url: editUrl, title: saved.name, isDirty: false })
      closeOne(pathname)
      router.push(editUrl)
    }
  }

  return (
    <div className="relative flex h-full flex-col overflow-hidden bg-workspace-surface">
      <FormToolbar
        title={isNew ? "Новый аккаунт крипто-провайдера" : name || "Аккаунт крипто-провайдера"}
        status={{
          label: isActive ? "Активен" : "Неактивен",
          variant: isActive ? "success" : "secondary",
        }}
        primaryAction={{
          label: "Записать и закрыть",
          onClick: () => handleSave(true),
          disabled: saving,
        }}
        secondaryActions={[
          {
            label: "Записать",
            onClick: () => handleSave(false),
            disabled: saving,
          },
        ]}
        backHref="/catalogs/crypto-provider-accounts"
        onClose={handleClose}
      />

      <ScrollArea className="flex-1">
        <main inert={saving} className="p-6 max-w-5xl w-full mx-auto space-y-6">
        {/* Card 1: Main configuration */}
        <Card>
          <CardHeader>
            <CardTitle className="text-base flex items-center gap-2">
              <Server className="size-4 text-primary" />
              Основные параметры аккаунта
            </CardTitle>
            <CardDescription>
              Настройка провайдера аренды вычислительных ресурсов (Tron Energy / Bandwidth)
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div className="space-y-1.5">
                <Label htmlFor="account-name">
                  Наименование <span className="text-destructive">*</span>
                </Label>
                <Input
                  id="account-name"
                  value={name}
                  onChange={(e) => change({ name: e.target.value })}
                  placeholder="Например: ITRX Основной пул Nile"
                />
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="account-code">Код сущности</Label>
                <Input
                  id="account-code"
                  value={code}
                  onChange={(e) => change({ code: e.target.value })}
                  placeholder="Авто или произвольный код"
                  className="font-mono text-sm"
                />
              </div>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div className="space-y-1.5">
                <Label htmlFor="account-provider">
                  Провайдер <span className="text-destructive">*</span>
                </Label>
                <Select
                  value={provider}
                  onValueChange={(val) => change({ provider: val })}
                >
                  <SelectTrigger id="account-provider">
                    <SelectValue placeholder="Выберите провайдера" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="itrx">ITRX (Аренда энергии Tron)</SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div className="space-y-1.5">
                <Label>
                  Блокчейн-сеть <span className="text-destructive">*</span>
                </Label>
                <ReferenceField
                  apiEndpoint="/catalog/blockchain-networks"
                  value={networkId}
                  onChange={(val) => change({ networkId: val })}
                  placeholder="Выберите сеть (например, Tron Nile)"
                />
              </div>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div className="space-y-1.5">
                <Label>
                  Токен баланса депозита <span className="text-destructive">*</span>
                </Label>
                <ReferenceField
                  apiEndpoint="/catalog/tokens"
                  value={balanceTokenId}
                  onChange={(val) => change({ balanceTokenId: val })}
                  placeholder="Выберите токен (например, TRX)"
                />
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="external-account-ref">Внешний ID / Референс аккаунта</Label>
                <Input
                  id="external-account-ref"
                  value={externalAccountRef}
                  onChange={(e) => change({ externalAccountRef: e.target.value })}
                  placeholder="Логин или ID субаккаунта на платформе"
                  className="font-mono text-sm"
                />
              </div>
            </div>

            <div className="flex items-center justify-between pt-2 border-t">
              <div className="space-y-0.5">
                <Label htmlFor="is-active" className="cursor-pointer">Активен для аренды</Label>
                <p className="text-xs text-muted-foreground">
                  Отключите, если хотите временно исключить аккаунт из автоматической ротации
                </p>
              </div>
              <Switch
                id="is-active"
                checked={isActive}
                onCheckedChange={(val) => change({ isActive: val })}
              />
            </div>
          </CardContent>
        </Card>

        {/* Card 2: Security & Credentials */}
        <Card className="border-primary/20">
          <CardHeader>
            <div className="flex items-center justify-between">
              <CardTitle className="text-base flex items-center gap-2">
                <KeyRound className="size-4 text-primary" />
                Учетные данные API провайдера
              </CardTitle>
              <Badge variant="outline" className="gap-1 font-mono text-xs">
                <Lock className="size-3 text-emerald-500" />
                AES-256-GCM
              </Badge>
            </div>
            <CardDescription>
              Сохранённые ключи и секреты нельзя прочитать. Оставьте поля пустыми, чтобы сохранить текущие значения.
            </CardDescription>
          </CardHeader>

          <CardContent className="space-y-4">
            {hasCredentials ? (
              <div className="rounded-lg border border-emerald-500/20 bg-emerald-500/10 p-3.5 flex items-start gap-3">
                <ShieldCheck className="size-5 text-emerald-600 dark:text-emerald-400 shrink-0 mt-0.5" />
                <div className="text-sm space-y-1">
                  <div className="font-semibold text-emerald-900 dark:text-emerald-200 flex items-center gap-2">
                    Учетные данные настроены и зашифрованы
                    {maskedApiKey ? (
                      <span className="font-mono font-normal text-xs px-2 py-0.5 rounded bg-emerald-500/20 text-emerald-800 dark:text-emerald-300">
                        {maskedApiKey}
                      </span>
                    ) : null}
                  </div>
                  <p className="text-xs text-muted-foreground">
                    Версия ключей #{credentialsVersion}
                    {credentialsUpdatedAt
                      ? ` · Обновлены ${new Date(credentialsUpdatedAt).toLocaleString()}`
                      : ""}
                    . Оставьте поля ключей пустыми, чтобы сохранить текущие настройки.
                  </p>
                </div>
              </div>
            ) : (
              <div className="rounded-lg border border-amber-500/20 bg-amber-500/10 p-3.5 flex items-start gap-3">
                <ShieldAlert className="size-5 text-amber-600 dark:text-amber-400 shrink-0 mt-0.5" />
                <div className="text-sm space-y-1">
                  <div className="font-semibold text-amber-900 dark:text-amber-200">
                    Учетные данные не заданы
                  </div>
                  <p className="text-xs text-muted-foreground">
                    Воркер платформы не сможет выполнять автоматическую аренду ресурсов для этого аккаунта, пока не будут указаны API-ключи.
                  </p>
                </div>
              </div>
            )}

            <ProviderCredentialsFields
              key={version}
              value={credentials}
              hasCredentials={hasCredentials}
              onChange={(value) => change({ credentials: value })}
            />

            <div className="flex items-center gap-2 text-xs text-muted-foreground pt-1">
              <Lock className="size-3 text-muted-foreground/80 shrink-0" />
              <span>
                Ключи шифруются симметричным ключом до записи в БД и никогда не передаются в сторонние логи.
              </span>
            </div>
          </CardContent>
        </Card>
        </main>
      </ScrollArea>
    </div>
  )
}
