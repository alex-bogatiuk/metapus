//go:build integration

package content_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

// A photograph of a car is kept with the documents of the add-on as with those
// of the base, and opens by the rights of the roles that come with it.
func TestAttachmentsOfTheWorkshop(t *testing.T) {
	db := sdktest.NewTenant(t, content.Automotive())
	stack, err := sdktest.Assemble(content.Automotive())
	require.NoError(t, err)
	meta := sdktest.BuildReadRegistry(sdktest.Compose(stack))
	for _, name := range []string{"RepairRequest", "WorkOrder", "Vehicle", "CustomerOrder", "Counterparty"} {
		def, ok := meta.Get(name)
		require.True(t, ok, name)
		require.True(t, def.Attachments, name)
	}
	_, currency, _, _ := seedCustomerOrderRefs(t, db)
	_, err = db.Pool.Exec(db.AdminContext(), `UPDATE cat_currencies SET is_base=true WHERE id=$1`, currency)
	require.NoError(t, err)

	as := func(role string) context.Context {
		var permissions []string
		require.NoError(t, db.Pool.QueryRow(db.AdminContext(), `SELECT array_agg(p.code) FROM auth_roles r JOIN auth_role_permissions rp ON rp.role_id=r.id
			JOIN auth_permissions p ON p.id=rp.permission_id WHERE r.code=$1`, role).Scan(&permissions))
		return db.Context(appctx.UserContext{UserID: id.New().String(), Roles: []string{role}, Permissions: permissions})
	}
	admin, desk, mechanic := serveTradeDocuments(t, db), serveTradeDocumentsAs(t, db, as(registry.RoleManager)), serveTradeDocumentsAs(t, db, as(content.RoleMechanic))
	switchOption := func(key string, enabled bool) {
		t.Helper()
		status, body := admin("PUT", "/options/"+key, fmt.Sprintf(`{"enabled":%t}`, enabled))
		require.Equal(t, 200, status, body)
	}
	switchOption("work_orders", true)
	switchOption("auto_service", true)
	status, body := desk("POST", "/document/repair-request", `{"number":"ЗР-0","date":"2026-12-01T10:00:00Z","clientName":"Иван","phone":"9008120123","model":"Golf"}`)
	require.Equal(t, 201, status, body)
	object := "/document/repair-request/" + body["id"].(string)

	photo := []byte("\xff\xd8\xff\xe0 вмятина")
	sum := sha256.Sum256(photo)
	attach := func() string {
		t.Helper()
		status, upload := desk("POST", object+"/files/uploads", fmt.Sprintf(`{"fileName":"Вмятина.jpg","size":%d,"sha256":%q}`, len(photo), hex.EncodeToString(sum[:])))
		require.Equal(t, 201, status, upload)
		status, body := desk("PUT", fmt.Sprintf("%s/files/uploads/%v/chunks/0", object, upload["id"]), fmt.Sprintf(`{"content":%q,"sha256":%q}`, base64.StdEncoding.EncodeToString(photo), hex.EncodeToString(sum[:])))
		require.Equal(t, 204, status, body)
		status, body = desk("POST", object+"/files", fmt.Sprintf(`{"uploadId":%q}`, upload["id"]))
		require.Equal(t, 200, status, body)
		return object + "/files/" + body["id"].(string) + "/content"
	}
	link := attach()
	status, body = desk("GET", link, "")
	require.Equal(t, 200, status, body)
	require.Equal(t, string(photo), body["raw"])

	// The mechanic works by the assignment and does not see the request.
	for _, path := range []string{object, object + "/files", link} {
		status, body = mechanic("GET", path, "")
		require.Equal(t, 403, status, path)
		require.NotContains(t, fmt.Sprint(body), "вмятина")
	}

	// With the option off the documents already entered stay in work, and so
	// do their files.
	switchOption("auto_service", false)
	status, body = desk("POST", "/document/repair-request", `{"number":"ЗР-1","date":"2026-12-01T10:00:00Z","clientName":"Иван","phone":"9008120123","model":"Golf"}`)
	require.Equal(t, 422, status, body)
	attach()
	status, body = desk("GET", object+"/files", "")
	require.Equal(t, 200, status, body)
	require.Len(t, body["items"], 2)
}
