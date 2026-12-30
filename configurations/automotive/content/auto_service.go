package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/department"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/repair_kind"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/service_bay"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/work_class"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/work_package"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/workshop"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/work_order_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/maintenance"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/appointment_repo"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/parts_repo"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/vehicle_repo"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

var AutoService = registry.NewOption("auto_service", "Автосервис", registry.OptionDependsOn(trade.WorkOrders), registry.OptionCanDisable(func(ctx context.Context) error {
	if err := vehicle_repo.CanDisableService(ctx); err != nil {
		return err
	}
	return appointment_repo.CanDisableService(ctx)
}))

// WorkOrderGoodsExtension records requested article, fitment check and origin
// line code on work-order goods lines.
var WorkOrderGoodsExtension = registry.ExtendPart[work_order.WorkOrder, work_order.GoodsLine, work_order_automotive.GoodsLineAutomotive](Name, "goods")

// WorkOrderMaterialsExtension records requested article, fitment check and
// origin line code on work-order included material lines.
var WorkOrderMaterialsExtension = registry.ExtendPart[work_order.WorkOrder, work_order.MaterialLine, work_order_automotive.MaterialLineAutomotive](Name, "materials")

func registerAutoService(reg *registry.Registry, reminders *ReminderEngine) (func(*work_order.WorkOrder) work_order_automotive.Reception, *requestDocuments) {
	registry.DeclareOption(reg, AutoService)
	reg.RegisterCatalog(registry.Catalog[work_class.WorkClass](registry.Presentation{
		Singular: "Класс работ", Plural: "Классы работ", NewLabel: "Новый класс работ", Genitive: "класс работ", GenitivePlural: "классов работ", Description: "Объедините работы с общим тарифом нормо-часа.",
	}).Option(AutoService))
	reg.RegisterCatalog(registry.Catalog[work_package.WorkPackage](registry.Presentation{
		Singular: "Пакет ТО", Plural: "Пакеты ТО", NewLabel: "Новый пакет ТО", Genitive: "пакет ТО", GenitivePlural: "пакетов ТО", Description: "Укажите причину для автоматического подбора. Добавьте работы и детали в «Состав ТО и сопутствующие позиции».",
	}).Option(AutoService))
	hold := registry.HoldOption(reg, AutoService)
	reg.RegisterInformation(maintenanceRules{maintenance.Norms, hold})
	reg.RegisterInformation(maintenanceRules{maintenance.Tariffs, hold})
	reg.RegisterInformation(maintenanceRules{maintenance.Components, hold})
	reg.RegisterCatalog(registry.Catalog[department.Department](registry.Presentation{
		Singular: "Подразделение", Plural: "Подразделения", NewLabel: "Новое подразделение", Genitive: "подразделение", GenitivePlural: "подразделений",
		Description: "Подразделения сервиса и их цеха.",
	}).Option(AutoService))
	reg.RegisterCatalog(registry.Catalog[workshop.Workshop](registry.Presentation{
		Singular: "Цех", Plural: "Цеха", NewLabel: "Новый цех", Genitive: "цех", GenitivePlural: "цехов",
		Description: "Цеха подразделения и посты обслуживания.",
	}).Option(AutoService))
	reg.RegisterCatalog(registry.Catalog[service_bay.ServiceBay](registry.Presentation{
		Singular: "Пост", Plural: "Посты", NewLabel: "Новый пост", Genitive: "пост", GenitivePlural: "постов",
		Description: "Места обслуживания автомобилей в цехе.",
	}).Option(AutoService))
	reg.RegisterCatalog(registry.Catalog[repair_kind.RepairKind](registry.Presentation{
		Singular: "Вид ремонта", Plural: "Виды ремонта", NewLabel: "Новый вид ремонта", Genitive: "вид ремонта", GenitivePlural: "видов ремонта",
		Description: "Для экспресс-услуг можно назначить контрагента по умолчанию.",
	}).Option(AutoService).Configure(func(s *domain.CatalogService[*repair_kind.RepairKind]) {
		s.Hooks().OnBeforeCreate(vehicle_repo.CheckWalkInCustomer)
		s.Hooks().OnBeforeUpdate(vehicle_repo.CheckWalkInCustomer)
	}))

	visit := registry.Extend[work_order.WorkOrder, work_order_automotive.Reception](Name, "Приёмка").
		OnWrite(work_order_automotive.ProtectHandover(vehicle_repo.Reader{})).
		OnWrite(work_order_automotive.KeepAgreed(vehicle_repo.Reader{})).
		OnWrite(work_order_automotive.BeforeWrite(vehicle_repo.Reader{}, registry.HoldOption(reg, AutoService)))
	visit.On(domain.TransactionUpdate, func(ctx context.Context, o *work_order.WorkOrder) error {
		return parts_repo.PruneWorkOrderSources(ctx, o.ID)
	})
	visit.On(domain.TransactionPost, checkWorkOrderMargin)
	syncRecommendations(func(event domain.HookEvent, sync func(context.Context, *work_order.WorkOrder) error) {
		visit.On(event, sync)
	}, work_order.Definition.Name)
	if reminders != nil {
		syncWO := func(ctx context.Context, o *work_order.WorkOrder) error {
			rec := visit.Read(o)
			return reminders.OnWorkOrderChanged(ctx, o, rec.VehicleID, rec.Mileage)
		}
		for _, ev := range []domain.HookEvent{
			domain.TransactionCreate, domain.TransactionUpdate,
			domain.TransactionPost, domain.TransactionUnpost,
			domain.TransactionSetDeletionMark, domain.TransactionClearDeletionMark,
			domain.TransactionDelete,
		} {
			visit.On(ev, syncWO)
		}
	}
	reg.RegisterExtension(visit)
	reg.RegisterExtension(WorkOrderGoodsExtension)
	reg.RegisterExtension(WorkOrderMaterialsExtension)
	reg.RegisterExtension(WorkOrderRecommendations)
	registerWorkshopPlaces(reg, visit.Read)
	registerServiceDesk(reg, visit.Read)
	repairDocs, accept := registerRepairRequests(reg, visit.Of, reminders)
	registerInspections(reg, visit.Read)
	registerAppointments(reg, repairDocs, accept, visit.Of, reminders)
	return visit.Read, repairDocs
}
