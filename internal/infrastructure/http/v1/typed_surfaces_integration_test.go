//go:build integration

package v1

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
)

func TestTypedRefAddOnStorage(t *testing.T) {
	type extra struct {
		Link entity.TypedRef `db:"link" json:"link" meta:"refs:pair_cat|pair_doc"`
	}
	type detail struct {
		Partner entity.TypedRef `db:"partner" json:"partner" meta:"refs:pair_cat"`
	}
	type note struct {
		LineID id.ID           `db:"line_id" json:"lineId" meta:"type:id"`
		LineNo int             `db:"line_no" json:"lineNo"`
		Source entity.TypedRef `db:"source" json:"source" meta:"refs:pair_cat"`
	}
	f := newPairFixture(t, func(r *FactoryRegistry) {
		r.RegisterExtension(Extend[pairDoc, extra]("shop", "Shop"))
		r.RegisterExtension(ExtendPart[pairDoc, pairLine, detail]("shop", "lines"))
		r.RegisterExtension(AddPart[pairDoc, note]("shop", "notes", "Notes"))
	})
	_, err := f.db.Pool.Exec(f.ctx, `
 CREATE TABLE doc_pair__shop(id uuid PRIMARY KEY REFERENCES doc_pair ON DELETE CASCADE,link_type text,link_id uuid);
 CREATE TABLE doc_pair__lines__shop(line_id uuid PRIMARY KEY REFERENCES doc_pair__lines ON DELETE CASCADE,partner_type text,partner_id uuid);
 CREATE TABLE doc_pair__shop__notes(document_id uuid REFERENCES doc_pair ON DELETE CASCADE,line_id uuid PRIMARY KEY,line_no integer,source_type text,source_id uuid);`)
	require.NoError(t, err)
	call := func(method, path, body string, status int) string {
		req := httptest.NewRequestWithContext(f.ctx, method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", id.New().String())
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
	pair, _ := json.Marshal(f.target)
	body := fmt.Sprintf(`{"number":"X","date":"2026-10-10T00:00:00Z","link":%[1]s,"lines":[{"partner":%[1]s}],"notes":[{"source":%[1]s}]}`, pair)
	for _, field := range []string{"link", "partner", "source"} {
		bad := strings.Replace(body, `"`+field+`":`+string(pair), `"`+field+`":`+strings.Replace(string(pair), f.target.ID.String(), id.New().String(), 1), 1)
		require.Contains(t, call("POST", "/docs", bad, 400), field)
	}
	created := call("POST", "/docs", body, 201)
	var doc pairDoc
	require.NoError(t, json.Unmarshal([]byte(created), &doc))
	read := call("GET", "/docs/"+doc.ID.String(), "", 200)
	for _, field := range []string{"link", "partner", "source"} {
		require.Contains(t, read, `"`+field+`":`+string(pair))
		require.Contains(t, read, `"`+field+`Display":`)
	}
	original := f.ctx
	path := "/docs/" + doc.ID.String()
	policy := &security.FieldPolicy{AllowedFields: []string{"*", "-link"}, TableParts: map[string][]string{
		"lines": {"*", "-partner"}, "notes": {"*", "-source"},
	}}
	f.ctx = security.WithFieldPolicies(original, map[string]*security.FieldPolicy{"pair_doc:read": policy})
	hidden := call("GET", path, "", 200)
	require.NotContains(t, hidden, f.target.ID.String())
	for _, field := range []string{"link", "partner", "source"} {
		require.NotContains(t, hidden, `"`+field+`Display":`)
	}
	f.ctx = security.WithFieldPolicies(original, map[string]*security.FieldPolicy{"pair_doc:write": policy})
	call("PUT", path, `{"version":1,"date":"2026-10-10T00:00:00Z","link":null}`, 403)
	f.ctx = original
	update := fmt.Sprintf(`{"version":1,"date":"2026-10-10T00:00:00Z","lines":[{"lineId":%q}]}`, doc.Lines[0].LineID)
	call("PUT", path, update, 200)
	for _, field := range []string{"link", "notes.source", "lines.partner"} {
		ids, err := f.svc.ListIDs(f.ctx, domain.ListFilter{AdvancedFilters: []filter.Item{{Field: field, Operator: "eq", Value: map[string]any{"refType": f.target.Type, "refId": f.target.ID.String()}}}}, 10)
		require.NoError(t, err)
		require.Equal(t, []id.ID{doc.ID}, ids)
	}
	finder := postgres.NewRefFinderRepo(f.meta)
	refs, err := finder.FindReferences(f.ctx, domain.FindReferencesRequest{EntityName: "PairCat", EntityID: f.target.ID})
	require.NoError(t, err)
	require.Len(t, refs, 3)
	_, err = f.db.Pool.Exec(f.ctx, "UPDATE cat_pair SET deletion_mark=true")
	require.NoError(t, err)
	plan, err := postgres.NewMarkedObjectsRepo(f.meta, nil).PlanDeletion(f.ctx, []domain.MarkedObjectRef{{EntityName: "PairCat", EntityID: f.target.ID}})
	require.NoError(t, err)
	require.Equal(t, 1, plan.Blocked)
	clear := fmt.Sprintf(`{"version":2,"date":"2026-10-10T00:00:00Z","link":null,"lines":[{"lineId":%q,"partner":null}],"notes":[]}`, doc.Lines[0].LineID)
	call("PUT", path, clear, 200)
	require.NotContains(t, call("GET", path, "", 200), f.target.ID.String())
	refs, err = finder.FindReferences(f.ctx, domain.FindReferencesRequest{EntityName: "PairCat", EntityID: f.target.ID})
	require.NoError(t, err)
	require.Empty(t, refs)

}

func TestTypedRefInformation(t *testing.T) {
	type record struct {
		information.RecordBase
		Subject entity.TypedRef `db:"subject" json:"subject" register:"dimension" meta:"refs:pair_cat|pair_doc"`
		Owner   entity.TypedRef `db:"owner" json:"owner" register:"resource,index" meta:"refs:pair_cat|pair_doc"`
	}
	reg := information.New[record](information.Definition{Key: "links", Label: "Links", Table: "reg_links", Mode: information.Independent, Periodicity: information.Day})
	f := newPairFixture(t, func(r *FactoryRegistry) { r.RegisterInformation(reg) })
	reg.Bind(register_repo.NewInformationStore())
	_, err := f.db.Pool.Exec(f.ctx, migration.InformationDDL(reg.Schema()))
	require.NoError(t, err)
	db := stdlib.OpenDBFromPool(f.db.Pool)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	check := func() error {
		return migration.CheckInformationRegisters(f.ctx, db, []*information.Schema{reg.Schema()})
	}
	require.NoError(t, check())
	_, err = f.db.Pool.Exec(f.ctx, "DROP INDEX idx_reg_links_owner; CREATE INDEX type_only ON reg_links(owner_type)")
	require.NoError(t, err)
	require.ErrorContains(t, check(), "owner_type, owner_id")
	doc := &pairDoc{Document: entity.NewDocument()}
	doc.ID = f.target.ID
	doc.Number = "X"
	require.NoError(t, f.svc.Create(f.ctx, doc))
	other := entity.NewTypedRef("PairDoc", doc.ID)
	at := time.Now().UTC()
	row := record{RecordBase: information.RecordBase{Period: at}, Subject: f.target, Owner: other}
	require.NoError(t, reg.Set(f.ctx, row))
	row.Subject, row.Owner = other, f.target
	require.NoError(t, reg.Set(f.ctx, row))
	got, err := reg.SliceLast(f.ctx, at, information.Filter{"subject": []entity.TypedRef{f.target, other}})
	require.NoError(t, err)
	require.Len(t, got, 2)
	got, err = reg.SliceLast(f.ctx, at, information.Filter{"subject_type": "PairDoc"})
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, other, got[0].Subject)
	got, err = reg.SliceLast(f.ctx, at, information.Filter{"owner": f.target})
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, other, got[0].Subject)
	_, err = reg.Records(f.ctx, information.Filter{"subject": doc.ID}, time.Time{}, time.Time{})
	require.Error(t, err)
	refs, err := postgres.NewRefFinderRepo(f.meta, reg).RegisterReferences(f.ctx, domain.FindReferencesRequest{EntityName: "PairCat", EntityID: f.target.ID})
	require.NoError(t, err)
	require.Len(t, refs, 2)
	require.EqualValues(t, 1, refs[0].Count)
	_, err = f.db.Pool.Exec(f.ctx, "UPDATE cat_pair SET deletion_mark=true")
	require.NoError(t, err)
	plan, err := postgres.NewMarkedObjectsRepo(f.meta, nil, reg).PlanDeletion(f.ctx, []domain.MarkedObjectRef{{EntityName: "PairCat", EntityID: f.target.ID}})
	require.NoError(t, err)
	require.Equal(t, 1, plan.Blocked)
	row.Owner = entity.NewTypedRef("PairCat", id.New())
	require.Error(t, reg.Set(f.ctx, row))
	row.Owner = entity.TypedRef{}
	require.Error(t, reg.Set(f.ctx, row))
	require.NoError(t, reg.Delete(f.ctx, row))
	got, err = reg.SliceLast(f.ctx, at, nil)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, f.target, got[0].Subject)
}

func TestTypedRefInformationRecorder(t *testing.T) {
	type record struct {
		information.RecordBase
		Subject entity.TypedRef `db:"subject" json:"subject" register:"dimension" meta:"refs:pair_doc"`
		Owner   entity.TypedRef `db:"owner" json:"owner" register:"resource" meta:"refs:pair_cat"`
	}
	reg := information.New[record](information.Definition{Key: "linked_rows", Label: "Links", Table: "reg_linked_rows", Mode: information.Recorder, Periodicity: information.NonPeriodic})
	f := newPairFixture(t, func(r *FactoryRegistry) { r.RegisterInformation(reg) })
	store := register_repo.NewInformationStore()
	reg.Bind(store)
	_, err := f.db.Pool.Exec(f.ctx, migration.InformationDDL(reg.Schema()))
	require.NoError(t, err)
	doc := &pairDoc{Document: entity.NewDocument()}
	doc.Number = "X"
	require.NoError(t, f.svc.Create(f.ctx, doc))
	row := record{RecordBase: information.RecordBase{RecorderID: doc.ID, RecorderType: "PairDoc"}, Subject: entity.NewTypedRef("PairDoc", doc.ID), Owner: f.target}
	require.NoError(t, store.InsertRecords(f.ctx, reg.Schema(), []information.Record{&row}))
	require.ErrorContains(t, reg.CheckRecorder(f.ctx, doc), "linked_rows.owner")
	type extra struct {
		Target entity.TypedRef `db:"target"`
	}
	entity.ExtensionOf[extra](doc).Target = f.target
	require.NoError(t, reg.CheckRecorder(f.ctx, doc))
	movements, err := reg.GetDocumentMovements(f.ctx, doc.ID)
	require.NoError(t, err)
	require.Len(t, movements, 1)
	require.Equal(t, []string{"PairCat"}, movements[0].Columns[1].AllowedRefTypes)
	require.Equal(t, "PairCat", movements[0].Data["owner"].(entity.MovementRefValue).RefType)
}
