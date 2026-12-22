package v1

import (
	"fmt"
	"testing"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

func BenchmarkAutoProjection(b *testing.B) {
	shape := autoShapeFor[autoRoute]()
	vehicle := id.New()
	tables := map[string]string{"carrier": "vehicles"}
	refs := postgres.ResolvedRefs{"vehicles": {vehicle.String(): {ID: vehicle.String(), Name: "Vehicle"}}}
	for _, count := range []int{100, 500} {
		rows := make([]*autoRoute, count)
		for i := range rows {
			rows[i] = &autoRoute{Catalog: entity.NewCatalog("R-1", "Route"), VehicleID: vehicle}
		}
		for _, path := range []string{"full", "list"} {
			b.Run(fmt.Sprintf("%s/%d", path, count), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					for _, row := range rows {
						if path == "full" {
							shape.response(row, tables, refs)
						} else {
							shape.listRowResponse(row, tables, refs, nil)
						}
					}
				}
			})
		}
	}
}
