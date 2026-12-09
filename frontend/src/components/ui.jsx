import React, { useEffect, useLayoutEffect, useRef, useState } from 'react'
// echarts 按需引入：只注册平台实际用到的图表/组件（新增图表类型需在此登记），避免整包进入首屏
import * as echarts from 'echarts/core'
import { LineChart, BarChart, PieChart, HeatmapChart, GraphChart, RadarChart, CustomChart } from 'echarts/charts'
import { GridComponent, TooltipComponent, LegendComponent, TitleComponent, MarkLineComponent, MarkPointComponent, DataZoomComponent, VisualMapComponent, RadarComponent } from 'echarts/components'
import { LabelLayout } from 'echarts/features'
import { CanvasRenderer } from 'echarts/renderers'
echarts.use([LineChart, BarChart, PieChart, HeatmapChart, GraphChart, RadarChart, CustomChart,
  GridComponent, TooltipComponent, LegendComponent, TitleComponent, MarkLineComponent, MarkPointComponent, DataZoomComponent, VisualMapComponent, RadarComponent,
  LabelLayout, CanvasRenderer])

// ScreenFit：1920×1080 设计稿等比缩放铺满窗口
export function ScreenFit({ children }) {
  const [s, setS] = useState(1)
  useLayoutEffect(() => {
    const f = () => setS(Math.min(window.innerWidth / 1920, window.innerHeight / 1080))
    f(); window.addEventListener('resize', f); return () => window.removeEventListener('resize', f)
  }, [])
  const left = (window.innerWidth - 1920 * s) / 2, top = (window.innerHeight - 1080 * s) / 2
  return <div className="screen-fit" style={{ transform: `translate(${left}px,${top}px) scale(${s})` }}>{children}</div>
}

// T23：外观由 theme.css 统一为 HUD 玻璃面板；新增 ai（紫色 AI 面板），旧 props 不变
export function Panel({ title, ext, children, style, bodyStyle, className = '', ai }) {
  return <div className={'panel ' + (ai ? 'ai ' : '') + className} style={style}>
    {title && <div className="panel-h">{title}{ext && <div className="ext">{ext}</div>}</div>}
    <div className="panel-b" style={bodyStyle}>{children}</div>
  </div>
}

export function Stat({ k, v, unit, d, color }) {
  return <div className="stat"><div className="k">{k}</div>
    <div className="v" style={color ? { color } : null}>{v ?? '--'}{unit && <small>{unit}</small>}</div>
    {d && <div className="d">{d}</div>}</div>
}

export const fmt = (v, n = 1) => v == null || isNaN(v) ? '--' : Number(v).toLocaleString('zh-CN', { maximumFractionDigits: n, minimumFractionDigits: 0 })

// 通用 ECharts 封装（深色主题默认值在 baseOption）
// T23：HUD 配色（与 styles/hud-tokens.css 的 --hud-* 对齐），tooltip 玻璃底
export const HUD_COLORS = ['#38bdf8', '#2dd4bf', '#34d399', '#fbbf24', '#fb923c', '#a78bfa', '#f87171', '#60a5fa']
const axisCommon = { axisLine: { lineStyle: { color: 'rgba(148,195,240,.22)' } }, axisTick: { show: false }, axisLabel: { color: '#88a9ca' }, splitLine: { lineStyle: { color: 'rgba(148,195,240,.08)', type: 'dashed' } }, nameTextStyle: { color: '#7f9bb8' } }
export const baseOption = {
  backgroundColor: 'transparent', textStyle: { color: '#94b2d0', fontFamily: '"PingFang SC","Microsoft YaHei",sans-serif' },
  color: HUD_COLORS,
  grid: { left: 50, right: 20, top: 30, bottom: 28 },
  tooltip: { trigger: 'axis', backgroundColor: 'rgba(10,24,46,.92)', borderColor: 'rgba(56,189,248,.42)', borderWidth: 1, padding: [8, 12],
    textStyle: { color: '#e2e8f0', fontSize: 12 }, extraCssText: 'border-radius:10px;backdrop-filter:blur(18px);box-shadow:0 12px 32px rgba(0,0,0,.45);',
    axisPointer: { lineStyle: { color: 'rgba(56,189,248,.45)' }, shadowStyle: { color: 'rgba(56,189,248,.06)' } } },
  legend: { textStyle: { color: '#94b2d0' }, top: 0, right: 10, itemWidth: 12, itemHeight: 8, icon: 'roundRect' },
}
export function Chart({ option, style, onClick }) {
  const ref = useRef(), inst = useRef()
  useEffect(() => {
    inst.current = echarts.init(ref.current)
    const ro = new ResizeObserver(() => inst.current?.resize()); ro.observe(ref.current)
    return () => { ro.disconnect(); inst.current.dispose() }
  }, [])
  useEffect(() => {
    if (!option) return
    const o = { ...baseOption, ...option }
    ;['xAxis', 'yAxis'].forEach(a => {
      if (o[a]) o[a] = (Array.isArray(o[a]) ? o[a] : [o[a]]).map(x => ({ ...axisCommon, ...x }))
    })
    inst.current.setOption(o, true)
  }, [option])
  useEffect(() => {
    if (!onClick) return
    inst.current.on('click', onClick); return () => inst.current.off('click', onClick)
  }, [onClick])
  return <div ref={ref} style={{ width: '100%', height: '100%', ...style }} />
}

export function Tag({ c = 'blue', children }) { return <span className={'tag ' + c}>{children}</span> }

export const statusTag = s => ({
  running: <Tag c="green">运行</Tag>, stopped: <Tag c="gray">备用/停机</Tag>, standby: <Tag c="gray">待机</Tag>, fault: <Tag c="red">故障</Tag>,
  maintain: <Tag c="yellow">检修</Tag>, offline: <Tag c="gray">离线</Tag>, normal: <Tag c="green">正常</Tag>, damaged: <Tag c="red">破损</Tag>,
  silted: <Tag c="yellow">淤积</Tag>, missing_cover: <Tag c="red">井盖缺失</Tag>, open: <Tag c="red">未处理</Tag>, ack: <Tag c="yellow">已确认</Tag>,
  closed: <Tag c="gray">已关闭</Tag>, draft: <Tag c="gray">草稿</Tag>, pending: <Tag c="yellow">待派发</Tag>, processing: <Tag c="blue">处理中</Tag>,
  review: <Tag c="orange">待验收</Tag>, done: <Tag c="green">已完成</Tag>,
}[s] || <Tag c="gray">{s}</Tag>)

// 分页表格：columns=[{k,t,r?:(row)=>node,w?}]
export function DataTable({ columns, rows, onRow, selected, rowKey = 'id' }) {
  if (!rows) return <div className="loading">加载中…</div>
  if (!rows.length) return <div className="empty">暂无数据</div>
  return <table className="tb"><thead><tr>{columns.map(c => <th key={c.k} style={{ width: c.w }}>{c.t}</th>)}</tr></thead>
    <tbody>{rows.map(r => <tr key={r[rowKey]} className={selected === r[rowKey] ? 'sel' : ''} onClick={() => onRow?.(r)} style={{ cursor: onRow ? 'pointer' : undefined }}>
      {columns.map(c => <td key={c.k}>{c.r ? c.r(r) : r[c.k]}</td>)}</tr>)}</tbody></table>
}

export function Pager({ page, size, total, onChange }) {
  const pages = Math.max(1, Math.ceil(total / size))
  return <div className="pager">共 <b className="num" style={{ color: '#fff' }}>{fmt(total, 0)}</b> 条
    <button className="btn ghost" disabled={page <= 1} onClick={() => onChange(page - 1)}>上一页</button>
    <span className="num">{page} / {pages}</span>
    <button className="btn ghost" disabled={page >= pages} onClick={() => onChange(page + 1)}>下一页</button></div>
}

export function Drawer({ title, onClose, children, width = 560 }) {
  return <><div className="mask" onClick={onClose} />
    <div className="drawer" style={{ width }}><div className="panel-h">{title}<div className="ext"><button className="btn ghost" onClick={onClose}>关闭</button></div></div>
      <div className="panel-b">{children}</div></div></>
}
