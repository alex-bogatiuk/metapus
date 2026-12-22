package v1

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
)

var roleCode = regexp.MustCompile(`^[a-z][a-z0-9_]{0,49}$`)

// DeclareRole adds a role during registration, or permissions to a role that
// exists (auth.DeclaredRole). The migration run syncs the declared roles into
// each tenant.
func DeclareRole(reg *FactoryRegistry, role auth.DeclaredRole) {
	fail := func(reason string) { panic(fmt.Sprintf("role %q: %s", role.Code, reason)) }
	if reg.declarationsClosed {
		fail("registry is closed for role declarations")
	}
	if !roleCode.MatchString(role.Code) {
		fail("the code must be a lowercase identifier of at most 50 characters")
	}
	if len(role.Grants) == 0 {
		fail("no permissions are granted")
	}
	at := slices.IndexFunc(reg.roles, func(r auth.DeclaredRole) bool { return r.Code == role.Code })
	extensible := slices.Contains([]string{auth.RoleAccountant, auth.RoleManager, auth.RoleUser}, role.Code)
	if strings.TrimSpace(role.Name) == "" {
		if role.Description != "" {
			fail("a declaration without a name only adds permissions")
		}
		if at < 0 && !extensible {
			fail("unknown role; name it to declare a new one")
		}
	} else {
		if at >= 0 || extensible || role.Code == "admin" || role.Code == "security_admin" {
			fail("already exists; leave the name empty to add permissions")
		}
		if utf8.RuneCountInString(role.Name) > 100 {
			fail("the name is longer than 100 characters")
		}
	}
	if at < 0 {
		role.Grants = slices.Clone(role.Grants)
		reg.roles = append(reg.roles, role)
		return
	}
	reg.roles[at].Grants = append(reg.roles[at].Grants, role.Grants...)
}

// Roles returns the declared roles by code, each with its permissions from
// every layer. It panics on a grant the application has no check for: a
// mistyped code would silently leave the role without the permission.
func (r *FactoryRegistry) Roles() []auth.DeclaredRole {
	known := map[string]bool{}
	for _, p := range slices.Concat(r.Permissions(), auth.SystemPermissions()) {
		known[p.Code] = true
	}
	roles := slices.Clone(r.roles)
	for i := range roles {
		grants := slices.Sorted(slices.Values(roles[i].Grants))
		roles[i].Grants = slices.Compact(grants)
		for _, code := range roles[i].Grants {
			if code == auth.PermissionSystemAdmin {
				panic(fmt.Sprintf("role %q: %s is equivalent to the admin role and cannot be declared", roles[i].Code, code))
			}
			if !known[code] {
				panic(fmt.Sprintf("role %q: unknown permission %q", roles[i].Code, code))
			}
		}
	}
	slices.SortFunc(roles, func(a, b auth.DeclaredRole) int { return strings.Compare(a.Code, b.Code) })
	return roles
}
