package catalog_repo

import (
	"context"

	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/catalogs/organization"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// OrganizationRepo implements organization.Repository.
type OrganizationRepo struct {
	*BaseCatalogRepo[*organization.Organization]
}

// NewOrganizationRepo creates a new organization repository.
func NewOrganizationRepo() *OrganizationRepo {
	return &OrganizationRepo{
		BaseCatalogRepo: NewCatalogRepoForDefinition[*organization.Organization](organization.Definition,
			postgres.ExtractDBColumns[organization.Organization](),
			func() *organization.Organization { return &organization.Organization{} }),
	}
}

// List implements organization.Repository.
func (r *OrganizationRepo) List(ctx context.Context, filter domain.ListFilter) (domain.CursorListResult[*organization.Organization], error) {
	return r.BaseCatalogRepo.List(ctx, filter)
}
