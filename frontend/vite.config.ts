import { defineConfig, loadEnv } from 'vite';
export default defineConfig(({mode}) => ({server:{proxy:{'/api':{target:process.env.API_PROXY_TARGET || loadEnv(mode, process.cwd(), '').API_PROXY_TARGET || 'http://localhost:8080',changeOrigin:true}}}}));
