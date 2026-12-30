package catalog_repo

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/domain"
)

func TestCounterpartyRepoListSearchIncludesPhoneAndINN(t *testing.T) {
	t.Parallel()
	repo := NewCounterpartyRepo()
	hasField := func(path string) bool {
		return slices.ContainsFunc(repo.listSearch, func(f domain.ListSearchField) bool {
			return f.Path == path && f.DigitsOnly
		})
	}
	require.True(t, hasField("phone"))
	require.True(t, hasField("inn"))
}
