import { defineConfig, devices } from '@playwright/test'

const configuration = process.env.E2E_CONFIGURATION === 'trade' ? 'trade' : 'crypto'
const tradeBasisSpec = '**/functional-options-basis.spec.ts'
const port = process.env.E2E_FRONTEND_PORT ?? (configuration === 'crypto' ? '3101' : '3000')
const baseURL = `http://localhost:${port}`

export default defineConfig({
  testDir: './tests',
  testMatch: configuration === 'trade' ? tradeBasisSpec : undefined,
  testIgnore: configuration === 'crypto' ? ['**/unit/**', tradeBasisSpec] : '**/unit/**',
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
  // Start local server before tests if not already running
  webServer: {
    // The basis scenario uses the generated trade contract. Other specs use crypto.
    command: configuration === 'crypto'
      ? `node tests/fixtures/subordinate-server.cjs ${port}`
      : `npm run configure -- trade && npm run dev -- --port ${port}`,
    env: { METAPUS_CONFIGURATION: configuration },
    url: baseURL,
    reuseExistingServer: configuration === 'trade' && !process.env.CI,
    gracefulShutdown: configuration === 'crypto' ? { signal: 'SIGTERM', timeout: 5000 } : undefined,
    timeout: 120 * 1000,
  },
})
