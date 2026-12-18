package domain

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
)

// scopedGroup is a catalog item behind the "scope" RLS dimension.
type scopedGroup struct {
	entity.Catalog
	Scope string
}

func (g *scopedGroup) GetRLSDimensions() map[string]string {
	return map[string]string{"scope": g.Scope}
}

type scopedRepo struct {
	CatalogRepository[*scopedGroup]
	items map[id.ID]*scopedGroup
}

func (r *scopedRepo) GetByID(_ context.Context, uid id.ID) (*scopedGroup, error) {
	if item, ok := r.items[uid]; ok {
		copy := *item
		return &copy, nil
	}
	return nil, apperror.NewNotFound("scoped_group", uid)
}
func (r *scopedRepo) Create(_ context.Context, item *scopedGroup) error {
	r.items[item.ID] = item
	return nil
}
func (r *scopedRepo) Update(_ context.Context, item *scopedGroup) error {
	r.items[item.ID] = item
	return nil
}
func (r *scopedRepo) ExistsByCode(context.Context, string) (bool, error) { return false, nil }
func (r *scopedRepo) LockHierarchy(context.Context) error                { return nil }

// TestCatalogParentMustBeReadable: a newly assigned parent the user may not
// read answers exactly like a missing one; a parent the record already has,
// and the ancestors above a readable parent, are not the user's to read.
func TestCatalogParentMustBeReadable(t *testing.T) {
	def := entity.Definition{Kind: entity.CatalogKind, Key: "scoped_group", Name: "ScopedGroup", Route: "scoped-groups", Table: "cat_scoped_groups",
		Code:      entity.CodeRule{Source: entity.CodeManual},
		Hierarchy: entity.CatalogMeta{Hierarchical: true, HierarchyType: entity.HierarchyGroupsAndItems, FolderAsParentOnly: true}}
	repo := &scopedRepo{items: map[id.ID]*scopedGroup{}}
	service := NewCatalogService(CatalogServiceConfig[*scopedGroup]{Definition: &def, Repo: repo, TxManager: &outboxTestTx{}})
	stored := func(code, scope string, parent *id.ID) *scopedGroup {
		item := &scopedGroup{Catalog: entity.NewCatalog(code, code), Scope: scope}
		item.IsFolder = true
		item.ParentID = parent
		repo.items[item.ID] = item
		return item
	}
	hiddenRoot := stored("ROOT", "hidden", nil)
	visible := stored("VISIBLE", "visible", &hiddenRoot.ID)
	hidden := stored("HIDDEN", "hidden", nil)
	ctx := security.WithDataScope(t.Context(), &security.DataScope{Dimensions: map[string][]string{"scope": {"visible"}}})

	child := func(code string, parent id.ID) *scopedGroup {
		item := &scopedGroup{Catalog: entity.NewCatalog(code, code), Scope: "visible"}
		item.ParentID = &parent
		return item
	}
	missing := id.New()
	missingErr := service.Create(ctx, child("C-MISSING", missing))
	hiddenErr := service.Create(ctx, child("C-HIDDEN", hidden.ID))
	require.Error(t, hiddenErr)
	missingApp, _ := apperror.AsAppError(missingErr)
	hiddenApp, _ := apperror.AsAppError(hiddenErr)
	require.NotNil(t, hiddenApp)
	require.Equal(t, apperror.CodeValidation, hiddenApp.Code)
	require.Equal(t, missingApp.Message, hiddenApp.Message, "a hidden parent reads as a missing one")
	require.Equal(t, "parentId", hiddenApp.Details["field"])
	require.Equal(t, hidden.ID.String(), hiddenApp.Details["parentId"])
	require.Equal(t, missing.String(), missingApp.Details["parentId"])

	require.NoError(t, service.Create(ctx, child("C-VISIBLE", visible.ID)), "the hidden grandparent is not checked")

	// An item already in a hidden group (put there by someone who may read
	// it) keeps its parent on a write of the user.
	kept := child("C-KEPT", hidden.ID)
	repo.items[kept.ID] = kept
	update := *kept
	update.Name = "Переименован"
	update.Version = kept.Version
	require.NoError(t, service.Update(ctx, &update))
	// Moving it to another hidden group is refused like a missing one.
	moved := *repo.items[kept.ID]
	moved.ParentID = &hiddenRoot.ID
	err := service.Update(ctx, &moved)
	app, _ := apperror.AsAppError(err)
	require.NotNil(t, app, "%v", err)
	require.Equal(t, missingApp.Message, app.Message)
}

func (r *scopedRepo) List(context.Context, ListFilter) (CursorListResult[*scopedGroup], error) {
	return CursorListResult[*scopedGroup]{}, nil
}
func (r *scopedRepo) GetTree(_ context.Context, rootID *id.ID) ([]*scopedGroup, error) {
	var tree []*scopedGroup
	for _, item := range r.items {
		if rootID == nil || (item.ParentID != nil && *item.ParentID == *rootID) {
			tree = append(tree, item)
		}
	}
	return tree, nil
}

// TestCatalogHierarchyReadsHonourAccess: a parent hidden by CEL, or a
// hidden item, reads as a missing parent; the list's parentId and isFolder
// parameters and the tree obey FLS; a hidden tree root reads as a missing one.
func TestCatalogHierarchyReadsHonourAccess(t *testing.T) {
	def := entity.Definition{Kind: entity.CatalogKind, Key: "scoped_group", Name: "ScopedGroup", Route: "scoped-groups", Table: "cat_scoped_groups",
		Code:      entity.CodeRule{Source: entity.CodeManual},
		Hierarchy: entity.CatalogMeta{Hierarchical: true, HierarchyType: entity.HierarchyGroupsAndItems, FolderAsParentOnly: true}}
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(engine.Stop)
	repo := &scopedRepo{items: map[id.ID]*scopedGroup{}}
	service := NewCatalogService(CatalogServiceConfig[*scopedGroup]{Definition: &def, Repo: repo, TxManager: &outboxTestTx{}, PolicyEngine: engine})
	stored := func(code, scope string, folder bool) *scopedGroup {
		item := &scopedGroup{Catalog: entity.NewCatalog(code, code), Scope: scope}
		item.IsFolder = folder
		repo.items[item.ID] = item
		return item
	}
	celHidden := stored("CEL-HIDDEN", "visible", true)
	hiddenItem := stored("HIDDEN-ITEM", "hidden", false)
	root := stored("ROOT", "hidden", true)
	inRoot := stored("IN-ROOT", "visible", false)
	inRoot.ParentID = &root.ID
	ctx := security.WithDataScope(t.Context(), &security.DataScope{Dimensions: map[string][]string{"scope": {"visible"}}})
	ctx = security.WithPolicyRules(ctx, []security.PolicyRule{
		testPolicyRule{id: "hide", expr: `doc.code == "CEL-HIDDEN"`, effect: "deny", actions: map[string]bool{"read": true}},
	})

	child := func(code string, parent id.ID) *scopedGroup {
		item := &scopedGroup{Catalog: entity.NewCatalog(code, code), Scope: "visible"}
		item.ParentID = &parent
		return item
	}
	message := func(err error) string {
		app, ok := apperror.AsAppError(err)
		require.True(t, ok, "%v", err)
		return app.Message
	}
	missing := message(service.Create(ctx, child("C-MISSING", id.New())))
	require.Equal(t, missing, message(service.Create(ctx, child("C-CEL", celHidden.ID))), "a parent CEL hides reads as a missing one")
	require.Equal(t, missing, message(service.Create(ctx, child("C-ITEM", hiddenItem.ID))), "a hidden item reads as missing, not as «not a group»")

	missingRoot := id.New()
	_, missingErr := service.GetTree(ctx, &missingRoot)
	_, hiddenErr := service.GetTree(ctx, &root.ID)
	require.True(t, apperror.IsNotFound(hiddenErr), "%v", hiddenErr)
	require.Equal(t, message(missingErr), message(hiddenErr), "a hidden root's subtree is not shown")

	fls := security.WithFieldPolicies(ctx, map[string]*security.FieldPolicy{
		"scoped_group:read": {EntityName: "scoped_group", Action: "read", AllowedFields: []string{"*", "-parent_id", "-is_folder"}},
	})
	folder := true
	_, err = service.List(fls, ListFilter{ParentID: &celHidden.ID, Limit: 5})
	require.True(t, apperror.IsForbidden(err), "?parentId= reads parent_id: %v", err)
	_, err = service.List(fls, ListFilter{IsFolder: &folder, Limit: 5})
	require.True(t, apperror.IsForbidden(err), "?isFolder= reads is_folder: %v", err)
	_, err = service.List(fls, ListFilter{Limit: 5})
	require.NoError(t, err)
	_, err = service.GetTree(fls, nil)
	require.True(t, apperror.IsForbidden(err), "the tree is parent_id: %v", err)
}
