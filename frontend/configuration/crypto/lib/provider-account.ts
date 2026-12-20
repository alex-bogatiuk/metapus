import type { CreateCryptoProviderAccountRequest, CryptoProviderAccountResponse } from "@/configuration/crypto/types/generated/http-contracts"

export type Credentials = Required<Pick<CreateCryptoProviderAccountRequest, "baseUrl" | "callbackUrl" | "apiKey" | "apiSecret">>

const emptyCredentials: Credentials = { baseUrl: "", callbackUrl: "", apiKey: "", apiSecret: "" }
export const newCredentials: Credentials = { ...emptyCredentials, baseUrl: "https://api.itrx.io" }

export function providerAccountFields(account?: CryptoProviderAccountResponse, networkId = "") {
  return {
    code: account?.code ?? "",
    name: account?.name ?? "",
    provider: account?.provider ?? "itrx",
    networkId: account?.networkId ?? networkId,
    balanceTokenId: account?.balanceTokenId,
    externalAccountRef: account?.externalAccountRef ?? "",
    isActive: account?.isActive ?? true,
    credentials: account ? emptyCredentials : newCredentials,
  }
}

export function providerAccountPayload(input: CreateCryptoProviderAccountRequest) {
  const name = input.name.trim()
  const provider = input.provider.trim()
  if (!name) return { error: "Укажите наименование аккаунта" } as const
  if (!provider) return { error: "Выберите провайдера" } as const
  if (!input.networkId) return { error: "Выберите блокчейн-сеть" } as const
  if (!input.balanceTokenId) return { error: "Выберите токен баланса" } as const

  const payload: CreateCryptoProviderAccountRequest = {
    name, provider, networkId: input.networkId, balanceTokenId: input.balanceTokenId, isActive: input.isActive,
  }
  // An omitted write-only field preserves its stored value on update.
  for (const key of ["code", "externalAccountRef", "baseUrl", "apiKey", "apiSecret", "callbackUrl"] as const) {
    const value = input[key]?.trim()
    if (value) payload[key] = value
  }
  return { payload } as const
}
