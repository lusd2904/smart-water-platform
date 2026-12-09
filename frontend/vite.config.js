import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
export default defineConfig({
  plugins: [react()],
  server: { port: 5173, proxy: { '/api': process.env.SW_API || 'http://localhost:8080' } },
  // 拆包：大依赖单独 chunk，三维引擎仅在孪生页按需加载
  build: {
    chunkSizeWarningLimit: 1200,
    rollupOptions: {
      output: {
        manualChunks(id) {
          if (!id.includes('node_modules')) return
          if (id.includes('echarts') || id.includes('zrender')) return 'echarts'
          if (id.includes('maplibre-gl')) return 'maplibre'
          if (id.includes('leaflet')) return 'leaflet'
          if (id.includes('/three/')) return 'three'
          if (id.includes('react') || id.includes('scheduler')) return 'react'
          return 'vendor'
        },
      },
    },
  },
})
