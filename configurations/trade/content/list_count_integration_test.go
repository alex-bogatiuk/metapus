//go:build integration

package content_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security_profile"
	"github.com/stretchr/testify/require"
)

func TestListCount(t *testing.T) {
	f := newStockFixture(t)
	router := f.profileRouter(t)
	def := customer_order.Definition
	path := documentPath(def)
	other := f.addOrganization(t, "OTHER")
	f.exec(t, `INSERT INTO doc_customer_orders(id,date,number,customer_id,organization_id,warehouse_id,currency_id,deletion_mark)
 SELECT gen_random_uuid_v7(),now()+i*interval '1 minute','S-'||i,$1,
 CASE WHEN i=7 THEN $2::uuid ELSE $3::uuid END,$4,$5,i=1 FROM generate_series(1,7) i`, f.supplier, other, f.organization, f.warehouse, f.currency)
	trace := new(listTrace)
	ctx := f.referencePool(t, f.documentUser(def), trace)
	ctx = withSecurityProfile(ctx, map[string][]string{"organization": {f.organization.String()}}, map[string]*security.FieldPolicy{def.Key + ":read": {AllowedFields: []string{"*", "-description"}}})
	request := func(ctx context.Context, target string, status int) string {
		t.Helper()
		*trace = listTrace{}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, target, nil))
		require.Equal(t, status, rec.Code, rec.Body.String())
		return rec.Body.String()
	}
	request(ctx, path+"/count?after=cursor", 400)
	request(ctx, path+"/count?filter="+url.QueryEscape(`[{"field":"description","operator":"eq","value":"x"}]`), 403)
	request(appctx.WithUser(ctx, &appctx.UserContext{UserID: id.New().String()}), path+"/count", 403)
	request(ctx, path+"/count", 200)
	require.JSONEq(t, `{"totalCount":5}`, request(ctx, path+"/count", 200))
	require.Len(t, trace.queries, 1)
	require.Contains(t, trace.queries[0].SQL, "SELECT COUNT(*) FROM doc_customer_orders")
	require.JSONEq(t, `{"totalCount":0}`, request(ctx, path+"/count?search=ZZZ", 200))
	require.JSONEq(t, `{"totalCount":6}`, request(ctx, path+"/count?includeDeleted=true", 200))
	require.JSONEq(t, `{"totalCount":1}`, request(ctx, path+"/count?filter="+url.QueryEscape(`[{"field":"number","operator":"eq","value":"S-3"}]`), 200))
	require.JSONEq(t, `{"totalCount":0}`, request(ctx, "/catalog/items/count?search=notpresent", 200))
	// A persisted rule can outlive its model field. Never substitute zeroes or a raw SQL total.
	unavailable := sdktest.WithPolicyRules(ctx, []security.PolicyRule{
		&security_profile.PolicyRule{ID: id.New(), EntityName: def.Key, Actions: []string{"read"}, Expression: `doc.removedField == "x"`, Effect: "deny", Enabled: true},
	})
	require.JSONEq(t, `{"totalCount":null}`, request(unavailable, path+"/count", 200))
	require.Empty(t, trace.queries)
	ctx = sdktest.WithPolicyRules(ctx, []security.PolicyRule{
		&security_profile.PolicyRule{ID: id.New(), EntityName: def.Key, Actions: []string{"read"}, Expression: `doc.number in ["S-3","S-4"]`, Effect: "deny", Enabled: true},
	})
	require.JSONEq(t, `{"totalCount":3}`, request(ctx, path+"/count", 200))
	require.Len(t, trace.queries, 1)
	require.Contains(t, trace.queries[0].SQL, "SELECT id, number FROM")
	require.NotContains(t, trace.queries[0].SQL, "attributes")
	var visible []string
	next := path + "?limit=2"
	for i := 0; i < 4; i++ {
		raw := request(ctx, next, 200)
		require.Contains(t, raw, `"totalCount":null`)
		for _, q := range trace.queries {
			require.NotContains(t, strings.ToLower(q.SQL), "count(")
		}
		var page profileResponse
		require.NoError(t, json.Unmarshal([]byte(raw), &page))
		if i == 1 {
			require.Empty(t, page.Items)
			require.True(t, page.HasMore)
		}
		for _, item := range page.Items {
			visible = append(visible, item.Number)
		}
		if !page.HasMore {
			break
		}
		next = path + "?limit=2&after=" + url.QueryEscape(page.NextCursor)
	}
	require.Equal(t, []string{"S-6", "S-5", "S-2"}, visible)
	f.exec(t, `INSERT INTO doc_customer_orders(id,date,number,customer_id,organization_id,warehouse_id,currency_id)
 SELECT gen_random_uuid_v7(),now(),'EXTRA-'||i,$1,$2,$3,$4 FROM generate_series(1,4995) i`, f.supplier, f.organization, f.warehouse, f.currency)
	require.JSONEq(t, `{"totalCount":4998}`, request(ctx, path+"/count", 200))
	require.JSONEq(t, `{"totalCount":null}`, request(ctx, path+"/count?includeDeleted=true", 200))
	require.Len(t, trace.queries, 1)
}
