import React, { useEffect, useRef } from 'react'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { addPointLayer, bindInteraction, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'

// 厂站分布地图：MapLibre 三维底座（Map3D）+ circle 点图层（T24-D 由 Leaflet 迁移）
// items: [{ id, name, lat, lng, size(0-1), color, label, popup(html), onEnter }]
// fitPad：沿用 Leaflet 语义 { paddingTopLeft:[左,上], paddingBottomRight:[右,下] }，转换为 m.fitPoints 的 pad [上,右,下,左]
// 厂名标签：底座没有字体 glyphs，不建 DOM marker，改为 hover 提示；点击弹出详情（沿用 items[].popup 与 onEnter）
const padOf = p => p ? [p.paddingTopLeft?.[1] ?? 250, p.paddingBottomRight?.[0] ?? 470, p.paddingBottomRight?.[1] ?? 110, p.paddingTopLeft?.[0] ?? 470] : undefined

export default function PlantMap({ items, height = '100%', fitPad }) {
  const m = useMap3D({ center: [120.65, 31.32], zoom: 10.5 })
  const { map, ml, ready } = m
  const itemsRef = useRef([]); itemsRef.current = items || []
  const popRef = useRef(null)
  const landmarkRef = useRef(null)
  const cityStyleRef = useRef(null)

  // 图层与交互只建一次，之后只 setData
  useEffect(() => {
    if (!ready || !map || !ml) return
    cityStyleRef.current = applyCity3DStyle(map, { centers: [[120.65, 31.32]], rivers: true, buildings: true, sky: true, light: true })
    landmarkRef.current = addThreeLandmarkLayer(map, ml, 'ck-plant-3d', { items: [], lowEnd: m.lowEnd })
    // 光晕（原 r×2.2 圈）在下，实心圆点在上
    addPointLayer(map, 'pm-halo', { data: EMPTY_FC, color: ['get', 'color'], radius: ['get', 'rh'], opacity: 0.1, strokeColor: ['get', 'color'], strokeWidth: 1 })
    addPointLayer(map, 'pm-dot', { data: EMPTY_FC, color: ['get', 'color'], radius: ['get', 'r'], opacity: 0.95, strokeColor: ['get', 'color'], strokeWidth: 2 })
    const pop = new ml.Popup({ closeButton: false, closeOnClick: false, offset: 16, className: 'ck-popup', maxWidth: '320px' })
    popRef.current = pop
    const off = bindInteraction(map, ml, ['pm-dot'], {
      tip: f => pop.isOpen() ? null : `<b>${escapeHtml(f.properties.label)}</b>`,
      onClick: f => {
        const it = itemsRef.current.find(i => String(i.id) === String(f.properties.id))
        if (!it || !it.popup) return
        const div = document.createElement('div'); div.className = 'ck-pop'; div.innerHTML = it.popup
        const btn = div.querySelector('[data-enter]'); if (btn && it.onEnter) btn.onclick = () => it.onEnter()
        pop.setLngLat([it.lng, it.lat]).setDOMContent(div).addTo(map)
      },
    })
    const away = e => { if (!map.queryRenderedFeatures(e.point, { layers: ['pm-dot'] }).length) pop.remove() }
    map.on('click', away)
    return () => { off(); map.off('click', away); pop.remove(); landmarkRef.current?.remove?.(); cityStyleRef.current?.remove?.(); landmarkRef.current = null; cityStyleRef.current = null }
  }, [ready, map, ml])

  useEffect(() => {
    if (!ready || !map || !items) return
    popRef.current?.remove()
    const pts = items.filter(i => i.lat && i.lng)
    const prop = i => { const r = 8 + (i.size || 0) * 10; return { id: i.id, color: i.color, label: i.label || i.name, r, rh: r * 2.2 } }
    setData(map, 'pm-halo', fc(pts.map(i => pointFeature(i.lng, i.lat, prop(i)))))
    setData(map, 'pm-dot', fc(pts.map(i => pointFeature(i.lng, i.lat, prop(i)))))
    landmarkRef.current?.update(pts.map(it => ({ id: it.id, lng: it.lng, lat: it.lat, kind: 'wwtp', scale: 0.9 + (it.size || 0) * 1.1, color: it.color, state: it.color === '#ff4d4f' ? 'fault' : it.color === '#ffc53d' ? 'alert' : 'normal' })))
    if (pts.length > 1) m.fitPoints(pts.map(i => [i.lng, i.lat]), { pad: padOf(fitPad), maxZoom: 12 })
    else if (pts.length === 1) m.flyTo([pts[0].lng, pts[0].lat], 13)
    // eslint-disable-next-line
  }, [ready, map, items])

  return <div className='ck-map-wrap' style={{ height }}><Map3D m={m} /></div>
}
