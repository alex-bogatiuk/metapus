package auth

// The platform's seeded roles a declaration may add permissions to. The admin
// role holds every permission already, and the security administrator must not
// gain business ones.
const (
	RoleAccountant = "accountant"
	RoleManager    = "manager"
	RoleUser       = "user"
)

// DeclaredRole is a role that comes with the application: a configuration
// declares what its users need to do their job, so a new tenant can be given
// out by role at once. The migration run keeps the tenant's role equal to its
// declaration, and the role is a system one: a tenant that needs other
// permissions creates a role of its own.
//
// A declaration without a Name adds Grants to a role that exists: one of the
// platform's (RoleAccountant, RoleManager, RoleUser) or one a lower layer
// declared.
type DeclaredRole struct {
	Code        string
	Name        string
	Description string
	// Grants are permission codes ("document:goods_issue:post"). Each must be
	// one the application checks.
	Grants []string
}
