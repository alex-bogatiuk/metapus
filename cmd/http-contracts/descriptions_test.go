package main

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

// The list of a catalog or a document explains itself while it is empty: what
// is missing and what it is for.
func TestEveryCatalogAndDocumentExplainsItsEmptyList(t *testing.T) {
	for _, cfg := range configurations() {
		t.Run(cfg.Name(), func(t *testing.T) {
			checked := 0
			var silent []string
			for _, e := range sdktest.BuildReadRegistry(composeServingStack(cfg)).List() {
				if e.Type != metadata.TypeCatalog && e.Type != metadata.TypeDocument {
					continue
				}
				checked++
				if e.Presentation.Description == "" || e.Presentation.GenitivePlural == "" {
					silent = append(silent, e.Key)
				}
			}
			require.NotZero(t, checked)
			require.Empty(t, silent, "set Presentation.GenitivePlural and Description")
		})
	}
}
