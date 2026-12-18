package catalog_repo

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain"
)

// LockHierarchy serializes hierarchy writes on the same key as catalog imports.
func (r *BaseCatalogRepo[T]) LockHierarchy(ctx context.Context) error {
	if !r.hierarchical {
		return nil
	}
	return LockCatalog(ctx, entity.Definition{Kind: entity.CatalogKind, Table: r.tableName})
}

// Repository-level enforcement also covers imports and batch callers that do
// not use CatalogService. Every writer of parent_id follows the same protocol:
// the hierarchy mode bounds what an item holds, a stored item stays a group
// or an item, and a newly assigned parent is a live group of the catalog.
func (r *BaseCatalogRepo[T]) withHierarchyWrite(ctx context.Context, value T, isUpdate bool, write func(context.Context) error) error {
	accessor, ok := any(value).(domain.ParentAccessor)
	if !r.hierarchical {
		// Models without a hierarchy (test rows, plain tables) have nothing to check.
		if ok {
			if err := domain.ValidateHierarchyShape(r.hierarchyMeta, accessor); err != nil {
				return err
			}
		}
		return write(ctx)
	}
	if !ok {
		return fmt.Errorf("hierarchical model has no parent accessor")
	}
	return r.GetTxManager(ctx).RunInTransaction(ctx, func(ctx context.Context) error {
		if err := r.LockHierarchy(ctx); err != nil {
			return err
		}
		meta := r.hierarchyMeta
		if err := domain.ValidateHierarchyShape(meta, accessor); err != nil {
			return err
		}
		uid := accessor.GetID()
		parentChanged := true
		if isUpdate {
			stored, err := r.GetByID(ctx, uid)
			if err != nil {
				return err
			}
			previous := any(stored).(domain.ParentAccessor)
			if err := domain.ValidateFolderFixed(meta, previous, accessor); err != nil {
				return err
			}
			parentChanged = !sameParent(previous.GetParentID(), accessor.GetParentID())
		}
		if !parentChanged {
			return write(ctx)
		}
		get := func(ctx context.Context, uid id.ID) (domain.ParentAccessor, error) {
			parent, err := r.GetByID(ctx, uid)
			if err != nil {
				return nil, err
			}
			return any(parent).(domain.ParentAccessor), nil
		}
		if err := domain.NewHierarchyValidator(meta).ValidateHierarchy(ctx, accessor, get); err != nil {
			return err
		}
		if err := r.requireLiveParent(ctx, accessor.GetParentID()); err != nil {
			return err
		}
		// Moving a branch must preserve the depth of every descendant.
		if meta.MaxDepth > 0 && isUpdate {
			children, err := r.readTree(ctx, &uid, true)
			if err != nil {
				return err
			}
			parents := map[id.ID]domain.ParentAccessor{uid: accessor}
			for _, child := range children {
				p := any(child).(domain.ParentAccessor)
				parents[p.GetID()] = p
			}
			getMoved := func(ctx context.Context, uid id.ID) (domain.ParentAccessor, error) {
				if row, ok := parents[uid]; ok {
					return row, nil
				}
				return get(ctx, uid)
			}
			validator := domain.NewHierarchyValidator(meta)
			for _, child := range children {
				if err := validator.ValidateHierarchy(ctx, any(child).(domain.ParentAccessor), getMoved); err != nil {
					return err
				}
			}
		}
		return write(ctx)
	})
}

// requireLiveParent refuses a parent marked for deletion. Items already in a
// group marked later keep it: only a newly assigned parent is checked.
func (r *BaseCatalogRepo[T]) requireLiveParent(ctx context.Context, parentID *id.ID) error {
	if parentID == nil || id.IsNil(*parentID) {
		return nil
	}
	parent, err := r.GetByID(ctx, *parentID)
	if err != nil {
		return err
	}
	if marked, ok := any(parent).(interface{ IsDeletionMarked() bool }); ok && marked.IsDeletionMarked() {
		return apperror.NewValidation("parent is marked for deletion").
			WithDetail("field", "parentId").
			WithDetail("parentId", parentID.String())
	}
	return nil
}

func sameParent(a, b *id.ID) bool {
	aRoot, bRoot := a == nil || id.IsNil(*a), b == nil || id.IsNil(*b)
	if aRoot || bRoot {
		return aRoot == bRoot
	}
	return *a == *b
}

// Rootless cycles would otherwise disappear from a roots-first recursive read.
func (r *BaseCatalogRepo[T]) validateHierarchyGraph(ctx context.Context) error {
	rows, err := r.GetTxManager(ctx).GetQuerier(ctx).Query(ctx, "SELECT id, parent_id FROM "+r.tableName)
	if err != nil {
		return err
	}
	defer rows.Close()
	parents := map[id.ID]*id.ID{}
	for rows.Next() {
		var uid id.ID
		var parent *id.ID
		if err := rows.Scan(&uid, &parent); err != nil {
			return err
		}
		parents[uid] = parent
	}
	if err := rows.Err(); err != nil {
		return err
	}
	complete := map[id.ID]bool{}
	for uid := range parents {
		path := map[id.ID]bool{}
		for current := &uid; current != nil && !complete[*current]; current = parents[*current] {
			if path[*current] {
				return apperror.NewValidation("catalog hierarchy contains a cycle")
			}
			path[*current] = true
		}
		for visited := range path {
			complete[visited] = true
		}
	}
	return nil
}
