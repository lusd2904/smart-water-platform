import { useCallback, useEffect, useRef, useState } from 'react'
import { http } from '../../../api'
import { EMPTY_FC, fc } from '../../../components/map3d/layers'

export const t29n01LinesToFC = (lines, zoom = 16) => fc((lines || []).map(line => {
  if (Array.isArray(line)) {
    const diameter = Number(line[2]) || 0
    line = { id: line[0], kind: line[1], diameter, level: diameter >= 1000 ? 'trunk' : diameter >= 600 ? 'submain' : diameter >= 400 ? 'branch' : 'service', coordinates: line[4], risk: line[3] }
  }
  return line
}).filter(line => line.coordinates?.length > 1 && (zoom >= 14.5 || ['trunk', 'submain'].includes(line.level)) && (zoom >= 12 || line.level === 'trunk')).map(line => ({
  type: 'Feature', id: line.id, geometry: { type: 'LineString', coordinates: line.coordinates },
  properties: { ...line, d: line.diameter, risk: line.risk || 0 },
})))
export const t29n01Width = ['match', ['get', 'level'], 'trunk', 4.2, 'submain', 3, 'branch', 2, 'service', 1.2, 1.5]
export const t29n01Color = ['match', ['get', 'kind'], 'WS', '#45e6a8', 'YS', '#42bfff', 'HS', '#ffb54a', '#a9bfd2']
export const t29n01ManholesToFC = list => fc((list || []).map(node => ({
  type: 'Feature', geometry: { type: 'Point', coordinates: [node.lng, node.lat] },
  properties: { id: node.id, code: node.code, kind: node.kind, depth: node.depth, c: node.kind === '雨水井' ? '#42bfff' : '#45e6a8', r: 2.8 },
})))

export function useT29N01NetLines() {
  const [geo, setGeo] = useState(null)
  const [info, setInfo] = useState({ z: 11, minD: 0, n: 0, trunc: false, loading: true })
  const ctl = useRef(null)
  const load = useCallback(view => {
    ctl.current?.abort()
    const controller = new AbortController(); ctl.current = controller
    const params = view ? { w: view.w, s: view.s, e: view.e, n: view.n, z: view.z } : {}
    setInfo(state => ({ ...state, z: view?.z || 11, loading: true }))
    http.get('/netgeo/v2/lines', { params, signal: controller.signal })
      .catch(() => http.get('/netgeo/lines', { params, signal: controller.signal }).then(data => ({ ...data, source: 'legacy_fallback', isDemo: true, manholes: [] })))
      .then(data => { if (ctl.current !== controller) return; setGeo(data); setInfo({ z: view?.z || 11, minD: 0, n: data.lines?.length || 0, trunc: !!data.truncated, loading: false }) })
      .catch(() => { if (ctl.current === controller) setInfo(state => ({ ...state, loading: false })) })
  }, [])
  useEffect(() => () => ctl.current?.abort(), [])
  return { geo, info, load }
}

export function addT29N01DirectionLayer(map) {
  const source = 'net-direction'
  if (!map.getSource(source)) map.addSource(source, { type: 'geojson', data: EMPTY_FC })
  if (!map.getLayer('net-direction-arrows')) map.addLayer({
    id: 'net-direction-arrows', type: 'symbol', source, minzoom: 12,
    layout: { 'symbol-placement': 'line', 'symbol-spacing': 100, 'text-field': '➤', 'text-size': 11, 'text-keep-upright': false, 'text-allow-overlap': true },
    paint: { 'text-color': t29n01Color, 'text-halo-color': '#071426', 'text-halo-width': 1.2 },
  })
  return source
}
