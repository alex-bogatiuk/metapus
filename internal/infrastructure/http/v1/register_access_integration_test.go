//go:build integration

package v1

import (
	"context"
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// TestRegisterIsNotAReferenceSource: a register in the read registry is read
// by reports only; reference search, deletion and related documents still
// skip its movements.
func TestRegisterIsNotAReferenceSource(t *testing.T) {
	f := newPairFixture(t)
	def, ok := f.meta.Get("pair_register")
	require.True(t, ok)
	require.Equal(t, metadata.TypeRegister, def.Type)

	// A movement may name only what its document names, so the document
	// refers to the same objects: every reference found must be the
	// document's own.
	doc := &pairDoc{Document: entity.NewDocument(), register: f.reg, move: f.target, Target: f.target}
	doc.Number = "P-REF"
	require.NoError(t, f.svc.CreateAndPost(f.ctx, doc))
	var stored int
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT count(*) FROM reg_pair_movements WHERE target_id=$1", f.target.ID).Scan(&stored))
	require.Equal(t, 1, stored, "the register refers to the catalog item")

	refs, err := postgres.NewRefFinderRepo(f.meta).FindReferences(f.ctx, domain.FindReferencesRequest{EntityName: "PairCat", EntityID: f.target.ID})
	require.NoError(t, err)
	require.Len(t, refs, 1)
	require.Equal(t, "PairDoc", refs[0].SourceEntityName)
	require.Equal(t, doc.ID, refs[0].SourceID)

	_, err = f.db.Pool.Exec(f.ctx, "UPDATE cat_pair SET deletion_mark=true")
	require.NoError(t, err)
	plan, err := postgres.NewMarkedObjectsRepo(f.meta, nil).PlanDeletion(f.ctx, []domain.MarkedObjectRef{{EntityName: "PairCat", EntityID: f.target.ID}})
	require.NoError(t, err)
	require.Len(t, plan.Items, 1)
	item := plan.Items[0]
	require.Equal(t, 1, item.RefCount, "only the document counts")
	require.NotNil(t, item.BlockedBy)
	require.Equal(t, "PairDoc", item.BlockedBy.SourceEntityName)
	require.NotEqual(t, domain.SourceKindRegister, item.BlockedBy.SourceEntityType)

	basis := &pairDoc{Document: entity.NewDocument()}
	basis.Number = "P-BASIS"
	require.NoError(t, f.svc.Create(f.ctx, basis))
	link := entity.NewTypedRef("PairDoc", basis.ID)
	mover := &pairDoc{Document: entity.NewDocument(), register: f.reg, move: link, Target: link}
	mover.Number = "P-MOVER"
	require.NoError(t, f.svc.CreateAndPost(f.ctx, mover))
	related, err := postgres.NewRelatedDocRepo(f.meta).FindRelatedDocuments(f.ctx, domain.RelatedDocumentsRequest{EntityName: "PairDoc", EntityID: basis.ID})
	require.NoError(t, err)
	require.Len(t, related.FlatGroups, 1, "the document relates by its field, the movement adds nothing")
	require.Equal(t, "PairDoc", related.FlatGroups[0].EntityName)
	require.Len(t, related.FlatGroups[0].Items, 1)
	require.Equal(t, mover.ID, related.FlatGroups[0].Items[0].ID)
}

// TestDocumentMovementsRegisterAccess: the document's «Движения» tab shows a
// register's movements only with the register's read permission, and only
// the movements its RLS and read rules admit.
func TestDocumentMovementsRegisterAccess(t *testing.T) {
	f := newPairFixture(t)
	doc := &pairDoc{Document: entity.NewDocument(), register: f.reg, move: f.target, Target: f.target}
	doc.Number = "P-MOV"
	require.NoError(t, f.svc.CreateAndPost(f.ctx, doc))
	orgA, orgB := id.New(), id.New()
	for _, row := range []struct {
		org  id.ID
		note string
	}{{orgA, "open"}, {orgB, "open B"}, {orgA, "secret"}, {id.Nil(), "open"}} {
		_, err := f.db.Pool.Exec(f.ctx, `INSERT INTO reg_pair_scoped_movements(line_id, recorder_id, recorder_type, recorder_version, period, record_type, created_at, org_id, note, units)
			VALUES($1,$2,'PairDoc',1,now(),'receipt',now(),$3,$4,10000)`, id.New(), doc.ID, row.org, row.note)
		require.NoError(t, err)
	}
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(engine.Stop)
	providers := []entity.MovementProvider{f.reg, f.scoped}
	info := infoMovements{}
	providers = append(providers, info)
	readAs := func(ctx context.Context, user appctx.UserContext) map[string][]entity.DocumentMovement {
		t.Helper()
		base := readaccess.WithService(f.db.Context(user), postgres.NewAuthorizedReadService(f.meta, engine))
		if scope := security.GetDataScope(ctx); scope != nil {
			base = security.WithDataScope(base, scope)
		}
		if rules := security.GetPolicyRules(ctx); rules != nil {
			base = security.WithPolicyRules(base, rules)
		}
		if policies := security.GetFieldPolicies(ctx); policies != nil {
			base = security.WithFieldPolicies(base, policies)
		}
		reads, ok := readaccess.FromContext(base)
		require.True(t, ok)
		rows, err := reads.ReadMovements(base, "pair_doc", doc.ID, postgres.ReadSnapshot, func(context.Context, id.ID) error { return nil }, providers, nil)
		require.NoError(t, err)
		byRegister := map[string][]entity.DocumentMovement{}
		for _, row := range rows {
			byRegister[row.PolicyEntity] = append(byRegister[row.PolicyEntity], row)
		}
		return byRegister
	}
	read := func(ctx context.Context, permissions ...string) map[string][]entity.DocumentMovement {
		t.Helper()
		return readAs(ctx, appctx.UserContext{UserID: id.New().String(), Permissions: append([]string{"document:pair_doc:read"}, permissions...)})
	}
	both := []string{"register:pair_register:read", "register:pair_scoped:read"}

	all := read(security.WithSystemScope(context.Background()), both...)
	require.Len(t, all["pair_register"], 1)
	require.Len(t, all["pair_scoped"], 4, "without a restriction a movement without an organization is shown, as in the report")

	withoutScoped := read(security.WithSystemScope(context.Background()), "register:pair_register:read")
	require.Len(t, withoutScoped["pair_register"], 1)
	require.Empty(t, withoutScoped["pair_scoped"], "no register right, no movements")
	alone := read(security.WithSystemScope(context.Background()))
	require.Equal(t, []string{"pair_info"}, slices.Collect(maps.Keys(alone)), "a document right alone shows no accumulation register")
	require.Len(t, alone["pair_info"], 1, "an information register is shown under the document's right, as before")
	_, readable := any(newRegistrationInformation("pair_info")).(readaccess.ReadableMovementProvider)
	require.False(t, readable, "an information register has no rights of its own")
	admin := readAs(security.WithSystemScope(context.Background()), appctx.UserContext{UserID: id.New().String(), IsAdmin: true})
	require.Len(t, admin["pair_scoped"], 4, "an administrator sees every movement")
	require.Len(t, admin["pair_register"], 1)

	scope := func(orgs ...string) context.Context {
		return security.WithDataScope(context.Background(), &security.DataScope{Dimensions: map[string][]string{"organization": orgs}})
	}
	onlyA := read(scope(orgA.String()), both...)
	require.Len(t, onlyA["pair_scoped"], 2, "organization A's: a movement without an organization is not one")
	require.Len(t, onlyA["pair_register"], 1, "a register without RLS dimensions is not limited by them")
	require.Empty(t, read(scope(), both...)["pair_scoped"])

	// A hidden RLS dimension is still checked on the stored value.
	hidden := security.WithFieldPolicies(scope(orgA.String()), map[string]*security.FieldPolicy{"pair_scoped:read": {AllowedFields: []string{"*", "-org_id"}}})
	masked := read(hidden, both...)
	require.Len(t, masked["pair_scoped"], 2, "organization B's movement stays out")
	for _, row := range masked["pair_scoped"] {
		require.NotContains(t, row.Data, "org_id")
		for _, column := range row.Columns {
			require.NotEqual(t, "org_id", column.PolicyField)
		}
	}

	denyA := &security_profile.PolicyRule{ID: id.New(), EntityName: "pair_scoped", Expression: "doc.organizationId == '" + orgA.String() + "'", Effect: "deny", Actions: []string{"read"}, Enabled: true}
	scoped := scope(orgA.String(), orgB.String())
	require.Len(t, read(scoped, both...)["pair_scoped"], 3)
	visible := read(security.WithPolicyRules(scoped, []security.PolicyRule{denyA}), both...)["pair_scoped"]
	require.Len(t, visible, 1)
	require.Equal(t, "open B", visible[0].Data["note"])

	rule := &security_profile.PolicyRule{ID: id.New(), EntityName: "pair_scoped", Expression: "doc.note == 'secret'", Effect: "deny", Actions: []string{"read"}, Enabled: true}
	ruled := read(security.WithPolicyRules(security.WithSystemScope(context.Background()), []security.PolicyRule{rule}), both...)
	require.Len(t, ruled["pair_scoped"], 3)
	notes := make([]string, 0, 3)
	for _, row := range ruled["pair_scoped"] {
		notes = append(notes, row.Data["note"].(string))
	}
	require.ElementsMatch(t, []string{"open", "open B", "open"}, notes)
}

// infoMovements stands for an information register in the movements tab: a
// provider without rights of its own.
type infoMovements struct{}

func (infoMovements) Key() string          { return "pair_info" }
func (infoMovements) RegisterName() string { return "Сведения" }
func (infoMovements) GetDocumentMovements(context.Context, id.ID) ([]entity.DocumentMovement, error) {
	return []entity.DocumentMovement{{PolicyEntity: "pair_info", RegisterName: "Сведения",
		Columns: []entity.MovementColumnDef{{Key: "note", Label: "Заметка", Type: "text", PolicyField: "note"}}, Data: map[string]any{"note": "info"}}}, nil
}
