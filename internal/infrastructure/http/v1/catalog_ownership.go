package v1

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
	"github.com/alex-bogatiuk/metapus/internal/platform"
)

func (r *FactoryRegistry) catalogByKey(key string) CatalogRegistration {
	for _, catalog := range r.catalogs {
		if catalog.EntityDefinition().Key == key {
			return catalog
		}
	}
	return nil
}

func (r *FactoryRegistry) ownerLabel(key string) string {
	owner := r.catalogByKey(key)
	if named, ok := owner.(platform.Presentable); ok {
		if label := named.EntityPresentation().Singular; label != "" {
			return label
		}
	}
	return "Владелец"
}

func bindCatalogOwnerMetadata(def *metadata.EntityDef, entityDef entity.Definition, r *FactoryRegistry) {
	if entityDef.Owner != "" {
		metadata.BindOwner(def, entityDef.Owner, r.ownerLabel(entityDef.Owner))
	}
}

// checkOwnerFields verifies meta:"ownedBy:…": the field refers to a
// subordinate catalog, and the column of the line or the header field it names
// refers to the owner. It also verifies what meta:"from:…" copies.
func (r *FactoryRegistry) checkOwnerFields(def metadata.EntityDef) {
	check := func(path string, field metadata.FieldDef, line []metadata.FieldDef) {
		if field.OwnerField == "" {
			return
		}
		target := r.catalogByKey(field.ReferenceType)
		if field.Type != metadata.TypeReference || target == nil || target.EntityDefinition().Owner == "" {
			panic(fmt.Sprintf("%s%s: ownedBy %q needs a reference to a subordinate catalog", path, field.Name, field.OwnerField))
		}
		owner := target.EntityDefinition().Owner
		among, place := def.Fields, "header field"
		if slices.ContainsFunc(line, func(f metadata.FieldDef) bool { return f.Name == field.OwnerField }) {
			among, place = line, "column of the line"
		}
		if !slices.ContainsFunc(among, func(f metadata.FieldDef) bool {
			return f.Name == field.OwnerField && f.Type == metadata.TypeReference && f.ReferenceType == owner
		}) {
			panic(fmt.Sprintf("%s%s: ownedBy %q is not a %s that refers to %q", path, field.Name, field.OwnerField, place, owner))
		}
	}
	checkFrom := func(path string, column metadata.FieldDef, line []metadata.FieldDef) {
		if column.From == "" {
			return
		}
		reference, name, _ := strings.Cut(column.From, ".")
		at := slices.IndexFunc(line, func(f metadata.FieldDef) bool { return f.Name == reference })
		target := r.catalogByKey(line[at].ReferenceType)
		if target != nil {
			fields := metadata.Inspect(reflect.New(catalogModelType(target)).Interface(), "", metadata.TypeCatalog).Fields
			if slices.ContainsFunc(fields, func(f metadata.FieldDef) bool { return f.Name == name && f.Type == column.Type }) {
				return
			}
		}
		panic(fmt.Sprintf("%s%s: from %q is not a field of a catalog with the column's type", path, column.Name, column.From))
	}
	for _, field := range def.Fields {
		check(def.Name+".", field, nil)
	}
	for _, part := range def.TableParts {
		for _, column := range part.Columns {
			check(def.Name+"."+part.Name+".", column, part.Columns)
			checkFrom(def.Name+"."+part.Name+".", column, part.Columns)
		}
	}
}

func (r *FactoryRegistry) checkCatalogOwnership() {
	for _, catalog := range r.catalogs {
		def := catalog.EntityDefinition()
		model := catalogModelType(catalog)
		owned := model != nil && model.Kind() == reflect.Struct && embeds(model, reflect.TypeFor[entity.Owned]())
		if owned != (def.Owner != "") {
			panic(fmt.Sprintf("catalog %q owner %q: entity.Owned and Definition.Owner must be declared together", def.Key, def.Owner))
		}
		if def.Owner == "" {
			continue
		}
		if def.Hierarchy.Hierarchical {
			panic(fmt.Sprintf("catalog %q owner %q: a subordinate catalog must be flat", def.Key, def.Owner))
		}
		owner := r.catalogByKey(def.Owner)
		if owner == nil {
			panic(fmt.Sprintf("catalog %q owner %q: owner must be a registered catalog", def.Key, def.Owner))
		}
		if r.catalogLayers[def.Owner].Kind > r.catalogLayers[def.Key].Kind {
			panic(fmt.Sprintf("catalog %q owner %q: owner is in a higher layer", def.Key, def.Owner))
		}
		requireOwnedRLSModel(catalog)
		requireOwnedRLSModel(owner)
	}

	done := make(map[string]bool, len(r.catalogs))
	for _, catalog := range r.catalogs {
		var chain []string
		for key := catalog.EntityDefinition().Key; key != "" && !done[key]; key = r.catalogByKey(key).EntityDefinition().Owner {
			if slices.Contains(chain, key) {
				panic("catalog ownership cycle: " + strings.Join(append(chain, key), " → "))
			}
			chain = append(chain, key)
		}
		for _, key := range chain {
			done[key] = true
		}
	}
	for _, catalog := range r.catalogs {
		def := catalog.EntityDefinition()
		if def.Owner != "" {
			checkOwnerContracts(catalog, def)
		}
		checkHierarchyContracts(catalog, def)
	}
}

// checkHierarchyContracts refuses a catalog whose create, update or read DTO
// declares a hierarchy field its Definition does not have: parentId of a flat
// catalog, isFolder of one without groups. A DTO that embeds the model would
// otherwise publish them (see metadata.BindHierarchy).
func checkHierarchyContracts(catalog CatalogRegistration, def entity.Definition) {
	absent := []string{}
	if !def.Hierarchy.Hierarchical {
		absent = append(absent, "parentId")
	}
	if def.Hierarchy.HierarchyType != entity.HierarchyGroupsAndItems {
		absent = append(absent, "isFolder")
	}
	if len(absent) == 0 {
		return
	}
	bundle := catalog.HTTPContracts()
	types := make(map[string]contracts.Contract, len(bundle.Contracts))
	for _, contract := range bundle.Contracts {
		types[contract.Name] = contract
	}
	base := "/catalog/" + def.Route
	for _, route := range bundle.Routes {
		name, direction := route.Request, contracts.Input
		switch route.Method + " " + route.Path {
		case "POST " + base, "PUT " + base + "/:id":
		case "GET " + base + "/:id":
			name, direction = route.Response, contracts.Output
		default:
			continue
		}
		contract, ok := types[name]
		if !ok {
			continue
		}
		for _, field := range absent {
			found, _, err := contracts.LookupJSONField(contract.Type, field, direction)
			if err != nil {
				panic(fmt.Sprintf("catalog %q: %s %s DTO: %v", def.Key, route.Method, route.Path, err))
			}
			if found.Type != nil {
				panic(fmt.Sprintf("catalog %q: %s %s DTO declares %s, which its hierarchy does not have", def.Key, route.Method, route.Path, field))
			}
		}
	}
}

func checkOwnerContracts(catalog CatalogRegistration, def entity.Definition) {
	bundle := catalog.HTTPContracts()
	types := make(map[string]contracts.Contract, len(bundle.Contracts))
	for _, contract := range bundle.Contracts {
		types[contract.Name] = contract
	}
	base := "/catalog/" + def.Route
	required := map[string]string{"POST " + base: "create", "PUT " + base + "/:id": "update", "GET " + base + "/:id": "read"}
	for _, route := range bundle.Routes {
		key := route.Method + " " + route.Path
		if purpose, ok := required[key]; ok {
			name, direction := route.Request, contracts.Input
			if purpose == "read" {
				name, direction = route.Response, contracts.Output
			}
			contract := types[name]
			field, requiredField, err := contracts.LookupJSONField(contract.Type, "ownerId", direction)
			if err != nil {
				panic(fmt.Sprintf("catalog %q: %s DTO: %v", def.Key, purpose, err))
			}
			if field.Type == nil {
				panic(fmt.Sprintf("catalog %q: %s DTO must declare ownerId", def.Key, purpose))
			}
			if contract.Direction != direction {
				panic(fmt.Sprintf("catalog %q: %s DTO must not be shared between request and response", def.Key, purpose))
			}
			if field.Type != reflect.TypeFor[id.ID]() {
				panic(fmt.Sprintf("catalog %q: %s DTO must declare ownerId as id.ID", def.Key, purpose))
			}
			if direction == contracts.Input && !requiredField {
				panic(fmt.Sprintf("catalog %q: %s DTO must require ownerId", def.Key, purpose))
			}
			delete(required, key)
		}
	}
	if len(required) > 0 {
		panic(fmt.Sprintf("catalog %q: create, update and read contracts must declare ownerId", def.Key))
	}
}

func catalogModelType(catalog CatalogRegistration) reflect.Type {
	inspector, ok := catalog.(platform.Inspectable)
	if !ok {
		return nil
	}
	model := reflect.TypeOf(inspector.EntityStruct())
	if model != nil && model.Kind() == reflect.Pointer {
		model = model.Elem()
	}
	return model
}

func requireOwnedRLSModel(catalog CatalogRegistration) {
	def := catalog.EntityDefinition()
	dimensions := len(def.RLSDimensions)
	if provider, ok := catalog.(platform.RLSProvider); ok {
		dimensions += len(provider.RLSDimensions())
	}
	if dimensions == 0 {
		return
	}
	model := catalogModelType(catalog)
	if model == nil || !reflect.PointerTo(model).Implements(reflect.TypeFor[security.RLSDimensionable]()) {
		panic(fmt.Sprintf("catalog %q owner %q: RLS dimensions require RLSDimensionable", def.Key, def.Owner))
	}
}

type ownedCatalogHandler interface {
	BindCatalogOwnership(domain.OwnedCatalogs, bool, bool)
	PreLockDeletionMark(context.Context) error
	AuthorizeOwnerRead(context.Context, id.ID, bool) error
	ApplyBranchDeletionMark(context.Context, id.ID, bool, bool) error
}

// Each router binds the graph to its own handlers and their configured services.
type catalogOwnership struct {
	catalogs     map[string]entity.Definition
	children     map[string][]string
	handlers     map[string]ownedCatalogHandler
	preLockOrder map[string][]string
}

func (*catalogOwnership) WithAttemptLockTimeout(ctx context.Context, budget time.Duration, attempt func(context.Context) error) error {
	return catalog_repo.WithCascadeLockTimeout(ctx, budget, attempt)
}

func newCatalogOwnership(reg *FactoryRegistry) *catalogOwnership {
	g := &catalogOwnership{
		catalogs:     make(map[string]entity.Definition),
		children:     make(map[string][]string),
		handlers:     make(map[string]ownedCatalogHandler),
		preLockOrder: make(map[string][]string),
	}
	for _, catalog := range reg.Catalogs() {
		def := catalog.EntityDefinition()
		if def.Owner != "" {
			g.catalogs[def.Key] = def
			g.catalogs[def.Owner] = reg.catalogByKey(def.Owner).EntityDefinition()
			g.children[def.Owner] = append(g.children[def.Owner], def.Key)
		}
	}
	for key := range g.catalogs {
		g.preLockOrder[key] = branchTypes(g.children, key)
	}
	return g
}

// branchTypes lists root and every type below it in key order. One global
// order keeps cascades from different roots from taking the same pre-locks
// in opposite order.
func branchTypes(children map[string][]string, root string) []string {
	keys := []string{root}
	for i := 0; i < len(keys); i++ {
		keys = append(keys, children[keys[i]]...)
	}
	slices.Sort(keys)
	return keys
}

func (g *catalogOwnership) bind(key string, handler CatalogRouteHandler) {
	if _, participates := g.catalogs[key]; !participates {
		return
	}
	owned, ok := handler.(ownedCatalogHandler)
	if !ok {
		panic(fmt.Sprintf("catalog %q: ownership requires a catalog service", key))
	}
	g.handlers[key] = owned
	owned.BindCatalogOwnership(g, len(g.children[key]) > 0, g.catalogs[key].Owner != "")
}

func (g *catalogOwnership) LockOwner(ctx context.Context, key string, uid id.ID) error {
	if err := catalog_repo.LockOwnerRow(ctx, g.catalogs[key], uid); err != nil {
		return err
	}
	return g.handlers[key].AuthorizeOwnerRead(ctx, uid, true)
}

func (*catalogOwnership) RequireReadCommitted(ctx context.Context) error {
	return catalog_repo.RequireCascadeReadCommitted(ctx)
}

func (g *catalogOwnership) PreLockBranch(ctx context.Context, root string) error {
	for _, key := range g.preLockOrder[root] {
		if err := g.handlers[key].PreLockDeletionMark(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (g *catalogOwnership) ApplyDeletionMark(ctx context.Context, item domain.OwnedItem, marked, root bool) error {
	return g.handlers[item.Key].ApplyBranchDeletionMark(ctx, item.ID, marked, root)
}

func (g *catalogOwnership) LockBranch(ctx context.Context, root domain.OwnedItem) ([]domain.OwnedItem, error) {
	var branch []domain.OwnedItem
	err := g.walk(ctx, root, true, func(key string, row catalog_repo.OwnedRow) {
		branch = append(branch, domain.OwnedItem{Key: key, ID: row.ID})
	})
	return branch, err
}

func (g *catalogOwnership) BranchHasMark(ctx context.Context, root domain.OwnedItem, marked bool) (bool, error) {
	valid := true
	err := g.walk(ctx, root, false, func(_ string, row catalog_repo.OwnedRow) {
		valid = valid && row.Marked == marked
	})
	return valid, err
}

func (g *catalogOwnership) walk(ctx context.Context, root domain.OwnedItem, lock bool, visit func(string, catalog_repo.OwnedRow)) error {
	row, err := catalog_repo.ReadBranchRoot(ctx, g.catalogs[root.Key], root.ID, lock)
	if err != nil {
		return err
	}
	visit(root.Key, row)
	level := map[string][]id.ID{root.Key: {root.ID}}
	for len(level) > 0 {
		targets := make(map[string][]id.ID)
		for parent, ids := range level {
			for _, child := range g.children[parent] {
				targets[child] = ids
			}
		}
		next := make(map[string][]id.ID, len(targets))
		keys := slices.SortedFunc(maps.Keys(targets), func(a, b string) int {
			return strings.Compare(g.catalogs[a].Name, g.catalogs[b].Name)
		})
		for _, key := range keys {
			rows, err := catalog_repo.ReadOwnedRows(ctx, g.catalogs[key], targets[key], lock)
			if err != nil {
				return err
			}
			ids := make([]id.ID, 0, len(rows))
			for _, row := range rows {
				ids = append(ids, row.ID)
				visit(key, row)
			}
			if len(ids) != 0 {
				next[key] = ids
			}
		}
		level = next
	}
	return nil
}
