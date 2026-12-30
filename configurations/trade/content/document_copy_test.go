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
		"work_order":          {"costCurrencyId", "responsibleId", "stateId", "status", "workshopStock", "startedAt", "completedAt", "closedAt", "supplyOrderId", "appliedAdvance", "works.itemKind", "works.timeNorm", "works.coefficient", "works.unit", "goods.code", "goods.markingCodes", "goods.unit", "goods.orderLine", "goods.supplied", "goods.reserve", "materials.code", "materials.markingCodes", "materials.orderLine", "materials.supplied", "materials.reserve", "performers"},
		"customer_order":      {"workOrderId", "stateId", "status", "goods.code", "goods.itemKind", "goods.unit", "goods.timeNorm", "goods.cancelled", "goods.released", "goods.workOrderLine"},
		"goods_issue":         {"customerOrderId", "dueDate", "allocationMode", "goods.markingCodes", "goods.itemKind", "goods.unit", "goods.timeNorm", "goods.reserve", "goods.orderLine", "prepayment"},
		"goods_receipt":       {"dueDate", "allocationMode", "goods.markingCodes", "goods.packages", "goods.packageRatio", "goods.customerOrderId", "goods.supplierOrderId", "goods.supplierOrderLine", "goods.placedOrderId", "prepayment"},
		"supplier_order":      {"basis", "expectedDate", "status", "goods.code", "goods.packages", "goods.packageRatio", "goods.price", "goods.priceOrigin", "goods.refreshPrice", "goods.amount", "goods.customerOrderId", "goods.refused", "goods.cancelled"},
		"stock_count":         {"byBins", "byCharacteristics", "bySeries", "goods.book", "goods.actual", "goods.difference"},
		"bin_transfer":        {"goods.markingCodes"},
		"stock_transfer":      {"goods.markingCodes"},
		"workshop_issue":      {"recipientId", "goods.markingCodes"},
		"workshop_return":     {"returnedById", "goods.markingCodes"},
		"stock_write_off":     {"basis", "goods.markingCodes"},
		"stock_surplus":       {"basis", "goods.markingCodes"},
		"cash_receipt":        {"basis", "allocationMode", "allocation"},
		"cash_payment":        {"basis", "allocationMode", "allocation"},
		"payment_invoice":     {"basis"},
		"bank_receipt":        {"basis", "allocationMode", "allocation"},
		"bank_payment":        {"basis", "allocationMode", "allocation"},
		"money_transfer":      nil,
		"retail_shift":        {"status", "openedAt", "closedAt", "openingCash", "closingCash", "salesCash", "salesCard", "salesSbp", "returnsCash", "returnsCard", "returnsSbp", "workOrderCash", "workOrderCard", "workOrderSbp", "workOrderRefundCash", "workOrderRefundCard", "workOrderRefundSbp", "cashIn", "cashOut", "totalCash", "totalCard", "totalSbp", "totalAmount", "receiptCount"},
		"sales_return":        {"debtAmount", "refundAmount", "goods.markingCodes"},
		"purchase_return":     {"debtAmount", "refundAmount", "goods.markingCodes"},
		"sales_correction":    {"debtAmount", "refundAmount", "goods.markingCodes", "goods.oldQuantity", "goods.oldPrice", "goods.oldAmount", "goods.oldVatRateId", "goods.oldVatAmount", "goods.oldTotal"},
		"purchase_correction": {"debtAmount", "refundAmount", "goods.markingCodes", "goods.oldQuantity", "goods.oldPrice", "goods.oldAmount", "goods.oldVatRateId", "goods.oldVatAmount", "goods.oldTotal"},
		"retail_receipt":      {"basis", "originalReceiptId", "workOrderId", "settlementKind", "cashAmount", "cardAmount", "sbpAmount", "goods.markingCodes", "goods.itemKind", "goods.unit"},
		"tax_invoice":         {"basis", "revisionNo", "correctionDate", "correctionReason", "sourceHash", "edoStatus", "lines"},
		"tax_correction":      {"basis", "taxInvoiceId", "previousCorrectionId", "revisionNo", "correctionDate", "correctionReason", "sourceHash", "edoStatus", "lines"},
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
