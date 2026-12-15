// 排水模块 Map3D 共用辅助（T24-E）：管网线 / 检查井视窗加载 hook、普通线图层、GeoJSON 构造
// 不依赖 Leaflet；components/map3d/* 保持不动，这里只放本模块的本地辅助。
import { useCallback, useEffect, useRef, useState } from 'react'
import { http } from '../../api'
import { EMPTY_FC, fc, pointFeature } from '../../components/map3d/layers'

// 三级 LOD：宏观保留主干截污/雨干渠，片区展开次干管，井段显示支管。
export const drainageLod = z => z < 12 ? 1 : z < 14.5 ? 2 : 3
export const minDiaOf = z => z < 12 ? 1000 : z < 14.5 ? 400 : 0
export const MANHOLE_MIN_Z = 14.5

// 视窗外扩 10%
const padBox = v => {
  const px = (v.e - v.w) * 0.1, py = (v.n - v.s) * 0.1
  return { w: v.w - px, s: v.s - py, e: v.e + px, n: v.n + py }
}

// GET /api/netgeo/lines：视窗外扩 10%，AbortController 取消过期请求
// 返回 { geo:{lines,truncated,vertices,pumps,outfalls}|null, info:{z,minD,n,trunc,loading}, load(viewport) }
export function useNetLines() {
  const [geo, setGeo] = useState(null)
  const [info, setInfo] = useState({ z: 11, minD: minDiaOf(11), n: 0, trunc: false, loading: true })
  const ctl = useRef(null)
  const load = useCallback(v => {
    ctl.current?.abort()
    const c = new AbortController(); ctl.current = c
    const minD = minDiaOf(v.z)
    setInfo(i => ({ ...i, z: v.z, minD, loading: true }))
    http.get('/netgeo/lines', { params: { ...padBox(v), minDiameter: minD }, signal: c.signal })
      .then(d => {
        if (ctl.current !== c) return
        setGeo(d); setInfo({ z: v.z, minD, n: d.lines.length, trunc: d.truncated, loading: false })
      })
      .catch(() => { if (ctl.current === c) setInfo(i => ({ ...i, loading: false })) })
  }, [])
  useEffect(() => () => ctl.current?.abort(), [])
  return { geo, info, load }
}

// GET /api/drainage/manholes/view：仅 z>=MANHOLE_MIN_Z 时请求，低于则清空
// 返回 { list:[[id,code,kind,lng,lat,status,depth],...], truncated, load(viewport) }
export function useManholes() {
  const [st, setSt] = useState({ list: [], truncated: false })
  const ctl = useRef(null)
  const load = useCallback(v => {
    ctl.current?.abort()
    if (v.z < MANHOLE_MIN_Z) { setSt(s => s.list.length ? { list: [], truncated: false } : s); return }
    const c = new AbortController(); ctl.current = c
    http.get('/drainage/manholes/view', { params: { ...padBox(v), limit: 3000 }, signal: c.signal })
      .then(d => { if (ctl.current === c) setSt({ list: d.list || [], truncated: !!d.truncated }) })
      .catch(() => {})
  }, [])
  useEffect(() => () => ctl.current?.abort(), [])
  return { ...st, load }
}

// 检查井状态
export const MANHOLE_STATUS = { normal: '正常', damaged: '破损', missing_cover: '井盖缺失', silted: '淤堵' }
export const manholeColor = s => s === 'normal' ? '#5ec8ff' : s === 'silted' ? '#ffc53d' : '#ff4d4f'
export const manholesToFC = list => fc((list || []).map(([id, code, kind, lng, lat, status, depth]) =>
  pointFeature(lng, lat, { id, code, kind, status, depth, c: manholeColor(status), r: status === 'normal' ? 2.6 : 4.2 })))

// 普通线图层（幂等）：color / width 可为表达式；dash 为 line-dasharray
export function addPlainLine(map, id, { data, color = '#3ff2ff', width = 3, opacity = 0.9, dash, before } = {}) {
  const src = map.getSource(id)
  if (src) src.setData(data || EMPTY_FC); else map.addSource(id, { type: 'geojson', data: data || EMPTY_FC })
  if (!map.getLayer(id)) {
    map.addLayer({
      id, type: 'line', source: id, layout: { 'line-cap': 'round', 'line-join': 'round' },
      paint: { 'line-color': color, 'line-width': width, 'line-opacity': opacity, ...(dash ? { 'line-dasharray': dash } : {}) },
    }, before && map.getLayer(before) ? before : undefined)
  }
  return { ids: [id], hitId: id }
}

// 线要素 / 折线要素
export const lineFeature = (coords, props = {}) => ({ type: 'Feature', geometry: { type: 'LineString', coordinates: coords }, properties: props })

// 图层显隐过滤：HL 合流管恒显示，WS / YS 受开关控制
export const kindFilter = (show, perspective = 'all') => {
  const kinds = perspective === 'all' || perspective === 'mixed' ? ['WS', 'YS'].filter(k => show[k]) : [perspective]
  return ['any', ['==', ['get', 'kind'], 'HL'], ['in', ['get', 'kind'], ['literal', kinds]]]
}
