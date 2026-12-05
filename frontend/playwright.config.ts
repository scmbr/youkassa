import {defineConfig} from '@playwright/test';

const baseURL = new URL(process.env.TEST_WIDGET_URL ?? 'http://127.0.0.1:5197');
if (baseURL.protocol !== 'http:' || baseURL.hostname !== '127.0.0.1' || !baseURL.port) {
 throw new Error('TEST_WIDGET_URL must be an HTTP loopback address with an explicit port.');
}

export default defineConfig({
 testMatch: 'widget.spec.ts',
 timeout: 120000,
 workers: 1,
 use: {baseURL: baseURL.origin, channel: process.env.CI ? undefined : 'msedge', headless: true},
 webServer: {
  command: `node node_modules/vite/bin/vite.js --host 127.0.0.1 --port ${baseURL.port} --strictPort`,
  url: baseURL.origin,
  reuseExistingServer: false,
  timeout: 120000,
 },
});
