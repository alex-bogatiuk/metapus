package content_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

// Every document users enter can be copied, and a copy takes neither the state
// of an order nor the order an invoice belongs to. A field added to a document
// that ties it to its source belongs in this list.
// Not parallel: composing binds the registers the configuration shares.
func TestDocumentsAreCopiedWithoutWhatBelongsToTheirSource(t *testing.T) {
	want := map[string][]string{
		"work_order":      {"costCurrencyId", "responsibleId", "stateId", "status", "workshopStock", "startedAt", "completedAt", "closedAt", "supplyOrderId", "appliedAdvance", "works.itemKind", "works.timeNorm", "works.coefficient", "works.unit", "goods.code", "goods.unit", "goods.orderLine", "goods.supplied", "goods.reserve", "materials.code", "materials.orderLine", "materials.supplied", "materials.reserve", "performers"},
		"customer_order":  {"workOrderId", "stateId", "status", "goods.code", "goods.itemKind", "goods.unit", "goods.timeNorm", "goods.cancelled", "goods.released", "goods.workOrderLine"},
		"goods_issue":     {"customerOrderId", "dueDate", "allocationMode", "goods.itemKind", "goods.unit", "goods.timeNorm", "goods.reserve", "goods.orderLine", "prepayment"},
		"goods_receipt":   {"dueDate", "allocationMode", "goods.packages", "goods.packageRatio", "goods.customerOrderId", "goods.supplierOrderId", "goods.supplierOrderLine", "goods.placedOrderId", "prepayment"},
		"supplier_order":  {"basis", "expectedDate", "status", "goods.code", "goods.packages", "goods.packageRatio", "goods.price", "goods.priceOrigin", "goods.refreshPrice", "goods.amount", "goods.customerOrderId", "goods.refused", "goods.cancelled"},
		"stock_count":     {"byBins", "goods.book", "goods.actual", "goods.difference"},
		"workshop_issue":  {"recipientId"},
		"workshop_return": {"returnedById"},
		"stock_write_off": {"basis"},
		"stock_surplus":   {"basis"},
		"cash_receipt":    {"basis", "allocationMode", "allocation"},
		"cash_payment":    {"basis", "allocationMode", "allocation"},
		"bank_receipt":    {"basis", "allocationMode", "allocation"},
		"bank_payment":    {"basis", "allocationMode", "allocation"},
	}
	reg := sdktest.Compose(content.Trade())
	entities := sdktest.BuildReadRegistry(reg)
	for _, document := range reg.Documents() {
		key := document.EntityDefinition().Key
		def, ok := entities.Get(key)
		require.True(t, ok, key)
		require.True(t, document.(v1.DocumentCapabilitiesProvider).DocumentCapabilities().Copy, key)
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
		require.Equal(t, want[key], got, key)
	}
}
