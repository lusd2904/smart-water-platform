// 供水（T20）/ 水利（T21）共用前端组件：地图底座、指标格、AI 结论卡、角色权限、流转按钮、告警列表、图表 option 构造
// 水利页面从 ../supply/common 引用；样式见 supply.css（前缀 sup-）
import React, { useEffect, useRef, useState } from 'react'
import L from 'leaflet'
import { Tag, fmt } from '../../components/ui'
import { TILE_URL, useApi } from '../../api'
import './supply.css'

// ===== 地图 =====
export const SUP_CENTER = [31.3, 120.66]

// useSupMap：Leaflet 地图（canvas 渲染 + 后端瓦片代理暗色底图），返回 [ref, map]
export function useSupMap({ zoom = 10, center = SUP_CENTER } = {}) {
  const ref = useRef()
  const [map, setMap] = useState(null)
  useEffect(() => {
    const m = L.map(ref.current, { preferCanvas: true, zoomControl: false, attributionControl: false, center, zoom, minZoom: 8, maxZoom: 18, zoomSnap: 0.5 })
    L.control.zoom({ position: 'bottomright' }).addTo(m)
    L.tileLayer(TILE_URL(), { maxZoom: 18 }).addTo(m)
    setMap(m)
    // ScreenFit 缩放后容器尺寸变化时刷新
    const ro = new ResizeObserver(() => m.invalidateSize())
    ro.observe(ref.current)
    return () => { ro.disconnect(); m.remove() }
    // eslint-disable-next-line
  }, [])
  return [ref, map]
}

export function SupMap({ mref, children, className = '' }) {
  return <div className={'sup-map ' + className}><div ref={mref} className="sup-map-in map-dark" />{children}</div>
}

export const supIcon = (cls, size = 14) => L.divIcon({ className: '', html: `<div class="sup-ico ${cls}"></div>`, iconSize: [size, size], iconAnchor: [size / 2, size / 2] })
export const supTip = (layer, html) => layer.bindTooltip(html, { className: 'sup-tt', direction: 'top', offset: [0, -6] })

export function supFit(map, pts, pad = 0.08) {
  const ok = (pts || []).filter(p => p && p[0] && p[1])
  if (!map || !ok.length) return
  if (ok.length === 1) { map.setView(ok[0], 13, { animate: false }); return }
  map.fitBounds(L.latLngBounds(ok).pad(pad), { animate: false })
}

// useSupLayer：deps 变化时在地图上重建一个图层组
export function useSupLayer(map, build, deps) {
  useEffect(() => {
    if (!map) return
    const g = L.layerGroup().addTo(map)
    build(g)
    return () => { g.remove() }
    // eslint-disable-next-line
  }, [map, ...deps])
}

// useSupFit：数据到达后按点位自适应视野（key 变化才重新适配，不打断用户缩放）
export function useSupFit(map, pts, key) {
  useEffect(() => {
    if (map && key) supFit(map, pts)
    // eslint-disable-next-line
  }, [map, key])
}

// ===== 小部件 =====
export function SupKpi({ k, v, unit, c, sub }) {
  return <div className="sup-kpi"><div className="k">{k}</div>
    <div className="v num" style={c ? { color: c } : null}>{v ?? '--'}{unit && <small>{unit}</small>}</div>
    {sub && <div className="s" title={typeof sub === 'string' ? sub : undefined}>{sub}</div>}</div>
}

export function SupSeg({ value, options, onChange }) {
  return <div className="sup-seg">{options.map(([v, t]) => <button key={v} className={value === v ? 'on' : ''} onClick={() => onChange(v)}>{t}</button>)}</div>
}

export function SupField({ label, children }) { return <div className="sup-field"><span>{label}</span><b>{children}</b></div> }

export function SupRate({ n, v, max = 100, c, text }) {
  const w = Math.max(0, Math.min(100, (v || 0) / max * 100))
  return <div className="sup-rate"><span className="n" title={n}>{n}</span>
    <div className="sup-bar"><i style={{ width: w + '%', ...(c ? { background: c, boxShadow: '0 0 6px ' + c } : {}) }} /></div>
    <span className="p">{text ?? fmt(v, 1) + '%'}</span></div>
}

// SupRing：环形百分比（CSS 绘制，不依赖 echarts gauge）
export function SupRing({ v, label, c = '#3ff2ff', size = 86, unit = '%', max = 100 }) {
  const p = Math.max(0, Math.min(100, (v || 0) / max * 100))
  return <div className="sup-ring" style={{ width: size, height: size, background: `conic-gradient(${c} ${p * 3.6}deg, rgba(0,120,255,.16) 0)`, boxShadow: `0 0 12px ${c}55` }}>
    <div><b className="num" style={{ color: c }}>{fmt(v, 1)}<small>{unit}</small></b><span>{label}</span></div></div>
}

// AI 结论卡：结论 + 依据 + 置信度 + 建议（写操作仅生成草稿/工单，需人工确认）
export function SupAi({ ai, title = '苏水智脑·水务大模型', level, children }) {
  if (!ai) return null
  const lv = level || ai.level || 'blue'
  return <div className={'sup-ai ' + lv}>
    <div className="h"><i className="spark" /><span className="brand">{title}</span>{ai.model && <span className="m">{ai.model}</span>}
      {ai.confidence != null && <span className="cf">置信度 <b className="num">{fmt(ai.confidence, 0)}%</b></span>}</div>
    <div className="c">{ai.conclusion}</div>
    {ai.evidence && <div className="e"><span>依据</span>{ai.evidence}</div>}
    {ai.action && <div className="a"><span>建议</span>{ai.action}</div>}
    {children}
  </div>
}

export function useSupToast() {
  const [msg, setMsg] = useState(null)
  useEffect(() => { if (!msg) return; const t = setTimeout(() => setMsg(null), 4200); return () => clearTimeout(t) }, [msg])
  const node = msg && <div className={'sup-toast ' + (msg.err ? 'err' : '')}>{msg.text}</div>
  return [node, (text, err) => setMsg({ text, err })]
}

// ===== 角色与权限 =====
// usePerm：取板块权限说明 { level, levelName, org, caps, rules }，按钮按 caps 显示（后端同样校验）
export function usePerm(fetch) {
  const p = useApi(fetch, [])
  return p.data || { caps: {}, rules: [] }
}

export function SupRole({ perm }) {
  if (!perm?.levelName) return null
  return <span className="sup-role" title={(perm.rules || []).join('\n')}>{perm.org} · {perm.levelName}</span>
}

// SupOps：流转按钮。next = { 状态: [[目标状态, 按钮名, 所需能力], ...] }，无能力的按钮不显示
export function SupOps({ row, next, caps, onMove, busy }) {
  const ops = (next[row.status] || []).filter(([, , cap]) => caps?.[cap])
  if (!ops.length) return <span className="sup-mute">—</span>
  return <span className="sup-ops">{ops.map(([s, n]) => <button key={s} disabled={busy} className={'btn sup-sm' + (s === 'rejected' ? ' ghost' : '')}
    onClick={e => { e.stopPropagation(); onMove(row, s) }}>{n}</button>)}</span>
}

// SupStatusTag：dict = { 状态: [颜色, 名称] }
export const supStatusTag = (dict, s) => <Tag c={dict[s]?.[0] || 'gray'}>{dict[s]?.[1] || s}</Tag>

// ===== 告警列表 =====
export const SUP_ALARM_LV = { 1: ['red', '严重'], 2: ['orange', '一般'], 3: ['yellow', '提示'] }
export function SupAlarms({ list, empty = '暂无告警' }) {
  if (!list) return <div className="loading">加载中…</div>
  if (!list.length) return <div className="empty">{empty}</div>
  return <div className="sup-als">{list.map((a, i) => <div key={i} className={'sup-al l' + a.level}>
    <Tag c={SUP_ALARM_LV[a.level]?.[0] || 'blue'}>{a.kind}</Tag>
    <div className="m"><b title={a.object}>{a.object}</b><span title={a.text}>{a.text}</span></div>
    <em>{a.unit}</em></div>)}</div>
}

// ===== 颜色与格式 =====
export const supNrwColor = v => v > 18 ? '#ff4d4f' : v > 12 ? '#ffc53d' : '#2ee6a6'
export const supRateColor = v => v >= 99 ? '#2ee6a6' : v >= 95 ? '#ffc53d' : '#ff4d4f'
export const supLoadColor = v => v > 100 ? '#ff4d4f' : v > 90 ? '#ff8a3d' : v > 75 ? '#ffc53d' : '#2ee6a6'
const pad2 = n => String(n).padStart(2, '0')
export const supTs = t => { if (!t) return '--'; const d = new Date(t); return `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}` }
export const supHH = t => { const d = new Date(t); return `${pad2(d.getHours())}:00` }

// ===== 图表 option 构造 =====
export const SUP_LEGEND = { textStyle: { color: '#9cc9f0', fontSize: 11 }, top: 0, right: 10, itemWidth: 12, itemHeight: 8, type: 'scroll' }
export const supGrad = (rgb, a = 0.35) => ({ type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: `rgba(${rgb},${a})` }, { offset: 1, color: `rgba(${rgb},0)` }] })
export const supHGrad = (a, b) => ({ type: 'linear', x: 0, y: 0, x2: 1, y2: 0, colorStops: [{ offset: 0, color: a }, { offset: 1, color: b }] })
export const supTimeAxis = (f = '{HH}:00') => ({ type: 'time', axisLabel: { color: '#7fb0dd', fontSize: 11, formatter: f, hideOverlap: true } })
export const supCatAxis = (data, extra = {}) => ({ type: 'category', data, axisLabel: { color: '#7fb0dd', fontSize: 11, hideOverlap: true, ...extra } })
export const supValAxis = (name, extra = {}) => ({ type: 'value', name, nameTextStyle: { color: '#7fb0dd', fontSize: 11 }, scale: true, axisLabel: { color: '#7fb0dd', fontSize: 11 }, ...extra })
export const supLine = (name, data, color, extra = {}) => ({ name, type: 'line', smooth: true, showSymbol: false, data, lineStyle: { color, width: 2 }, itemStyle: { color }, ...extra })
export const supBar = (name, data, color, extra = {}) => ({ name, type: 'bar', barMaxWidth: 14, data, itemStyle: { color }, ...extra })
export const supLimit = (v, text, color = '#ff4d4f') => ({ silent: true, symbol: 'none', lineStyle: { color, type: 'dashed' }, label: { color, formatter: text, position: 'insideEndTop', fontSize: 11 }, data: [{ yAxis: v }] })
export const supPie = (data, { radius = ['50%', '74%'], center = ['32%', '52%'], colors } = {}) => ({
  tooltip: { trigger: 'item', formatter: '{b}<br/>{c}（{d}%）' },
  legend: { orient: 'vertical', right: 8, top: 'middle', textStyle: { color: '#9cc9f0', fontSize: 12 }, itemWidth: 10, itemHeight: 8 },
  ...(colors ? { color: colors } : {}),
  series: [{ type: 'pie', radius, center, label: { show: false }, itemStyle: { borderColor: '#021028', borderWidth: 2 }, data }],
})
