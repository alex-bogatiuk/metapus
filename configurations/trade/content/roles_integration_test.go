//go:build integration

package content_test

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

// roleUser is a user who has only the role, with the permissions the
// migration run gave it in the tenant.
func (f *stockFixture) roleUser(t *testing.T, role string) context.Context {
	t.Helper()
	var permissions []string
	require.NoError(t, f.db.Pool.QueryRow(t.Context(), `
		SELECT array_agg(p.code ORDER BY p.code) FROM auth_roles r
		JOIN auth_role_permissions rp ON rp.role_id = r.id
		JOIN auth_permissions p ON p.id = rp.permission_id
		WHERE r.code = $1 AND r.is_system`, role).Scan(&permissions))
	return f.db.Context(appctx.UserContext{UserID: id.New().String(), Roles: []string{role}, Permissions: permissions})
}

// Each role can do its job with nothing but the permissions it is declared
// with, and nothing of another's.
func TestDeclaredRolesDoTheirJobs(t *testing.T) {
	f := newStockFixture(t)
	f.stockUp(t, f.organization)
	router := f.settlementRouter(t)
	order := documentPath(customer_order.Definition)
	issue := documentPath(goods_issue.Definition)
	receipt := documentPath(goods_receipt.Definition)
	cash := documentPath(cash_receipt.Definition)

	for _, tt := range []struct {
		role      string
		works     []string // creates and posts
		reads     []string // lists, but cannot create
		forbidden []string // cannot even list
	}{
		{registry.RoleManager, []string{order, receipt, issue}, []string{cash}, nil},
		{registry.RoleAccountant, []string{receipt, issue}, []string{order}, nil},
		{content.RoleStorekeeper, []string{receipt, issue}, []string{order}, []string{cash}},
		{content.RoleCashier, nil, []string{order, receipt, issue}, nil},
		{registry.RoleUser, nil, nil, []string{order, receipt, issue, cash}},
	} {
		t.Run(tt.role, func(t *testing.T) {
			user := f.roleUser(t, tt.role)
			for _, path := range tt.works {
				def := goods_issue.Definition
				switch path {
				case order:
					def = customer_order.Definition
				case receipt:
					def = goods_receipt.Definition
				}
				body := f.documentBody(def, tt.role+" "+def.Key)
				body["organizationId"], body["postImmediately"] = f.organization, true
				created := callDocument(t, router, user, http.MethodPost, path, body, 201)
				callDocument(t, router, user, http.MethodGet, path+"/"+created["id"].(string), nil, 200)
			}
			for _, path := range tt.reads {
				callDocument(t, router, user, http.MethodGet, path, nil, 200)
				callDocument(t, router, user, http.MethodPost, path, map[string]any{}, 403)
			}
			for _, path := range tt.forbidden {
				callDocument(t, router, user, http.MethodGet, path, nil, 403)
			}
		})
	}
	// Selling is not the storekeeper's to order, and a closed order is only
	// reopened by an administrator.
	callDocument(t, router, f.roleUser(t, content.RoleStorekeeper), http.MethodPost, order, f.documentBody(customer_order.Definition, "чужой"), 403)
	require.NotContains(t, appctx.GetUser(f.roleUser(t, registry.RoleManager)).Permissions, customer_order.Definition.Permission()+":reopen")
}

// withoutPermissions is the user less some of the role's rights.
func withoutPermissions(t *testing.T, f *workshop, user context.Context, without ...string) context.Context {
	t.Helper()
	known := appctx.GetUser(user)
	require.NotNil(t, known)
	kept := slices.DeleteFunc(slices.Clone(known.Permissions), func(p string) bool { return slices.Contains(without, p) })
	require.Len(t, kept, len(known.Permissions)-len(without))
	return f.db.Context(appctx.UserContext{UserID: known.UserID, Roles: known.Roles, Permissions: kept})
}
