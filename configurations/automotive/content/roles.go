package content

import (
	"slices"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/department"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand_synonym"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/refusal_reason"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/repair_kind"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/repair_reason"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/service_bay"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle_equipment"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle_make"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle_model"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle_trim"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/work_class"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/work_package"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/workshop"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/price_list_load"
	core "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/price_list"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/supplier_offers"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

// RoleMechanic opens workshop assignments without access to the financial document.
const RoleMechanic = "mechanic"

func registerRoles(reg *registry.Registry) {
	for _, role := range []string{registry.RoleManager, trade.RoleStorekeeper} {
		registry.DeclareRole(reg, registry.Role{Code: role, Grants: []string{"document:container_opening:read", "document:container_opening:create", "document:container_opening:update", "document:container_opening:post", "document:container_opening:unpost"}})
	}
	read := []string{
		"processing:part_pick:run", "processing:part_pick:offers",
		"processing:part_lookup:run", "register:part_crosses:read", "register:part_fitments:read",
		part_brand.Definition.Permission() + ":read", part_brand_synonym.Definition.Permission() + ":read",
		price_list_load.Definition.Permission() + ":read",
	}
	var catalogRead, catalogWrite []string
	for _, perm := range []string{
		work_class.Definition.Permission(), work_package.Definition.Permission(),
		department.Definition.Permission(), workshop.Definition.Permission(), service_bay.Definition.Permission(), repair_kind.Definition.Permission(), repair_reason.Definition.Permission(), refusal_reason.Definition.Permission(), vehicle_equipment.Definition.Permission(),
		vehicle.Definition.Permission(), vehicle_make.Definition.Permission(),
		vehicle_model.Definition.Permission(), vehicle_trim.Definition.Permission(),
	} {
		catalogRead = append(catalogRead, perm+":read")
		catalogWrite = append(catalogWrite, perm+":create", perm+":update")
	}
	registry.DeclareRole(reg, registry.Role{
		Code: registry.RoleManager,
		Grants: slices.Concat(read, catalogRead, catalogWrite, []string{
			"processing:part_pick:transfer", "catalog:organization:read", "catalog:currency:read", "catalog:counterparty:read", "catalog:contract:read",
			"processing:order_desk:run", "processing:order_desk:update_line", "processing:order_desk:refuse",
			"processing:order_desk:reorder", "processing:order_desk:substitute", "processing:order_desk:create_issue", "processing:order_desk:notify_ready",
			"processing:work_substitute:run", "processing:work_substitute:apply",
			"document:repair_request:read", "document:repair_request:create", "document:repair_request:update", "document:repair_request:post", "document:repair_request:unpost", "document:repair_request:delete",
			"document:vehicle_inspection:read", "document:vehicle_inspection:create", "document:vehicle_inspection:update", "document:vehicle_inspection:post", "document:vehicle_inspection:unpost", "document:vehicle_inspection:delete",
			"processing:car_recommendations:run", "processing:car_recommendations:decline", "processing:car_recommendations:restore",
			"processing:estimate_pick:run", "processing:estimate_versions:run", "processing:inspection_revisions:run",
			"register:work_norms:read", "register:work_norms:update", "register:work_tariffs:read", "register:work_tariffs:update",
			"register:maintenance_components:read", "register:maintenance_components:update",
			"processing:repair_reception:run", "processing:repair_reception:accept",
			"processing:vehicle_handover:run", "processing:vehicle_handover:deliver", "processing:work_sheet:run",
			"processing:" + ClientDossier + ":run",
			"processing:" + ClientDossier + ":create_request",
			"processing:" + ClientDossier + ":save_trustee",
			"processing:" + ClientDossier + ":save_vehicle_document",
			"processing:" + ClientDossier + ":save_equipment",
			"processing:" + ClientDossier + ":set_next_service",
			"processing:" + ServiceReminders + ":run",
			"processing:" + ServiceReminders + ":save_rule",
			"processing:" + ServiceReminders + ":sync",
			"processing:" + ServiceReminders + ":complete",
			"processing:" + ServiceReminders + ":cancel",
			"processing:" + ServiceReminders + ":retry",
			"processing:" + ServiceReminders + ":resolve_unknown",
			"processing:" + ServiceReminders + ":set_recommendation_remind",
			"processing:" + ServiceReminders + ":complete_service",
			"report:" + ConversionReport + ":read",
			"report:" + RepeatClientsReport + ":read",
			"report:" + LostClientsReport + ":read",
			"report:" + RefusalReasonsReport + ":read",
			"report:" + TimeInStatesReport + ":read",
		}, appointmentGrants("run", "suggest", "confirm", "monitor", "book", "reschedule", "fit_norm", "cancel", "no_show", "receive", "estimate")),
	})
	registry.DeclareRole(reg, registry.Role{Code: trade.RoleCashier, Grants: []string{"processing:vehicle_handover:run"}})
	registry.DeclareRole(reg, registry.Role{
		Code: RoleMechanic, Name: "Механик", Description: "Рабочий лист по номеру заказ-наряда",
		Grants: []string{
			"processing:work_execution:run", "processing:work_execution:clock", "catalog:resource:read", "processing:work_sheet:run", "catalog:item:read", "catalog:employee:read", "catalog:crew:read",
			"catalog:vehicle:read", "catalog:service_bay:read", "catalog:workshop:read", "catalog:repair_kind:read",
		},
	})
	// The storekeeper issues goods to a place of the car service, prints order labels and picks customer orders.
	registry.DeclareRole(reg, registry.Role{Code: trade.RoleStorekeeper, Grants: []string{
		"processing:order_desk:run", "processing:order_desk:create_issue", "processing:order_desk:notify_ready",
		"processing:work_substitute:run",
		part_brand.Definition.Permission() + ":read",
		department.Definition.Permission() + ":read", workshop.Definition.Permission() + ":read", service_bay.Definition.Permission() + ":read",
	}})
	registry.DeclareRole(reg, registry.Role{Code: registry.RoleAccountant, Grants: slices.Concat(catalogRead, []string{
		"processing:order_desk:run", "processing:work_substitute:run",
		"processing:" + ClientDossier + ":run",
		"document:repair_request:read", "document:vehicle_inspection:read", "processing:car_recommendations:run", "processing:estimate_versions:run", "processing:inspection_revisions:run",
		"report:" + RepeatClientsReport + ":read",
		"report:" + LostClientsReport + ":read",
		"report:" + TimeInStatesReport + ":read",
	}, appointmentGrants("run"))})
	registry.DeclareRole(reg, registry.Role{Code: registry.RoleUser, Grants: []string{part_brand.Definition.Permission() + ":read"}})
	registry.DeclareRole(reg, registry.Role{
		Code: trade.RolePurchaser,
		Grants: slices.Concat(read, []string{
			"processing:order_desk:run", "processing:order_desk:update_line", "processing:order_desk:refuse", "processing:order_desk:reorder",
			"catalog:vehicle_make:read", "catalog:vehicle_model:read", "catalog:vehicle_trim:read",
			"processing:load_part_rules:run", "processing:load_part_rules:load",
			"register:part_crosses:update", "register:part_fitments:update",
			"register:part_markups:read", "register:part_markups:update",
			part_brand.Definition.Permission() + ":create", part_brand.Definition.Permission() + ":update",
			part_brand_synonym.Definition.Permission() + ":create", part_brand_synonym.Definition.Permission() + ":update",
			"processing:" + core.Key + ":run", "register:" + supplier_offers.Register.Key() + ":read",
			item.Definition.Permission() + ":read", "catalog:counterparty:read", "catalog:currency:read",
		}),
	})
}

// appointmentGrants are the commands of «Запись в сервис».
func appointmentGrants(commands ...string) []string {
	grants := make([]string, len(commands))
	for i, command := range commands {
		grants[i] = "processing:" + ServiceAppointments + ":" + command
	}
	return grants
}
