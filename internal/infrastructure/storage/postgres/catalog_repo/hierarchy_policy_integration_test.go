//go:build integration

package catalog_repo_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/catalogs/counterparty"
	"github.com/alex-bogatiuk/metapus/internal/domain/catalogs/currency"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

// requireFieldError asserts a validation error naming field.
func requireFieldError(t *testing.T, err error, field string) {
	t.Helper()
	require.Error(t, err)
	app, ok := apperror.AsAppError(err)
	require.True(t, ok, "%v", err)
	require.Equal(t, apperror.CodeValidation, app.Code, "%v", err)
	require.Equal(t, field, app.Details["field"], "%v", err)
}

// TestHierarchyWritePolicy: the repository, which every writer goes through,
// holds the hierarchy mode of a catalog.
func TestHierarchyWritePolicy(t *testing.T) {
	tenants := testsupport.NewSecurityTenants(t)
	ctx := tenants[0].Context(appctx.UserContext{UserID: id.New().String()})
	groups := catalog_repo.NewCounterpartyRepo()
	newCounterparty := func(code string, folder bool, parent *id.ID) *counterparty.Counterparty {
		row := counterparty.NewCounterparty(code, code, counterparty.TypeCustomer, counterparty.LegalCompany)
		row.IsFolder = folder
		row.ParentID = parent
		return row
	}

	t.Run("flat", func(t *testing.T) {
		repo := catalog_repo.NewCurrencyRepo()
		iso := func(code string) *string { return &code }
		parent := id.New()
		withParent := currency.NewCurrency("FLAT-P", "Flat parent", iso("ZZP"), nil)
		withParent.ParentID = &parent
		requireFieldError(t, repo.Create(ctx, withParent), "parentId")
		folder := currency.NewCurrency("FLAT-F", "Flat folder", iso("ZZF"), nil)
		folder.IsFolder = true
		requireFieldError(t, repo.Create(ctx, folder), "isFolder")
		plain := currency.NewCurrency("FLAT-OK", "Flat item", iso("ZZO"), iso("¤"))
		require.NoError(t, repo.Create(ctx, plain))
		plain.IsFolder = true
		requireFieldError(t, repo.Update(ctx, plain), "isFolder")
		plain.IsFolder = false
		plain.ParentID = &parent
		requireFieldError(t, repo.Update(ctx, plain), "parentId")
	})

	t.Run("items_only", func(t *testing.T) {
		def := counterparty.Definition
		def.Hierarchy = entity.CatalogMeta{Hierarchical: true, HierarchyType: entity.HierarchyItemsOnly}
		repo := catalog_repo.NewCatalogRepoForDefinition(def, postgres.ExtractDBColumns[counterparty.Counterparty](), func() *counterparty.Counterparty { return &counterparty.Counterparty{} })
		requireFieldError(t, repo.Create(ctx, newCounterparty("ITEMS-F", true, nil)), "isFolder")
		parent := newCounterparty("ITEMS-P", false, nil)
		require.NoError(t, repo.Create(ctx, parent))
		require.NoError(t, repo.Create(ctx, newCounterparty("ITEMS-C", false, &parent.ID)), "any item may be a parent")
		parent.IsFolder = true
		requireFieldError(t, repo.Update(ctx, parent), "isFolder")

		// items_only has no is_folder to filter or sort by, and ignores the
		// isFolder query parameter.
		folders := []filter.Item{{Field: "is_folder", Operator: filter.Equal, Value: true}}
		_, err := repo.List(ctx, domain.ListFilter{AdvancedFilters: folders, Limit: 5})
		require.Error(t, err)
		_, err = repo.List(ctx, domain.ListFilter{OrderBy: "is_folder", Limit: 5})
		require.Error(t, err)
		yes := true
		listed, err := repo.List(ctx, domain.ListFilter{IsFolder: &yes, Search: "ITEMS-", Limit: 10})
		require.NoError(t, err)
		require.Len(t, listed.Items, 2, "isFolder=true does not hide the items of items_only")
	})

	t.Run("folder_fixed", func(t *testing.T) {
		group := newCounterparty("FIXED-G", true, nil)
		item := newCounterparty("FIXED-I", false, nil)
		require.NoError(t, groups.Create(ctx, group))
		require.NoError(t, groups.Create(ctx, item))
		group.IsFolder = false
		requireFieldError(t, groups.Update(ctx, group), "isFolder")
		item.IsFolder = true
		requireFieldError(t, groups.Update(ctx, item), "isFolder")
		group.IsFolder, item.IsFolder = true, false
		group.Name, item.Name = "Группа", "Элемент"
		require.NoError(t, groups.Update(ctx, group), "a group written again stays a group")
		require.NoError(t, groups.Update(ctx, item), "an item written again stays an item")
		stored, err := groups.GetByID(ctx, group.ID)
		require.NoError(t, err)
		require.True(t, stored.IsFolder)
	})

	t.Run("marked_parent", func(t *testing.T) {
		group := newCounterparty("MARK-G", true, nil)
		require.NoError(t, groups.Create(ctx, group))
		resident := newCounterparty("MARK-R", false, &group.ID)
		require.NoError(t, groups.Create(ctx, resident))
		require.NoError(t, groups.SetDeletionMark(ctx, group.ID, true))
		requireFieldError(t, groups.Create(ctx, newCounterparty("MARK-N", false, &group.ID)), "parentId")
		resident.Name = "Остался в группе"
		require.NoError(t, groups.Update(ctx, resident), "an item in a group marked later keeps it")
		stray := newCounterparty("MARK-S", false, nil)
		require.NoError(t, groups.Create(ctx, stray))
		stray.ParentID = &group.ID
		requireFieldError(t, groups.Update(ctx, stray), "parentId")
	})

	t.Run("marking_waits_for_a_writer", func(t *testing.T) {
		// A writer that has checked the parent is live holds the hierarchy
		// lock until it commits; a direct mark of that parent waits for it.
		group := newCounterparty("WAIT-G", true, nil)
		require.NoError(t, groups.Create(ctx, group))
		locked, release := make(chan struct{}), make(chan struct{})
		var once sync.Once
		free := func() { once.Do(func() { close(release) }) }
		t.Cleanup(free) // a failed run must not leave the writer's transaction open
		writer := make(chan error, 1)
		go func() {
			writer <- postgres.MustGetTxManager(ctx).RunInTransaction(ctx, func(ctx context.Context) error {
				if err := groups.Create(ctx, newCounterparty("WAIT-C", false, &group.ID)); err != nil {
					return err
				}
				close(locked)
				<-release
				return nil
			})
		}()
		<-locked
		marked := make(chan error, 1)
		go func() { marked <- groups.SetDeletionMark(ctx, group.ID, true) }()
		select {
		case err := <-marked:
			t.Fatalf("the mark did not wait for the writer: %v", err)
		case <-time.After(300 * time.Millisecond):
		}
		free()
		require.NoError(t, <-writer)
		require.NoError(t, <-marked)
	})

	t.Run("flat_filters", func(t *testing.T) {
		flat := catalog_repo.NewCurrencyRepo()
		folders := []filter.Item{{Field: "is_folder", Operator: filter.Equal, Value: true}}
		_, err := flat.List(ctx, domain.ListFilter{AdvancedFilters: folders, Limit: 5})
		require.Error(t, err, "a flat catalog has no is_folder to filter by")
		_, err = flat.List(ctx, domain.ListFilter{OrderBy: "parent_id", Limit: 5})
		require.Error(t, err, "a flat catalog has no parent_id to sort by")
		_, err = flat.List(ctx, domain.ListFilter{AdvancedFilters: []filter.Item{{Field: "parent_id", Operator: filter.Equal, Value: id.New().String()}}, Limit: 5})
		require.Error(t, err, "a flat catalog has no parent_id to filter by")
		_, err = flat.List(ctx, domain.ListFilter{OrderBy: "is_folder", Limit: 5})
		require.Error(t, err, "a flat catalog has no is_folder to sort by")
		_, err = groups.List(ctx, domain.ListFilter{AdvancedFilters: folders, OrderBy: "parent_id", Limit: 5})
		require.NoError(t, err)
	})
}
