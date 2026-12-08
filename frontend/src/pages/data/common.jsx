// 数据中台公共：取数（随组织切换刷新）、字典、状态标签、KPI/筛选小组件、图表 option 构造
import React from 'react'
import { Tag, fmt } from '../../components/ui'
import { useApi } from '../../api'
import { useApp } from '../../ctx'

// useData：useApi + 组织切换（ver）自动刷新
export function useData(fn, deps = []) {
  const { ver } = useApp() || {}
  return useApi(fn, [ver, ...deps])
}

// canDo：按当前用户角色权限码判断按钮是否可用（后端同样校验）
export function canDo(me, perm) {
  const p = me?.user?.role?.perms || ''
  return p === '*' || (',' + p + ',').includes(',' + perm + ',')
}

// ===== 字典 =====
export const SRC_STATUS = { online: ['在线', 'green'], delay: ['延迟', 'yellow'], offline: ['离线', 'red'] }
export const ISSUE_STATUS = { open: ['待整改', 'red'], fixing: ['整改中', 'yellow'], closed: ['已闭环', 'green'] }
export const APPLY_STATUS = { pending: ['待审批', 'yellow'], approved: ['已通过', 'green'], rejected: ['已驳回', 'red'] }
export const JOB_STATUS = { success: ['成功', 'green'], failed: ['失败', 'red'], running: ['运行中', 'blue'] }
export const REPORT_STATUS = { success: ['已上报', 'green'], failed: ['上报失败', 'red'], pending: ['待上报', 'yellow'] }
export const DEV_STATUS = { running: '运行', stopped: '停机', standby: '待机', maintain: '检修', fault: '故障', offline: '离线' }
export const LEVEL = { 1: ['严重', 'red'], 2: ['一般', 'orange'], 3: ['提示', 'blue'] }
export const LAYER_COLOR = { ODS: '#5b8ff9', DWD: '#2fb4ff', DWS: '#3ff2ff', ADS: '#2ee6a6' }
export const LAYER_DESC = { ODS: '贴源层', DWD: '明细层', DWS: '汇总层', ADS: '应用层' }
export const SEC_COLOR = { 公开: '#2ee6a6', 内部: '#2fb4ff', 敏感: '#ff8a3d' }

export const stTag = (dict, s) => { const [t, c] = dict[s] || [s, 'gray']; return <Tag c={c}>{t}</Tag> }
export const rateColor = r => r >= 98 ? '#2ee6a6' : r >= 95 ? '#3ff2ff' : r >= 90 ? '#ffc53d' : '#ff4d4f'
export const scoreColor = s => s >= 95 ? '#2ee6a6' : s >= 90 ? '#3ff2ff' : s >= 85 ? '#ffc53d' : '#ff4d4f'
const p2 = n => String(n).padStart(2, '0')
export const tsLabel = t => { if (!t) return '--'; const d = new Date(t); return `${p2(d.getMonth() + 1)}-${p2(d.getDate())} ${p2(d.getHours())}:${p2(d.getMinutes())}` }
export const big = v => v == null ? '--' : v >= 1e8 ? fmt(v / 1e8, 2) + ' 亿' : v >= 1e4 ? fmt(v / 1e4, 1) + ' 万' : fmt(v, 0)
export const secLabel = s => s == null ? '--' : s >= 3600 ? fmt(s / 3600, 1) + ' h' : s >= 60 ? fmt(s / 60, 1) + ' min' : fmt(s, 1) + ' s'

// ===== 小组件 =====
export function Kpi({ k, v, unit, c, sub }) {
  return <div className="dp-kpi"><div className="k">{k}</div>
    <div className="v num" style={c ? { color: c } : null}>{v ?? '--'}{unit && <small>{unit}</small>}</div>
    {sub && <div className="s">{sub}</div>}</div>
}

export function Kpis({ cols = 3, children, style }) {
  return <div className="dp-kpis" style={{ gridTemplateColumns: `repeat(${cols}, 1fr)`, ...style }}>{children}</div>
}

export function Seg({ value, options, onChange }) {
  return <div className="dp-seg">{options.map(([v, t]) => <button key={v} className={value === v ? 'on' : ''} onClick={() => onChange(v)}>{t}</button>)}</div>
}

export function Sel({ value, onChange, options, all = '全部' }) {
  return <select className="dp-sel" value={value} onChange={e => onChange(e.target.value)}>
    {all && <option value="">{all}</option>}
    {options.map(o => Array.isArray(o) ? <option key={o[0]} value={o[0]}>{o[1]}</option> : <option key={o} value={o}>{o}</option>)}
  </select>
}

// RateRow：名称 + 进度条 + 百分比
export function RateRow({ name, rate, extra, color }) {
  const c = color || rateColor(rate)
  return <div className="dp-rate"><span className="n" title={name}>{name}</span>
    <div className="dp-bar"><i style={{ width: `${Math.max(0, Math.min(100, rate || 0))}%`, background: c, boxShadow: `0 0 6px ${c}` }} /></div>
    <span className="p">{fmt(rate, 2)}%{extra && <em>{extra}</em>}</span></div>
}

// Loading/Empty 包装：state 来自 useApi
export function Box({ s, children }) {
  if (s.error) return <div className="empty">{s.error}</div>
  if (!s.data) return <div className="loading">加载中…</div>
  return children(s.data)
}

export function Msg({ msg }) {
  if (!msg) return null
  return <div className={'dp-msg ' + (msg.ok ? 'ok' : 'err')}>{msg.text}</div>
}

// ===== 图表 =====
const axisLabel = { color: '#7fb0dd', fontSize: 11 }
export const pieOpt = (data, { radius = ['50%', '74%'], center = ['32%', '52%'], colors, unit = '' } = {}) => ({
  tooltip: { trigger: 'item', formatter: `{b}<br/>{c}${unit}（{d}%）` },
  legend: { orient: 'vertical', right: 6, top: 'middle', textStyle: { color: '#9cc9f0', fontSize: 12 }, itemWidth: 10, itemHeight: 8 },
  ...(colors ? { color: colors } : {}),
  series: [{ type: 'pie', radius, center, label: { show: false }, itemStyle: { borderColor: '#021028', borderWidth: 2 }, data }],
})

export const grad = (a, b) => ({ type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: a }, { offset: 1, color: b }] })
export const hgrad = (a, b) => ({ type: 'linear', x: 0, y: 0, x2: 1, y2: 0, colorStops: [{ offset: 0, color: a }, { offset: 1, color: b }] })

// barOpt：分类柱状图（可横向），series=[{name,data,...}]
export const barOpt = (cats, series, { horizontal = false, grid, rotate = 0, yName } = {}) => {
  const c = { type: 'category', data: cats, axisLabel: { ...axisLabel, rotate, interval: 0 } }
  const v = { type: 'value', name: yName, nameTextStyle: { color: '#7fb0dd' }, axisLabel }
  return {
    grid: grid || { left: horizontal ? 92 : 46, right: 18, top: series.length > 1 || yName ? 30 : 12, bottom: horizontal ? 18 : 28 },
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    legend: series.length > 1 ? { textStyle: { color: '#9cc9f0' }, top: 0, right: 10, itemWidth: 12, itemHeight: 8 } : { show: false },
    xAxis: horizontal ? v : c, yAxis: horizontal ? { ...c, inverse: true } : v,
    series: series.map(s => ({ type: 'bar', barMaxWidth: 14, ...s })),
  }
}

// rateTrendOpt：柱（量）+ 线（率）双轴
export const rateTrendOpt = (cats, bars, rates, { barName, rateName, rateMin } = {}) => ({
  grid: { left: 52, right: 46, top: 32, bottom: 26 },
  tooltip: { trigger: 'axis' },
  legend: { textStyle: { color: '#9cc9f0' }, top: 0, right: 10, itemWidth: 12, itemHeight: 8 },
  xAxis: { type: 'category', data: cats, axisLabel },
  yAxis: [
    { type: 'value', axisLabel: { ...axisLabel, formatter: v => v >= 1e4 ? (v / 1e4).toFixed(0) + '万' : v } },
    { type: 'value', min: rateMin ?? (v => Math.max(0, Math.floor(v.min - 2))), max: 100, axisLabel: { ...axisLabel, formatter: '{value}%' }, splitLine: { show: false } },
  ],
  series: [
    { name: barName, type: 'bar', barMaxWidth: 16, data: bars, itemStyle: { color: grad('rgba(47,180,255,.9)', 'rgba(47,180,255,.15)') } },
    { name: rateName, type: 'line', yAxisIndex: 1, smooth: true, symbolSize: 5, data: rates, lineStyle: { color: '#2ee6a6' }, itemStyle: { color: '#2ee6a6' } },
  ],
})

export const lineOpt = (cats, series, { min, unit } = {}) => ({
  grid: { left: 46, right: 18, top: 30, bottom: 26 },
  tooltip: { trigger: 'axis' },
  legend: series.length > 1 ? { textStyle: { color: '#9cc9f0' }, top: 0, right: 10, itemWidth: 12, itemHeight: 8, type: 'scroll' } : { show: false },
  xAxis: { type: 'category', data: cats, boundaryGap: false, axisLabel },
  yAxis: { type: 'value', min, name: unit, nameTextStyle: { color: '#7fb0dd' }, axisLabel, scale: min == null },
  series: series.map(s => ({ type: 'line', smooth: true, showSymbol: false, ...s })),
})
