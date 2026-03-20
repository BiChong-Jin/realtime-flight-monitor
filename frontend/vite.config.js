import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: 'http://localhost:8080',
        changeOrigin: true,
      },
      '/ws': {
        target: 'ws://localhost:8080',
        ws: true,          // critical: enables WebSocket proxying
        changeOrigin: true,
        configure: (proxy) => {
          // Suppress ECONNRESET logs – these fire normally when the browser
          // closes the WebSocket tab or refreshes the page.
          proxy.on('error', (err) => {
            if (err.code !== 'ECONNRESET') console.error('[ws proxy]', err)
          })
        },
      },
    },
  },
})
