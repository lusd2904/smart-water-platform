import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
export default defineConfig({
  plugins: [react()],
  // dev 下 maplibre-gl 不走依赖预构建，否则其 worker 加载失败
  optimizeDeps: { exclude: ['maplibre-gl'] },
  server: { port: 5173, proxy: { '/api': process.env.SW_API || 'http://localhost:8080' } },
  // 拆包：大依赖单独 chunk，三维引擎仅在孪生页按需加载
  build: {
    chunkSizeWarningLimit: 1200,
    rollupOptions: {
      output: {
        // maplibre worker（.mjs）作为静态资源产出时改用 .js 后缀：nginx 未映射 .mjs 的 MIME，而模块 worker 要求 JS MIME
        assetFileNames: a => /\.mjs$/.test((a.names && a.names[0]) || a.name || '') ? 'assets/[name]-[hash].js' : 'assets/[name]-[hash][extname]',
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
