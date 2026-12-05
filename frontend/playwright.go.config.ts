import {defineConfig} from '@playwright/test';

if (!process.env.SOBERU_MCP_FIXTURE_URL || !process.env.API_PROXY_TARGET) {
  throw new Error('Run npm run test:go with SOBERU_BACKEND_DIR pointing to the Go backend.');
}

export default defineConfig({
  testMatch: process.env.SOBERU_TEST_DATABASE_URL ? 'onboarding.spec.ts' : 'go-integration.spec.ts',
  timeout: 120000,
  workers: 1,
  outputDir: 'test-results/go',
  use: {channel: process.env.CI ? undefined : 'msedge', headless: true, baseURL: 'http://127.0.0.1:5188'},
  webServer: {
    command: 'node node_modules/vite/bin/vite.js --host 127.0.0.1 --port 5188 --strictPort',
    url: 'http://127.0.0.1:5188',
    reuseExistingServer: false,
    timeout: 120000,
  },
});
