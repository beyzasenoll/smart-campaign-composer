import vue from '@vitejs/plugin-vue'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  plugins: [vue()],
  server: {
    port: 3000,
    strictPort: true,
    headers: { 'Content-Security-Policy': "frame-ancestors 'none'" }, // as in nginx.conf
    // The browser only talks to the page's own address, so the API needs no CORS rules.
    proxy: { '/readyz': 'http://127.0.0.1:8080', '/api': 'http://127.0.0.1:8080' },
  },
  test: { environment: 'jsdom' },
})
