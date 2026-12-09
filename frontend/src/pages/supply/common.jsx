// 供水（T20）/ 水利（T21）共用前端部件：地图底座、A 范式全屏舞台、角色权限、告警列表、图表 option 构造
// 水利页面从 ../supply/common 引用；样式见 supply.css（前缀 sup-，只放页面布局与内容排版）
// T23 C4：KPI / 分段 / AI 卡 / 预警列表统一由 components/hud 渲染，SupKpi / SupSeg / SupAi / SupAlarms 仅为薄封装（保留旧调用签名）
import React, { useEffect, useRef, useState } from 'react'
import L from 'leaflet'
import { fmt } from '../../components/ui'
import { TILE_URL, useApi } from '../../api'
import { HudStage, HudCols, HudKpi, HudSeg, HudAiCard, HudAlertList, HudTag, Icon } from '../../components/hud'
import './supply.css'

// ===== HUD 配色（与 styles/hud-tokens.css 的 --hud-* 一致；ECharts / Leaflet 需要具体色值） =====
export const SUP_C = {
  primary: '#38bdf8', aqua: '#2dd4bf', ai: '#a78bfa', ok: '#34d399', warn: '#fbbf24',
  orange: '#fb923c', danger: '#f87171', blue: '#60a5fa', muted: '#7f9bb8', t2: '#cbd5e1',
}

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

// SupStage：A 范式（GIS 全屏）——地图铺满 1920×1080 舞台，顶部 ≤5 张 KPI，两侧 HudCols 410px 可折叠浮层
// children 为地图区内的悬浮件（SupFloat 图例 / SupPop 点位气泡）；底部居中留给全局 AI 提问条
export const SUP_KPI_H = 112
export function SupStage({ mref, kpis, left, right, children }) {
  return <HudStage bg={<SupMap mref={mref} className="full" />}>
    {kpis && <div className="sup-a-top">{kpis}</div>}
    <HudCols left={left} right={right} top={kpis ? SUP_KPI_H : 0} />
    {children}
  </HudStage>
}

// 地图区悬浮件：pos = tl（左上，图层开关 / 图例）| tr（右上）
export function SupFloat({ pos = 'tl', children, style }) {
  return <div className={'sup-a-float ' + pos} style={style}>{children}</div>
}

// 点位气泡（.hud-map-popup）：rows = [[名称, 值, 颜色?]]；foot 放深链或白名单写操作
export function SupPop({ icon = 'pin', title, sub, color = SUP_C.primary, rows = [], foot, onClose, style }) {
  if (!title) return null
  return <div className="hud-map-popup sup-a-pop" style={{ borderColor: color + '88', ...style }}>
    <div className="ph"><div className="ic" style={{ color, borderColor: color + '73', background: color + '24' }}><Icon n={icon} s={17} /></div>
      <div style={{ minWidth: 0 }}><b title={title}>{title}</b>{sub && <span style={{ color }}>{sub}</span>}</div>
      {onClose && <span className="x" onClick={onClose} title="关闭"><Icon n="x" s={14} /></span>}</div>
    {rows.length > 0 && <div className="pb">{rows.map(([k, v, c], i) => <div key={i}><span>{k}</span><b style={c ? { color: c } : null} title={typeof v === 'string' ? v : undefined}>{v ?? '--'}</b></div>)}</div>}
    {foot && <div className="pf">{foot}</div>}
  </div>
}

export const supIcon = (cls, size = 14) => L.divIcon({ className: '', html: `<div class="sup-ico ${cls}"></div>`, iconSize: [size, size], iconAnchor: [size / 2, size / 2] })
// 点位悬停气泡：Leaflet tooltip 套 .hud-map-popup 玻璃样式
export const supTip = (layer, html) => layer.bindTooltip(html, { className: 'sup-tt hud-map-popup', direction: 'top', offset: [0, -6] })

export function supFit(map, pts, pad = 0.08) {
  const ok = (pts || []).filter(p => p && p[0] && p[1])
  if (!map || !ok.length) return
  if (ok.length === 1) { map.setView(ok[0], 13, { animate: false }); return }
  map.fitBounds(L.latLngBounds(ok).pad(pad), { animate: false })
}
// A 范式下两侧浮层遮住地图左右各 ~440px、顶部 KPI 条：适配视野时留出内边距
export const SUP_STAGE_PAD = { paddingTopLeft: [470, 260], paddingBottomRight: [470, 90] }
export function supFitStage(map, pts) {
  const ok = (pts || []).filter(p => p && p[0] && p[1])
  if (!map || !ok.length) return
  if (ok.length === 1) { map.setView(ok[0], 13, { animate: false }); return }
  map.fitBounds(L.latLngBounds(ok), { animate: false, ...SUP_STAGE_PAD })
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

// useSupFit：数据到达后按点位自适应视野（key 变化才重新适配，不打断用户缩放）；stage=true 时按 A 范式留边
export function useSupFit(map, pts, key, stage) {
  useEffect(() => {
    if (map && key) (stage ? supFitStage : supFit)(map, pts)
    // eslint-disable-next-line
  }, [map, key])
}

// ===== 小部件（薄封装 components/hud，不自造样式） =====
export function SupKpi({ k, v, unit, c, sub, icon, trend, glow, onClick }) {
  return <HudKpi k={k} v={v ?? '--'} unit={unit} color={c} sub={sub} icon={icon} trend={trend} glow={glow} onClick={onClick} />
}

export function SupSeg({ value, options, onChange, style }) {
  return <HudSeg items={options.map(([k, t]) => ({ k, t }))} value={value} onChange={onChange} style={style} />
}

export function SupField({ label, children }) { return <div className="sup-field"><span>{label}</span><b>{children}</b></div> }

export function SupRate({ n, v, max = 100, c, text }) {
  const w = Math.max(0, Math.min(100, (v || 0) / max * 100))
  return <div className="sup-rate"><span className="n" title={n}>{n}</span>
    <div className="sup-bar"><i style={{ width: w + '%', ...(c ? { background: c } : {}) }} /></div>
    <span className="p">{text ?? fmt(v, 1) + '%'}</span></div>
}

// AI 结论卡：结论 + 依据 + 置信度 + 建议（写操作仅生成草稿/工单，需人工确认；按钮由调用方经 extra 传入）
export function SupAi({ ai, title = '苏水智脑 · 水务大模型', extra, children, style }) {
  if (!ai) return null
  return <HudAiCard title={ai.model ? `${title} · ${ai.model}` : title} conclusion={ai.conclusion} basis={ai.evidence}
    conf={ai.confidence} tips={ai.action ? [ai.action] : undefined} extra={extra} style={style}>{children}</HudAiCard>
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

// supStatusTag：dict = { 状态: [颜色, 名称] }
export const supStatusTag = (dict, s) => <HudTag c={dict[s]?.[0] || 'gray'}>{dict[s]?.[1] || s}</HudTag>

// ===== 告警列表（HudAlertList；字段 level / kind / object / text / unit） =====
export const SUP_ALARM_LV = { 1: ['red', '严重'], 2: ['orange', '一般'], 3: ['yellow', '提示'] }
export const supAlarmItems = list => list && list.map((a, i) => ({
  id: i, lv: a.level || 4, tag: <HudTag c={SUP_ALARM_LV[a.level]?.[0] || 'blue'}>{a.kind}</HudTag>,
  title: [a.object, a.text].filter(Boolean).join(' · '), time: a.unit,
}))
export function SupAlarms({ list, empty = '暂无告警', max, deep }) {
  return <HudAlertList items={supAlarmItems(list)} empty={empty} max={max} deep={deep} />
}

// ===== 颜色与格式 =====
export const supNrwColor = v => v > 18 ? SUP_C.danger : v > 12 ? SUP_C.warn : SUP_C.ok
export const supRateColor = v => v >= 99 ? SUP_C.ok : v >= 95 ? SUP_C.warn : SUP_C.danger
export const supLoadColor = v => v > 100 ? SUP_C.danger : v > 90 ? SUP_C.orange : v > 75 ? SUP_C.warn : SUP_C.ok
const pad2 = n => String(n).padStart(2, '0')
export const supTs = t => { if (!t) return '--'; const d = new Date(t); return `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}` }
export const supHH = t => { const d = new Date(t); return `${pad2(d.getHours())}:00` }

// ===== 图表 option 构造（深色 HUD 配色） =====
export const SUP_LEGEND = { textStyle: { color: '#94b2d0', fontSize: 11 }, top: 0, right: 10, itemWidth: 12, itemHeight: 8, type: 'scroll' }
export const supGrad = (rgb, a = 0.35) => ({ type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: `rgba(${rgb},${a})` }, { offset: 1, color: `rgba(${rgb},0)` }] })
export const supHGrad = (a, b) => ({ type: 'linear', x: 0, y: 0, x2: 1, y2: 0, colorStops: [{ offset: 0, color: a }, { offset: 1, color: b }] })
const AX = '#7f9bb8'
export const supTimeAxis = (f = '{HH}:00') => ({ type: 'time', axisLabel: { color: AX, fontSize: 11, formatter: f, hideOverlap: true } })
export const supCatAxis = (data, extra = {}) => ({ type: 'category', data, axisLabel: { color: AX, fontSize: 11, hideOverlap: true, ...extra } })
export const supValAxis = (name, extra = {}) => ({ type: 'value', name, nameTextStyle: { color: AX, fontSize: 11 }, scale: true, axisLabel: { color: AX, fontSize: 11 }, ...extra })
export const supLine = (name, data, color, extra = {}) => ({ name, type: 'line', smooth: true, showSymbol: false, data, lineStyle: { color, width: 2 }, itemStyle: { color }, ...extra })
export const supBar = (name, data, color, extra = {}) => ({ name, type: 'bar', barMaxWidth: 14, data, itemStyle: { color, borderRadius: [3, 3, 0, 0] }, ...extra })
export const supLimit = (v, text, color = SUP_C.danger) => ({ silent: true, symbol: 'none', lineStyle: { color, type: 'dashed' }, label: { color, formatter: text, position: 'insideEndTop', fontSize: 11 }, data: [{ yAxis: v }] })
export const supPie = (data, { radius = ['50%', '74%'], center = ['32%', '52%'], colors } = {}) => ({
  tooltip: { trigger: 'item', formatter: '{b}<br/>{c}（{d}%）' },
  legend: { orient: 'vertical', right: 8, top: 'middle', textStyle: { color: '#94b2d0', fontSize: 12 }, itemWidth: 10, itemHeight: 8 },
  ...(colors ? { color: colors } : {}),
  series: [{ type: 'pie', radius, center, label: { show: false }, itemStyle: { borderColor: '#0b1a31', borderWidth: 2 }, data }],
})
