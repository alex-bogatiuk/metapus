import type * as Platform from "@/types/generated/http-contracts"
import type * as Wire from "@/configuration/crypto/types/generated/http-contracts"
import "./contracts" // registers the configuration's route contracts before any request
import type { CursorListParams } from "@/types/common"
import { apiFetch, assertUuidPathParam, buildListQS, idempotencyHeaders } from "@/lib/api/core"

export const cryptoOperationsApi = {
    unidentifiedReceipts: {
        list: (state: import("@/configuration/crypto/types/unidentified-receipt").ReceiptJournalState, includeDust: boolean, offset = 0) =>
            apiFetch<Wire.UnidentifiedReceiptListResponse>(
                `/crypto/unidentified-receipts?state=${state}&includeDust=${includeDust}&limit=50&offset=${offset}`,
            ),
        detail: (receiptId: string) =>
            apiFetch<Wire.CustodyReceiptDetailResponse>(
                `/crypto/unidentified-receipts/${assertUuidPathParam(receiptId, "receiptId")}`,
            ),
        prepareCredit: (receiptId: string, merchantId: string, key: string) =>
            apiFetch<Wire.MerchantCreditResponse>(
                `/crypto/unidentified-receipts/${assertUuidPathParam(receiptId, "receiptId")}/credits`,
                { method: "POST", headers: idempotencyHeaders(key), body: JSON.stringify({ merchantId: assertUuidPathParam(merchantId, "merchantId") }) },
            ),
        approveCredit: (creditId: string, version: number, key: string) =>
            apiFetch<Wire.MerchantCreditResponse>(
                `/crypto/merchant-credits/${assertUuidPathParam(creditId, "creditId")}/approve`,
                { method: "POST", headers: idempotencyHeaders(key), body: JSON.stringify({ version }) },
            ),
        rejectCredit: (creditId: string, version: number, reason: string, key: string) =>
            apiFetch<Wire.MerchantCreditResponse>(
                `/crypto/merchant-credits/${assertUuidPathParam(creditId, "creditId")}/reject`,
                { method: "POST", headers: idempotencyHeaders(key), body: JSON.stringify({ version, reason }) },
            ),
        walletFundings: (offset = 0) =>
            apiFetch<Wire.WalletFundingListResponse>(`/crypto/wallet-fundings?limit=50&offset=${offset}`),
        preparePlatformFunding: (receiptId: string, command: Wire.PreparePlatformFundingRequest, key: string) =>
            apiFetch<Wire.PlatformFundingResponse>(
                `/crypto/unidentified-receipts/${assertUuidPathParam(receiptId, "receiptId")}/platform-fundings`,
                { method: "POST", headers: idempotencyHeaders(key), body: JSON.stringify(command) },
            ),
        approvePlatformFunding: (fundingId: string, version: number, key: string) =>
            apiFetch<Wire.PlatformFundingResponse>(
                `/crypto/platform-fundings/${assertUuidPathParam(fundingId, "fundingId")}/approve`,
                { method: "POST", headers: idempotencyHeaders(key), body: JSON.stringify({ version }) },
            ),
        rejectPlatformFunding: (fundingId: string, version: number, reason: string, key: string) =>
            apiFetch<Wire.PlatformFundingResponse>(
                `/crypto/platform-fundings/${assertUuidPathParam(fundingId, "fundingId")}/reject`,
                { method: "POST", headers: idempotencyHeaders(key), body: JSON.stringify({ version, reason }) },
            ),
    },
    financialAdjustments: {
        paymentSources: (paymentId: string) =>
            apiFetch<Wire.FinancialAdjustmentPaymentSourcesResponse>(
                `/document/treasury-withdrawal/reconciliation/financial-adjustments/payment/${assertUuidPathParam(paymentId, "paymentId")}/sources`,
            ),
        list: (status = "", paymentId = "") => {
            const params = new URLSearchParams()
            if (status) params.set("status", status)
            if (paymentId) params.set("paymentId", assertUuidPathParam(paymentId, "paymentId"))
            const qs = params.size ? `?${params}` : ""
            return apiFetch<Wire.FinancialAdjustmentListResponse>(
                `/document/treasury-withdrawal/reconciliation/financial-adjustments${qs}`,
            )
        },
        get: (id: string) =>
            apiFetch<Wire.FinancialAdjustmentResponse>(
                `/document/treasury-withdrawal/reconciliation/financial-adjustments/${assertUuidPathParam(id, "adjustmentId")}`,
            ),
        propose: (data: Wire.ProposeFinancialAdjustmentRequest) =>
            apiFetch<Wire.FinancialAdjustmentResponse>(
                "/document/treasury-withdrawal/reconciliation/financial-adjustments",
                { method: "POST", headers: idempotencyHeaders(), body: JSON.stringify(data) },
            ),
        approve: (id: string, reason: string) =>
            apiFetch<Wire.FinancialAdjustmentResponse>(
                `/document/treasury-withdrawal/reconciliation/financial-adjustments/${assertUuidPathParam(id, "adjustmentId")}/approve`,
                { method: "POST", headers: idempotencyHeaders(), body: JSON.stringify({ reason }) },
            ),
        reject: (id: string, reason: string) =>
            apiFetch<Wire.FinancialAdjustmentResponse>(
                `/document/treasury-withdrawal/reconciliation/financial-adjustments/${assertUuidPathParam(id, "adjustmentId")}/reject`,
                { method: "POST", headers: idempotencyHeaders(), body: JSON.stringify({ reason }) },
            ),
    },
    cryptoSweeps: {
        get: (id: string) =>
            apiFetch<Wire.CryptoSweepDetailResponse>(
                `/document/crypto-sweep/${assertUuidPathParam(id, "id")}`,
            ),
        movements: (id: string) =>
            apiFetch<Platform.DocumentMovementsResponse>(
                `/document/crypto-sweep/${assertUuidPathParam(id, "id")}/movements`,
            ),
        retry: (id: string) =>
            apiFetch<Platform.SuccessResponse>(
                `/document/crypto-sweep/${assertUuidPathParam(id, "id")}/retry`,
                { method: "POST", headers: idempotencyHeaders() },
            ),
    },
    withdrawalRequests: {
        get: (id: string) =>
            apiFetch<Wire.AdminWithdrawalRequestDetail>(
                `/document/withdrawal-request/${assertUuidPathParam(id, "id")}`,
            ),
        approve: (id: string) =>
            apiFetch<Wire.AdminApproveWithdrawalResponse>(
                `/document/withdrawal-request/${assertUuidPathParam(id, "id")}/approve`,
                { method: "POST", headers: idempotencyHeaders() },
            ),
        reject: (id: string, reason: string) =>
            apiFetch<Platform.StatusResponse>(
                `/document/withdrawal-request/${assertUuidPathParam(id, "id")}/reject`,
                { method: "POST", headers: idempotencyHeaders(), body: JSON.stringify({ reason }) },
            ),
        signingJob: (id: string) =>
            apiFetch<Wire.SigningJobStatusResponse>(
                `/document/withdrawal-request/${assertUuidPathParam(id, "id")}/signing-job`,
            ),
        retrySigning: (id: string) =>
            apiFetch<Platform.StatusResponse>(
                `/document/withdrawal-request/${assertUuidPathParam(id, "id")}/retry-signing`,
                { method: "POST", headers: idempotencyHeaders() },
            ),
    },

    treasuryWithdrawals: {
        list: (params?: CursorListParams) =>
            apiFetch<Wire.TreasuryWithdrawalCursorResponse>(
                `/document/treasury-withdrawal${buildListQS(params)}`,
            ),
        create: (data: Wire.CreateTreasuryWithdrawalRequest, idempotencyKey?: string) =>
            apiFetch<Wire.TreasuryWithdrawalResponse>("/document/treasury-withdrawal", {
                method: "POST",
                headers: idempotencyHeaders(idempotencyKey),
                body: JSON.stringify(data),
            }),
        addresses: {
            list: () =>
                apiFetch<Wire.TreasuryAddressListResponse>(
                    "/document/treasury-withdrawal/addresses",
                ),
            create: (data: Wire.CreateTreasuryAddressRequest, idempotencyKey?: string) =>
                apiFetch<Platform.IDResponse>("/document/treasury-withdrawal/addresses", {
                    method: "POST",
                    headers: idempotencyHeaders(idempotencyKey),
                    body: JSON.stringify(data),
                }),
        },
        availability: (tokenId: string) =>
            apiFetch<Wire.TreasuryAvailabilityResponse>(
                `/document/treasury-withdrawal/availability?tokenId=${encodeURIComponent(tokenId)}`,
            ),
        createReceiptRefund: (data: Wire.CreateReceiptRefundRequest, idempotencyKey: string) =>
            apiFetch<Wire.TreasuryWithdrawalResponse>("/document/treasury-withdrawal/receipt-refunds", {
                method: "POST",
                headers: idempotencyHeaders(idempotencyKey),
                body: JSON.stringify(data),
            }),
        requestReceiptRefundProof: (data: Wire.RequestReceiptRefundProofRequest, idempotencyKey: string) =>
            apiFetch<Wire.ReceiptRefundProofResponse>("/document/treasury-withdrawal/receipt-refunds/proofs", {
                method: "POST",
                headers: idempotencyHeaders(idempotencyKey),
                body: JSON.stringify(data),
            }),
        sourceWallets: (tokenId: string) =>
            apiFetch<Wire.TreasurySourceWalletListResponse>(
                `/document/treasury-withdrawal/source-wallets?tokenId=${encodeURIComponent(tokenId)}`,
            ),
        approve: (id: string, reason?: string, idempotencyKey?: string) =>
            apiFetch<Platform.SuccessResponse>(`/document/treasury-withdrawal/${assertUuidPathParam(id, "id")}/approve`, {
                method: "POST",
                headers: idempotencyHeaders(idempotencyKey),
                body: JSON.stringify({ reason: reason || "" }),
            }),
        reject: (id: string, reason?: string, idempotencyKey?: string) =>
            apiFetch<Platform.SuccessResponse>(`/document/treasury-withdrawal/${assertUuidPathParam(id, "id")}/reject`, {
                method: "POST",
                headers: idempotencyHeaders(idempotencyKey),
                body: JSON.stringify({ reason: reason || "" }),
            }),
        signingJob: (id: string) =>
            apiFetch<Wire.SigningJobStatusResponse>(
                `/document/treasury-withdrawal/${assertUuidPathParam(id, "id")}/signing-job`,
            ),
        retrySigning: (id: string) =>
            apiFetch<Platform.StatusResponse>(
                `/document/treasury-withdrawal/${assertUuidPathParam(id, "id")}/retry-signing`,
                { method: "POST", headers: idempotencyHeaders() },
            ),
        reconciliation: {
            outflows: (params?: { status?: string; limit?: number }) => {
                const entries: [string, string][] = []
                if (params?.status) entries.push(["status", params.status])
                if (params?.limit) entries.push(["limit", String(params.limit)])
                const qs = entries.length > 0 ? "?" + new URLSearchParams(entries).toString() : ""
                return apiFetch<Wire.ExternalOutflowListResponse>(
                    `/document/treasury-withdrawal/reconciliation/outflows${qs}`,
                )
            },
            getOutflow: (id: string) =>
                apiFetch<Wire.ExternalOutflowDetailResponse>(
                    `/document/treasury-withdrawal/reconciliation/outflows/${assertUuidPathParam(id, "outflowId")}`,
                ),
            classifyOutflow: (id: string, body: Wire.ClassifyExternalOutflowRequest) =>
                apiFetch<Wire.ExternalOutflowDetailResponse>(
                    `/document/treasury-withdrawal/reconciliation/outflows/${assertUuidPathParam(id, "outflowId")}/classify`,
                    { method: "POST", body: JSON.stringify(body) },
                ),
            resolveOutflow: (id: string, reason: string) =>
                apiFetch<Wire.ExternalOutflowDetailResponse>(
                    `/document/treasury-withdrawal/reconciliation/outflows/${assertUuidPathParam(id, "outflowId")}/resolve`,
                    { method: "POST", body: JSON.stringify({ reason }) },
                ),
            approveCustodyAdjustment: (id: string, reason: string) =>
                apiFetch<Wire.CustodyAdjustmentResponse>(
                    `/document/treasury-withdrawal/reconciliation/custody-adjustments/${assertUuidPathParam(id, "adjustmentId")}/approve`,
                    { method: "POST", body: JSON.stringify({ reason }) },
                ),
            rejectCustodyAdjustment: (id: string, reason: string) =>
                apiFetch<Wire.CustodyAdjustmentResponse>(
                    `/document/treasury-withdrawal/reconciliation/custody-adjustments/${assertUuidPathParam(id, "adjustmentId")}/reject`,
                    { method: "POST", body: JSON.stringify({ reason }) },
                ),
        },
    },

    walletPools: {
        list: () =>
            apiFetch<Wire.WalletPoolListResponse>(
                "/crypto/wallet-pools"
            ),
        updatePolicy: (
            networkId: string,
            policy: Wire.UpdateWalletPoolPolicyRequest
        ) =>
            apiFetch<Wire.WalletPoolStateResponse>(
                `/crypto/wallet-pools/${assertUuidPathParam(networkId, "networkId")}/policy`,
                {
                    method: "PATCH",
                    body: JSON.stringify(policy),
                }
            ),
        reconcile: (networkId: string) =>
            apiFetch<Wire.WalletPoolReconcileResponse>(
                `/crypto/wallet-pools/${assertUuidPathParam(networkId, "networkId")}/reconcile`,
                {
                    method: "POST",
                    headers: idempotencyHeaders(),
                }
            ),
        getMerchantOverride: (networkId: string, merchantId: string) =>
            apiFetch<Wire.MerchantWalletAllocationLimitsResponse>(
                `/crypto/wallet-pools/${assertUuidPathParam(networkId, "networkId")}/merchant-overrides/${assertUuidPathParam(merchantId, "merchantId")}`
            ),
        updateMerchantOverride: (
            networkId: string,
            merchantId: string,
            limits: Wire.UpdateMerchantWalletAllocationLimitsRequest
        ) =>
            apiFetch<Wire.MerchantWalletAllocationLimitsResponse>(
                `/crypto/wallet-pools/${assertUuidPathParam(networkId, "networkId")}/merchant-overrides/${assertUuidPathParam(merchantId, "merchantId")}`,
                {
                    method: "PUT",
                    body: JSON.stringify(limits),
                }
            ),
    },

    cryptoNetworks: {
		rpcConfiguration: (networkId: string) =>
			apiFetch<Wire.CryptoRPCConfigurationResponse>(
				`/admin/crypto/networks/${assertUuidPathParam(networkId, "networkId")}/rpc-configuration`,
			),
		updateRPCConfiguration: (networkId: string, data: Wire.UpdateCryptoRPCConfigurationRequest, key: string) =>
			apiFetch<Wire.CryptoRPCConfigurationResponse>(
				`/admin/crypto/networks/${assertUuidPathParam(networkId, "networkId")}/rpc-configuration`,
				{ method: "PATCH", headers: idempotencyHeaders(key), body: JSON.stringify(data) },
			),
        shadowStatus: (networkId: string) =>
            apiFetch<Wire.CryptoShadowControlResponse>(
                `/admin/crypto/networks/${assertUuidPathParam(networkId, "networkId")}/shadow`
            ),
        setShadowPaused: (
            networkId: string,
            command: Wire.SetCryptoShadowControlRequest,
            idempotencyKey: string,
        ) =>
            apiFetch<Wire.CryptoShadowControlResponse>(
                `/admin/crypto/networks/${assertUuidPathParam(networkId, "networkId")}/shadow`,
                { method: "POST", headers: idempotencyHeaders(idempotencyKey), body: JSON.stringify(command) },
            ),
        list: () =>
            apiFetch<Wire.CryptoNetworkListResponse>(
                "/admin/crypto/networks"
            ),
        setWatching: (
            networkId: string,
            command: Wire.SetCryptoNetworkWatchingRequest,
            idempotencyKey: string,
        ) =>
            apiFetch<Wire.CryptoNetworkStateResponse>(
                `/admin/crypto/networks/${assertUuidPathParam(networkId, "networkId")}/watching`,
                { method: "POST", headers: idempotencyHeaders(idempotencyKey), body: JSON.stringify(command) },
            ),
        updatePolicy: (
            networkId: string,
            policy: Wire.UpdateCryptoNetworkPolicyRequest
        ) =>
            apiFetch<Wire.CryptoNetworkStateResponse>(
                `/admin/crypto/networks/${assertUuidPathParam(networkId, "networkId")}/policy`,
                {
                    method: "PATCH",
                    headers: idempotencyHeaders(),
                    body: JSON.stringify(policy),
                }
            ),
    },
}
