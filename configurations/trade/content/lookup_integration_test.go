//go:build integration

package content_test

import (
	"context"
	"encoding/base64"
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

func TestLookup(t *testing.T) {
	f := newStockFixture(t)
	router := f.profileRouter(t)
	trace := new(listTrace)
	ctx := f.referencePool(t, f.ctx, trace)
	get := func(ctx context.Context, path string, status int) profileResponse {
		t.Helper()
		*trace = listTrace{}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil))
		require.Equal(t, status, rec.Code, rec.Body.String())
		var page profileResponse
		if status == 200 {
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
			if strings.Contains(path, "/lookup") {
				if strings.Contains(path, "/catalog/items/lookup?limit=1") {
					require.NotContains(t, rec.Body.String(), `"name"`)
				}
				for _, field := range []string{"totalCount", "attributes", "description", "version", "customerId", "email", "goods", "prevCursor"} {
					require.NotContains(t, rec.Body.String(), `"`+field+`"`)
				}
			}
		}
		return page
	}
	folder, child, other := id.New(), id.New(), id.New()
	f.exec(t, `INSERT INTO cat_items(id,code,name,is_folder,parent_id) VALUES ($1,'A','HiddenName',true,NULL),($2,'B','Nested',true,$1),($3,'C','Root',true,NULL)`, folder, child, other)
	const path = "/catalog/items/lookup"
	get(ctx, path+"?around=x", 400)
	get(ctx, path+"?isFolder=wrong", 400)
	get(ctx, path+"?after=x", 400)
	get(appctx.WithUser(ctx, &appctx.UserContext{UserID: id.New().String()}), path, 403)
	folders := get(ctx, path+"?isFolder=true&parentId="+folder.String(), 200)
	require.Len(t, folders.Items, 1)
	require.Equal(t, child.String(), folders.Items[0].ID)
	filter := url.QueryEscape(`[{"field":"id","operator":"nin_hierarchy","value":"` + folder.String() + `"}]`)
	roots := get(ctx, path+"?isFolder=true&filter="+filter, 200)
	require.Len(t, roots.Items, 1)
	require.Equal(t, other.String(), roots.Items[0].ID)
	hidden := withSecurityProfile(f.referencePool(t, f.documentUser(customer_order.Definition), trace), nil, map[string]*security.FieldPolicy{"item:read": {AllowedFields: []string{"*", "-name", "-parent_id"}}})
	get(hidden, path+"?parentId="+folder.String(), 403)
	get(hidden, path+"?search=HiddenName", 403)
	get(hidden, path+"?isFolder=true", 200) // warm the sort metadata of this pool
	first := get(hidden, path+"?limit=1&isFolder=true", 200)
	require.Len(t, first.Items, 1)
	require.Equal(t, "A", first.Items[0].Code)
	require.True(t, first.HasMore)
	require.Len(t, trace.queries, 1)
	require.NotContains(t, trace.queries[0].SQL, "parent_id")
	require.NotContains(t, trace.queries[0].SQL, "attributes")
	raw, err := base64.RawURLEncoding.DecodeString(first.NextCursor)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "HiddenName")
	require.NotContains(t, string(raw), folder.String())
	get(hidden, path+"?after="+first.NextCursor, 400)
	next := get(hidden, path+"?isFolder=true&after="+first.NextCursor, 200)
	require.Len(t, next.Items, 2)
	get(hidden, path+"?isFolder=true&after="+first.NextCursor+"AA", 400)
	get(hidden, path+"?isFolder=true&orderBy=code&after="+first.NextCursor, 400)

	def := customer_order.Definition
	doc := documentPath(def)
	outside := f.addOrganization(t, "OTHER")
	f.exec(t, `INSERT INTO doc_customer_orders(id,date,number,description,customer_id,organization_id,warehouse_id,currency_id)
 SELECT gen_random_uuid_v7(),now()+i*interval '1 minute','S-'||i,CASE WHEN i>5 THEN 'private' ELSE 'open' END,$1,
 CASE WHEN i=5 THEN $2::uuid ELSE $3::uuid END,$4,$5 FROM generate_series(1,60) i`, f.supplier, outside, f.organization, f.warehouse, f.currency)
	require.Len(t, get(ctx, doc+"/lookup?limit=999", 200).Items, 50)
	user := withSecurityProfile(f.referencePool(t, f.documentUser(def), trace), map[string][]string{"organization": {f.organization.String()}}, map[string]*security.FieldPolicy{def.Key + ":read": {AllowedFields: []string{"*", "-description"}}})
	restricted := sdktest.WithPolicyRules(user, []security.PolicyRule{
		&security_profile.PolicyRule{ID: id.New(), EntityName: def.Key, Actions: []string{"read"}, Expression: `doc.description=="private"`, Effect: "deny", Enabled: true},
	})
	base := doc + "/lookup?limit=6"
	get(user, doc+"/lookup?limit=2", 200)
	denied := get(restricted, base, 200)
	require.Empty(t, denied.Items)
	require.True(t, denied.HasMore)
	require.Len(t, trace.queries, 8)
	for _, q := range trace.queries {
		require.Contains(t, q.SQL, "description")
		require.NotContains(t, q.SQL, "attributes")
		require.NotContains(t, q.SQL, "COUNT")
	}
	rest := get(restricted, base+"&after="+denied.NextCursor, 200)
	require.False(t, rest.HasMore)
	require.Len(t, rest.Items, 4)
	require.Equal(t, "S-4", rest.Items[0].Number)
	ordinary := get(restricted, doc+"?limit=100", 200)
	require.Equal(t, ordinary.Items, rest.Items)
	get(restricted, doc+"/lookup?filter="+url.QueryEscape(`[{"field":"description","operator":"eq","value":"private"}]`), 403)

	// A legacy rule that consumes the entire doc must see real values even
	// when the response excludes description. An invalid rule fails closed.
	withRule := func(expression string) context.Context {
		return sdktest.WithPolicyRules(user, []security.PolicyRule{
			&security_profile.PolicyRule{ID: id.New(), EntityName: def.Key, Actions: []string{"read"}, Expression: expression, Effect: "deny", Enabled: true},
		})
	}
	full := get(withRule(`size(doc) > 0 && doc.description == "private"`), doc+"/lookup?limit=50", 200)
	require.Equal(t, ordinary.Items, full.Items)
	require.NotEmpty(t, trace.queries)
	require.Contains(t, trace.queries[0].SQL, "attributes")
	require.Empty(t, get(withRule(`doc.unknown == "private"`), doc+"/lookup?limit=50", 200).Items)

}
