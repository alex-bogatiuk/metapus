// Package rate_source provides the RateSource catalog.
// RateSources represent exchange rate providers (CoinGecko or manual entry).
package rate_source

import (
	"context"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/numerator"
	"github.com/alex-bogatiuk/metapus/internal/domain"
)

// SourceType identifies the provider integration type.
type SourceType string

// RateSource represents an exchange rate provider.
type RateSource struct {
	entity.Catalog

	// SourceType identifies the provider integration ("coingecko" or "manual").
	SourceType SourceType `db:"source_type" json:"sourceType" meta:"label:Тип источника"`

	// BaseURL is the API base URL for the provider.
	BaseURL *string `db:"base_url" json:"baseUrl,omitempty" meta:"label:API URL"`

	IntegrationPoolID *id.ID `db:"integration_pool_id" json:"integrationPoolId,omitempty" meta:"label:Пул аккаунтов,ref:integration_pool"`

	// RateLimitRPM is the maximum number of requests per minute.
	RateLimitRPM int `db:"rate_limit_rpm" json:"rateLimitRpm" meta:"label:Лимит запросов/мин"`

	// Priority determines fallback ordering (lower = higher priority).
	Priority int `db:"priority" json:"priority" meta:"label:Приоритет"`

	// IsActive enables/disables rate fetching from this source.
	IsActive bool `db:"is_active" json:"isActive" meta:"label:Активен"`
}

// NewRateSource creates a new RateSource with required fields.
func NewRateSource(code, name, sourceType string) *RateSource {
	return &RateSource{
		Catalog:      entity.NewCatalog(code, name),
		SourceType:   SourceType(sourceType),
		RateLimitRPM: 30,
		Priority:     100,
		IsActive:     true,
	}
}

// Validate implements entity.Validatable.
func (rs *RateSource) Validate(ctx context.Context) error {
	if err := rs.Catalog.Validate(ctx); err != nil {
		return err
	}

	if rs.SourceType == "" {
		return apperror.NewValidation("source type is required").
			WithDetail("field", "sourceType")
	}

	if rs.RateLimitRPM < 1 {
		return apperror.NewValidation("rate limit must be at least 1 RPM").
			WithDetail("field", "rateLimitRpm")
	}

	if rs.Priority < 1 {
		return apperror.NewValidation("priority must be at least 1").
			WithDetail("field", "priority")
	}

	return nil
}

// TableName returns the database table name.
func (RateSource) TableName() string { return "cat_rate_sources" }

// ── Repository & Service ──────────────────────────────────────────────────

// Repository defines storage operations for RateSource.
type Repository interface {
	domain.CatalogRepository[*RateSource]
	IsUsed(context.Context, id.ID) (bool, error)
}

// Service provides business logic for RateSource catalog.
type Service struct {
	*domain.CatalogService[*RateSource]
}

// NewService creates a new RateSource service.
func NewService(repo Repository, num numerator.Generator) *Service {
	base := domain.NewCatalogService(domain.CatalogServiceConfig[*RateSource]{
		Repo:       repo,
		Numerator:  num,
		Definition: &Definition,
	})

	base.Hooks().OnBeforeUpdate(func(ctx context.Context, updated *RateSource) error {
		previous, err := repo.GetByID(ctx, updated.ID)
		if err != nil {
			return err
		}
		if previous.SourceType != updated.SourceType {
			used, err := repo.IsUsed(ctx, updated.ID)
			if err != nil {
				return err
			}
			if used {
				return apperror.NewBusinessRule("RATE_SOURCE_TYPE_LOCKED", "Тип используемого источника изменить нельзя")
			}
		}
		return nil
	})
	return &Service{CatalogService: base}
}
