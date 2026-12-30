import { test, expect } from "@playwright/test"
import {
  SERIES_TRACE_KEY,
  availableResultSchema,
  documentBatchesResultSchema,
  formatQty,
  traceResultSchema,
} from "../../configuration/trade/lib/series-trace"

test("formatQty trims trailing zeros cleanly", () => {
  expect(SERIES_TRACE_KEY).toBe("series_trace")
  expect(formatQty(10)).toBe("10")
  expect(formatQty(12.5)).toBe("12,5")
  expect(formatQty(0.125)).toBe("0,125")
})

test("traceResultSchema parses full batch trace payload", () => {
  const parsed = traceResultSchema.parse({
    series: {
      id: "01960000-0000-7000-8000-000000000001",
      code: "SR-000001",
      name: "001",
      itemId: "01960000-0000-7000-8000-000000000002",
      itemName: "Шина летняя",
      characteristicId: "01960000-0000-7000-8000-000000000003",
      characteristicName: "205/55 R16",
      serialNumber: false,
      productionDate: "2026-01-15",
      expiryDate: "2030-01-15",
      originDocument: {
        type: "GoodsReceipt",
        id: "01960000-0000-7000-8000-000000000004",
        name: "ПН-2026-00001",
        url: "/documents/goods-receipt/01960000-0000-7000-8000-000000000004",
      },
    },
    totalStock: 3,
    totalWorkshop: 0,
    warehouses: [
      {
        organizationId: "01960000-0000-7000-8000-000000000005",
        organizationName: "ООО Торг",
        warehouseId: "01960000-0000-7000-8000-000000000006",
        warehouseName: "Основной склад",
        quantity: 3,
      },
    ],
    bins: [],
    workshop: [],
    history: [
      {
        period: "2026-02-01T10:00:00Z",
        register: "stock",
        registerLabel: "Склад",
        recordType: "receipt",
        document: {
          type: "GoodsReceipt",
          id: "01960000-0000-7000-8000-000000000004",
          name: "ПН-2026-00001",
          url: "/documents/goods-receipt/01960000-0000-7000-8000-000000000004",
        },
        organizationId: "01960000-0000-7000-8000-000000000005",
        warehouseId: "01960000-0000-7000-8000-000000000006",
        warehouseName: "Основной склад",
        delta: 10,
        stockBalance: 10,
        workshopBalance: 0,
      },
    ],
  })
  expect(parsed.totalStock).toBe(3)
  expect(parsed.history).toHaveLength(1)
  expect(parsed.series.originDocument?.name).toBe("ПН-2026-00001")
})

test("availableResultSchema and documentBatchesResultSchema parse payloads", () => {
  const avail = availableResultSchema.parse({
    organizationId: "01960000-0000-7000-8000-000000000005",
    warehouseId: "01960000-0000-7000-8000-000000000006",
    itemId: "01960000-0000-7000-8000-000000000002",
    itemName: "Шина летняя",
    useCharacteristics: true,
    useSeries: true,
    serialNumbers: false,
    useBins: false,
    totalFree: 25,
    totalReserved: 0,
    rows: [
      {
        characteristicId: "01960000-0000-7000-8000-000000000003",
        characteristicName: "205/55 R16",
        seriesId: "01960000-0000-7000-8000-000000000001",
        seriesName: "001",
        freeQty: 10,
        reservedQty: 0,
        totalAvailable: 10,
      },
    ],
  })
  expect(avail.rows[0].totalAvailable).toBe(10)

  const docBatches = documentBatchesResultSchema.parse({
    document: {
      type: "GoodsIssue",
      id: "01960000-0000-7000-8000-000000000007",
      name: "РН-2026-00001",
      url: "/documents/goods-issue/01960000-0000-7000-8000-000000000007",
    },
    batches: [
      {
        seriesId: "01960000-0000-7000-8000-000000000001",
        code: "SR-000001",
        name: "001",
        itemId: "01960000-0000-7000-8000-000000000002",
        itemName: "Шина летняя",
        serialNumber: false,
        movedQty: -10,
        remainingStock: 0,
        remainingWorkshop: 0,
      },
    ],
  })
  expect(docBatches.batches[0].movedQty).toBe(-10)
})
