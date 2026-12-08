package domain

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tx"
)

// OwnedCatalogs is the transaction-scoped storage and dispatch port for a
// registry's ownership graph.
type OwnedCatalogs interface {
	LockOwner(context.Context, string, id.ID) error
	RequireReadCommitted(context.Context) error
	WithAttemptLockTimeout(context.Context, time.Duration, func(context.Context) error) error
	PreLockBranch(context.Context, string) error
	LockBranch(context.Context, OwnedItem) ([]OwnedItem, error)
	ApplyDeletionMark(context.Context, OwnedItem, bool, bool) error
	BranchHasMark(context.Context, OwnedItem, bool) (bool, error)
}

type OwnedItem struct {
	Key string
	ID  id.ID
}

var ErrOwnedBranchBusy = errors.New("owned catalog branch is locked")

const _ownedLockTimeout = 10 * time.Second

type OwnedCodeRepository[T any] interface {
	GetByOwnerCode(context.Context, id.ID, string) (T, error)
	ExistsByOwnerCode(context.Context, id.ID, string) (bool, error)
}

// DeletionMarkPreLocker is implemented by repositories whose SetDeletionMark
// takes a catalog or configuration lock also used by ordinary writes.
type DeletionMarkPreLocker interface {
	PreLockDeletionMark(context.Context) error
}

func (s *CatalogService[T]) PreLockDeletionMark(ctx context.Context) error {
	if repo, ok := s.repo.(DeletionMarkPreLocker); ok {
		return repo.PreLockDeletionMark(ctx)
	}
	return nil
}

// BindOwnership connects the service built for a catalog to its registry.
func (s *CatalogService[T]) BindOwnership(port OwnedCatalogs, hasChildren bool) {
	s.ownership = port
	s.hasOwned = hasChildren || s.ownerKey != ""
}

func ownerOf(item any) id.ID {
	if owned, ok := item.(interface{ GetOwnerID() id.ID }); ok {
		return owned.GetOwnerID()
	}
	return id.Nil()
}

func missingOwner() error {
	return apperror.NewValidation("Укажите владельца").WithDetail("field", "ownerId")
}

func (s *CatalogService[T]) requireOwner(item T) error {
	if s.ownerKey != "" && id.IsNil(ownerOf(item)) {
		return missingOwner()
	}
	return nil
}

func (s *CatalogService[T]) prepareOwnerWrite(ctx context.Context, item T, previous id.ID) error {
	if s.ownerKey == "" {
		return nil
	}
	if err := s.requireOwner(item); err != nil {
		return err
	}
	owner := ownerOf(item)
	if owner == previous {
		return nil
	}
	if s.ownership == nil {
		return apperror.NewInternal(fmt.Errorf("catalog %s is not bound to its owner", s.entityName))
	}
	return s.ownership.LockOwner(ctx, s.ownerKey, owner)
}

func (s *CatalogService[T]) codeTaken(ctx context.Context, item T, code string) (bool, error) {
	if s.ownerKey == "" {
		return s.repo.ExistsByCode(ctx, code)
	}
	repo, ok := s.repo.(OwnedCodeRepository[T])
	if !ok {
		return false, apperror.NewInternal(fmt.Errorf("catalog %s has no owner-scoped code lookup", s.entityName))
	}
	return repo.ExistsByOwnerCode(ctx, ownerOf(item), code)
}

// HasCatalogPermission applies the same catalog permission as the HTTP routes.
func HasCatalogPermission(ctx context.Context, key, action string) bool {
	user := appctx.GetUser(ctx)
	return user != nil && (user.IsAdmin || slices.Contains(user.Permissions, "catalog:"+key+":"+action))
}

func InvalidCatalogOwner() *apperror.AppError {
	return apperror.NewBusinessRule("INVALID_OWNER", "Владелец недоступен. Выберите другой элемент.").
		WithDetail("field", "ownerId")
}

// AuthorizeOwnerRead is called on the service for the referenced catalog.
// The write path holds a share lock on the row before loading it here.
func (s *CatalogService[T]) AuthorizeOwnerRead(ctx context.Context, uid id.ID, validateLink bool) error {
	if !HasCatalogPermission(ctx, s.entityName, "read") {
		return InvalidCatalogOwner()
	}
	item, err := s.GetByID(ctx, uid)
	if apperror.IsNotFound(err) || apperror.IsForbidden(err) {
		return InvalidCatalogOwner()
	}
	if err != nil || !validateLink {
		return err
	}
	if folder, ok := any(item).(interface{ GetIsFolder() bool }); ok && folder.GetIsFolder() {
		return InvalidCatalogOwner()
	}
	if state, ok := any(item).(interface{ IsDeletionMarked() bool }); ok && state.IsDeletionMarked() {
		return apperror.NewBusinessRule("OWNER_DELETION_MARKED", "Владелец помечен на удаление.").
			WithDetail("field", "ownerId")
	}
	return nil
}

// ApplyBranchDeletionMark performs one transition using the configured service.
// The coordinator has already locked this row and all its descendants.
func (s *CatalogService[T]) ApplyBranchDeletionMark(ctx context.Context, uid id.ID, marked, root bool) error {
	denied := apperror.NewForbidden("Недостаточно прав для изменения пометки удаления.")
	if root && !HasCatalogPermission(ctx, s.entityName, "delete") {
		return denied
	}
	item, err := s.repo.GetByID(ctx, uid)
	if err != nil {
		return s.normalizeGetErr(err, uid)
	}
	state, hasMark := any(item).(interface{ IsDeletionMarked() bool })
	unchanged := hasMark && state.IsDeletionMarked() == marked
	if unchanged && !root {
		return nil
	}
	if !root && !HasCatalogPermission(ctx, s.entityName, "delete") {
		return denied
	}
	if err := s.checkRLSAccess(ctx, item); err != nil {
		return denied
	}
	if err := s.checkCELPolicy(ctx, "delete", item); err != nil {
		if apperror.IsForbidden(err) {
			return denied
		}
		return err
	}
	if unchanged {
		return nil
	}
	return s.writeDeletionMark(ctx, uid, marked)
}

func (s *CatalogService[T]) markOwnedBranch(ctx context.Context, uid id.ID, marked bool) error {
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return err
	}
	txm, err := s.getTxManager(ctx)
	if err != nil {
		return apperror.NewInternal(err)
	}
	savepoints, ok := txm.(tx.SavepointManager)
	if !ok {
		return apperror.NewInternal(fmt.Errorf("catalog cascade requires savepoints"))
	}
	graph := s.ownership
	root := OwnedItem{Key: s.entityName, ID: uid}
	return txm.RunInTransaction(ctx, func(ctx context.Context) error {
		if err := graph.RequireReadCommitted(ctx); err != nil {
			return err
		}
		deadline := time.Now().Add(_ownedLockTimeout)
		delay := 10 * time.Millisecond
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			remaining := time.Until(deadline)
			if remaining <= 0 {
				return ownedBranchConflict(root)
			}
			err := savepoints.RunInSavepoint(ctx, func(ctx context.Context) error {
				err := graph.WithAttemptLockTimeout(ctx, time.Until(deadline), func(ctx context.Context) error {
					if err := s.lockHierarchy(ctx); err != nil {
						return err
					}
					if err := graph.PreLockBranch(ctx, root.Key); err != nil {
						return err
					}
					return applyBranchMark(ctx, graph, root, marked)
				})
				if err != nil {
					return err
				}
				if err := ctx.Err(); err != nil {
					return err
				}
				if !time.Now().Before(deadline) {
					return ownedBranchConflict(root)
				}
				return nil
			})
			if !errors.Is(err, ErrOwnedBranchBusy) {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			remaining = time.Until(deadline)
			if remaining <= 0 {
				return ownedBranchConflict(root)
			}
			timer := time.NewTimer(min(delay, remaining))
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
			delay = min(2*delay, 200*time.Millisecond)
		}
	})
}

func applyBranchMark(ctx context.Context, graph OwnedCatalogs, root OwnedItem, marked bool) error {
	branch, err := graph.LockBranch(ctx, root)
	if err != nil {
		return err
	}
	for i, item := range branch {
		if err := graph.ApplyDeletionMark(ctx, item, marked, i == 0); err != nil {
			return err
		}
	}
	valid, err := graph.BranchHasMark(ctx, root, marked)
	if err == nil && !valid {
		return ownedBranchConflict(root)
	}
	return err
}

func ownedBranchConflict(root OwnedItem) error {
	err := apperror.NewConcurrentModification(root.Key, root.ID)
	err.Details = nil
	return err
}
