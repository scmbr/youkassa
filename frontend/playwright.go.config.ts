import {defineConfig} from '@playwright/test';

if (!process.env.SOBERU_MCP_FIXTURE_URL || !process.env.API_PROXY_TARGET) {
  throw new Error('Run npm run test:go with SOBERU_BACKEND_DIR pointing to the Go backend.');
}

const port = process.env.SOBERU_TEST_DATABASE_URL ? 5189 : 5188;
const baseURL = 'http://127.0.0.1:' + port;

export default defineConfig({
  testMatch: process.env.SOBERU_TEST_DATABASE_URL ? 'onboarding.spec.ts' : 'go-integration.spec.ts',
  timeout: 120000,
  workers: 1,
  outputDir: process.env.SOBERU_TEST_DATABASE_URL ? 'test-results/onboarding' : 'test-results/go',
  use: {channel: process.platform === 'win32' ? 'msedge' : undefined, headless: true, baseURL},
  webServer: {
    command: 'node node_modules/vite/bin/vite.js --host 127.0.0.1 --port ' + port + ' --strictPort',
    url: baseURL,
    reuseExistingServer: false,
    timeout: 120000,
  },
});
