//go:build integration

package content_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security_profile"
)

func (f *stockFixture) documentUser(def entity.Definition) context.Context {
	permissions := []string{
		"catalog:organization:read", "catalog:counterparty:read", "catalog:contract:read", "catalog:currency:read",
		"catalog:item:read", "catalog:warehouse:read",
		def.Permission() + ":read", def.Permission() + ":create", def.Permission() + ":update",
	}
	permissions = append(permissions, registerReadPermissions(f.reg)...)
	return f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: permissions})
}

// registerReadPermissions are the rights to read every register of reg: the
// document's movements show a register only to its readers.
func registerReadPermissions(reg *registry.Registry) []string {
	var permissions []string
	for _, p := range reg.Permissions() {
		if strings.HasPrefix(p.Code, "register:") && strings.HasSuffix(p.Code, ":read") {
			permissions = append(permissions, p.Code)
		}
	}
	return permissions
}

func withSecurityProfile(ctx context.Context, dimensions map[string][]string, fields map[string]*security.FieldPolicy) context.Context {
	profile := &security_profile.SecurityProfile{Dimensions: dimensions, FieldPolicies: fields}
	user := appctx.GetUser(ctx)
	policies := sdktest.BuildSecurityContext(profile, user != nil && user.IsAdmin)
	ctx = security.WithDataScope(ctx, policies.DataScope)
	return sdktest.WithFieldPolicies(ctx, policies.FieldPolicies)
}

func TestWithSecurityProfileWithoutUser(t *testing.T) {
	dimensions := map[string][]string{"organization": {id.New().String()}}
	policy := &security.FieldPolicy{AllowedFields: []string{"*", "-organization_id"}}
	ctx := withSecurityProfile(t.Context(), dimensions, map[string]*security.FieldPolicy{"goods_issue:read": policy})
	scope := security.GetDataScope(ctx)
	require.False(t, scope.IsAdmin)
	require.Equal(t, dimensions, scope.Dimensions)
	require.Equal(t, policy, security.GetFieldPolicy(ctx, "goods_issue", "read"))
}

func TestDocumentsAreScopedByOrganization(t *testing.T) {
	f := newStockFixture(t)
	orgB := f.addOrganization(t, "ORG-B")
	router := f.settlementRouter(t)
	for _, def := range settlementDocumentDefinitions() {
		t.Run(def.Key, func(t *testing.T) {
			user := f.documentUser(def)
			dims := map[string][]string{"organization": {orgB.String()}}
			scoped := withSecurityProfile(user, dims, nil)
			path := documentPath(def)

			bodyA := f.documentBody(def, "organization-A")
			docA := callDocument(t, router, f.ctx, http.MethodPost, path, bodyA, 201)
			expectOrganization(t, docA, f.organization)
			pathA := path + "/" + docA["id"].(string)
			callDocument(t, router, scoped, http.MethodGet, pathA, nil, 403)
			bodyA["organizationId"], bodyA["version"] = orgB, docA["version"]
			callDocument(t, router, scoped, http.MethodPut, pathA, bodyA, 403)
			require.Equal(t, f.organization, f.storedOrganization(t, def, docA["id"].(string)))

			bodyB := f.documentBody(def, "organization-B")
			callDocument(t, router, scoped, http.MethodPost, path, bodyB, 403)
			bodyB["organizationId"] = orgB
			docB := callDocument(t, router, scoped, http.MethodPost, path, bodyB, 201)
			expectOrganization(t, docB, orgB)
			pathB := path + "/" + docB["id"].(string)

			list := callDocument(t, router, scoped, http.MethodGet, path+"?limit=1", nil, 200)
			items := list["items"].([]any)
			require.Len(t, items, 1)
			require.Equal(t, docB["id"], items[0].(map[string]any)["id"])
			require.Equal(t, false, list["hasMore"], "organization A is excluded before SQL pagination")

			bodyB["organizationId"], bodyB["version"] = nil, docB["version"]
			out := callDocument(t, router, scoped, http.MethodPut, pathB, bodyB, 400)
			require.Contains(t, fmt.Sprint(out), "Укажите организацию")
			require.Equal(t, orgB, f.storedOrganization(t, def, docB["id"].(string)))

			policy := &security.FieldPolicy{AllowedFields: []string{"*", "-organization_id"}}
			restricted := withSecurityProfile(user, dims, map[string]*security.FieldPolicy{
				def.Key + ":read": policy, def.Key + ":write": policy,
			})
			bodyB["description"] = "Изменение с политикой поля"
			out = callDocument(t, router, restricted, http.MethodPut, pathB, bodyB, 200)
			require.Equal(t, bodyB["description"], out["description"])
			require.Equal(t, orgB, f.storedOrganization(t, def, docB["id"].(string)))
		})
	}
}

func TestSettlementMovementsFollowFieldPolicy(t *testing.T) {
	f := newStockFixture(t)
	f.fundIssues(t)
	payer := f.addCounterparty(t, "PAYER")
	router := f.settlementRouter(t)
	tests := []struct {
		def      entity.Definition
		register string
		party    id.ID
		kind     string
	}{
		{def: goods_issue.Definition, register: "Расчёты с покупателями", party: payer, kind: settlement_parties.Sale},
		{def: goods_receipt.Definition, register: "Расчёты с поставщиками", party: f.supplier, kind: settlement_parties.Supply},
	}
	for _, tt := range tests {
		t.Run(tt.def.Key, func(t *testing.T) {
			contract := f.addContract(t, tt.party, tt.kind, &f.currency)
			body := f.documentBody(tt.def, "policy")
			body["contractId"], body["postImmediately"] = contract, true
			if tt.def.Key == goods_issue.Definition.Key {
				body["payerId"] = payer
			}
			path := documentPath(tt.def)
			posted := callDocument(t, router, f.ctx, http.MethodPost, path, body, 201)
			path += "/" + posted["id"].(string) + "/movements"
			user := f.documentUser(tt.def)

			read := func(policy *security.FieldPolicy) (map[string]any, map[string]any) {
				ctx := withSecurityProfile(user, nil, map[string]*security.FieldPolicy{tt.def.Key + ":read": policy})
				response := callDocument(t, router, ctx, http.MethodGet, path, nil, 200)
				for _, value := range response["movements"].([]any) {
					movement := value.(map[string]any)
					if movement["registerName"] == tt.register {
						columns := map[string]any{}
						for _, value := range movement["columns"].([]any) {
							column := value.(map[string]any)
							columns[column["key"].(string)] = column
						}
						return columns, movement["data"].(map[string]any)
					}
				}
				t.Fatalf("no settlement movement in %v", response)
				return nil, nil
			}

			columns, data := read(&security.FieldPolicy{AllowedFields: []string{"*", "-description"}})
			for key, uid := range map[string]id.ID{
				"currency_id": f.currency, "organization_id": f.organization, "counterparty_id": tt.party, "contract_id": contract,
			} {
				require.Contains(t, columns, key)
				require.Contains(t, data, key)
				require.Equal(t, uid.String(), data[key].(map[string]any)["id"])
			}
			require.Equal(t, "RUB", data["currency_id"].(map[string]any)["currencyCode"])
			require.Equal(t, "currency_id", columns["amount"].(map[string]any)["currencyRef"])
			require.Equal(t, "120", data["amount"])

			columns, data = read(&security.FieldPolicy{
				AllowedFields: []string{"*"}, TableParts: map[string][]string{"goods": {"*", "-amount"}},
			})
			require.NotContains(t, columns, "amount")
			require.NotContains(t, data, "amount")
			require.Contains(t, data, "currency_id")

			if tt.def.Key == goods_issue.Definition.Key {
				columns, data = read(&security.FieldPolicy{AllowedFields: []string{"*", "-payer_id"}})
				require.NotContains(t, columns, "counterparty_id")
				require.NotContains(t, data, "counterparty_id")
			}
		})
	}
}
