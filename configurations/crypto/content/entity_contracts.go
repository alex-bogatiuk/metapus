package content

import (
	"github.com/alex-bogatiuk/metapus/configurations/crypto/infrastructure/http/cryptohttp/cryptodto"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/contracts"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/metadata"
)

func (r *CryptoNetworkOperationRegistration) HTTPContracts() contracts.Bundle {
	return contracts.EntityWithDetail[struct{}, struct{}, cryptodto.CryptoNetworkOperationResponse, cryptodto.CryptoNetworkOperationResponse](r.EntityDefinition(), r.DocumentCapabilities())
}

func (r *CryptoProviderBalanceOperationRegistration) HTTPContracts() contracts.Bundle {
	b := contracts.EntityWithDetail[struct{}, struct{}, cryptodto.CryptoProviderBalanceOperationResponse, cryptodto.CryptoProviderBalanceOperationDetail](r.EntityDefinition(), r.DocumentCapabilities())
	b.AddRoute(r.EntityDefinition(), "POST", "/provider-balance-incidents/:incidentId/prepare-opening", "PrepareProviderOpeningRequest", "ProviderBalanceDecisionResponse")
	b.AddRoute(r.EntityDefinition(), "POST", "/:id/approve", "ProviderBalanceDecisionRequest", "ProviderBalanceDecisionResponse")
	b.AddRoute(r.EntityDefinition(), "POST", "/:id/reject", "ProviderBalanceDecisionRequest", "ProviderBalanceDecisionResponse")

	return b
}

func (r *CryptoResourceRentalRegistration) HTTPContracts() contracts.Bundle {
	b := contracts.EntityWithDetail[struct{}, struct{}, cryptodto.CryptoResourceRentalResponse, cryptodto.CryptoResourceRentalResponse](r.EntityDefinition(), r.DocumentCapabilities())

	b.Contracts = append(b.Contracts, contracts.Response[cryptodto.ResourceRentalMetricsResponse]("ResourceRentalMetricsResponse"), contracts.Response[cryptodto.ProviderBalanceIncidentsResponse]("ProviderBalanceIncidentsResponse"), contracts.Response[cryptodto.ResourceRentalAllocationsResponse]("ResourceRentalAllocationsResponse"))
	b.AddRoute(r.EntityDefinition(), "GET", "/metrics", "", "ResourceRentalMetricsResponse")
	b.AddRoute(r.EntityDefinition(), "GET", "/provider-balance-incidents", "", "ProviderBalanceIncidentsResponse")
	b.AddRoute(r.EntityDefinition(), "GET", "/:id/allocations", "", "ResourceRentalAllocationsResponse")
	b.AddRoute(r.EntityDefinition(), "POST", "/provider-balance-incidents/:incidentId/acknowledge", "", "SuccessResponse")
	b.AddRoute(r.EntityDefinition(), "POST", "/:id/reclaim", "", "SuccessResponse")
	b.AddRoute(r.EntityDefinition(), "POST", "/:id/retry", "", "SuccessResponse")

	return b
}

func (r *CryptoInvoiceRegistration) HTTPContracts() contracts.Bundle {
	return contracts.EntityWithDetail[cryptodto.CreateCryptoInvoiceRequest, cryptodto.UpdateCryptoInvoiceRequest, cryptodto.CryptoInvoiceResponse, cryptodto.CryptoInvoiceResponse](r.EntityDefinition(), r.DocumentCapabilities())
}

func (r *CryptoPaymentRegistration) HTTPContracts() contracts.Bundle {
	return contracts.EntityWithDetail[cryptodto.CreateCryptoPaymentRequest, cryptodto.UpdateCryptoPaymentRequest, cryptodto.CryptoPaymentResponse, cryptodto.CryptoPaymentResponse](r.EntityDefinition(), r.DocumentCapabilities())
}

func (r *CryptoWithdrawalRegistration) HTTPContracts() contracts.Bundle {
	return contracts.EntityWithDetail[cryptodto.CreateCryptoWithdrawalRequest, cryptodto.UpdateCryptoWithdrawalRequest, cryptodto.CryptoWithdrawalResponse, cryptodto.CryptoWithdrawalResponse](r.EntityDefinition(), r.DocumentCapabilities())
}

func (r *CryptoSweepRegistration) HTTPContracts() contracts.Bundle {
	b := contracts.EntityWithDetail[cryptodto.CreateCryptoSweepRequest, cryptodto.UpdateCryptoSweepRequest, cryptodto.CryptoSweepResponse, cryptodto.CryptoSweepDetailResponse](r.EntityDefinition(), r.DocumentCapabilities())
	b.Contracts = append(b.Contracts, contracts.Response[cryptodto.CryptoSweepTokenDisplay]("CryptoSweepTokenDisplay"))
	b.Contracts = append(b.Contracts, contracts.Response[cryptodto.CryptoSweepWalletDisplay]("CryptoSweepWalletDisplay"))
	b.Contracts = append(b.Contracts, contracts.Response[cryptodto.CryptoSweepLineResponse]("CryptoSweepLineResponse"))
	b.Contracts = append(b.Contracts, contracts.Response[cryptodto.CryptoSweepNetworkFeeResponse]("CryptoSweepNetworkFeeResponse"))
	b.Contracts = append(b.Contracts, contracts.Response[cryptodto.CryptoSweepResourceCostResponse]("CryptoSweepResourceCostResponse"))
	b.AddRoute(r.EntityDefinition(), "POST", "/:id/retry", "", "SuccessResponse")

	return b
}

func (r *TreasuryWithdrawalRegistration) HTTPContracts() contracts.Bundle {
	b := contracts.EntityWithDetail[cryptodto.CreateTreasuryWithdrawalRequest, cryptodto.UpdateTreasuryWithdrawalRequest, cryptodto.TreasuryWithdrawalResponse, cryptodto.TreasuryWithdrawalResponse](r.EntityDefinition(), r.DocumentCapabilities())
	b.AddRoute(r.EntityDefinition(), "GET", "/addresses", "", "TreasuryAddressListResponse")
	b.AddRoute(r.EntityDefinition(), "POST", "/addresses", "CreateTreasuryAddressRequest", "IDResponse")
	b.AddRoute(r.EntityDefinition(), "GET", "/availability", "", "TreasuryAvailabilityResponse")
	b.AddRoute(r.EntityDefinition(), "GET", "/source-wallets", "", "TreasurySourceWalletListResponse")
	b.Contracts = append(b.Contracts, contracts.Request[cryptodto.CreateReceiptRefundRequest]("CreateReceiptRefundRequest"))
	b.AddRoute(r.EntityDefinition(), "POST", "/receipt-refunds", "CreateReceiptRefundRequest", "TreasuryWithdrawalResponse")
	b.Contracts = append(b.Contracts, contracts.Request[cryptodto.RequestReceiptRefundProofRequest]("RequestReceiptRefundProofRequest"),
		contracts.Response[cryptodto.ReceiptRefundProofResponse]("ReceiptRefundProofResponse"))
	b.AddRoute(r.EntityDefinition(), "POST", "/receipt-refunds/proofs", "RequestReceiptRefundProofRequest", "ReceiptRefundProofResponse")
	b.AddRoute(r.EntityDefinition(), "POST", "/:id/approve", "ApproveRejectRequest", "SuccessResponse")
	b.AddRoute(r.EntityDefinition(), "POST", "/:id/reject", "ApproveRejectRequest", "SuccessResponse")
	b.AddRoute(r.EntityDefinition(), "GET", "/:id/signing-job", "", "SigningJobStatusResponse")
	b.AddRoute(r.EntityDefinition(), "POST", "/:id/retry-signing", "", "StatusResponse")
	b.AddRoute(r.EntityDefinition(), "GET", "/reconciliation/outflows", "", "ExternalOutflowListResponse")
	b.AddRoute(r.EntityDefinition(), "GET", "/reconciliation/outflows/:outflowId", "", "ExternalOutflowDetailResponse")
	b.AddRoute(r.EntityDefinition(), "POST", "/reconciliation/outflows/:outflowId/classify", "ClassifyExternalOutflowRequest", "ExternalOutflowDetailResponse")
	b.AddRoute(r.EntityDefinition(), "POST", "/reconciliation/outflows/:outflowId/resolve", "ApproveRejectRequest", "ExternalOutflowDetailResponse")
	b.AddRoute(r.EntityDefinition(), "POST", "/reconciliation/custody-adjustments/:adjustmentId/approve", "ApproveRejectRequest", "CustodyAdjustmentResponse")
	b.AddRoute(r.EntityDefinition(), "POST", "/reconciliation/custody-adjustments/:adjustmentId/reject", "ApproveRejectRequest", "CustodyAdjustmentResponse")
	b.AddRoute(r.EntityDefinition(), "GET", "/reconciliation/financial-adjustments", "", "FinancialAdjustmentListResponse")
	b.AddRoute(r.EntityDefinition(), "GET", "/reconciliation/financial-adjustments/payment/:paymentId/sources", "", "FinancialAdjustmentPaymentSourcesResponse")
	b.AddRoute(r.EntityDefinition(), "POST", "/reconciliation/financial-adjustments", "ProposeFinancialAdjustmentRequest", "FinancialAdjustmentResponse")
	b.AddRoute(r.EntityDefinition(), "GET", "/reconciliation/financial-adjustments/:adjustmentId", "", "FinancialAdjustmentResponse")
	b.AddRoute(r.EntityDefinition(), "POST", "/reconciliation/financial-adjustments/:adjustmentId/approve", "ApproveRejectRequest", "FinancialAdjustmentResponse")
	b.AddRoute(r.EntityDefinition(), "POST", "/reconciliation/financial-adjustments/:adjustmentId/reject", "ApproveRejectRequest", "FinancialAdjustmentResponse")

	return b
}

func (r *WithdrawalRequestRegistration) HTTPContracts() contracts.Bundle {
	b := contracts.Bundle{Contracts: []contracts.Contract{contracts.Response[cryptodto.AdminWithdrawalRequestDetail]("AdminWithdrawalRequestDetail"), contracts.Response[cryptodto.AdminWithdrawalRequestListResponse]("AdminWithdrawalRequestListResponse")}}
	b.AddRoute(r.EntityDefinition(), "GET", "", "", "AdminWithdrawalRequestListResponse")
	b.AddRoute(r.EntityDefinition(), "POST", "/export-list", "ExportListRequest", "")
	b.AddRoute(r.EntityDefinition(), "GET", "/:id", "", "AdminWithdrawalRequestDetail")
	b.AddRoute(r.EntityDefinition(), "GET", "/:id/related-documents", "", "RelatedDocumentsResponse")
	b.AddRoute(r.EntityDefinition(), "GET", "/:id/movements", "", "DocumentMovementsResponse")
	b.AddRoute(r.EntityDefinition(), "POST", "/:id/approve", "", "AdminApproveWithdrawalResponse")
	b.AddRoute(r.EntityDefinition(), "POST", "/:id/reject", "ReasonRequest", "StatusResponse")
	b.AddRoute(r.EntityDefinition(), "GET", "/:id/signing-job", "", "SigningJobStatusResponse")
	b.AddRoute(r.EntityDefinition(), "POST", "/:id/retry-signing", "", "StatusResponse")

	return b
}

func (*CryptoInvoiceRegistration) DocumentCapabilities() metadata.DocumentCapabilities {
	return metadata.DocumentCapabilities{List: true, Read: true, Create: true, Update: true, Delete: true, SetDeletionMark: true, Post: true, Unpost: true, Repost: true, RelatedDocuments: true, Movements: true, PrintForms: true, BatchAction: true, BatchActionByFilter: true, ExportList: true}
}
