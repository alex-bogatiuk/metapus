import type * as Platform from "@/types/generated/http-contracts"
import type * as Wire from "@/configuration/crypto/types/generated/http-contracts"
import "./contracts" // registers the configuration's route contracts before any request
import { apiFetch, createScopedClient } from "@/lib/api/core"
import { downloadBlob } from "@/lib/download"

// The merchant portal is the configuration's own backend surface, /portal/v1.
const { fetch: portalFetch, fetchBlob: portalFetchBlob } = createScopedClient("portal")

export const portalApi = {
    merchants: () =>
        portalFetch<Wire.PortalMerchantListResponse>("/merchants"),

    summary: (merchantId?: string) => {
        const qs = merchantId ? `?merchant_id=${encodeURIComponent(merchantId)}` : ""
        return portalFetch<Wire.PortalSummaryResponse>(`/dashboard/summary${qs}`)
    },

    currencies: (merchantId?: string) => {
        const qs = merchantId ? `?merchant_id=${encodeURIComponent(merchantId)}` : ""
        return portalFetch<Wire.PortalCurrencyListResponse>(`/dashboard/currencies${qs}`)
    },

    chart: (period: "7d" | "30d" | "90d" = "30d", merchantId?: string) => {
        const params: string[] = [`period=${period}`]
        if (merchantId) params.push(`merchant_id=${encodeURIComponent(merchantId)}`)
        return portalFetch<Wire.PortalChartResponse>(`/dashboard/chart?${params.join("&")}`)
    },

    funnel: (merchantId?: string) => {
        const qs = merchantId ? `?merchant_id=${encodeURIComponent(merchantId)}` : ""
        return portalFetch<Wire.PortalFunnelResponse>(`/dashboard/funnel${qs}`)
    },

    balance: (merchantId?: string) => {
        const qs = merchantId ? `?merchant_id=${encodeURIComponent(merchantId)}` : ""
        return portalFetch<Wire.PortalBalanceResponse>(`/balances${qs}`)
    },

    riskBalance: (merchantId: string) =>
        portalFetch<Wire.PortalRiskBalanceResponse>(
            `/balances/risk?${new URLSearchParams({ merchant_id: merchantId })}`
        ),

    invoices: (params?: import("@/configuration/crypto/types/portal-api").InvoiceFilterParams) => {
        const entries: [string, string][] = []
        if (params?.merchantId) entries.push(["merchant_id", params.merchantId])
        if (params?.status) entries.push(["status", params.status])
        if (params?.search) entries.push(["search", params.search])
        if (params?.token) entries.push(["token", params.token])
        if (params?.dateFrom) entries.push(["dateFrom", params.dateFrom])
        if (params?.dateTo) entries.push(["dateTo", params.dateTo])
        if (params?.sort) entries.push(["sort", params.sort])
        if (params?.order) entries.push(["order", params.order])
        if (params?.limit) entries.push(["limit", String(params.limit)])
        if (params?.offset) entries.push(["offset", String(params.offset)])
        const qs = entries.length > 0 ? "?" + new URLSearchParams(entries).toString() : ""
        return portalFetch<Wire.PortalInvoiceListResponse>(`/invoices${qs}`)
    },

    exportInvoicesCsv: async (params?: import("@/configuration/crypto/types/portal-api").InvoiceFilterParams) => {
        const entries: [string, string][] = []
        if (params?.merchantId) entries.push(["merchant_id", params.merchantId])
        if (params?.status) entries.push(["status", params.status])
        if (params?.search) entries.push(["search", params.search])
        if (params?.token) entries.push(["token", params.token])
        if (params?.dateFrom) entries.push(["dateFrom", params.dateFrom])
        if (params?.dateTo) entries.push(["dateTo", params.dateTo])
        const qs = entries.length > 0 ? "?" + new URLSearchParams(entries).toString() : ""

        const { blob, filename } = await portalFetchBlob(`/invoices/export${qs}`)

        downloadBlob(blob, filename)
    },

    apiKeys: {
        list: (merchantId: string) =>
            portalFetch<Wire.MerchantAPIKeyListResponse>(`/api-keys?merchant_id=${encodeURIComponent(merchantId)}`),
        create: (merchantId: string, body: Wire.CreateMerchantAPIKeyRequest) =>
            portalFetch<Wire.MerchantAPIKeyResponse>(`/api-keys?merchant_id=${encodeURIComponent(merchantId)}`, {
                method: "POST",
                body: JSON.stringify(body),
            }),
        revoke: (merchantId: string, keyId: string) =>
            portalFetch<void>(`/api-keys/${keyId}?merchant_id=${encodeURIComponent(merchantId)}`, {
                method: "DELETE",
            }),
    },

    paymentLinks: {
        list: (params?: { merchantId?: string; limit?: number; offset?: number }) => {
            const entries: [string, string][] = []
            if (params?.merchantId) entries.push(["merchant_id", params.merchantId])
            if (params?.limit) entries.push(["limit", String(params.limit)])
            if (params?.offset) entries.push(["offset", String(params.offset)])
            const qs = entries.length > 0 ? "?" + new URLSearchParams(entries).toString() : ""
            return portalFetch<Wire.PortalPaymentLinkListResponse>(`/payment-links${qs}`)
        },
        create: (merchantId: string, body: Wire.CreatePaymentLinkRequest) =>
            portalFetch<Wire.PortalPaymentLinkCreateResponse>(`/payment-links?merchant_id=${encodeURIComponent(merchantId)}`, {
                method: "POST",
                body: JSON.stringify(body),
            }),
    },

    settings: {
        get: (merchantId: string) =>
            portalFetch<Wire.PortalSettingsResponse>(`/settings?merchant_id=${encodeURIComponent(merchantId)}`),
        update: (merchantId: string, body: Wire.UpdatePortalSettingsRequest) =>
            portalFetch<Wire.PortalSettingsResponse>(`/settings?merchant_id=${encodeURIComponent(merchantId)}`, {
                method: "PATCH",
                body: JSON.stringify(body),
            }),
        fees: (merchantId: string) =>
            portalFetch<Wire.PortalFeeScheduleResponse>(
                `/settings/fees?merchant_id=${encodeURIComponent(merchantId)}`,
            ),
    },

    createInvoice: (merchantId: string, body: Wire.PortalCreateInvoiceRequest) =>
        portalFetch<Wire.PortalCreateInvoiceResponse>(
            `/invoices?merchant_id=${encodeURIComponent(merchantId)}`,
            { method: "POST", body: JSON.stringify(body) },
        ),

    invoiceDetail: (invoiceId: string, merchantId?: string) => {
        const qs = merchantId ? `?merchant_id=${encodeURIComponent(merchantId)}` : ""
        return portalFetch<Wire.PortalInvoiceDetailResponse>(`/invoices/${invoiceId}${qs}`)
    },

    refundablePayment: (merchantId: string, paymentId: string) =>
        portalFetch<Wire.PortalRefundablePaymentResponse>(
            `/payments/${encodeURIComponent(paymentId)}/refund?merchant_id=${encodeURIComponent(merchantId)}`,
        ),

    withdrawals: (params?: { merchantId?: string; status?: string; sort?: string; order?: "asc" | "desc"; limit?: number; offset?: number }) => {
        const entries: [string, string][] = []
        if (params?.merchantId) entries.push(["merchant_id", params.merchantId])
        if (params?.status) entries.push(["status", params.status])
        if (params?.sort) entries.push(["sort", params.sort])
        if (params?.order) entries.push(["order", params.order])
        if (params?.limit) entries.push(["limit", String(params.limit)])
        if (params?.offset) entries.push(["offset", String(params.offset)])
        const qs = entries.length > 0 ? "?" + new URLSearchParams(entries).toString() : ""
        return portalFetch<Wire.PortalWithdrawalListResponse>(`/withdrawals${qs}`)
    },

    withdrawalAddresses: (merchantId: string) =>
        portalFetch<Wire.PortalWithdrawalAddressListResponse>(
            `/withdrawal-addresses?merchant_id=${encodeURIComponent(merchantId)}`,
        ),

    addWithdrawalAddress: (merchantId: string, body: Wire.PortalAddWithdrawalAddressRequest) =>
        portalFetch<Wire.PortalWithdrawalAddressCreatedResponse>(
            `/withdrawal-addresses?merchant_id=${encodeURIComponent(merchantId)}`,
            { method: "POST", body: JSON.stringify(body) },
        ),

    removeWithdrawalAddress: (merchantId: string, addressId: string) =>
        portalFetch<void>(
            `/withdrawal-addresses/${addressId}?merchant_id=${encodeURIComponent(merchantId)}`,
            { method: "DELETE" },
        ),

    withdrawalRequests: (merchantId?: string) => {
        const qs = merchantId ? `?merchant_id=${encodeURIComponent(merchantId)}` : ""
        return portalFetch<Wire.PortalWithdrawalRequestListResponse>(`/withdrawal-requests${qs}`)
    },

    createWithdrawalRequest: (merchantId: string, body: Wire.PortalCreateWithdrawalRequest) =>
        portalFetch<Wire.PortalWithdrawalCreatedResponse>(
            `/withdrawal-requests?merchant_id=${encodeURIComponent(merchantId)}`,
            { method: "POST", body: JSON.stringify(body) },
        ),

    rejectWithdrawalRequest: (merchantId: string, id: string, reason?: string) =>
        portalFetch<Platform.StatusResponse>(
            `/withdrawal-requests/${id}/reject?merchant_id=${encodeURIComponent(merchantId)}`,
            { method: "POST", body: JSON.stringify({ reason: reason ?? "" }) },
        ),

    webhookEndpoints: {
        list: (merchantId: string) =>
            portalFetch<Wire.WebhookEndpointListResponse>(
                `/webhook-endpoints?merchant_id=${encodeURIComponent(merchantId)}`,
            ),
        create: (merchantId: string, body: Wire.CreateWebhookEndpointRequest) =>
            portalFetch<Wire.WebhookEndpointResponse>(
                `/webhook-endpoints?merchant_id=${encodeURIComponent(merchantId)}`,
                { method: "POST", body: JSON.stringify(body) },
            ),
        update: (merchantId: string, endpointId: string, body: Wire.UpdateWebhookEndpointRequest) =>
            portalFetch<Wire.WebhookEndpointResponse>(
                `/webhook-endpoints/${encodeURIComponent(endpointId)}?merchant_id=${encodeURIComponent(merchantId)}`,
                { method: "PATCH", body: JSON.stringify(body) },
            ),
        remove: (merchantId: string, endpointId: string) =>
            portalFetch<void>(
                `/webhook-endpoints/${encodeURIComponent(endpointId)}?merchant_id=${encodeURIComponent(merchantId)}`,
                { method: "DELETE" },
            ),
        rotateSecret: (merchantId: string, endpointId: string) =>
            portalFetch<Wire.WebhookEndpointResponse>(
                `/webhook-endpoints/${encodeURIComponent(endpointId)}/rotate-secret?merchant_id=${encodeURIComponent(merchantId)}`,
                { method: "POST" },
            ),
        test: (merchantId: string, endpointId: string) =>
            portalFetch<Wire.WebhookTestResponse>(
                `/webhook-endpoints/${encodeURIComponent(endpointId)}/test?merchant_id=${encodeURIComponent(merchantId)}`,
                { method: "POST" },
            ),
    },

    merchantEvents: (merchantId: string, params?: { limit?: number; offset?: number }) => {
        const entries: [string, string][] = [["merchant_id", merchantId]]
        if (params?.limit) entries.push(["limit", String(params.limit)])
        if (params?.offset) entries.push(["offset", String(params.offset)])
        return portalFetch<Wire.MerchantEventListResponse>(
            `/events?${new URLSearchParams(entries).toString()}`,
        )
    },

    eventDeliveries: (merchantId: string, eventId: string) =>
        portalFetch<Wire.MerchantEventDeliveriesResponse>(
            `/events/${encodeURIComponent(eventId)}/deliveries?merchant_id=${encodeURIComponent(merchantId)}`,
        ),

    redeliverEvent: (merchantId: string, eventId: string, endpointId: string) =>
        portalFetch<Platform.StatusResponse>(
            `/events/${encodeURIComponent(eventId)}/redeliver?merchant_id=${encodeURIComponent(merchantId)}`,
            { method: "POST", body: JSON.stringify({ endpointId }) },
        ),

    networkPolicies: {
        get: (merchantId: string, surface: import("@/configuration/crypto/types/portal-api").MerchantNetworkSurface) =>
            portalFetch<Wire.MerchantNetworkPolicyResponse>(
                `/security/network-policies/${surface}?merchant_id=${encodeURIComponent(merchantId)}`,
            ),
        setMode: (merchantId: string, surface: import("@/configuration/crypto/types/portal-api").MerchantNetworkSurface, mode: import("@/configuration/crypto/types/portal-api").MerchantNetworkPolicyMode, reason: string) =>
            portalFetch<Wire.MerchantNetworkPolicy>(
                `/security/network-policies/${surface}?merchant_id=${encodeURIComponent(merchantId)}`,
                { method: "PUT", body: JSON.stringify({ mode, reason }) },
            ),
        addNetwork: (merchantId: string, surface: import("@/configuration/crypto/types/portal-api").MerchantNetworkSurface, cidr: string, label: string, reason: string) =>
            portalFetch<Wire.MerchantNetworkPolicy>(
                `/security/network-policies/${surface}/allowed-networks?merchant_id=${encodeURIComponent(merchantId)}`,
                { method: "POST", body: JSON.stringify({ cidr, label, reason }) },
            ),
        revokeNetwork: (merchantId: string, surface: import("@/configuration/crypto/types/portal-api").MerchantNetworkSurface, networkId: string, reason: string) =>
            portalFetch<Wire.MerchantNetworkPolicy>(
                `/security/network-policies/${surface}/allowed-networks/${encodeURIComponent(networkId)}?merchant_id=${encodeURIComponent(merchantId)}`,
                { method: "DELETE", body: JSON.stringify({ reason }) },
            ),
        getForKey: (merchantId: string, keyId: string) =>
            portalFetch<Wire.MerchantNetworkPolicyResponse>(
                `/api-keys/${encodeURIComponent(keyId)}/network-policy?merchant_id=${encodeURIComponent(merchantId)}`,
            ),
        setModeForKey: (merchantId: string, keyId: string, mode: import("@/configuration/crypto/types/portal-api").MerchantNetworkPolicyMode, reason: string) =>
            portalFetch<Wire.MerchantNetworkPolicy>(
                `/api-keys/${encodeURIComponent(keyId)}/network-policy?merchant_id=${encodeURIComponent(merchantId)}`,
                { method: "PUT", body: JSON.stringify({ mode, reason }) },
            ),
        addNetworkForKey: (merchantId: string, keyId: string, cidr: string, label: string, reason: string) =>
            portalFetch<Wire.MerchantNetworkPolicy>(
                `/api-keys/${encodeURIComponent(keyId)}/allowed-networks?merchant_id=${encodeURIComponent(merchantId)}`,
                { method: "POST", body: JSON.stringify({ cidr, label, reason }) },
            ),
        revokeNetworkForKey: (merchantId: string, keyId: string, networkId: string, reason: string) =>
            portalFetch<Wire.MerchantNetworkPolicy>(
                `/api-keys/${encodeURIComponent(keyId)}/allowed-networks/${encodeURIComponent(networkId)}?merchant_id=${encodeURIComponent(merchantId)}`,
                { method: "DELETE", body: JSON.stringify({ reason }) },
            ),
    },

    depositAddresses: {
        rotate: (merchantId: string, walletId: string, body: Wire.PortalRotateDepositAddressRequest) =>
            portalFetch<Wire.PortalRotateDepositAddressResponse>(
                `/deposit-addresses/${encodeURIComponent(walletId)}/rotate?${new URLSearchParams({ merchant_id: merchantId })}`,
                { method: "POST", body: JSON.stringify(body) },
            ),
        list: (params?: import("@/configuration/crypto/types/portal-api").DepositAddressFilterParams) => {
            const entries: [string, string][] = []
            if (params?.merchantId) entries.push(["merchant_id", params.merchantId])
            if (params?.networkId) entries.push(["network_id", params.networkId])
            if (params?.search) entries.push(["search", params.search])
            if (params?.limit !== undefined) entries.push(["limit", String(params.limit)])
            if (params?.offset !== undefined) entries.push(["offset", String(params.offset)])
            const qs = entries.length > 0 ? "?" + new URLSearchParams(entries).toString() : ""
            return portalFetch<Wire.PortalDepositAddressListResponse>(`/deposit-addresses${qs}`)
        },
        create: (merchantId: string, body: Wire.PortalCreateDepositAddressRequest) =>
            portalFetch<Wire.PortalCreateDepositAddressResponse>(
                `/deposit-addresses?merchant_id=${encodeURIComponent(merchantId)}`,
                { method: "POST", body: JSON.stringify(body) },
            ),
    },
}

export const merchantApiKeysApi = {
    list: (merchantId: string): Promise<Wire.MerchantAPIKeyListItem[]> =>
        apiFetch<Wire.MerchantAPIKeyListResponse>(`/merchant-admin/merchants/${merchantId}/api-keys`)
            .then((r) => r.items),

    create: (merchantId: string, body: Wire.CreateMerchantAPIKeyRequest): Promise<Wire.MerchantAPIKeyResponse> =>
        apiFetch<Wire.MerchantAPIKeyResponse>(`/merchant-admin/merchants/${merchantId}/api-keys`, {
            method: "POST",
            body: JSON.stringify(body),
        }),

    revoke: (merchantId: string, keyId: string): Promise<void> =>
        apiFetch<void>(`/merchant-admin/merchants/${merchantId}/api-keys/${keyId}`, {
            method: "DELETE",
        }),
}

export const merchantUsersApi = {
    list: (merchantId: string): Promise<Wire.MerchantUserItem[]> =>
        apiFetch<Wire.MerchantUserListResponse>(`/merchant-admin/merchants/${merchantId}/users`)
            .then((r) => r.items),

    add: (merchantId: string, body: Wire.AddMerchantUserRequest): Promise<void> =>
        apiFetch<void>(`/merchant-admin/merchants/${merchantId}/users`, {
            method: "POST",
            body: JSON.stringify(body),
        }),

    remove: (merchantId: string, userId: string): Promise<void> =>
        apiFetch<void>(`/merchant-admin/merchants/${merchantId}/users/${userId}`, {
            method: "DELETE",
        }),

    updateRole: (merchantId: string, userId: string, body: Wire.UpdateMerchantUserRoleRequest): Promise<void> =>
        apiFetch<void>(`/merchant-admin/merchants/${merchantId}/users/${userId}/role`, {
            method: "PATCH",
            body: JSON.stringify(body),
        }),
}

export const feeScheduleApi = {
    list: (): Promise<Wire.FeeScheduleListResponse> =>
        apiFetch<Wire.FeeScheduleListResponse>("/system/fee-schedule"),

    upsert: (body: Wire.FeeScheduleRequest): Promise<void> =>
        apiFetch<void>("/system/fee-schedule", {
            method: "PUT",
            body: JSON.stringify(body),
        }),

    delete: (body: Wire.FeeScheduleDeleteRequest): Promise<void> =>
        apiFetch<void>("/system/fee-schedule", {
            method: "DELETE",
            body: JSON.stringify(body),
        }),
}

export const merchantFeeScheduleApi = {
    list: (merchantId: string): Promise<Wire.FeeScheduleListResponse> =>
        apiFetch<Wire.FeeScheduleListResponse>(
            `/merchant-admin/merchants/${merchantId}/fee-schedule`
        ),

    upsert: (merchantId: string, body: Wire.FeeScheduleRequest): Promise<void> =>
        apiFetch<void>(`/merchant-admin/merchants/${merchantId}/fee-schedule`, {
            method: "PUT",
            body: JSON.stringify(body),
        }),

    delete: (merchantId: string, body: Wire.FeeScheduleDeleteRequest): Promise<void> =>
        apiFetch<void>(`/merchant-admin/merchants/${merchantId}/fee-schedule`, {
            method: "DELETE",
            body: JSON.stringify(body),
        }),
}
