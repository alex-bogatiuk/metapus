package currency

import (
	"context"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/numerator"
	"github.com/alex-bogatiuk/metapus/internal/domain"
)

// Service provides business logic for Currency catalog.
// Uses composition with domain.CatalogService for common CRUD operations.
type Service struct {
	*domain.CatalogService[*Currency]
	repo      Repository
	numerator numerator.Generator
}

// NewService creates a new Currency service.
// In Database-per-Tenant, TxManager is obtained from context, so it's optional here.
func NewService(
	repo Repository,
	numerator numerator.Generator,
) *Service {
	base := domain.NewCatalogService(domain.CatalogServiceConfig[*Currency]{
		Repo:       repo,
		TxManager:  nil, // Will be obtained from context
		Numerator:  numerator,
		Definition: &Definition,
	})

	svc := &Service{
		CatalogService: base,
		repo:           repo,
		numerator:      numerator,
	}

	base.Hooks().OnBeforeCreate(svc.prepareForCreate)
	base.Hooks().OnBeforeUpdate(svc.prepareForUpdate)
	base.Hooks().OnBeforeDelete(svc.validateBeforeDelete)

	return svc
}

// prepareForCreate handles code generation and uniqueness checks.
func (s *Service) prepareForCreate(ctx context.Context, curr *Currency) error {
	if err := s.repo.LockWrites(ctx); err != nil {
		return err
	}

	// Use ISO code as code if not provided
	if curr.Code == "" && curr.ISOCode != nil {
		curr.Code = *curr.ISOCode
	}

	// Check ISO code uniqueness
	if err := s.validateISOCodeUnique(ctx, curr.ISOCode, curr.ID); err != nil {
		return err
	}

	// If setting as base, clear other base currencies
	if curr.IsBase {
		if err := s.clearBase(ctx); err != nil {
			return err
		}
	}

	return nil
}

// prepareForUpdate handles immutability and uniqueness checks.
func (s *Service) prepareForUpdate(ctx context.Context, curr *Currency) error {
	if err := s.repo.LockWrites(ctx); err != nil {
		return err
	}

	current, err := s.repo.GetByID(ctx, curr.ID)
	if err != nil {
		return err
	}
	if curr.DecimalPlaces != current.DecimalPlaces {
		return apperror.NewValidation("Нельзя изменить количество знаков после запятой у существующей валюты").
			WithDetail("field", "decimalPlaces")
	}

	if err := s.validateISOCodeUnique(ctx, curr.ISOCode, curr.ID); err != nil {
		return err
	}

	if curr.IsBase {
		if err := s.clearBase(ctx); err != nil {
			return err
		}
	}

	return nil
}

// validateBeforeDelete prevents deletion of base currency.
func (s *Service) validateBeforeDelete(ctx context.Context, curr *Currency) error {
	if curr.IsBase {
		return apperror.NewValidation("cannot delete base currency")
	}
	return nil
}

// --- Entity-specific methods ---

// FindByISOCode retrieves currency by ISO code.
func (s *Service) FindByISOCode(ctx context.Context, isoCode string) (*Currency, error) {
	return s.repo.FindByISOCode(ctx, isoCode)
}

func (s *Service) validateISOCodeUnique(ctx context.Context, isoCode *string, excludeID id.ID) error {
	if isoCode == nil || *isoCode == "" {
		return nil
	}
	existing, err := s.repo.FindByISOCode(ctx, *isoCode)
	if apperror.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if existing.ID != excludeID {
		return apperror.NewConflict("currency with this ISO code already exists").
			WithDetail("isoCode", isoCode)
	}
	return nil
}

func (s *Service) clearBase(ctx context.Context) error {
	// Clear is_base on other currencies
	return s.repo.ClearBase(ctx)
}
