import type { FieldRule } from "@/hooks/useFormValidation"
import type { IntegrationProviderResponse } from "@/types/generated/http-contracts"

interface PoolFields {
  kind: string
  provider: string
  name: string
  isActive: boolean
  accountIds: string[]
}

export function integrationPoolFieldRules(providers: readonly IntegrationProviderResponse[], isNew: boolean): FieldRule<PoolFields>[] {
  const validProvider = (provider: string) => providers.some(p => p.id === provider && (!isNew || p.canCreate))
  const needsKind = (s: PoolFields) => isNew && !s.kind && !s.provider
  const providerError = "Выберите назначение и провайдера."

  return [
    { field: "kind", validate: s => needsKind(s) ? providerError : null },
    { field: "provider", validate: s => !needsKind(s) && !validProvider(s.provider) ? providerError : null },
    { field: "name", validate: s => s.provider && !s.name.trim() ? "Укажите наименование" : null },
    { field: "accountIds", validate: s => s.provider && s.isActive && !s.accountIds.length ? "Добавьте аккаунты или отключите пул" : null },
  ]
}
