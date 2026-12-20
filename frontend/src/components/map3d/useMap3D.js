// useMap3D：创建 / 销毁 MapLibre 地图（maplibre-gl 与其 CSS 均动态 import，不进主包）。
// 每个页面只保留一个 WebGL 上下文：卸载时 map.remove()。
import { useCallback, useEffect, useRef, useState } from 'react'
import { TILE_URL } from '../../api'
import { measureMapSafePadding, observeMapSafeControls } from './safePopup'

export const SUZHOU_LNGLAT = [120.66, 31.3]
export const DEFAULT_PITCH = 50
export const DEFAULT_BEARING = -15
export const MAX_PITCH = 65

let mlPromise = null
// 按需加载 maplibre-gl 及样式；多处调用共享同一个 Promise
export function loadMapLibre() {
  if (!mlPromise) mlPromise = Promise.all([import('maplibre-gl'), import('maplibre-gl/dist/maplibre-gl-worker.mjs?url'), import('maplibre-gl/dist/maplibre-gl.css')]).then(([m, w]) => {
    const ml = m.default || m
    // maplibre 6 默认按 import.meta.url 找同目录的 maplibre-gl-worker.mjs，打包后该文件不存在；显式指定 vite 产出的 worker 地址
    ;(m.setWorkerUrl || ml.setWorkerUrl)?.(w.default)
    return ml
  }).catch(e => { mlPromise = null; throw e })
  return mlPromise
}

// 低端 GPU：WebGL renderer 字符串含 swiftshader / llvmpipe
export function isLowEndRenderer(gl) {
  try {
    const ext = gl.getExtension('WEBGL_debug_renderer_info')
    const r = String(ext ? gl.getParameter(ext.UNMASKED_RENDERER_WEBGL) : gl.getParameter(gl.RENDERER))
    return /swiftshader|llvmpipe/i.test(r)
  } catch { return false }
}

// 暗色底图：raster 调色（invert + hue-rotate 185° + brightness .8 + saturate .55 + contrast .95），只作用于底图，不影响矢量图层
export const DARK_RASTER = { 'raster-brightness-min': 0.8, 'raster-brightness-max': 0, 'raster-hue-rotate': 185, 'raster-saturation': -0.45, 'raster-contrast': -0.05 }

export function rasterStyle({ dark = true } = {}) {
  return {
    version: 8,
    sources: { base: { type: 'raster', tiles: [TILE_URL()], tileSize: 256, maxzoom: 18 } },
    layers: [
      { id: 'bg', type: 'background', paint: { 'background-color': '#021028' } },
      { id: 'basemap', type: 'raster', source: 'base', paint: { 'raster-fade-duration': 0, ...(dark ? DARK_RASTER : {}) } },
    ],
  }
}

/**
 * useMap3D(opts) → { ref, map, ml, ready, mode, setMode, lowEnd, bbox, flyTo, fitPoints }
 * opts:
 *   center [lng,lat]  zoom  pitch(默认 50)  bearing(默认 -15)  minZoom(9) maxZoom(18)
 *   tiles(true)      是否加栅格底图
 *   dark(true)       底图暗色调色（等效旧版 .map-dark 滤镜）
 *   mode '3d'|'2d'    初始模式；2D 即 pitch 0、bearing 0
 *   onReady(map, ml)  样式加载完成后回调（一次）；在这里 addLayer
 *   moveDebounce(300) 视窗变化防抖毫秒，bbox 与 onViewport 使用
 *   onViewport(bbox)  防抖后的视窗回调 bbox={w,s,e,n,z}
 * 低端 GPU（renderer 含 swiftshader/llvmpipe，或持续帧时 >33ms）自动：pitch 0、关闭动画（lowEnd=true）。
 */
export function useMap3D({ center = SUZHOU_LNGLAT, zoom = 10, pitch = DEFAULT_PITCH, bearing = DEFAULT_BEARING, minZoom = 9, maxZoom = 18, tiles = true,
  mode: mode0 = '3d', dark = true, onReady, moveDebounce = 300, onViewport } = {}) {
  const ref = useRef()
  const [map, setMap] = useState(null)
  const [ml, setMl] = useState(null)
  const [ready, setReady] = useState(false)
  const [mode, setModeState] = useState(mode0)
  const [lowEnd, setLowEnd] = useState(false)
  const [bbox, setBbox] = useState(null)
  const cb = useRef({}); cb.current = { onReady, onViewport }
  const lowRef = useRef(false)

  useEffect(() => {
    let m, dead = false, ro, stopSafeControls, timer, probe = 0
    loadMapLibre().then(maplibre => {
      if (dead || !ref.current) return
      m = new maplibre.Map({
        container: ref.current, style: tiles ? rasterStyle({ dark }) : { version: 8, sources: {}, layers: [{ id: 'bg', type: 'background', paint: { 'background-color': '#021028' } }] },
        center, zoom, minZoom, maxZoom, maxPitch: MAX_PITCH,
        pitch: mode0 === '3d' ? pitch : 0, bearing: mode0 === '3d' ? bearing : 0,
        fadeDuration: 0, attributionControl: false, antialias: false, maxTileCacheSize: 80,
        transformRequest: url => (url.startsWith('/api/') || url.includes('/api/tiles/')) ? { url, credentials: 'same-origin' } : { url },
      })
      m.addControl(new maplibre.NavigationControl({ visualizePitch: true }), 'bottom-right')
      stopSafeControls = observeMapSafeControls(m, ref.current)
      setMl(maplibre)
      const emit = () => {
        const b = m.getBounds(), v = { w: b.getWest(), s: b.getSouth(), e: b.getEast(), n: b.getNorth(), z: m.getZoom() }
        setBbox(v); cb.current.onViewport?.(v)
      }
      m.on('moveend', () => { clearTimeout(timer); timer = setTimeout(emit, moveDebounce) })
      m.once('load', () => {
        if (dead) return
        if (isLowEndRenderer(m.painter?.context?.gl || m.getCanvas().getContext('webgl2') || m.getCanvas().getContext('webgl'))) degrade(m)
        else probeFrames(m)
        setReady(true); cb.current.onReady?.(m, maplibre); emit()
      })
      setMap(m)
      // ScreenFit 缩放后容器 CSS 尺寸不变；仍监听尺寸变化
      ro = new ResizeObserver(() => m.resize()); ro.observe(ref.current)
    })
    // 持续帧时检测：连续 90 帧平均 >33ms 视为低端
    function probeFrames(map) {
      let n = 0, sum = 0, last = performance.now()
      const f = t => {
        if (dead) return
        if (document.hidden) { last = t; probe = requestAnimationFrame(f); return }
        sum += t - last; last = t; n++
        if (n >= 90) { if (sum / n > 33) degrade(map); return }
        probe = requestAnimationFrame(f)
      }
      probe = requestAnimationFrame(f)
    }
    function degrade(map) {
      if (lowRef.current) return
      lowRef.current = true; setLowEnd(true); setModeState('2d')
      map.setMaxPitch(0); map.jumpTo({ pitch: 0, bearing: 0 })
    }
    return () => { dead = true; cancelAnimationFrame(probe); clearTimeout(timer); ro?.disconnect(); stopSafeControls?.(); m?.remove(); setMap(null); setReady(false) }
    // eslint-disable-next-line
  }, [])

  const setMode = useCallback(next => {
    if (!map || (lowRef.current && next === '3d')) return
    setModeState(next)
    map.setMaxPitch(next === '3d' ? MAX_PITCH : 0)
    map.easeTo({ pitch: next === '3d' ? pitch : 0, bearing: next === '3d' ? bearing : 0, duration: lowRef.current ? 0 : 600 })
  }, [map, pitch, bearing])

  const flyTo = useCallback((lngLat, z, extraOpts = {}) => map?.[lowRef.current ? 'jumpTo' : 'easeTo']({
    center: lngLat, zoom: z ?? Math.max(map.getZoom(), 12), padding: measureMapSafePadding(ref.current),
    retainPadding: false, ...(lowRef.current ? {} : { duration: 700 }), ...extraOpts,
  }), [map])

  // pts: [[lng,lat],...]；padding 默认让开左右 410 浮层、顶部 KPI、底部 AI 提问条（与 drainage fitStage 同值）
  const fitPoints = useCallback((pts, extraOpts = {}) => {
    const { pad, maxZoom: mz = 15, ...fitOpts } = extraOpts
    const ok = (pts || []).filter(p => p && p[0] && p[1])
    if (!map || !ok.length) return
    let w = 180, s = 90, e = -180, n = -90
    ok.forEach(([x, y]) => { w = Math.min(w, x); e = Math.max(e, x); s = Math.min(s, y); n = Math.max(n, y) })
    const padding = fitOpts.padding ?? (pad ? { top: pad[0], right: pad[1], bottom: pad[2], left: pad[3] } : measureMapSafePadding(ref.current))
    map.fitBounds([[w, s], [e, n]], { animate: false, ...fitOpts, padding, maxZoom: mz, retainPadding: fitOpts.retainPadding ?? false })
  }, [map])

  return { ref, map, ml, ready, mode, setMode, lowEnd, bbox, flyTo, fitPoints }
}
