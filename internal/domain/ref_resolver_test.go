package domain

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

func TestRefResolveResultURLFollowsEntityKindAndRoute(t *testing.T) {
	uid := id.New()
	require.Equal(t, "/documents/fixture-doc/"+uid.String(), RefResolveResult{EntityType: "document", Route: "fixture-doc", RefID: uid}.URL())
	require.Equal(t, "/catalogs/fixtures/"+uid.String(), RefResolveResult{EntityType: "catalog", Route: "fixtures", RefID: uid}.URL())
	require.Empty(t, RefResolveResult{EntityType: "catalog", RefID: uid}.URL(), "no route, no link")
}
