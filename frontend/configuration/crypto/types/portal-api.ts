export type MerchantNetworkPolicyMode = "off" | "warn" | "enforce"
export type MerchantNetworkSurface = "portal" | "api"

export interface InvoiceFilterParams {
  merchantId?: string
  status?: string
  search?: string
  token?: string
  dateFrom?: string
  dateTo?: string
  sort?: string
  order?: "asc" | "desc"
  limit?: number
  offset?: number
}

export type WithdrawalRiskClass = "low" | "medium" | "high" | "unknown"

export interface DepositAddressFilterParams {
  merchantId?: string
  networkId?: string
  search?: string
  limit?: number
  offset?: number
}
