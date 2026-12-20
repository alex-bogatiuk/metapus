import { formatMinorUnits } from "@/lib/format"
import type { CryptoTokenResponse } from "@/configuration/crypto/types/generated/http-contracts"

type DisplayToken = Pick<CryptoTokenResponse, "decimalPlaces" | "symbol" | "code">

/** A historical amount has no implied asset, even when the form has a selected token. */
export function treasuryAmount(minor: string, token?: DisplayToken): string {
  if (!token) return `${minor} мин. ед. (токен неизвестен)`
  return `${formatMinorUnits(minor, token.decimalPlaces)} ${token.symbol || token.code}`.trim()
}
