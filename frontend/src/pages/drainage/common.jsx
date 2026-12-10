// 排水模块公共：地图底座、字典、图表 option 构造、时序曲线
import React, { useEffect, useRef, useState } from 'react'
import L from 'leaflet'
import { Chart, fmt } from '../../components/ui'
import { HudTag as Tag, Icon } from '../../components/hud'
import { api } from './api'
import { TILE_URL } from '../../api'

// ===== 字典 =====
export const KIND_NET = { WS: '污水', YS: '雨水', HL: '合流' }
export const NET_COLOR = { WS: '#ffb547', YS: '#2fb4ff', HL: '#b37feb' }
export const PUMP_KIND = { sewage: '污水提升', rain: '雨水排涝', integrated: '一体化', storage: '调蓄池' }
export const PUMP_STATUS = { running: '运行', standby: '待机', fault: '故障', stopped: '停机', maintain: '检修', offline: '离线' }
export const OUT_KIND = { rain: '雨水排口', cso: '合流溢流口', plant: '厂区排口' }
export const OUT_STATUS = { normal: '正常', silted: '淤堵', damaged: '破损' }
export const RURAL_STATUS = { running: '运行', offline: '离线', fault: '故障' }
export const PT_KIND = { level: '液位', flow: '流量', quality: '水质', rain: '雨量', gas: '有毒气体' }
export const STATUS_COLOR = { running: '#2ee6a6', standby: '#8aa', stopped: '#8aa', fault: '#ff4d4f', offline: '#ffc53d', maintain: '#ffc53d' }

export const riskColor = r => r >= 85 ? '#ff4d4f' : r >= 70 ? '#ff8a3d' : r >= 40 ? '#ffc53d' : '#2ee6a6'
export const riskTag = r => <Tag c={r >= 85 ? 'red' : r >= 70 ? 'orange' : r >= 40 ? 'yellow' : 'green'}>{fmt(r, 0)}</Tag>
export const hhRiskTag = r => <Tag c={{ 高: 'red', 中: 'yellow', 低: 'green' }[r] || 'gray'}>{r}</Tag>
export const permitTag = p => <Tag c={{ 有效: 'green', 临期: 'yellow', 过期: 'red', 未办: 'orange' }[p] || 'gray'}>{p}</Tag>
export const pumpTag = s => <Tag c={{ running: 'green', standby: 'gray', fault: 'red', stopped: 'gray', maintain: 'yellow' }[s] || 'gray'}>{PUMP_STATUS[s] || s}</Tag>
export const tsLabel = t => { const d = new Date(t); const p = n => String(n).padStart(2, '0'); return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}` }
export const dateLabel = t => t ? new Date(t).toLocaleDateString('zh-CN') : '--'

// ===== 地图底座 =====
export const SUZHOU = [31.3, 120.66]

// useMap：创建 Leaflet 地图（canvas 渲染 + 高德暗色底图），返回 [ref, map]
export function useMap({ zoom = 11, center = SUZHOU, tiles = true } = {}) {
  const ref = useRef()
  const [map, setMap] = useState(null)
  useEffect(() => {
    const m = L.map(ref.current, { preferCanvas: true, zoomControl: false, attributionControl: false, center, zoom, minZoom: 9, maxZoom: 18, zoomSnap: 0.5 })
    L.control.zoom({ position: 'bottomright' }).addTo(m)
    if (tiles) L.tileLayer(TILE_URL(), { maxZoom: 18 }).addTo(m)
    setMap(m)
    // ScreenFit 缩放后容器尺寸以 CSS 像素计，变化时刷新
    const ro = new ResizeObserver(() => m.invalidateSize()); ro.observe(ref.current)
    return () => { ro.disconnect(); m.remove() }
    // eslint-disable-next-line
  }, [])
  return [ref, map]
}

export function MapBox({ mref, children, className = '' }) {
  return <div className={'dr-map ' + className}><div ref={mref} className="dr-map-in map-dark" />{children}</div>
}

// T23 A 范式：舞台底图（铺满 1920×1080，去掉旧 .dr-map 内发光；样式见 drainage-hud.css）
export function StageMap({ mref, children }) {
  return <MapBox mref={mref} className="drh-bg">{children}</MapBox>
}

// 舞台 fitBounds：只在中部可视区内取景（让开左右 410 浮层列、顶部 KPI 条和底部 AI 提问条）
export function fitStage(map, pts, pad = 0.05) {
  const ok = pts.filter(p => p && p[0] && p[1])
  if (!map || !ok.length) return
  map.fitBounds(L.latLngBounds(ok).pad(pad), { animate: false, paddingTopLeft: [470, 250], paddingBottomRight: [470, 110] })
}

// 分页（HUD 按钮 + 图标，替代旧 Pager）
export function MiniPager({ page, size, total, onChange }) {
  const pages = Math.max(1, Math.ceil((total || 0) / size))
  return <div className="drh-pager"><span>共 <b className="num t-cyan">{fmt(total, 0)}</b> 条</span>
    <button className="hud-btn ghost sm" disabled={page <= 1} onClick={() => onChange(page - 1)} title="上一页"><Icon n="chevLeft" s={13} /></button>
    <span className="num">{page} / {pages}</span>
    <button className="hud-btn ghost sm" disabled={page >= pages} onClick={() => onChange(page + 1)} title="下一页"><Icon n="chevRight" s={13} /></button></div>
}

// 后端 ai 结构 { conclusion, evidence, action, confidence, model } → HudAiCard props
// confidence 单位混用：drModelAcc 命中模型仓库时为 0–1 小数（ai_models.accuracy），未命中回落默认值为 0–100 百分数；
// HudAiCard 对 ≤1 自动 ×100，故原样透传即可；0/空视为无置信度不展示
export const aiProps = ai => ai ? {
  title: ai.model ? `AI 研判 · ${ai.model}` : 'AI 研判', conclusion: ai.conclusion, basis: ai.evidence,
  conf: ai.confidence > 0 ? ai.confidence : undefined, tips: ai.action ? [ai.action] : undefined,
} : {}

export const divIcon = (cls, size = 16) => L.divIcon({ className: '', html: `<div class="dr-ico ${cls}"></div>`, iconSize: [size, size], iconAnchor: [size / 2, size / 2] })

export function fitTo(map, pts, pad = 0.05) {
  const ok = pts.filter(p => p && p[0] && p[1])
  if (!map || !ok.length) return
  map.fitBounds(L.latLngBounds(ok).pad(pad), { animate: false })
}

// ===== 图表 =====
export const pieOpt = (data, { radius = ['48%', '72%'], center = ['35%', '52%'], colors } = {}) => ({
  tooltip: { trigger: 'item', formatter: '{b}<br/>{c}（{d}%）' },
  legend: { orient: 'vertical', right: 6, top: 'middle', textStyle: { color: '#9cc9f0', fontSize: 12 }, itemWidth: 10, itemHeight: 8 },
  ...(colors ? { color: colors } : {}),
  series: [{ type: 'pie', radius, center, label: { show: false }, itemStyle: { borderColor: '#021028', borderWidth: 2 }, data }],
})
export const barOpt = (cats, series, { horizontal = false, grid, rotate = 0 } = {}) => {
  const c = { type: 'category', data: cats, axisLabel: { color: '#7fb0dd', fontSize: 11, rotate, interval: 0 } }
  const v = { type: 'value' }
  return {
    grid: grid || { left: horizontal ? 70 : 40, right: 16, top: series.length > 1 ? 26 : 12, bottom: horizontal ? 20 : 30 },
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    legend: series.length > 1 ? baseLegend : { show: false },
    xAxis: horizontal ? v : c, yAxis: horizontal ? { ...c, inverse: true } : v,
    series: series.map(s => ({ type: 'bar', barMaxWidth: 14, ...s })),
  }
}
const baseLegend = { textStyle: { color: '#9cc9f0' }, top: 0, right: 10, itemWidth: 12, itemHeight: 8 }
export const grad = (a, b) => ({ type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: a }, { offset: 1, color: b }] })
export const hgrad = (a, b) => ({ type: 'linear', x: 0, y: 0, x2: 1, y2: 0, colorStops: [{ offset: 0, color: a }, { offset: 1, color: b }] })

// PointSeries：一个或多个监测点的时序曲线（含限值线）
export function PointSeries({ points, hours = 72, empty = '无关联监测点' }) {
  const [data, setData] = useState(null)
  const key = (points || []).map(p => p.id).join(',')
  useEffect(() => {
    if (!points?.length) { setData([]); return }
    let alive = true; setData(null)
    Promise.all(points.slice(0, 4).map(p => api.pointSeries(p.id, hours))).then(rs => alive && setData(rs)).catch(() => alive && setData([]))
    return () => { alive = false }
    // eslint-disable-next-line
  }, [key, hours])
  if (!points?.length) return <div className="hud-empty">{empty}</div>
  if (!data) return <div className="hud-skel" style={{ flex: 1, minHeight: 80 }} />
  const twoAxis = new Set(data.map(d => d.point.unit)).size > 1
  const units = [...new Set(data.map(d => d.point.unit))]
  const opt = {
    grid: { left: 46, right: twoAxis ? 46 : 18, top: 30, bottom: 26 },
    xAxis: { type: 'time', axisLabel: { color: '#7fb0dd', fontSize: 11, formatter: '{MM}-{dd} {HH}:00' } },
    yAxis: units.slice(0, 2).map((u, i) => ({ type: 'value', name: u, nameTextStyle: { color: '#7fb0dd' }, scale: true, position: i ? 'right' : 'left', splitLine: i ? { show: false } : undefined })),
    tooltip: { trigger: 'axis' },
    legend: { textStyle: { color: '#9cc9f0' }, top: 0, right: 10, itemWidth: 12, itemHeight: 8, type: 'scroll' },
    series: data.map((d, i) => ({
      name: d.point.name.replace(/^.*?(站|户|口|公司|市场|小区|医院|学校)/, '$1').slice(-10) || d.point.name, type: 'line', showSymbol: false, smooth: true,
      yAxisIndex: twoAxis ? Math.min(1, units.indexOf(d.point.unit)) : 0,
      areaStyle: data.length === 1 ? { color: grad('rgba(63,242,255,.35)', 'rgba(63,242,255,0)') } : undefined,
      data: d.series.map(r => [r.ts, r.value]),
      markLine: d.point.limit > 0 ? { silent: true, symbol: 'none', lineStyle: { color: '#ff4d4f', type: 'dashed' }, label: { color: '#ff4d4f', formatter: '限值 ' + d.point.limit }, data: [{ yAxis: d.point.limit }] } : undefined,
    })),
  }
  if (!data.some(d => d.series.length)) return <div className="hud-empty">近 {hours} 小时无数据</div>
  return <Chart option={opt} />
}

// 小指标格
export function Kpi({ k, v, unit, c, sub }) {
  return <div className="dr-kpi"><div className="k">{k}</div><div className="v num" style={c ? { color: c } : null}>{v}{unit && <small>{unit}</small>}</div>{sub && <div className="s">{sub}</div>}</div>
}

export function Seg({ value, options, onChange }) {
  return <div className="dr-seg">{options.map(([v, t]) => <button key={v} className={value === v ? 'on' : ''} onClick={() => onChange(v)}>{t}</button>)}</div>
}

export function Field({ label, children }) { return <div className="dr-field"><span>{label}</span><b>{children}</b></div> }

// AI 结论卡：结论 + 依据 + 置信度 + 建议动作（写操作仅生成草稿，需人工确认）
export function AiCard({ ai, title = '苏水智脑·水务大模型', level = 'blue', children, compact }) {
  if (!ai) return null
  return <div className={'dr-ai ' + level + (compact ? ' compact' : '')}>
    <div className="h"><i className="spark" /><span className="brand">{title}</span>{ai.model && <span className="m">{ai.model}</span>}
      {ai.confidence != null && <span className="cf">置信度 <b className="num">{fmt(ai.confidence, 0)}%</b></span>}</div>
    <div className="c">{ai.conclusion}</div>
    {ai.evidence && <div className="e"><span>依据</span>{ai.evidence}</div>}
    {ai.action && <div className="a"><span>建议</span>{ai.action}</div>}
    {children}
  </div>
}

// 轻提示
export function useToast() {
  const [msg, setMsg] = useState(null)
  useEffect(() => { if (!msg) return; const t = setTimeout(() => setMsg(null), 4200); return () => clearTimeout(t) }, [msg])
  const node = msg && <div className={'dr-toast ' + (msg.err ? 'err' : '')}>{msg.text}</div>
  return [node, (text, err) => setMsg({ text, err })]
}

export const DEPTH_COLOR = { red: '#ff4d4f', yellow: '#ffc53d', blue: '#2fb4ff', none: '#2ee6a6' }
export const depthLevel = d => d > 27 ? 'red' : d > 15 ? 'yellow' : d > 0.5 ? 'blue' : 'none'
export const GRADE_COLOR = { A: '#2ee6a6', B: '#2fb4ff', C: '#ffc53d', D: '#ff4d4f' }
export const LEVEL_NAME = { 4: 'Ⅳ级', 3: 'Ⅲ级', 2: 'Ⅱ级', 1: 'Ⅰ级' }
export const LEVEL_COLOR = { 4: '#2fb4ff', 3: '#ffc53d', 2: '#ff8a3d', 1: '#ff4d4f' }

// ===== T25 第 2b 批共用字典与轻组件 =====
export const PERMIT_COLOR = { 有效: '#2ee6a6', 临期: '#ffc53d', 过期: '#ff4d4f', 未办: '#ff8a3d' }
export const RULE_LABEL = { quality_spike: '水质突变', cond_spike: '电导突变', flow_anomaly: '水量异常' }
export const RULE_TAG_C = { quality_spike: 'red', cond_spike: 'orange', flow_anomaly: 'cyan' }

export function CaliberNote({ text, style }) {
  if (!text) return null
  return <div className="dr2-note" style={style}><Icon n="info" s={12} c="var(--hud-warn)" /><span>{text}</span></div>
}

// 视频通道预览弹窗（GB/T 28181 通道状态态势展示，用于泵站安防 X40 / 排口视频 O03 / 易涝点视频 F02）
export function VideoPreviewModal({ video, onClose }) {
  if (!video) return null
  return <div className="dr2-modal-bg" onClick={onClose}>
    <div className="dr2-modal" onClick={e => e.stopPropagation()}>
      <div className="drh-pop-h">
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <Icon n="video" s={15} c="var(--hud-primary)" />{video.title || video.name || '视频监控通道'}
        </span>
        <span className="drh-x" onClick={onClose} title="关闭"><Icon n="x" s={15} /></span>
      </div>
      <div className="dr2-video-box">
        <div className="dr2-video-grid" />
        <div className="dr2-video-hud">
          <div className="row">
            <Tag c={video.online ? 'green' : 'red'}>{video.online ? 'GB/T 28181 在线' : '通道离线'}</Tag>
            <span className="num">{video.code || '--'}</span>
          </div>
          <div className="center">
            <Icon n="video" s={32} c={video.online ? '#3ff2ff' : '#ff4d4f'} />
            <div>{video.online ? '视频通道就绪（流媒体网关待平台侧推流接入，当前展示设备在位与关联传感态势）' : '当前通道离线，请检查边缘视频网关与电源'}</div>
          </div>
          {video.metrics && <div className="dr2-video-metrics">{video.metrics}</div>}
        </div>
      </div>
      <div className="drh-hint">只读态势查看 · 通道目录由平台统一管理，不在此处变更云台或流配置</div>
    </div>
  </div>
}
