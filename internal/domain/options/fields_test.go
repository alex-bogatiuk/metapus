package options

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/security"
)

func TestFieldOptionsRespectDependenciesAndRole(t *testing.T) {
	parent := NewOption("parent", "Parent")
	child := NewOption("child", "Child", DependsOn(parent))
	repo := &optionMemory{stored: map[string]bool{"child": true}}
	service := NewService([]Declared{{Option: parent}, {Option: child}}, repo, nil)
	fields := NewFields(service, []Field{
		{Entity: "doc", Name: "placeId", Column: "place_id", Option: "child"},
		{Entity: "doc", Part: "items", Name: "lot", Column: "lot", Option: "child"},
	})
	role := &security.FieldPolicy{AllowedFields: []string{"place_id", "code"}, TableParts: map[string][]string{"items": {"*", "-price"}}}
	original := security.WithFieldPolicies(t.Context(), map[string]*security.FieldPolicy{"doc:read": role})
	ctx, err := fields.Bind(original)
	require.NoError(t, err)
	require.True(t, Hidden(ctx, "doc", "", "placeId"))
	require.True(t, Hidden(ctx, "doc", "items", "lot"))
	read := security.GetFieldPolicy(ctx, "doc", "read")
	require.False(t, read.IsFieldAllowed("place_id"))
	require.False(t, read.IsFieldAllowed("other"))
	require.True(t, read.IsFieldAllowed("code"))
	require.False(t, read.IsTablePartFieldAllowed("items", "price"))
	require.False(t, read.IsTablePartFieldAllowed("items", "lot"))
	require.True(t, read.IsTablePartFieldAllowed("items", "quantity"))
	write := security.GetFieldPolicy(ctx, "doc", "write")
	require.False(t, write.IsFieldAllowed("place_id"))
	require.False(t, write.IsTablePartFieldAllowed("items", "lot"))
	require.True(t, role.IsFieldAllowed("place_id"))
	require.True(t, role.IsTablePartFieldAllowed("items", "lot"))
	require.Nil(t, security.GetFieldPolicy(original, "doc", "write"))
	repo.stored["parent"] = true
	snapshot, err := fields.Bind(ctx)
	require.NoError(t, err)
	require.True(t, Hidden(snapshot, "doc", "", "placeId"))
	next, err := fields.Bind(original)
	require.NoError(t, err)
	require.False(t, HasHidden(next, "doc"))
	require.Same(t, role, security.GetFieldPolicy(next, "doc", "read"))
}
