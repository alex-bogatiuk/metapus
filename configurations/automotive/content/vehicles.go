package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle_make"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle_model"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle_trim"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/vehicle_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

func registerVehicles(reg *registry.Registry, reminders *ReminderEngine) *registry.AutoCatalog[vehicle.Vehicle, *vehicle.Vehicle] {
	reg.RegisterCatalog(registry.Catalog[vehicle_make.VehicleMake](registry.Presentation{
		Singular: "Марка автомобиля", Plural: "Марки автомобилей", NewLabel: "Новая марка", Genitive: "марку автомобиля",
		GenitivePlural: "марок автомобилей",
		Description:    "В карточке марки можно добавить модели автомобилей.",
	}))
	reg.RegisterCatalog(registry.Catalog[vehicle_model.VehicleModel](registry.Presentation{
		Singular: "Модель автомобиля", Plural: "Модели автомобилей", NewLabel: "Новая модель", Genitive: "модель автомобиля",
		GenitivePlural: "моделей автомобилей",
		Description:    "Модели и поколения автомобилей каждой марки. В карточке модели можно добавить комплектации.",
	}))
	reg.RegisterCatalog(registry.Catalog[vehicle_trim.VehicleTrim](registry.Presentation{
		Singular: "Комплектация", Plural: "Комплектации", NewLabel: "Новая комплектация", Genitive: "комплектацию",
		GenitivePlural: "комплектаций",
		Description:    "Варианты оснащения модели и годы выпуска.",
	}))
	vehicles := registry.Catalog[vehicle.Vehicle](registry.Presentation{
		Singular: "Автомобиль", Plural: "Автомобили", NewLabel: "Новый автомобиль", Genitive: "автомобиль",
		GenitivePlural: "автомобилей",
		Description:    "Ищите по VIN или его окончанию, госномеру, имени или телефону владельца.",
	}).Configure(func(s *domain.CatalogService[*vehicle.Vehicle]) {
		hook := vehicle.BeforeSave(vehicle_repo.Reader{})
		s.Hooks().OnBeforeCreate(hook)
		s.Hooks().OnBeforeUpdate(hook)
		if reminders != nil {
			syncCar := func(ctx context.Context, car *vehicle.Vehicle) error {
				return reminders.SyncVehicle(ctx, car.ID, true, car.ProprietorID)
			}
			s.Hooks().On(domain.TransactionCreate, syncCar)
			s.Hooks().On(domain.TransactionUpdate, syncCar)
			s.Hooks().On(domain.TransactionSetDeletionMark, syncCar)
			s.Hooks().On(domain.TransactionClearDeletionMark, syncCar)
			s.Hooks().On(domain.TransactionDelete, syncCar)
		}
	})
	configureVehicleHistoryAndSearch(reg, vehicles)
	reg.RegisterCatalog(vehicles)
	return vehicles
}
