import { defineConfig } from 'vite';
import vue from '@vitejs/plugin-vue';
import { resolve } from 'path';
import Components from 'unplugin-vue-components/vite';
import { PrimeVueResolver } from '@primevue/auto-import-resolver';
import { visualizer } from 'rollup-plugin-visualizer';
import { createRequire } from 'module';

const require = createRequire(import.meta.url);
const { getAppVersion } = require('./scripts/get-version.cjs');
const appVersion = process.env.APP_VERSION || getAppVersion();

// Dev-server hosts: localhost, any *.local mDNS name and IP addresses (always allowed by Vite),
// plus a comma-separated NODEHERDER_DEV_ALLOWED_HOSTS. Accepting every Host header allowed DNS
// rebinding against the dev server; the server still listens on all interfaces for LAN testing.
const devAllowedHosts = [
  'localhost',
  '.local',
  ...(process.env.NODEHERDER_DEV_ALLOWED_HOSTS ?? '').split(',').map((host) => host.trim()).filter(Boolean),
];

export default defineConfig(() => ({
  plugins: [
    vue(),
    Components({
      resolvers: [PrimeVueResolver()],
    }),
    ...(process.env.ANALYZE
      ? [
        visualizer({
          filename: 'bundle-report.html',
          gzipSize: true,
          brotliSize: true,
          template: 'treemap',
        }),
      ]
      : []),
  ],
  define: {
    __APP_VERSION__: JSON.stringify(appVersion),
  },
  /*
   * The browser suite runs against a production-mode bundle (see playwright.config.ts), so the
   * dev server's dependency optimizer is not involved and no route warm-up is needed. The dev
   * server remains available for debugging through E2E_DEV_SERVER=1.
   */
  server: {
    port: 4100,
    host: '0.0.0.0',
    allowedHosts: devAllowedHosts,
  },
  preview: {
    port: 9080,
  },
  resolve: {
    alias: {
      '@': resolve(__dirname, './src'),
    },
  },
}));
