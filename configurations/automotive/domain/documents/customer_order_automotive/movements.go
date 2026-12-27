package customer_order_automotive

import (
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/car_recommendations"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
)

// RecordRecommendations records each suggestion from a working or completed
// order that identifies a vehicle.
func RecordRecommendations(doc *customer_order.CustomerOrder, car CustomerOrderAutomotive, lines []Recommendation, out *accumulation.Movements) {
	if (car.VehicleID == nil && car.VIN == "") || (doc.Status != order_state.InProgress && doc.Status != order_state.Completed) {
		return
	}
	for _, line := range lines {
		record := car_recommendations.Record{
			VIN: car.VIN, RecommendationLineID: line.LineID.String(),
			Description: line.Description, Quantity: line.Quantity, Urgent: line.Urgent,
		}
		if car.VehicleID != nil {
			record.VehicleID = *car.VehicleID
		}
		if line.ItemID != nil {
			record.ItemID = *line.ItemID
		}
		car_recommendations.Register.Record(out, record)
	}
}
