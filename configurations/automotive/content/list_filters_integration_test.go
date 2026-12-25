//go:build integration

package content_test

import (
	"testing"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

func TestEveryOfferedFilterApplies(t *testing.T) {
	sdktest.CheckFilters(t, content.Automotive())
}
