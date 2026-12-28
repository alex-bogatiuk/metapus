package content_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

// A copy starts a new visit: it takes neither what was measured and found at
// the old one nor the answers of the client.
// Not parallel: composing binds the registers the configuration shares.
func TestVisitDocumentsAreCopiedWithoutTheVisit(t *testing.T) {
	want := map[string][]string{
		"vehicle_inspection": {"basis", "clientName", "mileage", "fuelLevel", "revision", "findings"},
		"repair_request": {"basis", "plannedAt", "dueAt", "estimateVersion", "agreedAmount", "reasons.recommendationId",
			"lines.decision", "lines.refusalReasonId", "lines.unit", "lines.itemKind", "lines.packageId", "lines.workClassId", "lines.normSource", "lines.tariff", "lines.tariffChoice", "lines.timeNorm", "lines.decidedAt", "lines.recommendationId"},
	}
	entities := sdktest.BuildReadRegistry(sdktest.Compose(content.Automotive()))
	for key, fields := range want {
		def, ok := entities.Get(key)
		require.True(t, ok, key)
		var got []string
		for _, field := range def.Fields {
			if field.NoCopy {
				got = append(got, field.Name)
			}
		}
		for _, part := range def.TableParts {
			if part.NoCopy {
				got = append(got, part.Name)
			}
			for _, column := range part.Columns {
				if column.NoCopy {
					got = append(got, part.Name+"."+column.Name)
				}
			}
		}
		require.Equal(t, fields, got, key)
	}
	// Recommendations belong to the visit they were made at.
	for _, key := range []string{"customer_order", "work_order"} {
		def, ok := entities.Get(key)
		require.True(t, ok, key)
		found := false
		for _, part := range def.TableParts {
			found = found || part.Name == "recommendations" && part.NoCopy
		}
		require.True(t, found, key)
	}
}
