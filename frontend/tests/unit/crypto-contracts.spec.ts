import { expect, test } from "@playwright/test"
import { treasuryAmount } from "@/configuration/crypto/lib/treasury-amount"
import { providerAccountPayload } from "@/configuration/crypto/lib/provider-account"
import { ids } from "../helpers"

test("treasury displays exact units using only the asset of the operation", () => {
  const token = { symbol: "USDT", code: "USDT_TRON", decimalPlaces: 6 }
  expect(treasuryAmount("1250000", token)).toBe("1.25 USDT")
  expect(treasuryAmount("100", { ...token, decimalPlaces: 0 })).toBe("100 USDT")
  expect(treasuryAmount("12345678901234567890123", { ...token, symbol: "ETH", decimalPlaces: 18 }))
    .toBe("12345.678901234567890123 ETH")
  expect(treasuryAmount("1250000")).toBe("1250000 мин. ед. (токен неизвестен)")
})

test("provider forms omit unchanged secrets and preserve an explicit deactivation", () => {
  const fields = { name: "Account", provider: "itrx", networkId: ids.network, balanceTokenId: ids.token, isActive: false }
  expect(providerAccountPayload({ ...fields, apiKey: "", apiSecret: " ", callbackUrl: "" })).toEqual({ payload: fields })
  expect(providerAccountPayload({ ...fields, name: " Account ", apiSecret: " value " }))
    .toEqual({ payload: { ...fields, apiSecret: "value" } })
  expect(providerAccountPayload({ ...fields, balanceTokenId: "" })).toHaveProperty("error")
})
