import React, { useEffect, useRef } from 'react'
import L from 'leaflet'
import { TILE_URL } from '../../api'

// 厂站分布地图：Leaflet + 高德底图（theme.css 的 .map-dark 暗色滤镜）
// items: [{ id, name, lat, lng, size(0-1), color, label, popup(html), onEnter }]
// fitPad：全屏舞台下两侧浮层遮挡区域（Leaflet fitBounds 的 paddingTopLeft / paddingBottomRight）
export default function PlantMap({ items, height = '100%', fitPad }) {
  const el = useRef(), map = useRef(), layer = useRef()
  useEffect(() => {
    const m = L.map(el.current, { zoomControl: false, attributionControl: false, zoomSnap: .25 }).setView([31.32, 120.65], 10.5)
    L.tileLayer(TILE_URL(), { maxZoom: 18 }).addTo(m)
    L.control.zoom({ position: 'bottomright' }).addTo(m)
    layer.current = L.layerGroup().addTo(m); map.current = m
    return () => m.remove()
  }, [])
  useEffect(() => {
    const m = map.current, g = layer.current
    if (!m || !items) return
    g.clearLayers()
    const pts = items.filter(i => i.lat && i.lng)
    pts.forEach(i => {
      const r = 8 + (i.size || 0) * 10
      L.circleMarker([i.lat, i.lng], { radius: r * 2.2, color: i.color, weight: 1, opacity: .35, fillColor: i.color, fillOpacity: .08, interactive: false }).addTo(g)
      const icon = L.divIcon({ className: '', iconSize: [r * 2, r * 2], iconAnchor: [r, r],
        html: `<div class="ck-pulse" style="width:${r * 2}px;height:${r * 2}px;color:${i.color};background:radial-gradient(circle,${i.color} 0 35%,${i.color}55 36% 100%);box-shadow:0 0 14px ${i.color}"></div>` })
      const mk = L.marker([i.lat, i.lng], { icon }).addTo(g)
      mk.bindTooltip(i.label || i.name, { permanent: true, direction: 'right', offset: [r + 2, 0], className: 'ck-lbl' })
      if (i.popup) {
        const div = document.createElement('div'); div.className = 'ck-pop'; div.innerHTML = i.popup
        const btn = div.querySelector('[data-enter]'); if (btn && i.onEnter) btn.onclick = () => i.onEnter()
        mk.bindPopup(div, { closeButton: false })
      }
    })
    if (pts.length > 1) m.fitBounds(L.latLngBounds(pts.map(p => [p.lat, p.lng])).pad(.15), { maxZoom: 12, ...fitPad })
    else if (pts.length === 1) m.setView([pts[0].lat, pts[0].lng], 13)
  }, [items])
  return <div className="ck-map-wrap" style={{ height }}><div ref={el} className="ck-map map-dark" /></div>
}
