// 调度地图：图层只建一次，之后 setData / setVisible。干管流向走 startFlow。
import { useEffect, useRef } from 'react'
import { fmt } from '../../../components/ui'
import { addLineLayer, addPointLayer, addExtrusionLayer, addPolygonLayer, addHeatLayer, startFlow, bindInteraction, linesToFC, setData, setVisible, fc, pointFeature, circlePolygon, escapeHtml, EMPTY_FC } from '../../../components/map3d/layers'
import { addPlainLine, lineFeature, kindFilter } from '../geo3d'
import { sid } from './normalize'

const PLANT_R = 230, STOR_R = 140, PLANT_SCALE = 16, STOR_SCALE = 12

function zoneFeature(z) {
  const props = { id: z.id ?? '', name: z.name || '', plantId: z.plantId ?? '', color: z.color || '#2fb4ff' }
  if (z.ring?.length > 2) return { type: 'Feature', geometry: { type: 'Polygon', coordinates: [z.ring] }, properties: props }
  const r = Math.sqrt(((z.areaKm2 > 0 ? z.areaKm2 : 4)) / Math.PI) * 1000
  return circlePolygon(z.lng, z.lat, r, props, 24)
}
function linesOf(edges) {
  return fc(edges.filter(e => e.coords?.length > 1).map(e => lineFeature(e.coords, { from: e.from, to: e.to, kind: e.kind || '', source: e.source || '' })))
}
const na = (v, n, unit) => (v == null ? '暂无' : fmt(v, n) + (unit || ''))

export function useDispatchMap(m, { view, lines, show, rainMode, sel, chain, onSelect }) {
  const { map, ml, ready, lowEnd } = m
  const lowRef = useRef(false)
  lowRef.current = lowEnd
  const bag = useRef({})
  bag.current = { view, onSelect }

  useEffect(() => {
    if (!ready || !map || !ml) return
    addPolygonLayer(map, 'zones', { data: EMPTY_FC, fillColor: ['get', 'color'], fillOpacity: 0.18, lineColor: ['get', 'color'], lineWidth: 1.1 })
    addPolygonLayer(map, 'zones-hl', { data: EMPTY_FC, fillColor: ['get', 'color'], fillOpacity: 0.42, lineColor: '#ffffff', lineWidth: 2.4 })
    addHeatLayer(map, 'rain-heat', { data: EMPTY_FC, weightProp: 'w', maxWeight: 20, radius: 30, intensity: 1.15 })
    const line = addLineLayer(map, 'net', { data: EMPTY_FC, flow: true })
    addPlainLine(map, 'topo-link', { color: '#ffd666', width: 2.6, opacity: 0.9 })
    addPlainLine(map, 'topo-arrow', { color: '#3ff2ff', width: 2.8, opacity: 0.95, dash: [1.6, 1.4] })
    addPointLayer(map, 'topo-head', { data: EMPTY_FC, color: '#3ff2ff', radius: 5, strokeColor: '#ffffff', strokeWidth: 1.2, opacity: 1 })
    addExtrusionLayer(map, 'stor-col', { data: EMPTY_FC, heightProp: 'h', scale: STOR_SCALE, color: ['get', 'c'], opacity: 0.84 })
    addExtrusionLayer(map, 'plant-col', { data: EMPTY_FC, heightProp: 'h', scale: PLANT_SCALE, color: ['get', 'c'], opacity: 0.9 })
    addPointLayer(map, 'pumps', { data: EMPTY_FC, color: ['get', 'c'], radius: ['interpolate', ['linear'], ['zoom'], 10, 3.2, 14, 7], strokeColor: '#021028', strokeWidth: 1, opacity: 1 })
    addPointLayer(map, 'stor-pt', { data: EMPTY_FC, color: '#b37feb', radius: 4.2, strokeColor: '#ffffff', strokeWidth: 1, opacity: 0.95 })
    addPointLayer(map, 'cso', { data: EMPTY_FC, color: '#ff8a3d', radius: 4.2, strokeColor: '#021028', strokeWidth: 1, opacity: 0.92 })
    addPointLayer(map, 'cso-blink', { data: EMPTY_FC, color: '#ff4d4f', radius: 7, strokeColor: '#ffffff', strokeWidth: 1.6, opacity: 1 })
    addPlainLine(map, 'chain', { color: '#ffffff', width: 5, opacity: 0.95 })
    addPointLayer(map, 'sel-ring', { data: EMPTY_FC, color: 'rgba(0,0,0,0)', radius: 13, strokeColor: '#ffffff', strokeWidth: 2, opacity: 1 })
    const stopFlow = startFlow(map, line.flowId, { enabled: () => !lowRef.current })
    const tip = f => {
      const v = bag.current.view
      const p = f.properties || {}
      const id = f.layer?.id || ''
      if (id === 'plant-col') {
        const x = v.plants.find(a => sid(a.id) === sid(p.id))
        if (!x) return null
        return `<b>${escapeHtml(x.short || x.name || '污水厂')}</b><br/>负荷率 ${escapeHtml(na(x.load, 1, '%'))}<br/>剩余能力 ${escapeHtml(na(x.remain, 2, x.remainUnit || ''))}${x.remainDerived ? '<br/>剩余能力按设计规模与负荷率折算' : ''}`
      }
      if (id === 'pumps') {
        const x = v.pumps.find(a => sid(a.id) === sid(p.id))
        if (!x) return null
        return `<b>${escapeHtml(x.name || '泵站')}</b><br/>前池 ${escapeHtml(na(x.level, 2, ' m'))} · 距警戒 ${escapeHtml(na(x.gap, 2, ' m'))}<br/>运行泵数 ${escapeHtml(na(x.running, 0, ' 台'))}`
      }
      if (id === 'stor-pt' || id === 'stor-col') {
        const x = v.storages.find(a => sid(a.id) === sid(p.id))
        if (!x) return null
        return `<b>${escapeHtml(x.name || '调蓄池')}</b><br/>可用容积率 ${escapeHtml(na(x.rate, 0, '%'))}`
      }
      if (id === 'cso' || id === 'cso-blink') {
        const x = v.csos.find(a => sid(a.id) === sid(p.id))
        if (!x) return null
        return `<b>${escapeHtml(x.name || '溢流口')}</b>${x.river ? ' · ' + escapeHtml(x.river) : ''}<br/>${x.overflowing == null ? '溢流状态暂无' : x.overflowing ? '<b style="color:#ff4d4f">溢流中</b>' : '未溢流'}`
      }
      if (id === 'zones-fill' || id === 'zones-hl-fill') {
        return `<b>${escapeHtml(p.name || '片区')}</b><br/>服务厂着色`
      }
      if (id === 'topo-link' || id === 'topo-arrow' || id === 'chain') {
        const role = id === 'topo-arrow' ? '调水' : '连通'
        return `${role}${p.kind ? ' · ' + escapeHtml(p.kind) : ''}${p.source ? '<br/>来源 ' + escapeHtml(p.source) : ''}`
      }
      return null
    }
    const onClick = f => {
      const v = bag.current.view
      const p = f.properties || {}
      const id = f.layer?.id || ''
      const pick = (kind, row) => row && bag.current.onSelect?.({ kind, id: row.id, name: row.short || row.name || '', lng: row.lng, lat: row.lat })
      if (id === 'plant-col') pick('plant', v.plants.find(a => sid(a.id) === sid(p.id)))
      else if (id === 'pumps') pick('pump', v.pumps.find(a => sid(a.id) === sid(p.id)))
      else if (id === 'stor-pt' || id === 'stor-col') pick('storage', v.storages.find(a => sid(a.id) === sid(p.id)))
      else if (id === 'cso' || id === 'cso-blink') pick('cso', v.csos.find(a => sid(a.id) === sid(p.id)))
      else if (id === 'zones-fill' || id === 'zones-hl-fill') {
        const plant = v.plants.find(a => sid(a.id) === sid(p.plantId))
        if (plant) pick('plant', plant)
      }
    }
    const offs = ['plant-col', 'pumps', 'stor-pt', 'stor-col', 'cso-blink', 'cso', 'zones-hl-fill', 'zones-fill', 'topo-arrow', 'topo-link', 'chain']
      .map(layer => bindInteraction(map, ml, [layer], { tip, onClick }))
    let blink = true
    const timer = setInterval(() => {
      if (lowRef.current || !map.getLayer('cso-blink')) return
      blink = !blink
      map.setPaintProperty('cso-blink', 'circle-opacity', blink ? 1 : 0.15)
      map.setPaintProperty('cso-blink', 'circle-stroke-opacity', blink ? 1 : 0.15)
    }, 460)
    return () => { stopFlow(); offs.forEach(fn => fn()); clearInterval(timer) }
  }, [ready, map, ml])

  useEffect(() => {
    if (!ready || !map) return
    setData(map, 'net', linesToFC(lines || []))
  }, [ready, map, lines])

  useEffect(() => {
    if (!ready || !map) return
    const plantId = sel?.kind === 'plant' ? sid(sel.id) : ''
    setData(map, 'zones', fc((view.zones || []).filter(z => z.lng != null).map(zoneFeature)))
    setData(map, 'zones-hl', fc((view.zones || []).filter(z => plantId && sid(z.plantId) === plantId && z.lng != null).map(zoneFeature)))
    setData(map, 'plant-col', fc((view.plants || []).filter(p => p.lng != null && p.load != null).map(p => circlePolygon(p.lng, p.lat, PLANT_R, { id: p.id, h: Math.max(p.load, 0), c: p.color }, 16))))
    setData(map, 'pumps', fc((view.pumps || []).map(p => pointFeature(p.lng, p.lat, { id: p.id, c: p.color }))))
    setData(map, 'stor-col', fc((view.storages || []).filter(s => s.rate != null).map(s => circlePolygon(s.lng, s.lat, STOR_R, { id: s.id, h: Math.max(s.rate, 0), c: '#b37feb' }, 14))))
    setData(map, 'stor-pt', fc((view.storages || []).map(s => pointFeature(s.lng, s.lat, { id: s.id }))))
    const calm = (view.csos || []).filter(c => c.overflowing !== true)
    const hot = (view.csos || []).filter(c => c.overflowing === true)
    setData(map, 'cso', fc(calm.map(c => pointFeature(c.lng, c.lat, { id: c.id }))))
    setData(map, 'cso-blink', fc(hot.map(c => pointFeature(c.lng, c.lat, { id: c.id }))))
    const links = (view.edges || []).filter(e => e.role !== 'arrow')
    const arrows = (view.edges || []).filter(e => e.role === 'arrow')
    setData(map, 'topo-link', linesOf(links))
    setData(map, 'topo-arrow', linesOf(arrows))
    setData(map, 'topo-head', fc(arrows.filter(e => e.coords).map(e => pointFeature(e.coords[1][0], e.coords[1][1], { from: e.from, to: e.to, kind: e.kind, source: e.source }))))
    setData(map, 'chain', linesOf(chain?.edges || []))
    const ring = sel?.lng != null ? [pointFeature(sel.lng, sel.lat, {})] : []
    setData(map, 'sel-ring', fc(ring))
    const weights = (view.rainPoints || []).map(p => (rainMode === 'p1' ? p.w1 : p.w6)).filter(w => w != null && w > 0)
    const maxW = Math.max(1, ...weights, 1)
    if (map.getLayer('rain-heat')) {
      map.setPaintProperty('rain-heat', 'heatmap-weight', ['interpolate', ['linear'], ['to-number', ['get', 'w'], 0], 0, 0, maxW, 1])
    }
    setData(map, 'rain-heat', fc((view.rainPoints || []).filter(p => {
      const w = rainMode === 'p1' ? p.w1 : p.w6
      return w != null && w > 0
    }).map(p => pointFeature(p.lng, p.lat, { name: p.name, w: rainMode === 'p1' ? p.w1 : p.w6 }))))
  }, [ready, map, view, rainMode, sel, chain])

  useEffect(() => {
    if (!ready || !map) return
    const netOn = !!show.net
    setVisible(map, ['net-base', 'net-flow'], netOn)
    if (netOn) {
      const ws = show.WS !== false, ys = show.YS !== false
      const expr = !ws && !ys ? ['==', ['get', 'kind'], 'HL'] : kindFilter({ WS: ws, YS: ys })
      ;['net-base', 'net-flow'].forEach(id => map.getLayer(id) && map.setFilter(id, expr))
    }
    setVisible(map, ['zones-fill', 'zones-line'], !!show.zone)
    setVisible(map, ['zones-hl-fill', 'zones-hl-line'], !!show.zone && sel?.kind === 'plant')
    setVisible(map, 'plant-col', !!show.plant)
    setVisible(map, 'pumps', !!show.pump)
    setVisible(map, ['stor-col', 'stor-pt'], !!show.storage)
    setVisible(map, ['cso', 'cso-blink'], !!show.cso)
    setVisible(map, 'topo-link', !!show.link)
    setVisible(map, ['topo-arrow', 'topo-head'], !!show.arrow)
    setVisible(map, 'rain-heat', !!show.rain)
    setVisible(map, 'chain', !!(chain?.edges || []).length)
  }, [ready, map, show, sel, chain])

  const fitted = useRef(false)
  useEffect(() => {
    if (!ready || !map || fitted.current) return
    const pts = [...(view.plants || []).filter(p => p.lng != null).map(p => [p.lng, p.lat]), ...(view.zones || []).map(z => [z.lng, z.lat])]
    if (!pts.length) return
    fitted.current = true
    m.fitPoints(pts, { pad: [70, 480, 310, 480], maxZoom: 12.2 })
  }, [ready, map, m, view.plants, view.zones])
}

