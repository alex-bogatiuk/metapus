package platformcontent

import (
	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/application/exchangerateapp"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/catalogs/rate_source"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts/spec"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// ---------------------------------------------------------------------------
// RateSource
// ---------------------------------------------------------------------------

// RateSourceRegistration is the declared catalog of exchange-rate sources with
// the routes of its currency mappings and feed state.
type RateSourceRegistration struct {
	*v1.AutoCatalog[rate_source.RateSource, *rate_source.RateSource]
}

func rateSourceRegistration() *RateSourceRegistration {
	return &RateSourceRegistration{v1.Catalog[rate_source.RateSource](metadata.Presentation{
		Singular: "Источник курсов", Plural: "Источники курсов", NewLabel: "Новый источник курсов", Genitive: "источника курсов",
		GenitivePlural: "источников курсов",
		Description:    "Сервисы, из которых загружаются курсы валют. Курсы можно вводить и вручную.",
	}).
		Service(func(deps v1.CatalogDeps) *domain.CatalogService[*rate_source.RateSource] {
			return rate_source.NewService(catalog_repo.NewRateSourceRepo(), deps.Numerator).CatalogService
		})}
}

func (r *RateSourceRegistration) HTTPContracts() spec.Bundle {
	b := r.AutoCatalog.HTTPContracts()
	b.AddRoute(r.EntityDefinition(), "GET", "/:id/mappings", "", "ExchangeRateMappingsResponse")
	b.AddRoute(r.EntityDefinition(), "GET", "/:id/feed-state", "", "ExchangeRateFeedStateResponse")
	b.AddRoute(r.EntityDefinition(), "PUT", "/:id/mappings/:currencyId/:baseCurrencyId", "UpdateRateMappingRequest", "ExchangeRateMappingResponse")

	return b
}

func exchangeRatesHandler() *handlers.ExchangeRatesHandler {
	return handlers.NewExchangeRatesHandler(exchangerateapp.NewRegisterService(register_repo.NewExchangeRateRepo(), register_repo.RateSnapshot))
}

type ExchangeRateRegisterRegistration struct{}

// exchangeRateRead is the permission to read the exchange rate register.
const exchangeRateRead = "register:exchange_rate:read"

func (*ExchangeRateRegisterRegistration) RoutePrefix() string { return "exchange-rates" }

// RegisterKey is the key of the register's permissions: no accumulation
// register may take it.
func (*ExchangeRateRegisterRegistration) RegisterKey() string { return "exchange_rate" }
func (*ExchangeRateRegisterRegistration) RegisterRoutes(group *gin.RouterGroup, _ v1.RouterConfig) {
	h := exchangeRatesHandler()
	group.GET("/current", middleware.RequirePermission(exchangeRateRead), h.Current)
	group.GET("/history", middleware.RequirePermission(exchangeRateRead), h.History)
	group.GET("/:id", middleware.RequirePermission(exchangeRateRead), h.Quote)
}
func (*RateSourceRegistration) RegisterSubresourceRoutes(group *gin.RouterGroup, _ v1.RouterConfig) {
	h := exchangeRatesHandler()
	group.GET("/:id/mappings", middleware.RequirePermission("catalog:rate_source:read"), h.Mappings)
	group.GET("/:id/feed-state", middleware.RequirePermission("catalog:rate_source:read"), h.FeedState)
	group.PUT("/:id/mappings/:currencyId/:baseCurrencyId", middleware.RequireAllPermissions("catalog:rate_source:read", "catalog:rate_source:update"), h.PutMapping)
}
