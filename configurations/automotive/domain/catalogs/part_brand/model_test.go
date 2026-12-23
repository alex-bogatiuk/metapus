package part_brand_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand"
)

func TestSpelling(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"MANN-FILTER": "MANNFILTER", " Mann Filter ": "MANNFILTER", "mann&filter": "MANNFILTER",
		"Лукойл": "ЛУКОЙЛ", "3M": "3M", " - ": "",
	} {
		require.Equal(t, want, part_brand.Spelling(name), name)
	}
	require.Error(t, part_brand.CheckSpelling("—"))
	require.NoError(t, part_brand.CheckSpelling("3M"))
}
