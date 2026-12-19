package entity

import (
	"context"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// CatalogEntity is the constraint for catalog entities.
// It ensures that any entity used in CatalogService provides self-validation and an ID.
type CatalogEntity interface {
	Validatable
	GetID() id.ID
}

// Catalog is the base type for reference data (Catalogs).
// Examples: Counterparties, Organizations, Merchants, Tokens.
type Catalog struct {
	BaseCatalog

	// Code is a human-readable identifier (unique within tenant database)
	Code string `db:"code" json:"code" meta:"label:Код"`

	// Name is the display name
	Name string `db:"name" json:"name" meta:"label:Наименование" binding:"required"`

	// ParentID for hierarchical catalogs (nullable)
	ParentID *id.ID `db:"parent_id" json:"parentId,omitempty" meta:"label:Родитель"`

	// IsFolder indicates if this is a group (folder) in hierarchy
	IsFolder bool `db:"is_folder" json:"isFolder" meta:"label:Группа"`
}

// NewCatalog creates a new Catalog with generated ID.
// In Database-per-Tenant architecture, tenantID is not required.
func NewCatalog(code, name string) Catalog {
	return Catalog{
		BaseCatalog: NewBaseCatalog(),
		Code:        code,
		Name:        name,
	}
}

// Validate implements Validatable interface.
func (c *Catalog) Validate(ctx context.Context) error {
	if c.Name == "" {
		return apperror.NewValidation("name is required").
			WithDetail("field", "name")
	}

	// Code may be empty here: the catalog service assigns it under the
	// rule of the entity Definition before the item is written.
	return nil
}

// Coded is a catalog item with a human-readable code: every model that
// embeds Catalog.
type Coded interface {
	GetCode() string
	SetCode(code string)
}

// GetCode returns the item's code.
func (c *Catalog) GetCode() string { return c.Code }

// SetCode replaces the item's code.
func (c *Catalog) SetCode(code string) { c.Code = code }

// SetParent sets the parent reference.
func (c *Catalog) SetParent(parentID id.ID) {
	if id.IsNil(parentID) {
		c.ParentID = nil
	} else {
		c.ParentID = &parentID
	}
}

// ClearParent removes the parent reference.
func (c *Catalog) ClearParent() {
	c.ParentID = nil
}

// IsRoot returns true if catalog has no parent.
func (c *Catalog) IsRoot() bool {
	return c.ParentID == nil || id.IsNil(*c.ParentID)
}

// GetID returns the entity ID (implements ParentAccessor).
func (c *Catalog) GetID() id.ID {
	return c.ID
}

// GetParentID returns the parent ID (implements ParentAccessor).
func (c *Catalog) GetParentID() *id.ID {
	return c.ParentID
}

// GetIsFolder returns whether this is a folder (implements ParentAccessor).
func (c *Catalog) GetIsFolder() bool {
	return c.IsFolder
}
