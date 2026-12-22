package v1

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
)

func TestDeclaredRolesJoinTheirLayers(t *testing.T) {
	reg := NewFactoryRegistry()
	RegisterInLayer(reg, RegistrationLayer{Kind: LayerBase, Name: "base"}, func(r *FactoryRegistry) {
		DeclareRole(r, auth.DeclaredRole{Code: "storekeeper", Name: "Кладовщик", Grants: []string{auth.PermissionWorkerJobRead}})
		DeclareRole(r, auth.DeclaredRole{Code: auth.RoleManager, Grants: []string{auth.PermissionEventLogRead}})
	})
	RegisterInLayer(reg, RegistrationLayer{Kind: LayerAddOn, Name: "addon"}, func(r *FactoryRegistry) {
		DeclareRole(r, auth.DeclaredRole{Code: "storekeeper", Grants: []string{auth.PermissionEventLogRead, auth.PermissionWorkerJobRead}})
	})
	require.Equal(t, []auth.DeclaredRole{
		{Code: auth.RoleManager, Grants: []string{auth.PermissionEventLogRead}},
		{Code: "storekeeper", Name: "Кладовщик", Grants: []string{auth.PermissionEventLogRead, auth.PermissionWorkerJobRead}},
	}, reg.Roles())
}

func TestRoleDeclarationRejectsMisuse(t *testing.T) {
	grants := []string{auth.PermissionEventLogRead}
	for name, tt := range map[string]struct {
		role auth.DeclaredRole
		want string
	}{
		"code":             {auth.DeclaredRole{Code: "Кладовщик", Name: "Кладовщик", Grants: grants}, `role "Кладовщик": the code must be a lowercase identifier of at most 50 characters`},
		"no grants":        {auth.DeclaredRole{Code: "a", Name: "A"}, `role "a": no permissions are granted`},
		"unknown":          {auth.DeclaredRole{Code: "a", Grants: grants}, `role "a": unknown role; name it to declare a new one`},
		"admin":            {auth.DeclaredRole{Code: "admin", Grants: grants}, `role "admin": unknown role; name it to declare a new one`},
		"platform renamed": {auth.DeclaredRole{Code: auth.RoleUser, Name: "Свой", Grants: grants}, `role "user": already exists; leave the name empty to add permissions`},
	} {
		t.Run(name, func(t *testing.T) {
			require.PanicsWithValue(t, tt.want, func() { DeclareRole(NewFactoryRegistry(), tt.role) })
		})
	}
	for _, tt := range []struct{ code, want string }{
		{"document:missing:read", `role "a": unknown permission "document:missing:read"`},
		{auth.PermissionSystemAdmin, `role "a": system:admin is equivalent to the admin role and cannot be declared`},
	} {
		reg := NewFactoryRegistry()
		DeclareRole(reg, auth.DeclaredRole{Code: "a", Name: "A", Grants: []string{tt.code}})
		require.PanicsWithValue(t, tt.want, func() { reg.Roles() })
	}
	reg := NewFactoryRegistry()
	ResolvePoints(reg)
	require.PanicsWithValue(t, `role "a": registry is closed for role declarations`, func() {
		DeclareRole(reg, auth.DeclaredRole{Code: "a", Name: "A", Grants: grants})
	})
}
