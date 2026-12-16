import React, { useEffect, useRef, useState } from 'react'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { addPointLayer, bindInteraction, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import StormSimBar from '../../components/twin3d/StormSimBar'
import { STORM_PRESETS, useStormSim } from '../../components/twin3d/stormSim.js'

// 厂站分布地图：MapLibre 三维底座（Map3D）+ circle 点图层（T24-D 由 Leaflet 迁移）
// items: [{ id, name, lat, lng, size(0-1), color, label, popup(html), onEnter }]
// fitPad：沿用 Leaflet 语义 { paddingTopLeft:[左,上], paddingBottomRight:[右,下] }，转换为 m.fitPoints 的 pad [上,右,下,左]
// 厂名标签：底座没有字体 glyphs，不建 DOM marker，改为 hover 提示；点击弹出详情（沿用 items[].popup 与 onEnter）
const padOf = p => p ? [p.paddingTopLeft?.[1] ?? 250, p.paddingBottomRight?.[0] ?? 470, p.paddingBottomRight?.[1] ?? 110, p.paddingTopLeft?.[0] ?? 470] : undefined
const PLANT_LEGEND = [['#3ff2ff', '常态'], ['#ffc53d', '关注'], ['#ff4d4f', '告警']]
const PM_STYLE = `
.pm-gis { container-type: size; }
.pm-dock { position: absolute; z-index: 8; left: 50%; top: auto; bottom: 14px; transform: translateX(-50%); width: min(720px, calc(100% - 36px)); max-height: calc(100% - 20px); display: flex; flex-direction: column; gap: 6px; pointer-events: none; }
.pm-dock > * { pointer-events: auto; }
.pm-callout { overflow: hidden; padding: 5px 10px; border-radius: 10px; color: #e7fbff; background: rgba(6, 22, 40, .72); border: 1px solid rgba(125, 211, 252, .4); font-size: 12px; line-height: 1.35; text-overflow: ellipsis; white-space: nowrap; backdrop-filter: blur(14px); }
.pm-legend { position: relative; align-self: flex-start; }
.pm-legend > button { border: 1px solid rgba(166, 222, 255, .4); border-radius: 9px; padding: 4px 10px; background: rgba(6, 22, 40, .72); color: #e7f7ff; font: inherit; font-size: 12px; cursor: pointer; backdrop-filter: blur(12px); }
.pm-legend > button.on { border-color: rgba(103, 232, 249, .72); }
.pm-legend-pop { position: absolute; left: 0; bottom: calc(100% + 6px); display: flex; gap: 10px; padding: 7px 10px; border-radius: 10px; border: 1px solid rgba(166, 222, 255, .38); background: rgba(6, 20, 38, .84); color: #e7f3fb; font-size: 12px; white-space: nowrap; backdrop-filter: blur(14px); }
.pm-legend-pop span { display: inline-flex; align-items: center; gap: 5px; }
.pm-legend-pop i { width: 8px; height: 8px; border-radius: 50%; }
.pm-dock .storm-sim-bar, .pm-dock .storm-sim-bar.is-compact { position: relative; left: auto; right: auto; bottom: auto; width: 100%; max-width: 100%; transform: none; }
@container (max-height: 460px) {
  .pm-dock { top: auto; bottom: 8px; transform: translateX(-50%); width: min(720px, calc(100% - 16px)); }
  .pm-dock .storm-sim-footnote { display: none; }
}
`

function stormReadout(state) {
  const preset = STORM_PRESETS.find(item => item.key === state.preset)
  const label = preset?.label || (state.rainMmH >= 70 ? '特大暴雨' : state.rainMmH >= 35 ? '大暴雨' : state.rainMmH >= 8 ? '中雨' : '晴天基准')
  const tip = state.rainMmH >= 70 ? '厂站联排情景，地图已切暴雨光照' : state.rainMmH >= 35 ? '暴雨光照为本地情景' : state.rainMmH >= 8 ? '地图转阴，负荷提示为本地情景' : '地图保持晴空，厂站指标仍来自接口'
  return label + ' · ' + Math.round(state.rainMmH) + ' mm/h · ' + tip
}

function PlantStormDock() {
  const { state } = useStormSim()
  const [legendOpen, setLegendOpen] = useState(false)
  return <div className="pm-dock">
    <div className="pm-callout" role="status">本地暴雨推演 · {stormReadout(state)} · 不改写接口口径</div>
    <div className="pm-legend" data-testid="map-legend">
      <button type="button" className={legendOpen ? 'on' : ''} aria-expanded={legendOpen} onClick={() => setLegendOpen(open => !open)}>{legendOpen ? '收起图例' : '图例'}</button>
      {legendOpen && <div className="pm-legend-pop" role="list">{PLANT_LEGEND.map(([color, label]) => <span key={label}><i style={{ background: color }} />{label}</span>)}<span>圆点大小约等于规模</span></div>}
    </div>
    <StormSimBar scope="dispatch" compact />
  </div>
}

export default function PlantMap({ items, height = '100%', fitPad, showStorm = true, focusId }) {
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
    const focused = focusId == null ? null : pts.find(i => String(i.id) === String(focusId))
    if (focused) {
      m.flyTo([focused.lng, focused.lat], 13)
      const div = document.createElement('div'); div.className = 'ck-pop'; div.innerHTML = focused.popup || ''
      const btn = div.querySelector('[data-enter]'); if (btn && focused.onEnter) btn.onclick = () => focused.onEnter()
      popRef.current?.setLngLat([focused.lng, focused.lat]).setDOMContent(div).addTo(map)
    }
    // eslint-disable-next-line
  }, [ready, map, items, focusId])

  return <div className='ck-map-wrap pm-gis' style={{ height }}><style>{PM_STYLE}</style><Map3D m={m} />{showStorm && <PlantStormDock />}</div>
}
