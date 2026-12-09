// Package cryptohttp mounts the crypto-processing configuration's HTTP
// routes (checkout, merchant API, merchant portal and crypto administration)
// on the platform router through v1.RouteModule.
package cryptohttp

import (
	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/application/checkout"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/application/cryptoapp"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/catalogs/merchant"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/documents/crypto_invoice"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/infrastructure/http/cryptohttp/cryptohandlers"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/infrastructure/http/cryptohttp/cryptomiddleware"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/infrastructure/storage/postgres/crypto_integration_repo"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/infrastructure/storage/postgres/crypto_repo"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/infrastructure/storage/postgres/portal_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/middleware"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
)

// Config holds the crypto configuration's HTTP dependencies.
type Config struct {
	// ChainCapabilities describes the family adapters linked into this binary.
	ChainCapabilities crypto.ChainFamilyCapabilityResolver

	// MerchantAPIKeyRepo enables the /merchant/v1/ public API.
	// If set, the merchant invoice routes are registered with API-key auth.
	MerchantAPIKeyRepo merchant.APIKeyRepository

	// MerchantInvoiceSvc is the crypto invoice service for checkout and the merchant public API.
	MerchantInvoiceSvc domain.DocumentService[*crypto_invoice.CryptoInvoice]

	// MerchantInvoiceAppSvc owns idempotent invoice creation for the public API and portal.
	// Required when MerchantAPIKeyRepo or PortalDashboardRepo is set.
	MerchantInvoiceAppSvc *cryptoapp.MerchantInvoiceService

	// MerchantWebhookSecretStore persists endpoint secrets outside PostgreSQL.
	// Public webhook management routes are enabled only when this is configured.
	MerchantWebhookSecretStore crypto.WebhookSecretStore

	// PaymentLinkSvc owns portal payment link creation and public refs.
	PaymentLinkSvc *cryptoapp.PaymentLinkService

	// MerchantUserRepo manages user ↔ merchant access associations.
	// Required for merchant user management endpoints.
	MerchantUserRepo merchant.MerchantUserRepository

	// CheckoutRefs resolves and builds customer-facing tenantless checkout URLs.
	CheckoutRefs *checkout.Service

	// MoneyMovementApprovalSigners signs and verifies configurable withdrawal approval artifacts.
	MoneyMovementApprovalSigners crypto.MoneyMovementApprovalSignerProvider
	// PolicyServer decides who approves money movements at stage 2 (P001).
	PolicyServer cryptoapp.PolicyServerLink

	// PortalDashboardRepo provides portal dashboard queries (scope-filtered).
	// If set, the /portal/v1/ routes are registered.
	PortalDashboardRepo *portal_repo.DashboardRepo
}

// Module is the crypto configuration's v1.RouteModule.
type Module struct {
	cfg Config
}

// New creates the crypto route module.
func New(cfg Config) *Module {
	return &Module{cfg: cfg}
}

var _ v1.RouteModule = (*Module)(nil)

// RegisterRoutes mounts every crypto route on the platform router.
func (m *Module) RegisterRoutes(rc v1.RouteContext) {
	cfg := rc.Config
	m.registerCheckoutRoutes(rc.Root, rc.API, cfg)
	m.registerWalletPoolRoutes(rc.Protected, cfg)
	m.registerCryptoNetworkRoutes(rc.Protected, cfg)
	m.registerFeeScheduleRoutes(rc.System, cfg)
	cryptohandlers.NewRPCKeyNamesHandler(crypto_integration_repo.RPCPoolConsumer{}).RegisterRoutes(rc.System)
	if m.cfg.MerchantAPIKeyRepo != nil {
		m.registerMerchantPublicRoutes(rc)
	}
}

// registerCheckoutRoutes mounts the public payment page and checkout API.
// Tenant is resolved from the opaque public ref before a tenant database
// connection is opened.
func (m *Module) registerCheckoutRoutes(router *gin.Engine, api *gin.RouterGroup, cfg v1.RouterConfig) {
	RegisterPaymentPage(router)

	if m.cfg.CheckoutRefs == nil {
		panic("cryptohttp: Config.CheckoutRefs must not be nil")
	}
	checkoutPageService := cryptoapp.NewCheckoutPageService(crypto_repo.NewCheckoutPageRepo(), m.cfg.MerchantInvoiceSvc, crypto_repo.NewMerchantInvoiceSettingsRepo())
	paymentPageHandler := cryptohandlers.NewPaymentPageHandler(checkoutPageService)

	checkoutGroup := api.Group("/checkout")
	checkoutGroup.Use(cryptomiddleware.CheckoutTenantDB(cfg.TenantManager, m.cfg.CheckoutRefs))
	{
		invoices := checkoutGroup.Group("/invoices")
		{
			invoices.GET("/:publicRef", paymentPageHandler.GetPaymentInfo)
			invoices.GET("/:publicRef/status", paymentPageHandler.GetInvoiceStatus)
		}
		links := checkoutGroup.Group("/links")
		{
			links.POST("/:publicRef/redeem", paymentPageHandler.RedeemPaymentLink)
		}
	}
}

// registerFeeScheduleRoutes mounts the global processing fee defaults.
func (m *Module) registerFeeScheduleRoutes(sysGroup *gin.RouterGroup, cfg v1.RouterConfig) {
	feeScheduleHandler := cryptohandlers.NewFeeScheduleHandler(crypto_repo.NewFeeScheduleRepo())
	requireStepUp := func(actionCode string) gin.HandlerFunc {
		return middleware.SensitiveActionGuard(cfg.MFARepo, actionCode, cfg.EventLogRepo)
	}
	feeGroup := sysGroup.Group("/fee-schedule")
	{
		feeGroup.GET("", feeScheduleHandler.ListGlobal)
		feeGroup.PUT("", requireStepUp("system.fee_schedule.write"), feeScheduleHandler.UpsertGlobal)
		feeGroup.DELETE("", requireStepUp("system.fee_schedule.delete"), feeScheduleHandler.DeleteGlobal)
	}
}
