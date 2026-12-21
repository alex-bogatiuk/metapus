//go:build integration

package v1

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/printing"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	printadapter "github.com/alex-bogatiuk/metapus/internal/infrastructure/printing"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type printedNote struct {
	entity.Document
	Note string `db:"note" json:"note" meta:"label:Примечание"`
}

func (printedNote) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.DocumentKind, Key: "printed_note", Name: "PrintedNote", Table: "doc_printed_notes", Route: "printed-notes"}
}
func (*printedNote) GetDocumentType() string { return "PrintedNote" }

var printedNoteForm = printing.PrintFormDef{Name: "standard", Label: "Записка", Template: printing.TableTemplate, PaperSize: "A4", Category: printing.CategoryStandard}

func buildPrintedNote(_ context.Context, doc *printedNote, policy *security.FieldPolicy) (*printing.PrintData, error) {
	note := doc.Note
	if policy != nil && !policy.IsFieldAllowed("note") {
		note = "скрыто"
	}
	return &printing.PrintData{Table: &printing.PrintTable{Title: "Записка", Subtitle: "№ " + doc.Number,
		Columns: []string{"Примечание"}, Rows: []printing.PrintTableRow{{Values: []string{note}}}}}, nil
}

// A tenant's template replaces one form's page for that tenant only, is saved
// in place of the version it was read at, with its record in the event log in
// the same transaction, and a reset brings the built-in page back.
func TestPrintTemplatesPerTenant(t *testing.T) {
	f := newWebhookFixture(t, 0)
	f.cfg.Registry.RegisterDocument(Document[printedNote](metadata.Presentation{Singular: "Записка", Plural: "Записки"}).Print(buildPrintedNote, printedNoteForm))
	f.stepUp.fresh = true
	stepUp := &diagnosticsStepUp{action: "system.print_templates.write", fresh: true}
	f.cfg.MFARepo = stepUp
	docs := make([]id.ID, 2)
	for i, db := range f.dbs {
		_, err := db.Pool.Exec(t.Context(), `CREATE TABLE doc_printed_notes(id uuid PRIMARY KEY,number text UNIQUE,date timestamptz,posted bool DEFAULT false,posted_version int DEFAULT 0,description text DEFAULT '',note text,
			created_by uuid,updated_by uuid,created_at timestamptz,updated_at timestamptz,deletion_mark bool DEFAULT false,version int DEFAULT 1,attributes jsonb,_txid bigint default 0,_deleted_at timestamptz)`)
		require.NoError(t, err)
		docs[i] = id.New()
		_, err = db.Pool.Exec(t.Context(), `INSERT INTO doc_printed_notes(id, number, date, note, created_at, updated_at) VALUES ($1, $2, now(), $3, now(), now())`,
			docs[i], "N-1", []string{"первая", "вторая"}[i])
		require.NoError(t, err)
	}
	router := NewRouter(f.cfg)
	call := func(tenantIdx int, method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer admin-session")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(middleware.TenantHeader, f.dbs[tenantIdx].ID.String())
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	print := func(tenantIdx int) string {
		t.Helper()
		w := call(tenantIdx, http.MethodGet, "/document/printed-notes/"+docs[tenantIdx].String()+"/print", "")
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Contains(t, w.Header().Get("Content-Security-Policy"), "default-src 'none'")
		return w.Body.String()
	}
	events := func(tenantIdx int) int {
		var n int
		require.NoError(t, f.dbs[tenantIdx].Pool.QueryRow(t.Context(), `SELECT count(*) FROM sys_event_log WHERE event_type = 'system.print_template_changed'`).Scan(&n))
		return n
	}

	require.Contains(t, print(0), "lines-table", "the built-in page before any template")

	w := call(0, http.MethodGet, "/system/print-templates", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var list dto.PrintTemplateListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	require.Equal(t, []dto.PrintTemplateForm{{EntityKey: "printed_note", EntityLabel: "Записка", FormName: "standard", Label: "Записка", PaperSize: "A4"}}, list.Items)

	w = call(0, http.MethodGet, "/system/print-templates/printed_note/standard", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var got dto.PrintTemplateResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.Equal(t, printadapter.DefaultCustomBody, got.Body, "without a template the built-in page is offered as one")

	own := `{"body":"<p class=\"own\">{{with .Table}}{{range .Rows}}{{range .Values}}{{.}}{{end}}{{end}}{{end}}</p>","version":0}`
	stepUp.fresh = false
	require.Equal(t, http.StatusForbidden, call(0, http.MethodPut, "/system/print-templates/printed_note/standard", own).Code, "a change asks to confirm the sign-in")
	stepUp.fresh = true

	w = call(0, http.MethodPut, "/system/print-templates/printed_note/standard", `{"body":"<img src=\"https://evil.example/p\">","version":0}`)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "внешние адреса запрещены")
	require.Zero(t, events(0), "a refused template leaves no record")

	w = call(0, http.MethodPut, "/system/print-templates/printed_note/standard", own)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.True(t, got.Form.Customized)
	require.Equal(t, 1, got.Form.Version)
	require.NotNil(t, got.Form.UpdatedBy)
	require.Equal(t, 1, events(0))

	page := print(0)
	require.Contains(t, page, `<p class="own">первая</p>`)
	require.Less(t, strings.Index(page, `<meta http-equiv="Content-Security-Policy" content="`+printadapter.PrintCSP+`">`), strings.Index(page, `<p class="own">`),
		"the policy is inside the page as well, for srcdoc, ahead of the template's output")
	require.NotEqual(t, -1, strings.Index(page, `http-equiv="Content-Security-Policy"`))
	require.Contains(t, print(1), "lines-table", "the other tenant keeps the built-in page")

	w = call(0, http.MethodPut, "/system/print-templates/printed_note/standard", own)
	require.Equal(t, http.StatusConflict, w.Code, "a save over a version read before the last save: %s", w.Body.String())
	w = call(0, http.MethodPut, "/system/print-templates/printed_note/standard", strings.Replace(own, `"version":0`, `"version":1`, 1))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.Equal(t, 2, got.Form.Version)
	w = call(0, http.MethodPut, "/system/print-templates/printed_note/standard", strings.Replace(own, `"version":0`, `"version":1`, 1))
	require.Equal(t, http.StatusConflict, w.Code, "a change over a version someone has already changed: %s", w.Body.String())
	require.Equal(t, 2, events(0), "a refused change leaves no record")

	w = call(0, http.MethodPost, "/system/print-templates/printed_note/standard/preview",
		`{"body":"<b>{{.FormLabel}}: {{with .Table}}{{range .Rows}}{{range .Values}}{{.}}{{end}}{{end}}{{end}}</b>","documentId":"`+docs[0].String()+`"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var preview dto.PreviewPrintTemplateResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &preview))
	require.Contains(t, preview.HTML, "<b>Записка: первая</b>", "a preview on a real document")
	w = call(0, http.MethodPost, "/system/print-templates/printed_note/standard/preview", `{"body":"<b>{{.FormLabel}}</b>"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "Записка")

	w = call(0, http.MethodPost, "/system/print-templates/printed_note/standard/reset", `{"version":2}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.False(t, got.Form.Customized)
	require.Equal(t, 3, events(0))
	require.Contains(t, print(0), "lines-table", "the reset brings the built-in page back")
	require.Equal(t, http.StatusConflict, call(0, http.MethodPost, "/system/print-templates/printed_note/standard/reset", `{"version":2}`).Code)

	require.Equal(t, http.StatusNotFound, call(0, http.MethodGet, "/system/print-templates/printed_note/other", "").Code)
}
