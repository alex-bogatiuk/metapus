"use client"

import useSWR from "swr"
import { KeyRound, Lock, ShieldCheck } from "lucide-react"

import type { CryptoProviderAccountResponse as CryptoProviderAccount } from "@/configuration/crypto/types/generated/http-contracts"
import { ProviderCredentialsFields } from "@/configuration/crypto/components/catalogs/provider-credentials-fields"
import { useProviderAccountForm } from "@/configuration/crypto/hooks/useProviderAccountForm"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { ReferenceField } from "@/components/shared/reference-field"

import { cryptoApi } from "@/configuration/crypto/lib/api"

interface ProviderAccountCredentialsDialogProps {
  onClose: () => void
  networkId: string
  account?: CryptoProviderAccount | null
  onSaved: (account: CryptoProviderAccount, isNew: boolean) => void
}

export function ProviderAccountCredentialsDialog({
  onClose,
  networkId,
  account,
  onSaved,
}: ProviderAccountCredentialsDialogProps) {
  const isNew = !account
  const { data } = useSWR(
    isNew ? ["provider-tokens", networkId] : null,
    () => cryptoApi.tokens.list({
      limit: 1, filter: [{ field: "networkId", fieldType: "reference", operator: "eq", value: networkId }],
    })
  )
  const defaultToken = data?.items.find(token => token.networkId === networkId)
  const { fields, change, save, saving } = useProviderAccountForm(account ?? undefined, {
    networkId, defaultTokenId: defaultToken?.id,
  })
  const { name, provider, balanceTokenId, externalAccountRef, credentials, isActive } = fields

  const handleSave = async () => {
    const saved = await save()
    if (!saved) return
    onSaved(saved, isNew)
  }

  return (
    <Dialog open onOpenChange={(open) => { if (!open && !saving) onClose() }}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <div className="flex items-center justify-between">
            <DialogTitle className="flex items-center gap-2 text-base">
              <KeyRound className="size-4 text-primary" />
              {isNew ? "Новый аккаунт провайдера" : `Настройка ключей: ${account?.name}`}
            </DialogTitle>
            <Badge variant="outline" className="gap-1 font-mono text-[10px]">
              <Lock className="size-3 text-emerald-500" />
              AES-256-GCM
            </Badge>
          </div>
          <DialogDescription className="text-xs">
            {isNew
              ? "Создайте аккаунт и укажите API-ключи для автоматической аренды энергии."
              : "Учетные данные шифруются в БД. Оставьте поля пустыми, если не хотите изменять текущие ключи."}
          </DialogDescription>
        </DialogHeader>

        <div inert={saving} className="space-y-3.5 py-1">
          {account?.hasCredentials ? (
            <div className="rounded-md border border-emerald-500/20 bg-emerald-500/10 p-2.5 flex items-center justify-between text-xs">
              <div className="flex items-center gap-2 text-emerald-900 dark:text-emerald-200">
                <ShieldCheck className="size-4 text-emerald-600 dark:text-emerald-400 shrink-0" />
                <span>Ключи настроены: <strong className="font-mono">{account.maskedApiKey || "Заданы"}</strong></span>
              </div>
              <span className="text-muted-foreground font-mono text-[10px]">v{account.credentialsVersion}</span>
            </div>
          ) : null}

          <div className="grid grid-cols-2 gap-3">
            <div className="space-y-1">
              <Label htmlFor="dlg-name" className="text-xs">Наименование <span className="text-destructive">*</span></Label>
              <Input
                id="dlg-name"
                value={name}
                onChange={(e) => change({ name: e.target.value })}
                placeholder="ITRX Основной"
                className="h-8 text-xs"
              />
            </div>
            <div className="space-y-1">
              <Label htmlFor="dlg-provider" className="text-xs">Провайдер</Label>
              <Select value={provider} onValueChange={(provider) => change({ provider })}>
                <SelectTrigger id="dlg-provider" className="h-8 text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="itrx">ITRX (Tron Energy)</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>

          <div className="grid grid-cols-2 gap-3">
            <div className="space-y-1">
              <Label className="text-xs">Токен баланса <span className="text-destructive">*</span></Label>
              <ReferenceField
                apiEndpoint="/catalog/tokens"
                value={balanceTokenId}
                displayName={balanceTokenId === defaultToken?.id ? defaultToken.name : undefined}
                onChange={(balanceTokenId) => change({ balanceTokenId })}
                placeholder="Токен (TRX)"
                compact
              />
            </div>
            <div className="space-y-1">
              <Label htmlFor="dlg-ref" className="text-xs">Внешний ID / Референс</Label>
              <Input
                id="dlg-ref"
                value={externalAccountRef}
                onChange={(e) => change({ externalAccountRef: e.target.value })}
                placeholder="Субаккаунт или логин"
                className="h-8 text-xs font-mono"
              />
            </div>
          </div>

          <div className="rounded-md border p-3 space-y-3 bg-muted/20">
            <div className="flex items-center justify-between">
              <span className="text-xs font-medium flex items-center gap-1.5">
                <Lock className="size-3 text-muted-foreground" />
                Секреты API (Write-Only)
              </span>
              <span className="text-[10px] text-muted-foreground font-mono">Защищено</span>
            </div>

            <ProviderCredentialsFields
              value={credentials}
              hasCredentials={account?.hasCredentials ?? false}
              onChange={(credentials) => change({ credentials })}
            />
          </div>

          <div className="flex items-center justify-between pt-1">
            <div className="space-y-0.5">
              <Label htmlFor="dlg-active" className="text-xs cursor-pointer">Активен для аренды</Label>
              <p className="text-[10px] text-muted-foreground">Использовать в маршрутизации заказов</p>
            </div>
            <Switch
              id="dlg-active"
              checked={isActive}
              onCheckedChange={(isActive) => change({ isActive })}
            />
          </div>
        </div>

        <DialogFooter className="gap-2 sm:gap-0">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={onClose}
            disabled={saving}
          >
            Отмена
          </Button>
          <Button
            type="button"
            size="sm"
            onClick={handleSave}
            disabled={saving}
          >
            {saving ? "Сохранение..." : isNew ? "Создать аккаунт" : "Сохранить"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
