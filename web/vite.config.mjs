import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
const proxy = { '/api': { target: 'http://127.0.0.1:18080', changeOrigin: true } }
export default defineConfig({
  plugins: [vue()],
  server: { host: '127.0.0.1', port: 5186, strictPort: true, proxy },
  preview: { port: 4186, proxy },
  build: {
    rollupOptions: {
      output: {
        manualChunks(id) {
          if (!id.includes('node_modules')) return
          if (
            id.includes('/element-plus/es/components/date-picker') ||
            id.includes('/element-plus/es/components/time-picker')
          )
            return 'dates'
          if (id.includes('/qrcode/')) return 'codes'
        },
      },
    },
  },
})
