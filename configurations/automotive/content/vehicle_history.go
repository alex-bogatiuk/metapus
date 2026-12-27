package content

import (
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/vehicle_history"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

func configureVehicleHistoryAndSearch(reg *registry.Registry, vehicles *registry.AutoCatalog[vehicle.Vehicle, *vehicle.Vehicle]) {
	reg.RegisterInformation(vehicle_history.Register)
	vehicles.Configure(func(service *domain.CatalogService[*vehicle.Vehicle]) {
		service.Hooks().On(domain.TransactionCreate, vehicle_history.Capture)
		service.Hooks().On(domain.TransactionUpdate, vehicle_history.Capture)
	})
	vehicles.Search(registry.SearchFields{
		SearchCols: []string{"name", "code", "vin", "plate"}, TitleCol: "name", SubtitleCol: "code",
	})
	vehicles.ListSearch(
		registry.ListSearchField{Path: "vin", Normalize: vehicle.NormalizeVIN},
		registry.ListSearchField{Path: "plate", Normalize: vehicle.NormalizePlate},
		registry.ListSearchField{Path: "proprietor_id.name"},
		registry.ListSearchField{Path: "proprietor_id.full_name"},
		registry.ListSearchField{Path: "proprietor_id.phone", DigitsOnly: true},
	)
}
