import type * as Wire from "@/types/generated/http-contracts"
/**
 * Shared types for Catalog entities.
 */

/** Request DTO for setting/clearing deletion mark. */
export type SetDeletionMarkRequest = Wire.SetDeletionMarkRequest

// ── Counterparty ────────────────────────────────────────────────────────

export type CounterpartyListRow = Wire.CounterpartyListRow
export type CounterpartyResponse = Wire.CounterpartyResponse
export type CreateCounterpartyRequest = Wire.CreateCounterpartyRequest
export type UpdateCounterpartyRequest = Wire.UpdateCounterpartyRequest

// ── Organization ────────────────────────────────────────────────────────

export type OrganizationListRow = Wire.OrganizationListRow
export type OrganizationResponse = Wire.OrganizationResponse
export type CreateOrganizationRequest = Wire.CreateOrganizationRequest
export type UpdateOrganizationRequest = Wire.UpdateOrganizationRequest
