package automation

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// RoleRepository is a minimal interface for resolving roles.
// Subset of auth.RoleRepository — avoids importing auth domain.
type RoleRepository interface {
	GetByCode(ctx context.Context, code string) (RoleBrief, error)
	ListUserIDsByRoleID(ctx context.Context, roleID id.ID) ([]id.ID, error)
}

// RoleBrief is a lightweight role view for the automation package.
type RoleBrief struct {
	ID   id.ID
	Code string
	Name string
}

// userResolver implements UserResolver over the role repository and a user lookup.
type userResolver struct {
	roleRepo   RoleRepository
	userExists func(context.Context, id.ID) (bool, error)
}

// NewUserResolver creates a UserResolver. userExists tells whether an ID belongs
// to a user not marked for deletion.
func NewUserResolver(repo RoleRepository, userExists func(context.Context, id.ID) (bool, error)) UserResolver {
	return &userResolver{roleRepo: repo, userExists: userExists}
}

// UserExists tells whether the ID belongs to a user.
func (r *userResolver) UserExists(ctx context.Context, userID id.ID) (bool, error) {
	return r.userExists(ctx, userID)
}

// ResolveUserIDsByRole resolves role code → role ID → user IDs.
func (r *userResolver) ResolveUserIDsByRole(ctx context.Context, roleCode string) ([]id.ID, error) {
	role, err := r.roleRepo.GetByCode(ctx, roleCode)
	if err != nil {
		return nil, fmt.Errorf("get role by code %q: %w", roleCode, err)
	}

	userIDs, err := r.roleRepo.ListUserIDsByRoleID(ctx, role.ID)
	if err != nil {
		return nil, fmt.Errorf("list users for role %q: %w", roleCode, err)
	}

	return userIDs, nil
}
