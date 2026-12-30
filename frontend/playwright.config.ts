import { defineConfig, devices } from '@playwright/test'

const liveEquipment = process.env.EQUIPMENT_LIVE_E2E === '1'
const chosen = process.env.E2E_CONFIGURATION
const configuration = chosen === 'trade' || chosen === 'automotive' ? chosen : 'crypto'
const automotiveSpecs = ['**/client-dossier.spec.ts', '**/interactions.spec.ts', '**/execution.spec.ts', '**/retail.spec.ts', '**/retail-live.spec.ts', '**/marking.spec.ts', '**/invoice-payments.spec.ts', '**/closing-documents.spec.ts', '**/service-appointments.spec.ts', '**/service-reminders.spec.ts', '**/work-order-parts.spec.ts', '**/order-desk.spec.ts', '**/part-pick.spec.ts', '**/part-rules.spec.ts', '**/repair-request.spec.ts', '**/car-recommendations.spec.ts', '**/vehicle-inspection.spec.ts', '**/price-list.spec.ts', '**/vehicle-reception.spec.ts', '**/workshop-stock.spec.ts', '**/f01-finance.spec.ts', '**/s02-characteristics-series.spec.ts']
const tradeSpecs = ['**/interactions.spec.ts', '**/execution.spec.ts', '**/retail.spec.ts', '**/retail-live.spec.ts', '**/marking.spec.ts', '**/invoice-payments.spec.ts', '**/closing-documents.spec.ts', '**/supplier-prices.spec.ts', '**/object-history.spec.ts', '**/object-files.spec.ts', '**/functional-options-basis.spec.ts', '**/document-copy.spec.ts', '**/document-refusal.spec.ts', '**/money-currency-scale.spec.ts', '**/trade-register-reports.spec.ts', '**/table-part-catalog-pick.spec.ts', '**/order-pick-columns.spec.ts', '**/stock-count.spec.ts', '**/item-scan.spec.ts', '**/reference-create.spec.ts', '**/list-views.spec.ts', '**/list-view-menu.spec.ts', '**/trade-dashboard.spec.ts', '**/trade-menu.spec.ts', '**/work-order-supply.spec.ts', '**/workshop-stock.spec.ts', '**/section-panel.spec.ts', '**/resource-scheduling.spec.ts', '**/f01-finance.spec.ts', '**/s02-characteristics-series.spec.ts']
const port = process.env.E2E_FRONTEND_PORT ?? (configuration === 'crypto' ? '3101' : '3000')
const baseURL = liveEquipment ? (process.env.EQUIPMENT_LIVE_UI_URL ?? 'http://127.0.0.1:13681') : `http://localhost:${port}`

export default defineConfig({
  testDir: './tests',
  testMatch: { trade: tradeSpecs, automotive: automotiveSpecs, crypto: undefined }[configuration],
  testIgnore: configuration === 'crypto' ? ['**/unit/**', ...tradeSpecs, ...automotiveSpecs] : '**/unit/**',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 2 : 0,
  workers: process.env.CI ? 1 : undefined,
  reporter: [
    ['html', { outputFolder: 'playwright-report', open: 'never' }],
    ['junit', { outputFile: 'test-results/playwright-junit.xml' }],
  ],
  outputDir: 'test-results/artifacts',
  use: {
    baseURL,
    trace: 'on-first-retry',
    screenshot: 'only-on-failure',
  },
  projects: [
    {
      name: 'chromium',
      use: { ...devices['Desktop Chrome'] },
    },
  ],
  // Start local server before tests if not already running (skipped for external live equipment stand)
  webServer: liveEquipment ? undefined : {
    // Trade and add-on scenarios use their own generated contracts. Other specs use crypto.
    command: configuration === 'crypto'
      ? `node tests/fixtures/subordinate-server.cjs ${port}`
      : `npm run configure -- ${configuration} && npm run dev -- --port ${port}`,
    env: { METAPUS_CONFIGURATION: configuration },
    url: baseURL,
    reuseExistingServer: configuration !== 'crypto' && !process.env.CI,
    gracefulShutdown: configuration === 'crypto' ? { signal: 'SIGTERM', timeout: 5000 } : undefined,
    timeout: 120 * 1000,
  },
})
