import { T29supfKpi as HudKpi } from './t29supf-ui'
// 供水（T20）/ 水利（T21）共用前端部件：地图悬浮件与点位气泡（MapLibre 三维底座与 A 范式舞台见 stage3d.jsx）、角色权限、告警列表、图表 option 构造
// 水利页面从 ../supply/common 引用；样式见 supply.css（前缀 sup-，只放页面布局与内容排版）
// T23 C4：KPI / 分段 / AI 卡 / 预警列表统一由 components/hud 渲染，SupKpi / SupSeg / SupAi / SupAlarms 仅为薄封装（保留旧调用签名）
import React, { useEffect, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { fmt } from '../../components/ui'
import { useApi } from '../../api'
import { HudSeg, HudAiCard, HudAlertList, HudTag, HudDropdown, Icon } from '../../components/hud'
import './supply.css'

// ===== HUD 配色（与 styles/hud-tokens.css 的 --hud-* 一致；ECharts / MapLibre 需要具体色值） =====
export const SUP_C = {
  primary: '#38bdf8', aqua: '#2dd4bf', ai: '#a78bfa', ok: '#34d399', warn: '#fbbf24',
  orange: '#fb923c', danger: '#f87171', blue: '#60a5fa', muted: '#7f9bb8', t2: '#cbd5e1',
}

// ===== 地图（T24-F：Leaflet 版底座已移除，三维底座见 stage3d.jsx）=====
// A 范式顶部 KPI 条高度（stage3d.jsx 的 SupStage3D 使用）
export const SUP_KPI_H = 112
// 地图区悬浮件：pos = tl（左上，图层开关 / 图例）| tr（右上）
export function SupFloat({ pos = 'tl', className = '', children, style }) {
  return <div className={'sup-a-float ' + pos + (className ? ' ' + className : '')} style={style}>{children}</div>
}

// 点位气泡（.hud-map-popup）：rows = [[名称, 值, 颜色?]]；foot 放深链或白名单写操作
export function SupPop({ icon = 'pin', title, sub, color = SUP_C.primary, rows = [], foot, onClose, className = '', style }) {
  if (!title) return null
  return <div className={'hud-map-popup sup-a-pop' + (className ? ' ' + className : '')} style={{ borderColor: color + '88', ...style }}>
    <div className="ph"><div className="ic" style={{ color, borderColor: color + '73', background: color + '24' }}><Icon n={icon} s={17} /></div>
      <div style={{ minWidth: 0 }}><b title={title}>{title}</b>{sub && <span style={{ color }}>{sub}</span>}</div>
      {onClose && <span className="x" onClick={onClose} title="关闭"><Icon n="x" s={14} /></span>}</div>
    {rows.length > 0 && <div className="pb">{rows.map(([k, v, c], i) => <div key={i}><span>{k}</span><b style={c ? { color: c } : null} title={typeof v === 'string' ? v : undefined}>{v ?? '--'}</b></div>)}</div>}
    {foot && <div className="pf">{foot}</div>}
  </div>
}

// ===== 小部件（薄封装 components/hud，不自造样式） =====
export function SupKpi({ k, v, unit, c, sub, icon, trend, glow, onClick }) {
  const missing = v == null || v === '' || v === '--'
  return <HudKpi k={k} v={missing ? null : v} unit={unit} color={missing ? SUP_C.muted : c} sub={sub} icon={icon} trend={missing ? undefined : trend} glow={missing ? undefined : glow} onClick={onClick} />
}

export function SupSeg({ value, options, onChange, style }) {
  return <HudSeg items={options.map(([k, t]) => ({ k, t }))} value={value} onChange={onChange} style={style} />
}

const SUP_CHAIN_ITEMS = [
  { k: 'overview', t: '1.综合一张图', group: '全链态势', r: '总览', to: '/supply/overview' },
  { k: 'raw', t: '2.原水一张图', group: '水源制水', r: '原水', to: '/supply/source?view=raw' },
  { k: 'plant', t: '3.制水生产', group: '水源制水', r: '水厂', to: '/supply/source?view=plant' },
  { k: 'network', t: '4.管网与关阀', group: '输配漏损', r: '管网', to: '/supply/leak?view=network' },
  { k: 'leak', t: '5.漏损与五级分区', group: '输配漏损', r: 'DMA', to: '/supply/leak?view=cjj92' },
  { k: 'secondary', t: '6.二次供水', group: '终端服务', r: '泵房', to: '/supply/secondary' },
  { k: 'quality', t: '7.水质保障', group: '终端服务', r: '水质', to: '/supply/quality' },
  { k: 'dispatch', t: '8.供水调度', group: '终端服务', r: '调度', to: '/supply/dispatch' },
  { k: 'rural', t: '农村供水', group: '终端服务', r: '村镇', to: '/supply/rural-supply' },
]

export function SupChainMenu({ active, align = 'left' }) {
  const go = useNavigate()
  const { pathname, search } = useLocation()
  const current = SUP_CHAIN_ITEMS.find(m => active ? m.k === active : (pathname + search).startsWith(m.to)) || SUP_CHAIN_ITEMS[0]
  return (
    <HudDropdown
      value={current.k}
      icon="layers"
      align={align}
      menuWidth={230}
      label={`供水全链 · ${current.t}`}
      title="供水业务全链快速切换（水源→制水→管网→DMA→二供→水质→调度）"
      items={SUP_CHAIN_ITEMS}
      onChange={(_, item) => { if (item?.to) go(item.to) }}
    />
  )
}

export function SupField({ label, children }) { return <div className="sup-field"><span>{label}</span><b>{children}</b></div> }

export function SupRate({ n, v, max = 100, c, text }) {
  if (v == null) return <div className="sup-mute">{n} · 缺测（未接入）</div>
  const w = Math.max(0, Math.min(100, v / max * 100))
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
export const supStatusTag = (dict, s) => <HudTag c={dict[s]?.[0] || 'gray'}>{dict[s]?.[1] || s || '缺测（未接入）'}</HudTag>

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
export const supNrwColor = v => v == null ? SUP_C.muted : v > 18 ? SUP_C.danger : v > 12 ? SUP_C.warn : SUP_C.ok
export const supRateColor = v => v == null ? SUP_C.muted : v >= 99 ? SUP_C.ok : v >= 95 ? SUP_C.warn : SUP_C.danger
export const supLoadColor = v => v == null ? SUP_C.muted : v > 100 ? SUP_C.danger : v > 90 ? SUP_C.orange : v > 75 ? SUP_C.warn : SUP_C.ok
const pad2 = n => String(n).padStart(2, '0')
export const supTs = t => { if (!t) return '--'; const d = new Date(t); return `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}` }
export const supHH = t => { const d = new Date(t); return `${pad2(d.getHours())}:00` }

// ===== 图表 option 构造（深色 HUD 配色） =====
// 图例居中：左右两侧顶部是 Y 轴名称（双轴图右侧也有），靠边放会与轴名重叠
export const SUP_LEGEND = { textStyle: { color: '#94b2d0', fontSize: 11 }, top: 0, left: 'center', itemWidth: 12, itemHeight: 8, type: 'scroll' }
export const supGrad = (rgb, a = 0.35) => ({ type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: `rgba(${rgb},${a})` }, { offset: 1, color: `rgba(${rgb},0)` }] })
export const supHGrad = (a, b) => ({ type: 'linear', x: 0, y: 0, x2: 1, y2: 0, colorStops: [{ offset: 0, color: a }, { offset: 1, color: b }] })
const AX = '#7f9bb8'
export const supTimeAxis = (f = '{HH}:00') => ({ type: 'time', axisLabel: { color: AX, fontSize: 11, formatter: f, hideOverlap: true } })
export const supCatAxis = (data, extra = {}) => ({ type: 'category', data, axisLabel: { color: AX, fontSize: 11, hideOverlap: true, ...extra } })
export const supValAxis = (name, extra = {}) => ({ type: 'value', name, nameTextStyle: { color: AX, fontSize: 11 }, scale: true, axisLabel: { color: AX, fontSize: 11 }, ...extra })
export const supLine = (name, data, color, extra = {}) => ({ name, type: 'line', smooth: true, showSymbol: false, data, lineStyle: { color, width: 2 }, itemStyle: { color }, ...extra, connectNulls: false })
export const supBar = (name, data, color, extra = {}) => ({ name, type: 'bar', barMaxWidth: 14, data, itemStyle: { color, borderRadius: [3, 3, 0, 0] }, ...extra })
export const supLimit = (v, text, color = SUP_C.danger) => ({ silent: true, symbol: 'none', lineStyle: { color, type: 'dashed' }, label: { color, formatter: text, position: 'insideEndTop', fontSize: 11 }, data: [{ yAxis: v }] })
export const supPie = (data, { radius = ['50%', '74%'], center = ['32%', '52%'], colors } = {}) => ({
  tooltip: { trigger: 'item', formatter: '{b}<br/>{c}（{d}%）' },
  legend: { orient: 'vertical', right: 8, top: 'middle', textStyle: { color: '#94b2d0', fontSize: 12 }, itemWidth: 10, itemHeight: 8 },
  ...(colors ? { color: colors } : {}),
  series: [{ type: 'pie', radius, center, label: { show: false }, itemStyle: { borderColor: '#0b1a31', borderWidth: 2 }, data }],
})
