// Package security provides authorization and access control.
package security

import (
	"context"
	"maps"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
)

// DataScope defines row-level visibility and mutation boundaries for the current request.
//
// Instead of hardcoding specific columns (organization_id, counterparty_id),
// DataScope uses a generic Dimensions map where each dimension represents
// an access boundary (e.g., "organization", "counterparty", "cost_article").
//
// This allows adding new RLS dimensions without modifying the core:
//   - New catalog added (e.g., CostArticle) → register dimension in repo constructor
//   - User gets access to specific values → add to Dimensions map
//
// DataScope is created per-request and placed into context.
// Repository layer uses ApplyConditions to inject WHERE conditions;
// service layer uses CanAccessRecord / CanMutate for point-checks.
type DataScope struct {
	// IsAdmin bypasses all RLS checks.
	IsAdmin bool

	// Dimensions maps dimension names to allowed ID sets (global, all entities).
	// Key = dimension name (e.g., "organization", "counterparty", "cost_article").
	// Value = list of allowed IDs for that dimension.
	// Empty slice for a dimension means no access to any value in that dimension.
	// Missing dimension means no restriction on that dimension (all values allowed).
	Dimensions map[string][]string

	// EntityDimensions maps entity names to per-entity dimension overrides.
	// Key = entity_name (e.g., "crypto_invoice"), value = dimension map.
	// Per-entity dimensions are merged with global Dimensions at query time.
	// Per-entity values override global values for the same dimension name.
	EntityDimensions map[string]map[string][]string

	// ReadOnly prevents any mutations (create/update/delete/post/unpost).
	ReadOnly bool

	// closed marks the scope of a context nobody gave access to.
	closed bool
}

// closedScope is what a context without a scope of its own gets.
var closedScope = &DataScope{closed: true}

// CheckGranted returns an error when no access was given: code that reads or
// writes without a scope is a mistake, and it must not see every record.
func (ds *DataScope) CheckGranted() error {
	if ds == nil || ds.closed {
		return apperror.NewForbidden("access denied: no access scope is set")
	}
	return nil
}

// Standard dimension names used across the system.
// New dimensions can be added by simply using new string constants.
const (
	DimOrganization = "organization"
	// Future dimensions added via SecurityProfile (DB/cache):
	// DimCounterparty  = "counterparty"
	// DimCostArticle   = "cost_article"
	// DimDepartment    = "department"
	// DimProject       = "project"
)

// EffectiveDimensions returns global dimensions merged with per-entity overrides.
// Per-entity values override global values for the same dimension name.
func (ds *DataScope) EffectiveDimensions(entityName string) map[string][]string {
	if ds == nil {
		return nil
	}

	// Start with global dimensions
	if len(ds.EntityDimensions) == 0 || entityName == "" {
		return ds.Dimensions
	}

	entityDims, hasEntity := ds.EntityDimensions[entityName]
	if !hasEntity || len(entityDims) == 0 {
		return ds.Dimensions
	}

	// Merge: copy global, override with per-entity
	merged := make(map[string][]string, len(ds.Dimensions)+len(entityDims))
	maps.Copy(merged, ds.Dimensions)
	maps.Copy(merged, entityDims)
	return merged
}

// CanAccessRecord checks if the current scope allows accessing a specific record.
//
// recordDimensions maps dimension names to the record's actual values.
// For each dimension present in BOTH the scope and recordDimensions,
// the record's value must be in the allowed set.
//
// Example:
//
//	scope.CanAccessRecord(map[string]string{
//	    "organization":  doc.OrganizationID.String(),
//	    "counterparty":  doc.CounterpartyID.String(),
//	})
//
// CanAccessRecord checks if the current scope allows accessing a specific record.
// entityName is used to merge per-entity dimension overrides.
func (ds *DataScope) CanAccessRecord(entityName string, recordDimensions map[string]string) bool {
	if ds.CheckGranted() != nil {
		return false
	}
	if ds.IsAdmin {
		return true
	}

	effective := ds.EffectiveDimensions(entityName)

	for dimName, recordValue := range recordDimensions {
		allowedIDs, hasDimension := effective[dimName]
		if !hasDimension {
			// Dimension not restricted in scope — skip
			continue
		}

		if len(allowedIDs) == 0 {
			// Dimension restricted to empty set — deny
			return false
		}

		found := slices.Contains(allowedIDs, recordValue)
		if !found {
			return false
		}
	}

	return true
}

// CanMutate returns an error if no access was given or the scope is read-only.
func (ds *DataScope) CanMutate() error {
	if err := ds.CheckGranted(); err != nil {
		return err
	}
	if ds.ReadOnly {
		return apperror.NewForbidden("action not allowed by policy: read-only access")
	}
	return nil
}

// --- Context helpers ---

type dataScopeKey struct{}

// WithDataScope adds DataScope to context.
func WithDataScope(ctx context.Context, scope *DataScope) context.Context {
	return context.WithValue(ctx, dataScopeKey{}, scope)
}

// WithSystemScope gives ctx access to every record. It is for work the platform
// does itself: the worker, a command line tool. Work done for a user takes the
// user's scope instead, and it replaces this one.
func WithSystemScope(ctx context.Context) context.Context {
	return WithDataScope(ctx, &DataScope{})
}

// GetDataScope returns the DataScope of the context. Without one access is
// closed: whoever starts the work sets the scope (the SecurityContext
// middleware, readaccess.PrincipalLoader, WithSystemScope).
func GetDataScope(ctx context.Context) *DataScope {
	if v, ok := ctx.Value(dataScopeKey{}).(*DataScope); ok && v != nil {
		return v
	}
	return closedScope
}
