package organization

import "github.com/alex-bogatiuk/metapus/internal/domain"

// Repository defines the interface for organization storage.
type Repository interface {
	domain.CatalogRepository[*Organization]
}
