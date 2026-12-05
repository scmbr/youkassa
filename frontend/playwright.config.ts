import {defineConfig} from '@playwright/test';
export default defineConfig({testMatch:'widget.spec.ts',timeout:120000,workers:1,use:{channel:process.env.CI ? undefined : 'msedge',headless:true},webServer:{command:'npm run dev',url:'http://localhost:5173',reuseExistingServer:true,timeout:120000}});
