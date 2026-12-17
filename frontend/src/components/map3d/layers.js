// map3d 图层辅助函数：数据一律用 GeoJSON source，setData 式更新，不逐个建 DOM marker。
// 所有 addXxx 都是幂等的：图层已存在时只更新数据，不会重复增删图层。
import { attachPopupToSafeLayer, safePopupPlacement } from './safePopup'

// CityTwin 的 kind 协议：WS 雨水、YS 污水、HL 合流/供水主干；未知 kind 仍由调用方覆盖。
export const NET_COLOR = { WS: '#45e6a8', YS: '#ffb54a', HL: '#48cfff' }
export const EMPTY_FC = { type: 'FeatureCollection', features: [] }

export const fc = features => ({ type: 'FeatureCollection', features: features || [] })
export const pointFeature = (lng, lat, props = {}) => ({ type: 'Feature', geometry: { type: 'Point', coordinates: [lng, lat] }, properties: props })

// 以经纬度为圆心生成近似圆（fill-extrusion 用，radiusM 单位米）
export function circlePolygon(lng, lat, radiusM, props = {}, steps = 12) {
  const dLat = radiusM / 111320, dLng = radiusM / (111320 * Math.cos(lat * Math.PI / 180))
  const ring = []
  for (let i = 0; i <= steps; i++) {
    const a = (i / steps) * Math.PI * 2
    ring.push([lng + Math.cos(a) * dLng, lat + Math.sin(a) * dLat])
  }
  return { type: 'Feature', geometry: { type: 'Polygon', coordinates: [ring] }, properties: props }
}

// /api/netgeo/lines 的 lines → GeoJSON LineString
// 每条：[链id, kind, 最大管径, 最大风险, [[lng,lat],...]]
export function linesToFC(lines) {
  return fc((lines || []).filter(l => l[4] && l[4].length > 1).map(([id, kind, d, risk, pts]) => ({
    type: 'Feature', id, geometry: { type: 'LineString', coordinates: pts }, properties: { id, kind, d, risk },
  })))
}

function upsertSource(map, id, data) {
  const s = map.getSource(id)
  if (s) { s.setData(data || EMPTY_FC); return s }
  map.addSource(id, { type: 'geojson', data: data || EMPTY_FC })
  return map.getSource(id)
}
function addLayerOnce(map, spec, before) {
  if (!map.getLayer(spec.id)) map.addLayer(spec, before && map.getLayer(before) ? before : undefined)
}

// 不传入 zoom 范围时，保持已有图层的可见范围。
function zoomRange({ minzoom, maxzoom }) {
  return { ...(minzoom == null ? {} : { minzoom }), ...(maxzoom == null ? {} : { maxzoom }) }
}

const PIPE_ZOOM_STOPS = [[9, 0.65], [12, 1], [16, 2], [20, 3.5]]
function pipeWidth(stops, opts, factor = 1, extra = 0) {
  const diameter = ['interpolate', ['linear'], ['to-number', ['get', 'd'], 0], ...stops.flatMap(([d, w]) => [d, Math.max(factor < 1 ? 0.8 : 0, w * factor)])]
  const scaled = scale => extra ? ['+', ['*', diameter, scale], extra] : ['*', diameter, scale]
  // zoom 必须位于最外层 interpolate，不能嵌入乘法。
  const zoomStops = opts.zoomStops || (opts.zoomScale ? PIPE_ZOOM_STOPS : null)
  return zoomStops ? ['interpolate', ['linear'], ['zoom'], ...zoomStops.flatMap(([z, scale]) => [z, scaled(scale)])] : extra ? ['+', diameter, extra] : diameter
}

// zoomScale / zoomStops 与 glow 均可按调用覆盖；管径线宽随 zoom 分档缩放。
// zoomStops: [[zoom, 管径线宽倍率], ...]；glow: true | { color, opacity, blur, width }
export function addLineLayer(map, id, opts = {}) {
  const { data, colors = NET_COLOR, widthStops = [[0, 1], [200, 1.2], [400, 1.55], [800, 2.1], [1200, 2.8], [2000, 4.2]], opacity = 0.9, flow = true, before, glow = { opacity: 0.22, blur: 2.8, width: 6 }, filter } = opts
  upsertSource(map, id, data)
  const categoryColor = opts.color ?? ['match', ['get', 'kind'], ...Object.entries(colors).flat(), '#8aa']
  const colorExpr = ['case', ['any', ['>=', ['to-number', ['get', 'risk'], 0], 3], ['in', ['downcase', ['to-string', ['get', 'risk']]], ['literal', ['high', 'critical', 'fault', 'danger', '超限', '故障']]]], '#ff5268', categoryColor]
  const shared = { source: id, ...zoomRange(opts), ...(filter ? { filter } : {}) }
  const ids = []
  if (glow) {
    const halo = typeof glow === 'object' ? glow : {}
    addLayerOnce(map, { ...shared, id: id + '-glow', type: 'line', layout: { 'line-cap': 'round', 'line-join': 'round' },
      paint: { 'line-color': halo.color ?? colorExpr, 'line-opacity': halo.opacity ?? opacity * 0.22, 'line-width': pipeWidth(widthStops, opts, 1, halo.width ?? 5), 'line-blur': halo.blur ?? 2.5 } }, before)
    ids.push(id + '-glow')
  }
  addLayerOnce(map, { ...shared, id: id + '-base', type: 'line', layout: { 'line-cap': 'round', 'line-join': 'round' },
    paint: { 'line-color': colorExpr, 'line-opacity': opacity * 0.8, 'line-width': pipeWidth(widthStops, opts) } }, before)
  ids.push(id + '-base')
  if (flow) {
    addLayerOnce(map, { ...shared, id: id + '-flow', type: 'line', layout: { 'line-cap': 'butt', 'line-join': 'round' },
      paint: { 'line-color': '#d9fbff', 'line-opacity': 0.68, 'line-width': pipeWidth(widthStops, opts, 0.34), 'line-dasharray': [0, 3.2, 2.4] } }, before)
    ids.push(id + '-flow')
  }
  if (opts.alert !== false) {
    addLayerOnce(map, { ...shared, id: id + '-alert', type: 'line', filter: ['all', ...(filter ? [filter] : []), ['any', ['>=', ['to-number', ['get', 'risk'], 0], 2], ['in', ['downcase', ['to-string', ['get', 'risk']]], ['literal', ['high', 'critical', 'fault', 'danger', '超限', '故障']]]]], layout: { 'line-cap': 'round', 'line-join': 'round' },
      paint: { 'line-color': '#ff5268', 'line-opacity': 0.72, 'line-width': pipeWidth(widthStops, opts, 0.72, 1.2), 'line-blur': 1.2, 'line-dasharray': [1, 1.4] } }, before)
    ids.push(id + '-alert')
  }
  return { ids, hitId: id + '-base', flowId: flow ? id + '-flow' : null }
}

// data 为选中管段、上下游路径或关阀影响段；filter 可筛选同源数据。
// 返回值兼容统一显隐/移除函数，并提供便捷句柄。
export function addPipeHighlightLayer(map, id, opts = {}) {
  const group = addLineLayer(map, id, { color: '#9cecff', opacity: 1, flow: false, glow: true, zoomScale: true,
    widthStops: [[0, 2.5], [300, 3], [800, 4], [1200, 5], [2000, 7]], ...opts })
  group.ids.forEach(layerId => map.setFilter(layerId, opts.filter ?? null))
  return { ...group, setData: data => setData(map, id, data), setVisible: visible => setVisible(map, group.ids, visible), remove: () => removeLayerGroup(map, id) }
}

// 流向动画：循环切换 dasharray 相位。仅在页面可见、画布在视口内、非低端模式、地图非空闲时运行。
// 空闲 = 超过 idleMs 无交互（移动/缩放/点击），此时降到 0fps，交互后自动恢复。返回 stop()
export function startFlow(map, layerId, { fps = 12, idleMs = 15000, enabled = () => true } = {}) {
  const steps = [[0, 4, 3], [0.5, 4, 2.5], [1, 4, 2], [1.5, 4, 1.5], [2, 4, 1], [2.5, 4, 0.5], [3, 4, 0], [0, 0.5, 3, 3.5], [0, 1, 3, 3], [0, 1.5, 3, 2.5], [0, 2, 3, 2], [0, 2.5, 3, 1.5], [0, 3, 3, 1], [0, 3.5, 3, 0.5]]
  let raf = 0, last = 0, i = 0, lastAct = performance.now(), visible = true
  const bump = () => { lastAct = performance.now() }
  const evs = ['movestart', 'move', 'zoom', 'click', 'mousemove']
  evs.forEach(e => map.on(e, bump))
  const io = typeof IntersectionObserver !== 'undefined' ? new IntersectionObserver(es => { visible = es[0]?.isIntersecting !== false }) : null
  io?.observe(map.getContainer())
  const tick = t => {
    raf = requestAnimationFrame(tick)
    if (document.hidden || !visible || !enabled() || t - lastAct > idleMs || t - last < 1000 / fps) return
    last = t
    if (!map.getLayer(layerId)) return
    i = (i + 1) % steps.length
    map.setPaintProperty(layerId, 'line-dasharray', steps[i])
  }
  raf = requestAnimationFrame(tick)
  return () => { cancelAnimationFrame(raf); evs.forEach(e => map.off(e, bump)); io?.disconnect() }
}

// ---- 点：circle 图层，颜色/半径可用表达式 ----
// opts: { data, color:'#2ee6a6'|expr, radius:3|expr, strokeColor, opacity, before }
export function addPointLayer(map, id, opts = {}) {
  const { data, color = '#2ee6a6', radius = 4, strokeColor = '#021028', strokeWidth = 1, opacity = 0.95, before } = opts
  upsertSource(map, id, data)
  addLayerOnce(map, { id, ...zoomRange(opts), type: 'circle', source: id, paint: { 'circle-color': color, 'circle-radius': radius, 'circle-opacity': opacity, 'circle-stroke-color': strokeColor, 'circle-stroke-width': strokeWidth, 'circle-pitch-alignment': 'map' } }, before)
  return { ids: [id], hitId: id }
}

// ---- 柱：fill-extrusion，高度按指标 ----
// data 里每个 Feature 为 Polygon（可用 circlePolygon 生成），properties 需含 heightProp 指定的数值
// opts: { data, heightProp:'h', scale:1, color:expr|string, base:0, opacity, before }
export function addExtrusionLayer(map, id, opts = {}) {
  const { data, heightProp = 'h', scale = 1, color = '#38bdf8', base = 0, opacity = 0.85, before } = opts
  upsertSource(map, id, data)
  addLayerOnce(map, { id, ...zoomRange(opts), type: 'fill-extrusion', source: id, paint: { 'fill-extrusion-color': color, 'fill-extrusion-height': ['*', ['to-number', ['get', heightProp], 0], scale], 'fill-extrusion-base': base, 'fill-extrusion-opacity': opacity, 'fill-extrusion-vertical-gradient': true } }, before)
  return { ids: [id], hitId: id }
}

// ---- 面：分区 / DMA（fill + outline）----
// opts: { data, fillColor:expr|string, fillOpacity, lineColor, lineWidth, before }
export function addPolygonLayer(map, id, opts = {}) {
  const { data, fillColor = '#2fb4ff', fillOpacity = 0.18, lineColor = '#2fb4ff', lineWidth = 1.2, before } = opts
  upsertSource(map, id, data)
  addLayerOnce(map, { id: id + '-fill', ...zoomRange(opts), type: 'fill', source: id, paint: { 'fill-color': fillColor, 'fill-opacity': fillOpacity } }, before)
  addLayerOnce(map, { id: id + '-line', ...zoomRange(opts), type: 'line', source: id, paint: { 'line-color': lineColor, 'line-width': lineWidth, 'line-opacity': 0.8 } }, before)
  return { ids: [id + '-fill', id + '-line'], hitId: id + '-fill' }
}

// ---- 热力图：Point 特征，weightProp 为权重 ----
export function addHeatLayer(map, id, opts = {}) {
  const { data, weightProp = 'w', maxWeight = 1, radius = 24, intensity = 1, before } = opts
  upsertSource(map, id, data)
  addLayerOnce(map, { id, ...zoomRange(opts), type: 'heatmap', source: id, paint: {
    'heatmap-weight': ['interpolate', ['linear'], ['to-number', ['get', weightProp], 0], 0, 0, maxWeight, 1],
    'heatmap-intensity': intensity, 'heatmap-radius': radius, 'heatmap-opacity': 0.8,
    'heatmap-color': ['interpolate', ['linear'], ['heatmap-density'], 0, 'rgba(0,0,0,0)', 0.2, '#2fb4ff', 0.5, '#2ee6a6', 0.75, '#ffc53d', 1, '#ff4d4f'],
  } }, before)
  return { ids: [id], hitId: null }
}

// 更新数据 / 显隐 / 删除
export const setData = (map, id, data) => { const s = map.getSource(id); if (s) s.setData(data || EMPTY_FC) }
export function setVisible(map, ids, vis) { [].concat(ids).forEach(i => map.getLayer(i) && map.setLayoutProperty(i, 'visibility', vis ? 'visible' : 'none')) }
export function removeLayerGroup(map, id) {
  ;[id + '-alert', id + '-flow', id + '-base', id + '-glow', id + '-line', id + '-fill', id].forEach(l => map.getLayer(l) && map.removeLayer(l))
  if (map.getSource(id)) map.removeSource(id)
}

const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]))
export { esc as escapeHtml }

// 统一 hover 提示 + 点击回调
// layerIds: 命中的图层 id；tip(feature)→HTML 字符串（已自行 escape）或 null；onClick(feature, lngLat, e)
// 返回 off()。tooltip 用 maplibre Popup（挂在画布容器内，随 ScreenFit 一起缩放）
// 同一张地图上的所有 bindInteraction 共用一张登记表：hover 提示与点击只交给最上层命中所属的那次绑定，
// 叠放图层（如泵站点压在管线命中层上）不会同时弹出多个提示或同时触发多个点击；光标按全部可交互图层统一计算，
// 避免后注册的绑定未命中时把光标重置。同一事件的拾取结果缓存在事件对象上，多次绑定不重复查询。
function topHit(map, e, kind) {
  const memo = e.__m3d || (e.__m3d = {})
  if (kind in memo) return memo[kind]
  const layers = []
  for (const b of map.__m3dBind || []) if (b[kind]) for (const i of b.ids) if (map.getLayer(i)) layers.push(i)
  return (memo[kind] = layers.length ? map.queryRenderedFeatures(e.point, { layers })[0] || null : null)
}

export function bindInteraction(map, maplibre, layerIds, { tip, onClick, onHover, cursor = true } = {}) {
  const ids = layerIds.filter(Boolean)
  const own = new Set(ids)
  const me = { ids, hover: !!(tip || onHover), click: !!onClick, any: !!(cursor && (tip || onHover || onClick)) }
  const reg = map.__m3dBind || (map.__m3dBind = new Set())
  reg.add(me)
  let popup = null, popupAnchor = null, detachPopup = null
  const clearPopup = () => { popup?.remove(); detachPopup?.(); popup = null; popupAnchor = null; detachPopup = null }
  const mine = f => (f && own.has(f.layer?.id) ? f : null)
  const move = e => {
    if (cursor) map.getCanvas().style.cursor = topHit(map, e, 'any') ? 'pointer' : ''
    const f = me.hover ? mine(topHit(map, e, 'hover')) : null
    onHover?.(f, e)
    const html = f && tip ? tip(f) : null
    if (html) {
      const placement = safePopupPlacement(map, e.lngLat, map.getContainer(), { width: 320, height: 160, offset: 12 })
      if (!popup || placement.anchor !== popupAnchor) {
        clearPopup()
        popupAnchor = placement.anchor
        popup = new maplibre.Popup({ closeButton: false, closeOnClick: false, anchor: placement.anchor, offset: placement.offset, className: 'm3d-tt', maxWidth: '320px' })
      }
      popup.setLngLat(e.lngLat).setHTML(html).addTo(map)
      if (!detachPopup) detachPopup = attachPopupToSafeLayer(map, popup, map.getContainer())
    } else clearPopup()
  }
  const leave = () => { clearPopup(); onHover?.(null); if (cursor) map.getCanvas().style.cursor = '' }
  const click = e => { const f = me.click ? mine(topHit(map, e, 'click')) : null; if (f) onClick(f, e.lngLat, e) }
  map.on('mousemove', move); map.on('mouseout', leave); map.on('click', click)
  return () => { reg.delete(me); map.off('mousemove', move); map.off('mouseout', leave); map.off('click', click); clearPopup() }
}
