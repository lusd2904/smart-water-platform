const IDS = { water: 'scene3d-city-water', waterGlow: 'scene3d-city-water-glow', buildings: 'scene3d-city-buildings' }

const DEFAULT_CENTERS = [
  [120.62, 31.31], // 苏州古城
  [120.68, 31.31], // 园区湖西
  [120.73, 31.32], // 园区湖东
  [120.57, 31.29], // 高新狮山
  [120.63, 31.24], // 吴中
  [120.65, 31.38], // 相城/吴江方向
]

// 代表性水面轮廓，按苏州经纬度绘制，避免引入在线地理数据依赖。
const WATER_POLYGONS = [
  [[120.38, 31.17], [120.40, 31.13], [120.44, 31.11], [120.49, 31.12], [120.53, 31.15], [120.54, 31.20], [120.51, 31.23], [120.46, 31.24], [120.42, 31.22], [120.38, 31.17]], // 太湖东岸
  [[120.67, 31.39], [120.71, 31.39], [120.75, 31.41], [120.77, 31.45], [120.75, 31.49], [120.70, 31.50], [120.66, 31.47], [120.65, 31.43], [120.67, 31.39]], // 阳澄湖
  [[120.67, 31.28], [120.69, 31.27], [120.72, 31.28], [120.73, 31.30], [120.72, 31.32], [120.69, 31.32], [120.67, 31.30], [120.67, 31.28]], // 金鸡湖
  [[120.69, 31.23], [120.72, 31.22], [120.75, 31.23], [120.76, 31.25], [120.75, 31.27], [120.72, 31.27], [120.69, 31.25], [120.69, 31.23]], // 独墅湖
  [[120.58, 31.22], [120.60, 31.21], [120.62, 31.22], [120.63, 31.24], [120.62, 31.26], [120.60, 31.26], [120.58, 31.24], [120.58, 31.22]], // 石湖
  [[120.60, 31.31], [120.62, 31.30], [120.64, 31.31], [120.66, 31.33], [120.66, 31.35], [120.64, 31.36], [120.61, 31.35], [120.60, 31.33], [120.60, 31.31]], // 古城护城河片区
  [[120.61, 31.10], [120.63, 31.11], [120.65, 31.14], [120.66, 31.18], [120.65, 31.22], [120.63, 31.25], [120.62, 31.22], [120.61, 31.18], [120.60, 31.14], [120.61, 31.10]], // 京杭大运河走廊
]

const fc = features => ({ type: 'FeatureCollection', features })
const polygonFeatures = () => WATER_POLYGONS.map((ring, i) => ({
  type: 'Feature', id: `water-${i}`, properties: {}, geometry: { type: 'Polygon', coordinates: [ring] },
}))
const hash = seed => { let x = seed | 0; return () => { x = (x + 0x6D2B79F5) | 0; let t = Math.imul(x ^ (x >>> 15), 1 | x); t ^= t + Math.imul(t ^ (t >>> 7), 61 | t); return ((t ^ (t >>> 14)) >>> 0) / 4294967296 } }
function insideRing(lng, lat, ring) {
  let inside = false
  for (let i = 0, j = ring.length - 1; i < ring.length; j = i++) {
    const [xi, yi] = ring[i], [xj, yj] = ring[j]
    if ((yi > lat) !== (yj > lat) && lng < ((xj - xi) * (lat - yi)) / (yj - yi) + xi) inside = !inside
  }
  return inside
}
function makeBuildings(centers) {
  const features = []
  const perCenter = Math.floor(1400 / centers.length)
  centers.forEach(([cx, cy], centerIndex) => {
    const rand = hash(20261214 + centerIndex * 7919)
    let accepted = 0, tries = 0
    while (accepted < perCenter && tries < perCenter * 12 && features.length < 1400) {
      tries++
      const lng = cx + (rand() - 0.5) * 0.085
      const lat = cy + (rand() - 0.5) * 0.070
      if (WATER_POLYGONS.some(ring => insideRing(lng, lat, ring))) continue
      const dx = (lng - cx) * 85000, dy = (lat - cy) * 111000
      const distance = Math.hypot(dx, dy)
      const height = Math.round(14 + (131 * Math.max(0, 1 - distance / 5200)) * (0.52 + rand() * 0.48))
      const half = 0.00009 + rand() * 0.00012
      const aspect = 0.65 + rand() * 0.75
      const x = half, y = half * aspect
      const ring = [[lng - x, lat - y], [lng + x, lat - y], [lng + x, lat + y], [lng - x, lat + y], [lng - x, lat - y]]
      features.push({ type: 'Feature', id: `building-${centerIndex}-${accepted}`, properties: { height, colorStep: Math.floor(rand() * 5) }, geometry: { type: 'Polygon', coordinates: [ring] } })
      accepted++
    }
  })
  return fc(features)
}
function firstBusinessLayer(map) {
  const layers = map.getStyle?.()?.layers || []
  return layers.find(layer => layer.id !== 'bg' && layer.id !== 'basemap' && layer.type !== 'background')?.id
}
function upsertGeoJSON(map, id, data) {
  const source = map.getSource(id)
  if (source) source.setData?.(data)
  else map.addSource(id, { type: 'geojson', data })
}

export function applyCity3DStyle(map, opts = {}) {
  const { centers = [], rivers = true, buildings = true, sky = true, light = true } = opts
  const before = firstBusinessLayer(map)
  const waters = polygonFeatures()
  const buildingData = makeBuildings(centers.length ? centers : DEFAULT_CENTERS)

  if (rivers) {
    upsertGeoJSON(map, IDS.water, fc(waters))
    if (!map.getLayer(IDS.water)) map.addLayer({ id: IDS.water, type: 'fill', source: IDS.water, paint: { 'fill-color': '#167ab5', 'fill-opacity': 0.32 } }, before)
    if (!map.getLayer(IDS.waterGlow)) map.addLayer({ id: IDS.waterGlow, type: 'line', source: IDS.water, paint: { 'line-color': '#42cfff', 'line-width': ['interpolate', ['linear'], ['zoom'], 9, 1, 14, 2.4], 'line-opacity': 0.72, 'line-blur': 2 } }, before)
  }
  if (buildings) {
    upsertGeoJSON(map, IDS.buildings, buildingData)
    if (!map.getLayer(IDS.buildings)) map.addLayer({ id: IDS.buildings, type: 'fill-extrusion', source: IDS.buildings, minzoom: 10.6, paint: {
      'fill-extrusion-color': ['interpolate', ['linear'], ['get', 'colorStep'], 0, '#0c2240', 2, '#12365b', 4, '#1d4e7a'],
      'fill-extrusion-height': ['get', 'height'], 'fill-extrusion-base': 0, 'fill-extrusion-vertical-gradient': true,
      'fill-extrusion-opacity': ['interpolate', ['linear'], ['zoom'], 10.6, 0, 11.5, 0.58],
    } }, before)
  }
  if (sky) {
    try { map.setSky?.({ 'sky-color': '#05152e', 'horizon-color': '#0d2b4e', 'fog-color': '#040b16', 'sky-horizon-blend': 0.65, 'atmosphere-blend': 0.5 }) } catch { /* 某些 MapLibre 样式模式不支持天空配置 */ }
  }
  if (light) map.setLight?.({ anchor: 'viewport', color: '#cfe8ff', intensity: 0.48, position: [1.5, 195, 38] })

  let removed = false
  const ownLayers = [IDS.waterGlow, IDS.water, IDS.buildings]
  const ownSources = [IDS.water, IDS.buildings]
  return {
    setVisible(vis) { if (removed) return; ownLayers.forEach(id => map.getLayer(id) && map.setLayoutProperty(id, 'visibility', vis ? 'visible' : 'none')) },
    remove() {
      if (removed) return
      removed = true
      ownLayers.forEach(id => map.getLayer(id) && map.removeLayer(id))
      ownSources.forEach(id => map.getSource(id) && map.removeSource(id))
    },
  }
}
