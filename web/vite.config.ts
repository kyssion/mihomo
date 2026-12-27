import { defineConfig, type ProxyOptions } from 'vite';
import react from '@vitejs/plugin-react';

const target = process.env.MIHOMO_API_TARGET || 'http://127.0.0.1:9090';

const apiPaths = [
  '/version',
  '/configs',
  '/service',
  '/config-sources',
  '/backups',
  '/proxies',
  '/group',
  '/rules',
  '/connections',
  '/providers',
  '/cache',
  '/dns',
  '/storage',
  '/restart',
  '/upgrade',
  '/traffic',
  '/traffic/history',
  '/memory',
  '/overview',
  '/audit',
  '/diagnostics',
  '/logs',
  '/debug',
];

const proxy: Record<string, ProxyOptions> = {};
for (const path of apiPaths) {
  proxy[path] = { target, changeOrigin: true, ws: true };
}

export default defineConfig({
  plugins: [react()],
  base: '/ui/',
  build: {
    outDir: '../hub/route/webui/dist',
    emptyOutDir: true,
    sourcemap: false,
    chunkSizeWarningLimit: 600,
  },
  server: {
    port: 5173,
    strictPort: true,
    proxy,
  },
});
