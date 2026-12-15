import { useEffect } from 'react'
import { useNavigate, useLocation } from 'react-router-dom'
import { deepLink } from '../../../components/hud'
import { addPointLayer, addLineLayer, bindInteraction, fc, pointFeature, setData, setVisible, escapeHtml, EMPTY_FC } from '../../../components/map3d/layers'

const POINTS = [['ck-pro-source', '#58b9ff'], ['ck-pro-plant', '#2ee6a6'], ['ck-pro-ring', '#ffc53d']]
const paths = { 'ck-pro-source': '/supply/source?view=raw', 'ck-pro-plant': '/supply/source?view=plant', 'ck-pro-ring': '/supply/leak', 'ck-pro-pipes-base': '/supply/leak?view=network' }
const valid = p => p?.lng != null && p?.lat != null && Number.isFinite(+p.lng) && Number.isFinite(+p.lat)

export default function useChainLayers({ map, ml, ready, active, raw, supply, network }) {
  const go = useNavigate(), { pathname } = useLocation()
  useEffect(() => {
    if (!map || !ml || !ready) return
    POINTS.forEach(([id]) => addPointLayer(map, id, { data: EMPTY_FC, color: ['get', '_fc'], radius: 8, strokeColor: '#e8f7ff', strokeWidth: 1.5 }))
    addLineLayer(map, 'ck-pro-pipes', { data: EMPTY_FC, flow: false, colors: { GS: '#2ee6a6' } })
    const off = bindInteraction(map, ml, Object.keys(paths), {
      tip: feature => '<b>' + escapeHtml(feature.properties?.name) + '</b><br/>点击钻取对应业务板块',
      onClick: feature => go(deepLink(paths[feature.layer.id], { id: feature.properties.id }, pathname)),
    })
    return () => {
      off()
      if (!map.getStyle?.()) return
      ;[...POINTS.map(([id]) => id), 'ck-pro-pipes-base'].forEach(id => { if (map.getLayer(id)) map.removeLayer(id) })
      ;[...POINTS.map(([id]) => id), 'ck-pro-pipes'].forEach(id => { if (map.getSource(id)) map.removeSource(id) })
    }
  }, [map, ml, ready, go, pathname])
  useEffect(() => {
    if (!map || !ready) return
    const data = [raw?.sources, raw?.plants, supply?.dmaPoints]
    POINTS.forEach(([id], i) => setData(map, id, fc((data[i] || []).filter(valid).map(p => pointFeature(+p.lng, +p.lat, { id: p.id, name: p.name, _fc: POINTS[i][1] })))))
    const pipes = (network?.pipes || []).filter(p => Array.isArray(p.path) && p.path.length > 1)
    setData(map, 'ck-pro-pipes', fc(pipes.map(p => ({ type: 'Feature', geometry: { type: 'LineString', coordinates: p.path }, properties: { id: p.id, name: p.name, kind: 'GS', d: +p.diameter || 0 } }))))
  }, [map, ready, raw, supply, network])
  useEffect(() => {
    if (!map || !ready) return
    POINTS.forEach(([id], i) => setVisible(map, id, active === ['source', 'plant', 'ring'][i]))
    setVisible(map, 'ck-pro-pipes-base', active === 'ring')
  }, [map, ready, active])
}
