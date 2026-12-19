package metadata

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/json"
)

func TestEntityActionUIPublishesOnlyRenderedPlacements(t *testing.T) {
	t.Parallel()

	encoded, err := json.Marshal(EntityActionUI{FormToolbar: true, ToolbarMenu: true})
	require.NoError(t, err)
	require.Equal(t, `{"formToolbar":true,"toolbarMenu":true}`, string(encoded))

	var decoded EntityActionUI
	err = json.UnmarshalStrict([]byte(`{"listRow":true}`), &decoded)
	require.ErrorContains(t, err, "listRow")
}
