import type { JsonObject } from "@/lib/json-value"
import type * as Wire from "@/types/generated/http-contracts"
/**
 * Shared types for Catalog entities.
 */

/** Attributes — arbitrary key-value map (mirrors entity.Attributes). */
export type Attributes = JsonObject

/** Request DTO for setting/clearing deletion mark. */
export type SetDeletionMarkRequest = Wire.SetDeletionMarkRequest

// ── Counterparty ────────────────────────────────────────────────────────

export type CounterpartyResponse = Wire.CounterpartyResponse
export type CreateCounterpartyRequest = Wire.CreateCounterpartyRequest
export type UpdateCounterpartyRequest = Wire.UpdateCounterpartyRequest

// ── Organization ────────────────────────────────────────────────────────

export type OrganizationResponse = Wire.OrganizationResponse
export type CreateOrganizationRequest = Wire.CreateOrganizationRequest
export type UpdateOrganizationRequest = Wire.UpdateOrganizationRequest

// ── Currency ───────────────────────────────────────────────────────────

export type CurrencyResponse = Wire.CurrencyResponse

export interface CreateCurrencyRequest {
  code?: string
  name: string
  isoCode?: string | null
  isoNumericCode?: string | null
  symbol?: string | null
  decimalPlaces: number
  isBase: boolean
  country?: string | null
}

export interface UpdateCurrencyRequest {
  code?: string
  name: string
  isoCode?: string | null
  isoNumericCode?: string | null
  symbol?: string | null
  decimalPlaces: number
  isBase: boolean
  country?: string | null
  version: number
}

// ── Contract ───────────────────────────────────────────────────────────

export type ContractType = "supply" | "sale" | "other"

export type ContractResponse = Wire.ContractResponse

export interface CreateContractRequest {
  code?: string
  name: string
  counterpartyId: string
  type: ContractType
  currencyId?: string | null
  validFrom?: string | null
  validTo?: string | null
  paymentTermDays: number
  description?: string | null
}

export interface UpdateContractRequest {
  code?: string
  name: string
  counterpartyId: string
  type: ContractType
  currencyId?: string | null
  validFrom?: string | null
  validTo?: string | null
  paymentTermDays: number
  description?: string | null
  version: number
}
