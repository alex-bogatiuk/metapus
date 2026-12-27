//go:build integration

package content_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/warehouse"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security_profile"
)

const jpeg = "\xff\xd8\xff\xe0 вмятина на двери"

// startUpload sends a file whole and returns the ID of the upload.
func startUpload(t *testing.T, router *gin.Engine, ctx context.Context, object, name string, content []byte) string {
	t.Helper()
	sum := sha256.Sum256(content)
	upload := callDocument(t, router, ctx, http.MethodPost, object+"/files/uploads",
		map[string]any{"fileName": name, "size": len(content), "sha256": hex.EncodeToString(sum[:])}, 201)
	size := int(upload["chunkSize"].(float64))
	for n := range int(upload["chunks"].(float64)) {
		part := content[n*size : min(len(content), (n+1)*size)]
		sum := sha256.Sum256(part)
		callDocument(t, router, ctx, http.MethodPut, fmt.Sprintf("%s/files/uploads/%v/chunks/%d", object, upload["id"], n),
			map[string]any{"content": base64.StdEncoding.EncodeToString(part), "sha256": hex.EncodeToString(sum[:])}, 204)
	}
	return upload["id"].(string)
}

func attachFile(t *testing.T, router *gin.Engine, ctx context.Context, object, name, content string) string {
	t.Helper()
	upload := startUpload(t, router, ctx, object, name, []byte(content))
	return callDocument(t, router, ctx, http.MethodPost, object+"/files", map[string]any{"uploadId": upload}, 200)["id"].(string)
}

func fileContent(router *gin.Engine, ctx context.Context, object, file string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, object+"/files/"+file+"/content", nil))
	return rec
}

func fileNames(list any) []string {
	names := []string{}
	for _, file := range list.([]any) {
		names = append(names, file.(map[string]any)["name"].(string))
	}
	return names
}

func (f *stockFixture) storedFiles(t *testing.T, object string) (files, chunks int) {
	t.Helper()
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT count(DISTINCT a.id), count(c.n) FROM sys_attachments a
		LEFT JOIN sys_attachment_chunks c ON c.attachment_id = a.id WHERE a.owner_id = $1`, object).Scan(&files, &chunks))
	return files, chunks
}

func TestAttachmentsOfADocument(t *testing.T) {
	o := newHistoryOrder(t)
	f := o.f
	f.exec(t, `INSERT INTO auth_users (id, email, password_hash, first_name, last_name) VALUES ($1, 'kotova@example.com', 'x', 'Мария', 'Котова')`, appctx.GetUser(f.ctx).UserID)
	list := callDocument(t, o.router, f.ctx, http.MethodGet, o.object+"/files", nil, 200)
	require.Equal(t, map[string]any{"items": []any{}, "removed": []any{}, "canChange": true, "maxSize": float64(50 << 20), "maxFiles": float64(100)}, list)

	// A file of two chunks.
	content := append([]byte("\xff\xd8\xff\xe0"), bytes.Repeat([]byte{1, 2, 3, 0}, 1<<20)...)
	upload := startUpload(t, o.router, f.ctx, o.object, "Вмятина 1.jpg", content)
	file := callDocument(t, o.router, f.ctx, http.MethodPost, o.object+"/files", map[string]any{"uploadId": upload}, 200)
	require.Equal(t, "Вмятина 1.jpg", file["name"])
	require.Equal(t, "image", file["preview"])
	require.Equal(t, "Мария Котова", file["author"])
	require.EqualValues(t, len(content), file["size"])
	// The answer was lost and the request came again.
	require.Equal(t, file, callDocument(t, o.router, f.ctx, http.MethodPost, o.object+"/files", map[string]any{"uploadId": upload}, 200))

	// Nothing of the file is left among the temporary ones, and their cleanup
	// does not touch it.
	var temporary int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT count(*) FROM sys_temporary_files`).Scan(&temporary))
	require.Zero(t, temporary)
	f.exec(t, `DELETE FROM sys_temporary_files`)
	got := fileContent(o.router, f.ctx, o.object, upload)
	require.Equal(t, 200, got.Code)
	require.True(t, bytes.Equal(content, got.Body.Bytes()))
	require.Equal(t, "image/jpeg", got.Header().Get("Content-Type"))
	require.Equal(t, "nosniff", got.Header().Get("X-Content-Type-Options"))
	require.Contains(t, got.Header().Get("Content-Disposition"), "attachment; filename*=utf-8''%D0%92")

	// What could run in the page is only saved.
	page := attachFile(t, o.router, f.ctx, o.object, "фото.jpg", "<html><script>alert(1)</script></html>")
	got = fileContent(o.router, f.ctx, o.object, page)
	require.Equal(t, "application/octet-stream", got.Header().Get("Content-Type"))

	// The files change with the document posted, and its version stays.
	callDocument(t, o.router, f.ctx, http.MethodPost, o.object+"/post", nil, 200)
	version := callDocument(t, o.router, f.ctx, http.MethodGet, o.object, nil, 200)["version"]
	attachFile(t, o.router, f.ctx, o.object, "Подписанный акт.pdf", "%PDF-1.7")
	removed := callDocument(t, o.router, f.ctx, http.MethodDelete, o.object+"/files/"+page, nil, 200)
	require.NotEmpty(t, removed["keptUntil"])
	require.Equal(t, "Мария Котова", removed["removedBy"])
	callDocument(t, o.router, f.ctx, http.MethodDelete, o.object+"/files/"+page, nil, 200)
	require.Equal(t, version, callDocument(t, o.router, f.ctx, http.MethodGet, o.object, nil, 200)["version"])
	list = callDocument(t, o.router, f.ctx, http.MethodGet, o.object+"/files", nil, 200)
	require.Equal(t, []string{"Вмятина 1.jpg", "Подписанный акт.pdf"}, fileNames(list["items"]))
	require.Equal(t, []string{"фото.jpg"}, fileNames(list["removed"]))
	require.Equal(t, 200, fileContent(o.router, f.ctx, o.object, page).Code)
	callDocument(t, o.router, f.ctx, http.MethodPost, o.object+"/files/"+page+"/restore", nil, 200)
	callDocument(t, o.router, f.ctx, http.MethodPost, o.object+"/files/"+page+"/restore", nil, 200)

	history := callDocument(t, o.router, f.ctx, http.MethodGet, o.object+"/history?limit=5", nil, 200)
	require.Equal(t, [][]string{
		{"Восстановлен файл", "Восстановлен файл: - → фото.jpg"},
		{"Удалён файл", "Удалён файл: фото.jpg → -"},
		{"Добавлен файл", "Добавлен файл: - → Подписанный акт.pdf"},
		{"Проведён"},
		{"Добавлен файл", "Добавлен файл: - → фото.jpg"},
	}, o.items(t, history))
	// The general journal is open to people who may not read the document.
	require.NotContains(t, fmt.Sprint(f.last(t, o.saved["id"]).Details), "фото")

	// The mark closes the files to changes, not to reading.
	callDocument(t, o.router, f.ctx, http.MethodPost, o.object+"/unpost", nil, 200)
	callDocument(t, o.router, f.ctx, http.MethodPost, o.object+"/deletion-mark", map[string]any{"marked": true}, 200)
	list = callDocument(t, o.router, f.ctx, http.MethodGet, o.object+"/files", nil, 200)
	require.Equal(t, false, list["canChange"])
	require.Len(t, list["items"], 3)
	require.Equal(t, 200, fileContent(o.router, f.ctx, o.object, page).Code)
	callDocument(t, o.router, f.ctx, http.MethodDelete, o.object+"/files/"+page, nil, 422)
	callDocument(t, o.router, f.ctx, http.MethodPost, o.object+"/files/uploads", map[string]any{"fileName": "a.pdf", "size": 1, "sha256": strings.Repeat("0", 64)}, 422)

	// The files go with the document, content and all.
	files, chunks := f.storedFiles(t, o.saved["id"].(string))
	require.Equal(t, [2]int{3, 4}, [2]int{files, chunks})
	meta := sdktest.BuildReadRegistry(f.reg)
	ctx := sdktest.WithReadService(f.ctx, sdktest.NewAuthorizedReadService(meta, nil))
	_, err := sdktest.NewMarkedObjectsRepo(meta, postgres.NewEventLogRepo()).DeleteMarked(ctx,
		[]domain.MarkedObjectRef{{EntityName: customer_order.Definition.Name, EntityID: id.MustParse(o.saved["id"].(string))}})
	require.NoError(t, err)
	callDocument(t, o.router, f.ctx, http.MethodGet, o.object+"/files", nil, 404)
	files, chunks = f.storedFiles(t, o.saved["id"].(string))
	require.Equal(t, [2]int{0, 0}, [2]int{files, chunks})
}

func TestAttachmentsOfACatalog(t *testing.T) {
	f := newStockFixture(t)
	router := f.historyRouter(t, postgres.NewEventLogRepo())
	path := "/history/" + warehouse.Definition.Route
	uid := callDocument(t, router, f.ctx, http.MethodPost, path, map[string]any{"code": "WH-2", "name": "Склад 2"}, 201)["id"].(string)
	attachFile(t, router, f.ctx, path+"/"+uid, "План склада.pdf", "%PDF-1.7")
	files, _ := f.storedFiles(t, uid)
	require.Equal(t, 1, files)
	callDocument(t, router, f.ctx, http.MethodDelete, path+"/"+uid, nil, 204)
	files, _ = f.storedFiles(t, uid)
	require.Zero(t, files)
}

// The files open to nobody the card does not open to, whatever link they have.
func TestAttachmentAccess(t *testing.T) {
	o := newHistoryOrder(t)
	f := o.f
	file := attachFile(t, o.router, f.ctx, o.object, "Акт.jpg", jpeg)
	hidden := attachFile(t, o.router, f.ctx, o.object, "Черновик.jpg", jpeg)
	callDocument(t, o.router, f.ctx, http.MethodDelete, o.object+"/files/"+hidden, nil, 200)
	editor := f.documentUser(customer_order.Definition)
	own := startUpload(t, o.router, editor, o.object, "Моё.jpg", []byte(jpeg))

	refuses := func(t *testing.T, ctx context.Context, want int) {
		t.Helper()
		callDocument(t, o.router, ctx, http.MethodGet, o.object+"/files", nil, want)
		got := fileContent(o.router, ctx, o.object, file)
		require.Equal(t, want, got.Code)
		require.NotContains(t, got.Body.String(), "вмятина")
	}
	keeps := func(t *testing.T, ctx context.Context) {
		t.Helper()
		callDocument(t, o.router, ctx, http.MethodDelete, o.object+"/files/"+file, nil, 403)
		callDocument(t, o.router, ctx, http.MethodPost, o.object+"/files/"+hidden+"/restore", nil, 403)
		callDocument(t, o.router, ctx, http.MethodPost, o.object+"/files", map[string]any{"uploadId": own}, 403)
		callDocument(t, o.router, ctx, http.MethodPost, o.object+"/files/uploads", map[string]any{"fileName": "a.pdf", "size": 1, "sha256": strings.Repeat("0", 64)}, 403)
	}

	t.Run("permission", func(t *testing.T) {
		stranger := f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: []string{"catalog:item:read"}})
		refuses(t, stranger, 403)
		keeps(t, stranger)
	})
	t.Run("organization", func(t *testing.T) {
		foreign := withSecurityProfile(editor, map[string][]string{"organization": {f.addOrganization(t, "ORG-B").String()}}, nil)
		refuses(t, foreign, 403)
		keeps(t, foreign)
	})
	t.Run("field policy", func(t *testing.T) {
		closed := withSecurityProfile(editor, nil, map[string]*security.FieldPolicy{"customer_order:read": {AllowedFields: []string{"*", "-attachments"}}})
		refuses(t, closed, 403)
		keeps(t, closed)
		callDocument(t, o.router, closed, http.MethodGet, o.object, nil, 200)
		history := callDocument(t, o.router, closed, http.MethodGet, o.object+"/history", nil, 200)
		require.Equal(t, [][]string{{"Создан"}}, o.items(t, history))

		readable := withSecurityProfile(editor, nil, map[string]*security.FieldPolicy{"customer_order:write": {AllowedFields: []string{"*", "-attachments"}}})
		list := callDocument(t, o.router, readable, http.MethodGet, o.object+"/files", nil, 200)
		require.Equal(t, false, list["canChange"])
		require.Equal(t, []string{"Акт.jpg"}, fileNames(list["items"]))
		keeps(t, readable)
	})
	t.Run("record rule", func(t *testing.T) {
		rule := func(action string) context.Context {
			return sdktest.WithPolicyRules(editor, []security.PolicyRule{&security_profile.PolicyRule{
				ID: id.New(), EntityName: customer_order.Definition.Key, Expression: "true", Effect: "deny", Actions: []string{action}, Enabled: true,
			}})
		}
		refuses(t, rule("read"), 403)
		keeps(t, rule("read"))
		keeps(t, rule("update"))
		list := callDocument(t, o.router, rule("update"), http.MethodGet, o.object+"/files", nil, 200)
		require.Equal(t, false, list["canChange"])
	})
	t.Run("reader", func(t *testing.T) {
		reader := f.db.Context(appctx.UserContext{UserID: id.New().String(), Permissions: []string{"document:customer_order:read"}})
		list := callDocument(t, o.router, reader, http.MethodGet, o.object+"/files", nil, 200)
		require.Equal(t, false, list["canChange"])
		require.Equal(t, []string{"Акт.jpg"}, fileNames(list["items"]))
		require.Empty(t, list["removed"])
		require.Equal(t, 200, fileContent(o.router, reader, o.object, file).Code)
		require.Equal(t, 404, fileContent(o.router, reader, o.object, hidden).Code)
		keeps(t, reader)
	})
	t.Run("another object", func(t *testing.T) {
		body := f.documentBody(customer_order.Definition, "ИСТ-10")
		other := o.path + "/" + callDocument(t, o.router, f.ctx, http.MethodPost, o.path, body, 201)["id"].(string)
		require.Equal(t, 404, fileContent(o.router, f.ctx, other, file).Code)
		callDocument(t, o.router, f.ctx, http.MethodDelete, other+"/files/"+file, nil, 404)
		callDocument(t, o.router, f.ctx, http.MethodPost, other+"/files", map[string]any{"uploadId": file}, 404)
		require.Equal(t, 404, fileContent(o.router, f.ctx, o.path+"/"+id.New().String(), file).Code)
		missing := callDocument(t, o.router, f.ctx, http.MethodDelete, o.path+"/"+id.New().String()+"/files/"+file, nil, 404)
		require.NotContains(t, fmt.Sprint(missing), customer_order.Definition.Table)
	})
	t.Run("another person's upload", func(t *testing.T) {
		callDocument(t, o.router, f.ctx, http.MethodPost, o.object+"/files", map[string]any{"uploadId": own}, 404)
		callDocument(t, o.router, editor, http.MethodPost, o.object+"/files", map[string]any{"uploadId": own}, 200)
	})
}

func TestAttachmentRefusals(t *testing.T) {
	o := newHistoryOrder(t)
	ctx, uploads := o.f.ctx, o.object+"/files/uploads"
	sha := strings.Repeat("0", 64)
	for _, body := range []map[string]any{
		{"fileName": "setup.exe", "size": 10, "sha256": sha},
		{"fileName": "a/b.pdf", "size": 10, "sha256": sha},
		{"fileName": "a.pdf", "size": 50<<20 + 1, "sha256": sha},
		{"fileName": "a.pdf", "size": 10, "sha256": "12"},
	} {
		callDocument(t, o.router, ctx, http.MethodPost, uploads, body, 422)
	}
	// An upload that did not end, and one whose content is not what was promised.
	upload := callDocument(t, o.router, ctx, http.MethodPost, uploads, map[string]any{"fileName": "a.pdf", "size": 3, "sha256": sha}, 201)["id"].(string)
	callDocument(t, o.router, ctx, http.MethodPost, o.object+"/files", map[string]any{"uploadId": upload}, 422)
	sum := sha256.Sum256([]byte("abc"))
	callDocument(t, o.router, ctx, http.MethodPut, uploads+"/"+upload+"/chunks/0", map[string]any{"content": "YWJj", "sha256": hex.EncodeToString(sum[:])}, 204)
	refused := callDocument(t, o.router, ctx, http.MethodPost, o.object+"/files", map[string]any{"uploadId": upload}, 422)
	require.Contains(t, fmt.Sprint(refused), "SHA-256")
	files, _ := o.f.storedFiles(t, o.saved["id"].(string))
	require.Zero(t, files)
}

// Requests that come together leave the files as some order of them would.
func TestAttachmentConcurrency(t *testing.T) {
	o := newHistoryOrder(t)
	f := o.f
	object := o.saved["id"].(string)
	race := func(calls ...func() int) []int {
		codes := make([]int, len(calls))
		var ready, done sync.WaitGroup
		ready.Add(1)
		for i, call := range calls {
			done.Go(func() { ready.Wait(); codes[i] = call() })
		}
		ready.Done()
		done.Wait()
		return codes
	}
	request := func(method, path string, body string) func() int {
		return func() int {
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(f.ctx, method, path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			o.router.ServeHTTP(rec, req)
			return rec.Code
		}
	}
	attach := func(upload string) func() int {
		return request(http.MethodPost, o.object+"/files", fmt.Sprintf(`{"uploadId":%q}`, upload))
	}

	t.Run("one upload twice", func(t *testing.T) {
		upload := startUpload(t, o.router, f.ctx, o.object, "a.jpg", []byte(jpeg))
		require.Equal(t, []int{200, 200, 200}, race(attach(upload), attach(upload), attach(upload)))
		files, chunks := f.storedFiles(t, object)
		require.Equal(t, [2]int{1, 1}, [2]int{files, chunks})
	})
	t.Run("the last place", func(t *testing.T) {
		f.exec(t, `INSERT INTO sys_attachments (id, owner_type, owner_id, file_name, media_type, file_size, sha256, chunks, created_by)
			SELECT gen_random_uuid(), 'customer_order', $1, 'x', 'text/plain', 1, sha256('x'), 1, gen_random_uuid() FROM generate_series(1, 98)`, object)
		one, two := startUpload(t, o.router, f.ctx, o.object, "b.jpg", []byte(jpeg)), startUpload(t, o.router, f.ctx, o.object, "c.jpg", []byte(jpeg))
		require.ElementsMatch(t, []int{200, 422}, race(attach(one), attach(two)))
		files, _ := f.storedFiles(t, object)
		require.Equal(t, 100, files)
	})
	t.Run("removed twice", func(t *testing.T) {
		var file string
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT id::text FROM sys_attachments WHERE owner_id = $1 AND file_name = 'a.jpg'`, object).Scan(&file))
		remove := request(http.MethodDelete, o.object+"/files/"+file, "")
		require.Equal(t, []int{200, 200}, race(remove, remove))
		var events int
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT count(*) FROM sys_event_log WHERE entity_id = $1 AND event_type = 'file.remove'`, object).Scan(&events))
		require.Equal(t, 1, events)
	})
	t.Run("the object deleted meanwhile", func(t *testing.T) {
		path := "/history/" + warehouse.Definition.Route
		for i := range 5 {
			uid := callDocument(t, o.router, f.ctx, http.MethodPost, path, map[string]any{"code": fmt.Sprint("W", i), "name": "Склад"}, 201)["id"].(string)
			upload := startUpload(t, o.router, f.ctx, path+"/"+uid, "a.jpg", []byte(jpeg))
			codes := race(request(http.MethodDelete, path+"/"+uid, ""), request(http.MethodPost, path+"/"+uid+"/files", fmt.Sprintf(`{"uploadId":%q}`, upload)))
			require.Equal(t, 204, codes[0])
			require.Contains(t, []int{200, 404}, codes[1])
			files, _ := f.storedFiles(t, uid)
			require.Zero(t, files, "no file outlives its object")
		}
	})
}
