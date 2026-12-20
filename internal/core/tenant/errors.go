package tenant

import "errors"

var (
	// ErrTenantNotFound is returned when tenant does not exist in meta-database.
	ErrTenantNotFound = errors.New("tenant not found")

	// ErrTenantNotActive is returned when tenant exists but is not active.
	ErrTenantNotActive = errors.New("tenant is not active")

	// ErrMaxPoolLimit is returned when tenant manager reached pool limit.
	ErrMaxPoolLimit = errors.New("max tenant pool limit reached")

	// ErrTenantProvisioningState is returned when provisioning cannot resume from the current state.
	ErrTenantProvisioningState = errors.New("tenant cannot be provisioned from its current state")

	// ErrConfigurationMismatch is returned when a binary of one configuration
	// would serve, migrate or provision a tenant of another.
	ErrConfigurationMismatch = errors.New("tenant belongs to another configuration")

	// ErrSchemaMismatch indicates a tenant of this stack at a different migration version.
	ErrSchemaMismatch = errors.New("tenant schema does not match the application")
)
