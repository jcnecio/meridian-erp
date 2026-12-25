import { defineConfig } from '@playwright/test';

const port = process.env.ERP_PORT || '18080';
const baseURL = `http://127.0.0.1:${port}`;

export default defineConfig({
  testDir: './tests',
  timeout: 30_000,
  expect: { timeout: 5_000 },
  retries: process.env.CI ? 1 : 0,
  use: {
    baseURL,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  webServer: {
    command: `cd ../app && ERP_ADDR=127.0.0.1:${port} ERP_SEED=true ERP_DATA_DIR=/tmp/meridian-e2e-data go run ./cmd/erp`,
    url: `${baseURL}/healthz`,
    reuseExistingServer: !process.env.CI,
    timeout: 120_000,
  },
  projects: [
    { name: 'chromium', use: { browserName: 'chromium' } },
  ],
});
