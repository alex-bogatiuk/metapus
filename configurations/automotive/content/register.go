package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/item_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/customer_order_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/car_recommendations"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/vehicle_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

// Group is the form group of the add-on's fields of the base's objects.
const Group = "Автобизнес"

// ItemExtension is the add-on's extension of the base's items: the brand and
// the normalized article, kept by the write hook and searched by the list.
var ItemExtension = registry.Extend[item.Item, item_automotive.ItemAutomotive](Name, Group).
	OnWrite(item_automotive.BeforeWrite).
	Search("normalized_article", item_automotive.NormalizeArticle).
	MassEdit("brandId")

// CustomerOrderExtension is the add-on's extension of the base's customer
// orders: the VIN and the mileage of the car the parts are for; the order
// list search finds an order by a prefix of its VIN.
var CustomerOrderExtension = registry.Extend[customer_order.CustomerOrder, customer_order_automotive.CustomerOrderAutomotive](Name, Group).
	OnWrite(customer_order_automotive.BeforeWrite(vehicle_repo.Reader{})).
	Search("vin", vehicle.NormalizeVIN)

// CustomerOrderGoodsExtension records the requested article and fitment on each goods line.
var CustomerOrderGoodsExtension = registry.ExtendPart[customer_order.CustomerOrder, customer_order.GoodsLine, customer_order_automotive.GoodsLineAutomotive](Name, "goods")

// CustomerOrderRecommendations records suggested parts or work for the customer's vehicle.
var CustomerOrderRecommendations = registry.AddPart[customer_order.CustomerOrder, customer_order_automotive.Recommendation](Name, "recommendations", "Рекомендации")

func register(reg *registry.Registry) {
	registerPriceLists(reg)
	registerVehicles(reg)
	registerAutoService(reg)
	registerRoles(reg)
	reg.RegisterExtension(ItemExtension)
	reg.RegisterExtension(CustomerOrderExtension)
	reg.RegisterExtension(CustomerOrderGoodsExtension)
	reg.RegisterExtension(CustomerOrderRecommendations)
	reg.RegisterInformation(car_recommendations.Register)
	reg.RegisterExtension(registry.AddMovements[customer_order.CustomerOrder](Name, registerCustomerOrderMovements).
		Sources(car_recommendations.Register.Key(), map[string][]string{
			"vehicle_id":             {"vehicle_id"},
			"vin":                    {"vin"},
			"recommendation_line_id": {"recommendations.line_id"},
			"item_id":                {"recommendations.item_id"},
			"description":            {"recommendations.description"},
			"quantity":               {"recommendations.quantity"},
			"urgent":                 {"recommendations.urgent"},
		}))
}

func registerCustomerOrderMovements(_ context.Context, doc *customer_order.CustomerOrder, out *accumulation.Movements) error {
	customer_order_automotive.RecordRecommendations(doc, CustomerOrderExtension.Read(doc), CustomerOrderRecommendations.Read(doc), out)
	return nil
}
