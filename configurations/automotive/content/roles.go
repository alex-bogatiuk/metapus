package content

import (
	"slices"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand_synonym"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/price_list_load"
	core "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/price_list"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/supplier_offers"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

// RolePurchaser works with suppliers' price lists and brands.
const RolePurchaser = "purchaser"

func registerRoles(reg *registry.Registry) {
	read := []string{
		part_brand.Definition.Permission() + ":read", part_brand_synonym.Definition.Permission() + ":read",
		price_list_load.Definition.Permission() + ":read",
	}
	registry.DeclareRole(reg, registry.Role{Code: registry.RoleManager, Grants: read})
	registry.DeclareRole(reg, registry.Role{Code: registry.RoleUser, Grants: []string{part_brand.Definition.Permission() + ":read"}})
	registry.DeclareRole(reg, registry.Role{
		Code: RolePurchaser, Name: "Закупщик", Description: "Прайсы поставщиков и бренды запчастей",
		Grants: slices.Concat(read, []string{
			part_brand.Definition.Permission() + ":create", part_brand.Definition.Permission() + ":update",
			part_brand_synonym.Definition.Permission() + ":create", part_brand_synonym.Definition.Permission() + ":update",
			"processing:" + core.Key + ":run", "register:" + supplier_offers.Register.Key() + ":read",
			item.Definition.Permission() + ":read", "catalog:counterparty:read", "catalog:currency:read",
		}),
	})
}
