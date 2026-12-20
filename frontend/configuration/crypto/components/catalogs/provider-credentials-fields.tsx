"use client"

import { useId, useState } from "react"
import { Eye, EyeOff } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { newCredentials, type Credentials } from "@/configuration/crypto/lib/provider-account"

export function ProviderCredentialsFields({ value, onChange, hasCredentials }: {
  value: Credentials
  onChange: (value: Credentials) => void
  hasCredentials: boolean
}) {
  const id = useId()
  const [visible, setVisible] = useState(false)
  const suffix = hasCredentials ? " (для замены)" : ""
  const field = (name: keyof Credentials) => ({
    id: id + name,
    value: value[name],
    onChange: (event: React.ChangeEvent<HTMLInputElement>) => onChange({ ...value, [name]: event.target.value }),
  })

  return (
    <div className="grid gap-3 sm:grid-cols-2">
      <div className="space-y-1.5">
        <Label htmlFor={id + "baseUrl"}>Базовый URL API</Label>
        <Input {...field("baseUrl")} placeholder={newCredentials.baseUrl} className="font-mono" />
      </div>
      <div className="space-y-1.5">
        <Label htmlFor={id + "callbackUrl"}>Callback URL</Label>
        <Input {...field("callbackUrl")} placeholder="https://…" className="font-mono" />
      </div>
      <div className="space-y-1.5">
        <Label htmlFor={id + "apiKey"}>API Key{suffix}</Label>
        <Input {...field("apiKey")} autoComplete="off" className="font-mono"
          placeholder={hasCredentials ? "••••••••" : "Введите API-ключ"} />
      </div>
      <div className="space-y-1.5">
        <Label htmlFor={id + "apiSecret"}>API Secret{suffix}</Label>
        <div className="relative">
          <Input {...field("apiSecret")} type={visible ? "text" : "password"} className="pr-9 font-mono"
            autoComplete="new-password" placeholder={hasCredentials ? "••••••••" : "Введите секрет API"} />
          <Button type="button" variant="ghost" size="icon" className="absolute right-0 top-0 h-full w-9"
            aria-label={visible ? "Скрыть секрет" : "Показать секрет"} onClick={() => setVisible(!visible)}>
            {visible ? <EyeOff /> : <Eye />}
          </Button>
        </div>
      </div>
    </div>
  )
}
