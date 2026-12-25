import { defineConfig } from 'vite'
import uni from '@dcloudio/vite-plugin-uni'
export default defineConfig({
  base: process.env.VITE_H5_BASE || '/',
  plugins: [uni()],
  server: { port: 5187, strictPort: true, proxy: { '/api': 'http://127.0.0.1:18080' } },
})
