import P5BPanel from './P5BPanel'
import { useChainFocus } from '../../components/waterchain/useChainFocus'
// 管网一张图（T23 A 范式 + T24 Map3D + T25 第 2b 批 N01-N08、X35、X38、X39 + T28-54）：
// 悬浮 HUD 通透布局 + 6 档暴雨情景隔离推演 + 3D 透视/纵断面/深链聚焦
import React, { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { fmt } from '../../components/ui'
import { HudStage, HudCols, HudPanel, HudKpis, HudKpi, HudKv, HudSeg, HudTag, HudAlertList, HudAiCard, HudChart, Icon } from '../../components/hud'
import { http, useApi } from '../../api'
import { api, dapi } from './api'
import { MiniPager, aiProps, NET_COLOR, KIND_NET, PUMP_KIND, PUMP_STATUS, OUT_KIND, riskColor, riskTag, pieOpt, barOpt, GRADE_COLOR, CaliberNote } from './common'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { useStormSim } from '../../components/twin3d/stormSim'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import { addLineLayer, addPointLayer, startFlow, bindInteraction, setData, setVisible, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useManholes, drainageLod, MANHOLE_MIN_Z, MANHOLE_STATUS, manholesToFC, addPlainLine, lineFeature, kindFilter, minDiaOf } from './geo3d'
import {
  NetTopDetail, NetBottomAnalysis, NetSensorPanel, NetHealthChart, QualityNodePopup, NetSegmentPopup,
} from './network/NetPanels'
import './drainage.css'
import './drainage-hud.css'
import { useT29N01NetLines, t29n01LinesToFC, t29n01ManholesToFC, addT29N01DirectionLayer, t29n01Width, t29n01Color } from './network/drainageNetLayers'

const COL_WIDTH = 376
const PR_C = { P1: 'red', P2: 'orange', P3: 'yellow' }
const GRADE_LV = { A: 4, B: 4, C: 3, D: 1 }
const GRADE_TAG = { A: 'green', B: 'blue', C: 'yellow', D: 'red' }
const pumpColor = s => s === 'fault' ? '#ff4d4f' : s === 'standby' ? '#7a9ab8' : '#2ee6a6'
const CC_COLOR = { 待整改: '#ff4d4f', 整改中: '#ff8a3d', 已销号: '#2ee6a6' }
const UndergroundNet3D = lazy(() => import('./net3d/UndergroundNet3D'))
const DEFAULT_NET_VP = { w: 120.52, s: 31.23, e: 120.76, n: 31.38, z: 13 }
const PipeProfileDrawer = lazy(() => import('./network/PipeProfileDrawer'))

const STORM_TIERS = [
  { key: 'clear', label: '晴天基准', rainMmH: 0, durationH: 0, preset: 'clear' },
  { key: 'light', label: '小雨', rainMmH: 8, durationH: 1.0 },
  { key: 'moderate', label: '中雨', rainMmH: 18, durationH: 1.5, preset: 'moderate' },
  { key: 'heavyRain', label: '大雨', rainMmH: 35, durationH: 2.5 },
  { key: 'heavy', label: '大暴雨', rainMmH: 50, durationH: 3.0, preset: 'heavy' },
  { key: 'extreme', label: '特大暴雨', rainMmH: 90, durationH: 4.5, preset: 'extreme' },
]

const RISK_LABEL = { normal: '正常', warn: '警戒', high: '高满管', critical: '满管溢流' }
const RISK_COLOR = { normal: 'green', warn: 'yellow', high: 'orange', critical: 'red' }

function activeStormTier(state) {
  const rain = Number(state?.rainMmH) || 0
  if (rain <= 0 && !state?.playing && (!state?.durationH || state.durationH <= 0)) return STORM_TIERS[0]
  if (rain >= 70) return STORM_TIERS[5]
  if (rain >= 45) return STORM_TIERS[4]
  if (rain >= 25) return STORM_TIERS[3]
  if (rain >= 14) return STORM_TIERS[2]
  if (rain > 0) return STORM_TIERS[1]
  return STORM_TIERS[0]
}

function StormSimLinkageCard({ storm }) {
  const { state, hydraulics, setPreset, setParams, togglePlay } = storm
  const tier = activeStormTier(state)
  const active = Boolean(state.playing || state.rainMmH > 0 || state.durationH > 0 || (state.preset && state.preset !== 'clear'))
  const pipePct = Math.round((hydraulics?.pipe?.fillRatio || 0) * 100)
  const pumpPct = Math.round((hydraulics?.pump?.activePumpRatio || 0) * 100)
  const boostPct = Math.round(hydraulics?.dispatch?.plantLoadBoostPct || 0)
  const transferOn = Boolean(hydraulics?.dispatch?.transferActive)
  const risk = hydraulics?.pipe?.surchargeRisk || 'normal'
  const pickTier = item => (item.preset ? setPreset(item.preset) : setParams({ rainMmH: item.rainMmH, durationH: item.durationH }))

  return <section aria-label="本地暴雨情景推演（非实测/非远控）" style={{
    flex: 'none', borderRadius: 10, padding: '8px 10px',
    border: active ? '1px dashed rgba(251, 191, 36, 0.56)' : '1px dashed rgba(148, 195, 240, 0.28)',
    background: active ? 'linear-gradient(145deg, rgba(18, 38, 68, 0.9), rgba(58, 36, 12, 0.44))' : 'rgba(10, 24, 46, 0.78)',
    backdropFilter: 'blur(14px)', display: 'flex', flexDirection: 'column', gap: 6,
  }}>
    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
      <span style={{ fontSize: 12, fontWeight: 600, color: '#fde68a', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
        本地暴雨情景推演（非实测/非远控）
      </span>
      <div style={{ display: 'flex', alignItems: 'center', gap: 4, flex: 'none' }}>
        <HudTag c={active ? 'amber' : 'gray'}>{active ? `${tier.label} · ${Math.round(state.rainMmH)}mm/h` : '待机'}</HudTag>
        <button type="button" className="hud-btn ghost sm" style={{ height: 22, padding: '0 7px', fontSize: 11 }} onClick={togglePlay} aria-pressed={state.playing}>
          {state.playing ? '暂停' : '演进'}
        </button>
      </div>
    </div>
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(6, minmax(0, 1fr))', gap: 4 }} role="group" aria-label="6 档暴雨情景切换">
      {STORM_TIERS.map(item => {
        const on = tier.key === item.key && (item.key !== 'clear' || !active)
        return <button key={item.key} type="button" onClick={() => pickTier(item)} aria-pressed={on} style={{
          height: 23, padding: '0 2px', borderRadius: 5, fontSize: 11, cursor: 'pointer', whiteSpace: 'nowrap',
          border: on ? '1px solid rgba(251, 191, 36, 0.7)' : '1px solid rgba(148, 195, 240, 0.18)',
          background: on ? 'rgba(217, 119, 6, 0.34)' : 'rgba(15, 34, 62, 0.68)',
          color: on ? '#fef3c7' : '#b7cde3',
        }}>{item.label}</button>
      })}
    </div>
    {active && <>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: '5px 10px', padding: '6px 8px', borderRadius: 7, background: 'rgba(4, 14, 28, 0.68)', border: '1px solid rgba(251, 191, 36, 0.2)' }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', fontSize: 11.5 }}>
          <span style={{ color: '#9ab4cf' }}>厂进水增幅</span>
          <b className="num" style={{ color: boostPct >= 25 ? '#fb923c' : '#7dd3fc' }}>+{boostPct}%</b>
        </div>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', fontSize: 11.5 }}>
          <span style={{ color: '#9ab4cf' }}>管网充盈度</span>
          <b className="num" style={{ color: risk === 'critical' || risk === 'high' ? '#f87171' : '#34d399' }}>
            {pipePct}% <small style={{ fontWeight: 400, fontSize: 10 }}>({RISK_LABEL[risk]})</small>
          </b>
        </div>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', fontSize: 11.5 }}>
          <span style={{ color: '#9ab4cf' }}>建议开泵</span>
          <b className="num" style={{ color: '#5eead4' }}>{pumpPct}% <small style={{ fontWeight: 400, fontSize: 10, color: '#9ab4cf' }}>+{hydraulics.pump.wetwellRiseM.toFixed(1)}m</small></b>
        </div>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', fontSize: 11.5 }}>
          <span style={{ color: '#9ab4cf' }}>跨厂调水态势</span>
          <HudTag c={transferOn ? 'orange' : RISK_COLOR[risk] === 'green' ? 'cyan' : 'yellow'}>{transferOn ? '已激活·跨厂分流' : '待命'}</HudTag>
        </div>
      </div>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', fontSize: 10.5, color: '#d6be8a', gap: 6 }}>
        <span>独立推演（历时 {state.durationH.toFixed(1)}h）· 与真实库监测/预案口径严格隔离</span>
        <button type="button" className="hud-btn ghost sm" style={{ height: 20, padding: '0 6px', fontSize: 10.5 }} onClick={() => setPreset('clear')}>复位</button>
      </div>
    </>}
  </section>
}

function NetworkMapView({ onState, onViewport, ctlRight = 396 }) {
  const m = useMap3D({ zoom: 11, onViewport })
  useEffect(() => { onState(m) }, [m.map, m.ml, m.ready, m.lowEnd, m.mode, onState])
  return <Map3D m={m} right={ctlRight} bottom={84} className="drh-safe-map" />
}

const T58_METRIC_LABELS = {
  avg_ct_value: 'CT均值', avg_ct_required: 'CT要求值', passed_ct_pass: 'CT达标数',
  avg_pass_rate_pct: '合格率均值(%)', avg_report_type: '报告类别数',
  avg_svi_ml_g: 'SVI均值(mL/g)', avg_current_tmp_kpa: '跨膜压差均值(kPa)', avg_decay_rate_pct: '膜衰减率均值(%)',
  avg_recovery_rate_pct: 'CIP恢复率均值(%)', avg_total_fee_yuan: '加价金额均值(元)', avg_supplied_wan_m3: '再生水供水量均值(万m³)', avg_dry_solids_out_t: '干基出泥(t)',
  avg_water_test_passed: '水质复核通过数', passed_water_test_passed: '水质复核通过数', avg_overflow_vol_m3: '溢流量均值(m³)', avg_actual_length_m: '清疏长度均值(m)', avg_sludge_m3: '清淤量均值(m³)',
  avg_return_period_yr: '设计重现期(年)', avg_storage_fill_pct: '调蓄池充满率(%)', avg_est_overflow_wan_m3: '预计溢流量(万m³)',
  avg_latest_value: '最新监测值', avg_measured_val: '实测值', avg_actual_flow_m3s: '实测生态流量(m³/s)', avg_min_eco_flow_m3s: '生态流量下限(m³/s)', avg_guarantee_rate_pct: '生态流量达标率(%)',
  passed_qualified: '强检合格数', statusCounts: '检定状态', clean_statusCounts: '洗消状态', report_typeCounts: '报告类别',
  diag_statusCounts: '诊断状态', health_statusCounts: '膜健康状态', clean_modeCounts: 'CIP方式', contract_statusCounts: '合同状态', bill_statusCounts: '账单状态', customer_statusCounts: '用户状态', batch_statusCounts: '处置状态',
  rec_statusCounts: '整治状态', record_typeCounts: '事件类型', response_statusCounts: '控排状态', sim_statusCounts: '推演状态', sensor_typeCounts: '测点类型', safety_statusCounts: '安全状态', reading_gradeCounts: '读数等级', severity_gradeCounts: '险情等级', incident_statusCounts: '处置状态', cmd_statusCounts: '调度状态', eco_statusCounts: '生态状态', plan_stageCounts: '配水阶段',
}
const T58_STATUS_LABELS = {
  planned: '计划中', irrigating: '灌溉中', settled: '已结算', mild: '轻旱', moderate: '中旱', severe: '重旱', normal: '正常', warning: '预警', alert: '告警', critical: '严重', safe: '安全', unsafe: '不安全',
  open: '待处理', pending: '待处理', processing: '处理中', rectifying: '整治中', rectified: '已整治', completed: '已完成', closed: '已闭环', qualified: '合格', unqualified: '不合格', pass: '通过', passed: '通过', fail: '未通过', failed: '未通过',
  running: '运行中', operating: '运行中', stopped: '已停止', active: '有效', signed: '已签约', effective: '生效', expired: '已到期', unpaid: '未缴费', paid: '已缴费', controlled: '已控排', control: '控排中', uncontrolled: '未控排',
  filtration: '过滤', backwash: '反冲洗', chemical: '化学清洗', physical: '物理清洗', finished: '已完成', issued: '已下达', executed: '已执行', cancelled: '已取消',
}
const t58MetricText = (metric, value) => {
  const label = T58_METRIC_LABELS[metric]
  if (!label) return null
  if (metric.endsWith('Counts') && value && typeof value === 'object') {
    const entries = Object.entries(value).map(([name, count]) => [T58_STATUS_LABELS[name] || (/^[a-z0-9_ -]+$/i.test(name) ? '其他' : name), count])
    return label + '：' + entries.map(([name, count]) => name + ' ' + count).join(' / ')
  }
  return label + '：' + (value == null ? '--' : value)
}

function T58Posture({ path, title, items }) {
  const q = useApi(() => http.get(path), [])
  return <section aria-label={title} style={{ display: 'grid', gridColumn: '1/-1', gap: 5, padding: '8px 10px', minWidth: 0, maxHeight: 152, overflowY: 'auto', overflowWrap: 'anywhere', border: '1px solid rgba(56,189,248,.2)', borderRadius: 8, background: 'rgba(5,16,34,.82)', color: '#dbeafe', fontSize: 11 }}>
    <b>{title}</b>
    {q.loading ? <span>读取中…</span> : q.error ? <span>态势暂不可用</span> : items.map(([key, label]) => {
      const row = q.data?.metrics?.[key]
      const details = row ? Object.entries(row).map(([metric, value]) => t58MetricText(metric, value)).filter(Boolean).join(' · ') : ''
      return <div key={key} style={{ display: 'grid', gridTemplateColumns: 'minmax(0,1fr) auto', gap: '2px 8px' }}><span>{label}</span><span>{row?.count == null ? '--' : row.count + ' 条'}</span>{row && <small style={{ gridColumn: '1/-1', color: '#94a3b8' }}>{details || '--'}</small>}</div>
    })}
  </section>
}
export default function Network() {
  const [stageMode, setStageMode] = useState('map')
  const [mapState, setMapState] = useState(null)
  const [viewport, setViewport] = useState(null)
  const [panelsOpen, setPanelsOpen] = useState(true)
  const onState = useCallback(next => setMapState(next), [])
  const m = stageMode === 'map' ? (mapState || { lowEnd: false, fitPoints() {}, flyTo() {} }) : { lowEnd: false, fitPoints() {}, flyTo() {} }
  return <NetworkContent stageMode={stageMode} setStageMode={setStageMode} panelsOpen={panelsOpen} setPanelsOpen={setPanelsOpen} clearMapState={() => setMapState(null)} m={m} viewport={viewport} mapView={stageMode === 'map' ? <NetworkMapView onState={onState} onViewport={setViewport} ctlRight={panelsOpen ? COL_WIDTH + 18 : 24} /> : null} />
}

function distToSeg(px, py, x1, y1, x2, y2, k) {
  const ax = (x1 - px) * k, ay = y1 - py, bx = (x2 - px) * k, by = y2 - py
  const dx = bx - ax, dy = by - ay, l2 = dx * dx + dy * dy
  const t = l2 ? Math.max(0, Math.min(1, -(ax * dx + ay * dy) / l2)) : 0
  return Math.hypot(ax + t * dx, ay + t * dy)
}

function NetworkContent({ stageMode, setStageMode, panelsOpen, setPanelsOpen, clearMapState, m, viewport, mapView }) {
  const focus = useChainFocus()
  const storm = useStormSim()
  const { geo, info, load: loadNet } = useT29N01NetLines()
  const { list: mhList, truncated: mhTrunc, load: loadMh } = useManholes()
  useEffect(() => {
    if (stageMode === '3d' && viewport) {
      loadNet(viewport)
      loadMh({ ...viewport, z: Math.max(viewport.z || 0, MANHOLE_MIN_Z) })
      return
    }
    const vp = stageMode === '3d' ? DEFAULT_NET_VP : viewport
    if (!vp) return
    loadNet(vp)
    if (stageMode === '3d') loadMh({ ...vp, z: Math.max(vp.z || 0, MANHOLE_MIN_Z) })
    else loadMh(vp)
  }, [stageMode, viewport, loadNet, loadMh])
  const { map, ml, ready } = m || {}

  const stats = useApi(() => api.netStats(), [])
  const health = useApi(() => dapi.netHealth(), [])
  const analysis = useApi(() => dapi.netAnalysis(), [])
  const diagnose = useApi(() => dapi.netDiagnose(), [])
  const sensors = useApi(() => dapi.netSensors(), [])

  const [mode, setMode] = useState('kind') // kind | risk | fullness | silt | health
  const [show, setShow] = useState({ WS: true, YS: true, pump: true, out: true, mh: true, cc: false, sensor: false, diag: false })
  const [layersOpen, setLayersOpen] = useState(false)
  const [perspective, setPerspective] = useState('all')
  const [fac, setFac] = useState(null)
  const [sel, setSel] = useState(null)
  const [selSensor, setSelSensor] = useState(null)
  const [mapDetail, setMapDetail] = useState(null)
  const [profileOpen, setProfileOpen] = useState(false)
  const [riskPage, setRiskPage] = useState(1)
  const risk = useApi(() => api.segments({ sort: 'risk', page: 1, size: 500 }), [])

  const [leftTopTab, setLeftTopTab] = useState('struct') // struct | cctv | diag | press
  const [chartTab, setChartTab] = useState('len')
  const [leftBotTab, setLeftBotTab] = useState('health') // health | full | infil | cc | silt
  const [rightTab, setRightTab] = useState('top') // top | plan | sensors
  const [sensorKind, setSensorKind] = useState('all')

  const [zoneSel, setZoneSel] = useState(null)
  const [repPage, setRepPage] = useState(1)
  const rep = useApi(() => dapi.repairCandidates({ page: repPage, size: 6, zoneId: zoneSel?.zoneId || '' }), [repPage, zoneSel?.zoneId])
  const focusedQuery = useRef('')

  const act = useRef({}), lowRef = useRef(false), hdRef = useRef(null), showRef = useRef(show), perspectiveRef = useRef(perspective)
  const pickCtl = useRef(null), fitted = useRef(false), sensorRef = useRef([]), landmarkRef = useRef(null)
  lowRef.current = m.lowEnd; hdRef.current = health.data; showRef.current = show; sensorRef.current = sensors.data?.items || []
  perspectiveRef.current = perspective

  // 初始化 Map3D 图层（只建一次）
  useEffect(() => {
    if (!ready || !map || !ml) return
    applyCity3DStyle(map, { rivers: true, buildings: true, sky: true, light: true })
    landmarkRef.current = addThreeLandmarkLayer(map, ml, 'drainage-network-landmarks', { items: [], lowEnd: m.lowEnd })
    const line = addLineLayer(map, 'net', { data: EMPTY_FC, flow: true })
    addT29N01DirectionLayer(map)
    ;['net-base', 'net-flow'].forEach(id => {
      if (map.getLayer(id)) { map.setPaintProperty(id, 'line-width', t29n01Width); map.setPaintProperty(id, 'line-color', t29n01Color) }
    })
    if (!map.getLayer('net-hit')) map.addLayer({ id: 'net-hit', type: 'line', source: 'net', layout: { 'line-cap': 'round', 'line-join': 'round' }, paint: { 'line-color': '#000000', 'line-width': 12, 'line-opacity': 0.01 } })
    addPlainLine(map, 'diag-lines', { color: ['get', 'c'], width: 4.5, opacity: 0.9 })
    addPointLayer(map, 'zones', { data: EMPTY_FC, color: ['get', 'color'], radius: ['get', 'r'], opacity: 0.28, strokeColor: ['get', 'color'], strokeWidth: ['get', 'w'] })
    addPlainLine(map, 'trace-up', { color: '#ffb547', width: 2.2, opacity: 0.78, dash: [2, 1.5] })
    addPlainLine(map, 'trace-hh-link', { color: '#ff8a3d', width: 1.4, opacity: 0.75, dash: [1, 1.5] })
    addPlainLine(map, 'trace-glow', { color: '#3ff2ff', width: 9, opacity: 0.25 })
    addPlainLine(map, 'trace-line', { color: '#3ff2ff', width: 3.5, opacity: 1, dash: [2, 1.6] })
    addPlainLine(map, 'trace-seg', { color: '#ffffff', width: 7, opacity: 1 })
    addPointLayer(map, 'manholes', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 0.8, opacity: 0.9 })
    addPointLayer(map, 'pumps', { data: EMPTY_FC, color: ['get', 'c'], radius: ['interpolate', ['linear'], ['zoom'], 10, 3.2, 14, 7], strokeColor: '#021028', strokeWidth: 1, opacity: 1 })
    addPointLayer(map, 'outs', { data: EMPTY_FC, color: ['get', 'c'], radius: ['interpolate', ['linear'], ['zoom'], 10, 2.6, 14, 6], strokeColor: ['get', 'sc'], strokeWidth: 1.2, opacity: 0.95 })
    addPointLayer(map, 'cc-pts', { data: EMPTY_FC, color: ['get', 'c'], radius: 4.5, strokeColor: '#ffffff', strokeWidth: 1, opacity: 0.95 })
    addPointLayer(map, 'pipe-sensors', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: ['get', 'sc'], strokeWidth: 1.2, opacity: 0.95 })
    addPointLayer(map, 'trace-hh', { data: EMPTY_FC, color: '#ff8a3d', radius: 5, strokeColor: '#ffffff', strokeWidth: 1.2, opacity: 1 })
    addPointLayer(map, 'trace-pts', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: ['get', 'sc'], strokeWidth: 2, opacity: 1 })

    const stopFlow = startFlow(map, line.flowId, { enabled: () => !lowRef.current })
    const offs = [
      bindInteraction(map, ml, ['net-hit'], { onClick: (f, ll) => act.current.pickAt?.(ll) }),
      bindInteraction(map, ml, ['zones'], { onClick: f => { const zone = hdRef.current?.zones?.find(item => String(item.zoneId) === String(f.properties.zoneId)); if (zone) act.current.pickZone?.(zone) } }),
      bindInteraction(map, ml, ['pipe-sensors'], {
        onClick: f => { const s = sensorRef.current.find(x => x.id === f.properties.id); if (s) { setSel(null); setMapDetail(null); setProfileOpen(false); setSelSensor(s) } },
      }),
      bindInteraction(map, ml, ['cc-pts'], {
        onClick: f => { const p = f.properties || {}; setSel(null); setSelSensor(null); setProfileOpen(false); setMapDetail({ title: `混错接点 ${p.code || ''}`, fields: [['类型', p.kind], ['触发判据', p.trigger], ['整改状态', p.status]] }) },
      }),
      bindInteraction(map, ml, ['pumps'], { onClick: f => { const p = f.properties || {}; setSel(null); setSelSensor(null); setProfileOpen(false); setMapDetail({ title: p.name || '泵站详情', fields: [['泵站类型', PUMP_KIND[p.kind] || p.kind], ['运行状态', PUMP_STATUS[p.status] || p.status], ['前池液位', p.level == null ? '--' : `${p.level} m`], ['运行组合', p.runningPumps == null || p.pumpCount == null ? '--' : `${p.runningPumps}/${p.pumpCount} 台`]] }) } }),
      bindInteraction(map, ml, ['outs'], { onClick: f => { const o = f.properties || {}; setSel(null); setSelSensor(null); setProfileOpen(false); setMapDetail({ title: `排口 ${o.code || ''}`, fields: [['类型', OUT_KIND[o.kind] || o.kind], ['受纳水体', o.river], ['旱天出流', o.dryFlow == null ? '--' : o.dryFlow ? '有风险' : '未见'], ['核查建议', o.dryFlow ? '优先核查混接' : '常态监测']] }) } }),
      bindInteraction(map, ml, ['manholes'], { onClick: f => { const h = f.properties || {}; setSel(null); setSelSensor(null); setProfileOpen(false); setMapDetail({ title: h.code || '检查井详情', fields: [['井型', h.kind], ['运行状态', MANHOLE_STATUS[h.status] || h.status], ['井深', h.depth == null || h.depth === 'null' ? '--' : `${h.depth} m`], ['管网定位', '已选中']] }) } }),
      bindInteraction(map, ml, ['trace-hh'], { onClick: f => { const h = f.properties || {}; setSel(null); setSelSensor(null); setProfileOpen(false); setMapDetail({ title: `上游排水户 ${h.name || ''}`, fields: [['行业', h.industry], ['风险等级', h.risk], ['日排水量', h.dailyFlow == null ? '--' : `${h.dailyFlow} m³/d`]] }) } }),
    ]
    return () => { stopFlow(); offs.forEach(f => f()); pickCtl.current?.abort(); landmarkRef.current?.remove(); landmarkRef.current = null }
  }, [ready, map, ml])

  useEffect(() => {
    if (!ready || !map || !landmarkRef.current) return
    const pumps = (fac?.pumps || []).filter(p => p.lng && p.lat).map(p => ({ ...p, kind: 'pump', state: p.status, color: pumpColor(p.status) }))
    const hotspots = (analysis.data?.crossConnect?.items || []).filter(x => x.lng && x.lat && x.status !== '已销号' && ((viewport?.z || 11) >= 12 || show.cc || perspective === 'mixed')).map(x => ({ ...x, kind: 'beacon', state: 'alert', name: x.code || '混错接/偷排热点' }))
    landmarkRef.current.update([...pumps, ...hotspots])
  }, [ready, map, fac, analysis.data, viewport?.z, show.cc, perspective])

  // 管网 + 泵站排口
  useEffect(() => {
    if (!ready || !map || !geo) return
    const netFC = t29n01LinesToFC(geo.lines, viewport?.z || info.z)
    setData(map, 'net', netFC)
    setData(map, 'net-direction', netFC)
    if (geo.manholes?.length) setData(map, 'manholes', (viewport?.z || info.z) >= MANHOLE_MIN_Z ? t29n01ManholesToFC(geo.manholes) : EMPTY_FC)
    setFac(f => f || { pumps: geo.pumps || [], outfalls: geo.outfalls || [] })
  }, [ready, map, geo, viewport?.z, info.z])

  useEffect(() => {
    if (!ready || !map || !fac) return
    setData(map, 'pumps', fc(fac.pumps.filter(p => p.lng && p.lat).map(p => pointFeature(p.lng, p.lat, { id: p.id, c: pumpColor(p.status), name: p.name, kind: p.kind, status: p.status, level: p.level, alertLevel: p.alertLevel, runningPumps: p.runningPumps, pumpCount: p.pumpCount }))))
    setData(map, 'outs', fc(fac.outfalls.filter(o => o.lng && o.lat).map(o => pointFeature(o.lng, o.lat, { id: o.id, c: o.dryFlow ? '#ff4d4f' : o.kind === 'plant' ? '#b37feb' : '#3ff2ff', sc: o.dryFlow ? '#ffffff' : '#021028', code: o.code, kind: o.kind, river: o.river, dryFlow: o.dryFlow }))))
    if (!fitted.current) {
      fitted.current = true
      const pts = [...fac.pumps, ...fac.outfalls].filter(p => p.lng && p.lat).map(p => [p.lng, p.lat])
      if (pts.length) m.fitPoints(pts)
    }
    // eslint-disable-next-line
  }, [ready, map, fac])

  useEffect(() => {
    if (!ready || !map) return
    setData(map, 'manholes', geo?.manholes?.length ? ((viewport?.z || info.z) >= MANHOLE_MIN_Z ? t29n01ManholesToFC(geo.manholes) : EMPTY_FC) : manholesToFC(mhList))
  }, [ready, map, mhList, geo, viewport?.z, info.z])

  // 混错接、管网感知(井盖/气体/水质/压力)、结构诊断异常段叠加
  useEffect(() => {
    if (!ready || !map) return
    const ccs = analysis.data?.crossConnect?.items || []
    setData(map, 'cc-pts', fc(ccs.filter(x => x.lng && x.lat).map(x => pointFeature(x.lng, x.lat, {
      id: x.id, code: x.code, kind: x.kind, trigger: x.trigger, status: x.status, c: CC_COLOR[x.status] || '#ffc53d',
    }))))
  }, [ready, map, analysis.data])

  useEffect(() => {
    if (!ready || !map) return
    const items = sensors.data?.items || []
    const kc = { cover: '#38bdf8', gas: '#b37feb', quality: '#2ee6a6', pressure: '#ffc53d' }
    setData(map, 'pipe-sensors', fc(items.filter(x => x.lng && x.lat).map(x => pointFeature(x.lng, x.lat, {
      id: x.id, name: x.name, subKind: x.subKind, alarm: x.alarm, alarmReason: x.alarmReason,
      c: x.alarm ? '#ff4d4f' : (kc[x.kind] || '#38bdf8'), sc: x.alarm ? '#ffffff' : '#021028', r: x.alarm ? 6.5 : 4.2,
    }))))
  }, [ready, map, sensors.data])

  useEffect(() => {
    if (!ready || !map) return
    const iss = (diagnose.data?.items || []).filter(x => x.lng1 && x.lat1 && x.lng2 && x.lat2)
    setData(map, 'diag-lines', fc(iss.slice(0, 150).map(x => lineFeature([[x.lng1, x.lat1], [x.lng2, x.lat2]], {
      c: x.type === 'loop_ring' ? '#3ff2ff' : x.type === 'flow_anomaly' ? '#ff4d4f' : '#ff8a3d',
    }))))
  }, [ready, map, diagnose.data])

  // 图层开关
  useEffect(() => {
    if (!ready || !map) return
    ;['net-base', 'net-flow', 'net-hit'].forEach(i => map.getLayer(i) && map.setFilter(i, kindFilter(show, perspective)))
    setVisible(map, 'pumps', show.pump)
    setVisible(map, 'outs', show.out)
    setVisible(map, 'manholes', show.mh)
    const z = viewport?.z ?? map.getZoom(), lod = drainageLod(z)
    setVisible(map, 'cc-pts', show.cc || perspective === 'mixed' || lod >= 2)
    setVisible(map, 'pipe-sensors', show.sensor || lod >= 2)
    if (map.getLayer('cc-pts')) map.setFilter('cc-pts', show.cc || perspective === 'mixed' || lod === 3 ? null : ['!=', ['get', 'status'], '已销号'])
    if (map.getLayer('pipe-sensors')) map.setFilter('pipe-sensors', show.sensor || lod === 3 ? null : ['==', ['get', 'alarm'], true])
    setVisible(map, 'diag-lines', show.diag)
    setVisible(map, 'zones', z >= 12.2)
  }, [ready, map, show, perspective, viewport?.z])

  // 管网着色模式：类型 / 风险 / 充满度 / 淤积 / 片区健康
  useEffect(() => {
    if (!ready || !map || !map.getLayer('net-base')) return
    const color = mode === 'kind' ? ['match', ['get', 'kind'], ...Object.entries(NET_COLOR).flat(), '#8aa']
      : mode === 'fullness' ? ['step', ['get', 'risk'], '#2ee6a6', 50, '#ffc53d', 75, '#ff8a3d', 88, '#ff4d4f']
      : mode === 'silt' ? ['step', ['get', 'risk'], '#38bdf8', 55, '#ffc53d', 75, '#ff8a3d', 90, '#ff4d4f']
      : mode === 'risk' ? ['step', ['get', 'risk'], riskColor(0), 40, riskColor(40), 70, riskColor(70), 85, riskColor(85)]
      : '#5b7a99'
    map.setPaintProperty('net-base', 'line-color', color)
    map.setPaintProperty('net-base', 'line-opacity', mode === 'health' || perspective === 'mixed' ? 0.25 : 0.9)
    setVisible(map, 'net-flow', mode === 'kind' && perspective !== 'mixed')
  }, [ready, map, mode, perspective])

  // 片区气泡（片区健康或充满度模式显示）
  useEffect(() => {
    if (!ready || !map) return
    if (mode === 'health' && health.data) {
      const zs = health.data.zones, maxL = Math.max(...zs.map(z => z.lengthKm), 1)
      setData(map, 'zones', fc(zs.map(z => pointFeature(z.lng, z.lat, { zoneId: z.zoneId, color: GRADE_COLOR[z.grade] || '#8aa', r: 10 + 22 * Math.sqrt(z.lengthKm / maxL), w: zoneSel?.zoneId === z.zoneId ? 3 : 1.5 }))))
    } else if (mode === 'fullness' && analysis.data?.fullness?.zones) {
      const zs = analysis.data.fullness.zones
      setData(map, 'zones', fc(zs.map(z => pointFeature(z.lng, z.lat, { zoneId: z.zoneId, color: z.high ? '#ff4d4f' : '#3ff2ff', r: 10 + z.fullness * 20, w: 1.5 }))))
    } else {
      setData(map, 'zones', EMPTY_FC)
    }
  }, [ready, map, mode, health.data, analysis.data, zoneSel?.zoneId])

  const pickZone = z => {
    setZoneSel(s => s?.zoneId === z.zoneId ? null : z); setRepPage(1); setRightTab('plan')
    if (map && z.lng && z.lat) m.flyTo([z.lng, z.lat], Math.max(map.getZoom(), 12.5))
  }
  const repList = rep.data?.list || []

  // 选中管段 → 调用 trace-ext（N08 + X39 水质指纹）
  const pick = useCallback((id, lngLat, segment = null) => {
    setSelSensor(null); setMapDetail(null); setProfileOpen(false)
    setSel({ id, lngLat, segment, trace: null })
    dapi.netTraceExt(id).then(t => setSel(s => s?.id === id ? { ...s, trace: t } : s))
      .catch(e => setSel(s => s?.id === id ? { ...s, err: e.message } : s))
  }, [])
  const handlePick3DPipe = useCallback(pipe => {
    if (pipe?.id) pick(pipe.id, null, pipe)
  }, [pick])

  const pickAt = useCallback(async ll => {
    if (!map) return
    const z = map.getZoom(), tol = 8 * 360 / (512 * Math.pow(2, z)), k = Math.cos(ll.lat * Math.PI / 180), box = tol * 1.5
    pickCtl.current?.abort(); const c = new AbortController(); pickCtl.current = c
    try {
      const kinds = ['HL', ...['WS', 'YS'].filter(kind => ['all', 'mixed'].includes(perspectiveRef.current) ? showRef.current[kind] : kind === perspectiveRef.current)]
      const res = await dapi.pick({ lng: ll.lng, lat: ll.lat, tol: Math.max(10, Math.round(box * 111320)), minDiameter: minDiaOf(z), kinds: kinds.join(',') }, c.signal)
      if (pickCtl.current !== c) return
      if (res?.segment?.id) pick(res.segment.id, [ll.lng, ll.lat], res.segment)
    } catch (e) {
      if (e?.name === 'AbortError' || e?.code === 'ERR_CANCELED' || c.signal.aborted || pickCtl.current !== c) return
      try {
        const d = await dapi.geo({ w: ll.lng - box / k, s: ll.lat - box, e: ll.lng + box / k, n: ll.lat + box, minDiameter: minDiaOf(z) }, c.signal)
        if (pickCtl.current !== c) return
        let best = null, bd = box
        for (const [id, kind, diameter, risk, p] of d.lines || []) {
          if (!(kind === 'HL' || (['all', 'mixed'].includes(perspectiveRef.current) ? showRef.current[kind] : kind === perspectiveRef.current)) || !p || p.length < 4) continue
          const dd = distToSeg(ll.lng, ll.lat, p[0], p[1], p[2], p[3], k)
          if (dd < bd) { bd = dd; best = { id, kind, diameter, risk, lng1: p[0], lat1: p[1], lng2: p[2], lat2: p[3] } }
        }
        if (best != null) pick(best.id, [ll.lng, ll.lat], best)
      } catch (fallbackError) { /* 兼容路径失败时忽略 */ }
    }
  }, [map, pick])
  act.current = { pickAt, pickZone }

  // 追溯高亮：下游路径 + 上游管网 + 上游排水户 + 户→井连线
  useEffect(() => {
    if (!ready || !map) return
    const t = sel?.trace
    if (!t) {
      ;['trace-glow', 'trace-line', 'trace-seg', 'trace-up', 'trace-hh-link'].forEach(i => setData(map, i, EMPTY_FC))
      ;['trace-pts', 'trace-hh'].forEach(i => setData(map, i, EMPTY_FC))
      return
    }
    const s = t.segment
    const path = [[s.lng1, s.lat1], [s.lng2, s.lat2], ...(t.downstream || []).map(x => [x.lng2, x.lat2])]
    setData(map, 'trace-glow', fc([lineFeature(path)]))
    setData(map, 'trace-line', fc([lineFeature(path)]))
    setData(map, 'trace-seg', fc([lineFeature([[s.lng1, s.lat1], [s.lng2, s.lat2]])]))
    setData(map, 'trace-up', fc((t.upstreamLines || []).map(l => lineFeature(l))))
    setData(map, 'trace-hh-link', fc((t.householdLinks || []).map(l => lineFeature(l))))
    setData(map, 'trace-hh', fc((t.households || []).filter(h => h.lng && h.lat).map(h => pointFeature(h.lng, h.lat, {
      name: h.name, industry: h.industry, risk: h.risk, dailyFlow: h.dailyFlow,
    }))))
    const end = path[path.length - 1]
    const endTip = t.outfall?.id ? `下游排口 ${escapeHtml(t.outfall.code)}（${escapeHtml(t.outfall.river)}）` : `下游追溯终点（${(t.downstream || []).length} 段）`
    setData(map, 'trace-pts', fc([
      pointFeature(s.lng1, s.lat1, { c: '#ff8a3d', sc: '#ffffff', r: 6, tip: `起点 ${escapeHtml(s.code)}` }),
      pointFeature(end[0], end[1], { c: '#021028', sc: '#3ff2ff', r: 8, tip: endTip }),
    ]))
  }, [ready, map, sel?.trace])

  const focusSeg = s => {
    const id = s.id || s.segmentId
    const c = s.lng1 != null && s.lat1 != null && s.lng2 != null && s.lat2 != null
      ? [(s.lng1 + s.lng2) / 2, (s.lat1 + s.lat2) / 2]
      : null
    if (map && c?.[0] && c?.[1]) m.flyTo(c, 15)
    if (id) pick(id, c, s)
  }
  const focusPoint = (lng, lat) => {
    if (!map || lng == null || lat == null) return
    m.flyTo([lng, lat], 15)
    setData(map, 'trace-pts', fc([pointFeature(lng, lat, { c: '#ff8a3d', sc: '#ffffff', r: 8, tip: '深链定位焦点' })]))
  }

  useEffect(() => {
    if (!ready || !map || (!focus.householdId && !focus.manholeId && !focus.pipeId && !focus.segmentId && !focus.zoneId && !focus.hasCoordinates)) return
    const key = [focus.householdId, focus.manholeId, focus.pipeId, focus.segmentId, focus.zoneId, focus.lng, focus.lat].join(':')
    if (focusedQuery.current === key) return
    let didFocus = false
    const targetSegmentId = focus.segmentId || focus.pipeId
    const line = targetSegmentId && geo?.lines?.find(row => String(row[0]) === targetSegmentId)
    if (line?.[4]?.length >= 4) {
      const segment = { id: line[0], kind: line[1], diameter: line[2], risk: line[3], lng1: line[4][0], lat1: line[4][1], lng2: line[4][2], lat2: line[4][3] }
      focusSeg(segment); didFocus = true
    } else if (targetSegmentId) {
      focusedQuery.current = key
      dapi.netTraceExt(targetSegmentId).then(trace => {
        if (trace?.segment?.lng1 != null && trace?.segment?.lat1 != null && trace?.segment?.lng2 != null && trace?.segment?.lat2 != null) focusSeg(trace.segment)
      }).catch(() => {})
      didFocus = true
    } else if (focus.manholeId) {
      const manhole = mhList.find(row => String(row[0]) === focus.manholeId)
      if (manhole) { focusPoint(manhole[3], manhole[4]); didFocus = true }
    }
    if (!didFocus && focus.zoneId) {
      const zone = health.data?.zones?.find(row => String(row.zoneId) === focus.zoneId)
      if (zone) { setMode('health'); pickZone(zone); didFocus = true }
    }
    if (!didFocus && focus.hasCoordinates) { focusPoint(focus.lng, focus.lat); didFocus = true }
    if (didFocus) focusedQuery.current = key
  }, [ready, map, geo, mhList, health.data, focus.householdId, focus.manholeId, focus.pipeId, focus.segmentId, focus.zoneId, focus.hasCoordinates, focus.lng, focus.lat])

  const st = stats.data, hd = health.data, an = analysis.data, dg = diagnose.data
  const len = k => st?.segments?.find(x => x.k === k)?.len ?? null
  const totalLen = st?.segments ? ['WS', 'YS', 'HL'].reduce((sum, key) => sum + (Number(len(key)) || 0), 0) : null
  const cctv = st?.cctv || []
  const pieO = useMemo(() => st && ({ ...pieOpt(st.segments.map(x => ({ name: (KIND_NET[x.k] || x.k) + '管', value: +x.len.toFixed(1), itemStyle: { color: NET_COLOR[x.k] } })), { center: ['32%', '52%'], grid: { left: 12, right: 12, top: 18, bottom: 18, containLabel: true } }), animation: false }), [st])
  const cctvO = useMemo(() => st && ({ ...barOpt(cctv.map(x => x.k + '级'), [
    { name: '管段数', data: cctv.map(x => ({ value: x.n, itemStyle: { color: ['#34d399', '#38bdf8', '#fbbf24', '#fb923c', '#f87171'][+x.k] } })), barMaxWidth: 26, label: { show: true, position: 'top', color: '#cbd5e1', fontSize: 11 } }],
    { grid: { left: 46, right: 14, top: 22, bottom: 30, containLabel: true } }), animation: false }), [st])
  const ageO = useMemo(() => hd && ({ ...barOpt(hd.age.map(x => x.k), [{ name: '管长(km)', data: hd.age.map((x, i) => ({ value: x.v, itemStyle: { color: ['#34d399', '#38bdf8', '#fbbf24', '#fb923c'][i] } })), barMaxWidth: 26, label: { show: true, position: 'top', color: '#cbd5e1', fontSize: 11 } }], { grid: { left: 46, right: 14, top: 22, bottom: 30, containLabel: true } }), animation: false }), [hd])
  const matO = useMemo(() => hd && ({ ...pieOpt(hd.material.map(x => ({ name: x.k, value: +x.v.toFixed(1) })), { center: ['32%', '52%'], grid: { left: 12, right: 12, top: 18, bottom: 18, containLabel: true } }), animation: false }), [hd])
  const chartO = { len: pieO, cctv: cctvO, age: ageO, mat: matO }[chartTab]
  const t = sel?.trace, sg = t?.segment

  const left = <>
    <T58Posture path="/cockpit/sector/drainage-deep" title="排水管网工艺态势" items={[["misconnections","雨污混错接整治"],["desiltingOrders","管网清疏工单"]]} />
    <HudPanel title="结构评估与诊断" icon="chart"
      ext={<HudSeg items={[{ k: 'struct', t: '构成' }, { k: 'cctv', t: 'RI/MI' }, { k: 'diag', t: '诊断' }, { k: 'press', t: '压力' }]} value={leftTopTab} onChange={setLeftTopTab} />}
      style={{ flex: 'none', height: 256 }}>
      {leftTopTab === 'struct' ? <>
        <div className="dr2-tabs" style={{ marginBottom: 4 }}>
          {[['len', '类型'], ['cctv', 'CCTV等级'], ['age', '管龄'], ['mat', '材质']].map(([k, lbl]) =>
            <span key={k} className={'dr2-tab' + (chartTab === k ? ' on' : '')} onClick={() => setChartTab(k)}>{lbl}</span>)}
        </div>
        <div style={{ flex: 1, minHeight: 0 }}>{chartO ? <HudChart option={chartO} /> : <div className="hud-skel" style={{ height: 170 }} />}</div>
      </> : <NetTopDetail tab={leftTopTab} analysis={an} diagnose={dg} onFocusSeg={focusSeg} onFocusPoint={focusPoint} />}
    </HudPanel>
    <HudPanel title="管网运行分析" icon="shield"
      ext={<HudSeg items={[{ k: 'health', t: '健康' }, { k: 'full', t: '充满度' }, { k: 'infil', t: '晴雨比' }, { k: 'cc', t: '混接' }, { k: 'silt', t: '淤积' }]} value={leftBotTab} onChange={setLeftBotTab} />} flex={1}>
      {leftBotTab === 'health' ? <>
        {hd?.ai && <HudAiCard {...aiProps(hd.ai)} style={{ flex: 'none', marginBottom: 8 }} />}
        <NetHealthChart health={hd} />
        <div className="drh-scroll">
          <HudAlertList items={hd ? hd.zones.map(z => ({
            id: z.zoneId, lv: GRADE_LV[z.grade] || 4, z,
            tag: <HudTag c={GRADE_TAG[z.grade] || 'gray'}>{z.grade}级 {fmt(z.score, 0)}</HudTag>,
            title: `${z.zone} · 缺陷 ${z.density}/km · 风险 ${fmt(z.avgRisk, 0)} · 管龄 ${fmt(z.age, 0)}年`,
            time: `待修 ${fmt(z.repairKm, 1)}km`,
          })) : null} onItem={a => { setMode('health'); pickZone(a.z) }} empty="暂无片区评估" />
        </div>
      </> : <NetBottomAnalysis tab={leftBotTab} analysis={an} onFocusZone={z => focusPoint(z.lng, z.lat)} onFocusPoint={focusPoint} onFocusSeg={focusSeg} />}
    </HudPanel>
  </>

  const segPool = risk.data?.list || []
  const RISK_PAGE_SIZE = 7
  const totalPages = Math.max(1, Math.ceil(segPool.length / RISK_PAGE_SIZE))
  const safeRiskPage = Math.min(riskPage, totalPages)
  const pagedRiskSegs = segPool.slice((safeRiskPage - 1) * RISK_PAGE_SIZE, safeRiskPage * RISK_PAGE_SIZE)

  const riskItems = risk.data ? pagedRiskSegs.map((s, i) => ({
    id: s.id, lv: s.risk >= 85 ? 1 : s.risk >= 70 ? 2 : 3, tag: riskTag(s.risk), s,
    title: `${(safeRiskPage - 1) * RISK_PAGE_SIZE + i + 1}. ${s.code} · ${s.road} · ${KIND_NET[s.kind]}管 DN${s.diameter} · CCTV ${s.cctvGrade}级`,
    time: `淤积 ${fmt(s.siltRatio, 0)}%`,
  })) : null

  const right = <>
    <StormSimLinkageCard storm={storm} />
    <HudPanel title={{ top: '风险管段与清单', plan: '待修评估候选', sensors: '井盖 · 气体 · 水质节点' }[rightTab]}
      icon={rightTab === 'sensors' ? 'flask' : rightTab === 'plan' ? 'wrench' : 'alert'}
      ext={<HudSeg items={[{ k: 'top', t: '风险' }, { k: 'plan', t: '待修' }, { k: 'sensors', t: '感知' }]} value={rightTab} onChange={setRightTab} />} flex={1.15}>
      {rightTab === 'top' && <>
        <div className="drh-scroll">
          <HudAlertList
            items={riskItems}
            onItem={a => focusSeg(a.s)}
            empty="暂无风险管段"
          />
        </div>
        {risk.data && <MiniPager page={safeRiskPage} size={RISK_PAGE_SIZE} total={segPool.length} onChange={setRiskPage} />}
      </>}
      {rightTab === 'plan' && <>
        {rep.data && <div style={{ flex: 'none', marginBottom: 8 }}>
          <HudKv cols={3} items={[
            { k: '候选管段', v: rep.data.total, unit: '段', n: 0 },
            { k: '管长', v: rep.data.lengthKm, unit: 'km', n: 1 },
            { k: '估算投资', v: rep.data.costWan / 10000, unit: '亿元', n: 2, color: 'var(--hud-warn)' },
          ]} />
        </div>}
        <div className="drh-bar">
          <span className="drh-hint">风险≥85 或 CCTV 4级</span>
          {zoneSel && <span className="hud-chip" onClick={() => { setZoneSel(null); setRepPage(1) }}>片区 {zoneSel.zone} <Icon n="x" s={11} /></span>}
        </div>
        <div className="drh-scroll">
          {repList.map(s => <div key={s.id} className="dr-chk" style={{ gridTemplateColumns: '30px 1fr auto', cursor: 'pointer' }} onClick={() => focusSeg(s)}>
            <HudTag c={PR_C[s.priority] || 'gray'}>{s.priority}</HudTag>
            <div className="m"><b>{s.code} · {s.road} · DN{s.diameter}</b><span>CCTV {s.cctvGrade}级 · {s.method}</span></div>
            <span className="cost num" style={{ fontVariantNumeric: 'tabular-nums' }}>{fmt(s.cost, 1)}万</span></div>)}
        </div>
        {rep.data && <MiniPager page={repPage} size={6} total={rep.data.total} onChange={setRepPage} />}
      </>}
      {rightTab === 'sensors' && <NetSensorPanel sensors={sensors.data} sensorKind={sensorKind} setSensorKind={setSensorKind} onSelectSensor={setSelSensor} onFocusPoint={focusPoint} />}
    </HudPanel>
    <HudPanel title="上下游追溯到户与水质指纹" icon="route"
      ext={sg && riskTag(sg.risk)} flex={1}>
      {!sel && <div className="hud-empty">点击地图管段或上方高风险段，追溯至排水户与排口</div>}
      {sel && !t && !sel.err && <div className="hud-skel" style={{ height: 150 }} />}
      {sel?.err && <div className="hud-empty">{sel.err}</div>}
      {sg && <div className="drh-scroll" style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        <HudKv cols={3} items={[
          { k: '管段', v: `${sg.code} DN${sg.diameter}` }, { k: '材质/坡度', v: `${sg.material} ${fmt(sg.slope, 1)}‰` },
          { k: 'CCTV/淤积', v: `${sg.cctvGrade}级 / ${fmt(sg.siltRatio, 0)}%` },
          { k: '下游管段', v: (t.downstream || []).length, unit: '段', n: 0, color: 'var(--hud-primary)' },
          { k: '上游井', v: t.upstreamManholes, unit: '座', n: 0 },
          { k: '上游排水户', v: t.upstreamHouseholds, unit: '户', n: 0, color: 'var(--hud-warn)' },
        ]} />
        <div className="drh-hint">去向：{t.outfall?.id ? <b className="t-cyan">排口 {t.outfall.code}（{OUT_KIND[t.outfall.kind]}，入 {t.outfall.river}）</b> : <b className="t-cyan">{sg.kind === 'WS' ? '汇入污水厂主干' : '追溯至末端'}</b>}</div>
        {t.fingerprintMatches?.length > 0 && <div style={{ fontSize: 11, color: 'var(--hud-t2)' }}>
          <b>邻近水质节点 {t.nearestQualityNode?.code} 指纹匹配：</b>
          <div className="drh-bar" style={{ marginTop: 4, marginBottom: 2 }}>
            {t.fingerprintMatches.map(fp => <HudTag key={fp.code} c={fp.similarity >= 80 ? 'orange' : 'cyan'}>{fp.industry}·{fp.name} {fmt(fp.similarity, 0)}%</HudTag>)}
          </div>
        </div>}
        {t.households?.length > 0 && <HudAlertList items={t.households.slice(0, 6).map(h => ({
          id: h.id, h, lv: h.risk === '高' ? 1 : 3,
          tag: <HudTag c={h.risk === '高' ? 'red' : 'yellow'}>{h.industry}</HudTag>,
          title: `${h.name} · 许可 ${h.permit} · 日排 ${fmt(h.dailyFlow, 0)} m³/d`,
        }))} onItem={a => focusPoint(a.h.lng, a.h.lat)} />}
      </div>}
    </HudPanel>
  </>

  if (stageMode === '3d') return <>
    <div style={{ position: 'fixed', top: 122, left: 16, right: 16, bottom: 68, zIndex: 32, display: 'flex', gap: 12, minHeight: 0, minWidth: 0, pointerEvents: 'none' }}>
      {panelsOpen && <aside aria-label="管网左侧诊断分析面板" style={{ width: 368, flex: 'none', display: 'flex', flexDirection: 'column', gap: 10, minHeight: 0, height: '100%', pointerEvents: 'auto' }}>{left}</aside>}
      <div style={{ flex: 1, minWidth: 0, minHeight: 0, position: 'relative', display: 'flex', borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)', pointerEvents: 'auto' }}>
        <Suspense fallback={<div className="loading">地下管网三维剖面加载中…</div>}><UndergroundNet3D lines={geo?.lines} manholes={mhList} sensors={sensors.data?.items} crossConnects={analysis.data?.crossConnect?.items} trace={sel?.trace} colorMode={mode} onPickPipe={handlePick3DPipe} onBack={() => { clearMapState(); setStageMode('map') }} /></Suspense>
        <button type="button" className="hud-btn ghost sm" onClick={() => setPanelsOpen(v => !v)} aria-pressed={!panelsOpen}
          style={{ position: 'absolute', top: 52, left: 12, zIndex: 10, pointerEvents: 'auto' }}>
          {panelsOpen ? '收起两侧面板' : '展开两侧面板'}
        </button>
      </div>
      {panelsOpen && <aside aria-label="管网右侧风险追溯面板" style={{ width: 368, flex: 'none', display: 'flex', flexDirection: 'column', gap: 10, minHeight: 0, height: '100%', pointerEvents: 'auto' }}>{right}</aside>}
    </div>
    <NetSegmentPopup selection={sel} onClose={() => { setSel(null); setProfileOpen(false) }} onOpenProfile={() => setProfileOpen(true)} />
    {sel && profileOpen && <Suspense fallback={null}><PipeProfileDrawer segment={{ id: sel.id, ...sel.segment, ...sel.trace?.segment }} manholes={mhList} onClose={() => setProfileOpen(false)} /></Suspense>}
  </>

  return <>
    {focus.hasFocus && <div role="status" style={{ position: 'fixed', zIndex: 90, top: 78, left: 18, display: 'flex', gap: 10, alignItems: 'center', padding: '8px 12px', borderRadius: 8, color: '#dff6ff', background: 'rgba(4,22,40,.94)', border: '1px solid rgba(56,189,248,.45)' }}>
      <span>来自 {focus.from ? new URL(focus.from, window.location.origin).pathname : focus.sector || '业务链路'} 的定位焦点{focus.householdId ? ' · 排水户 #' + focus.householdId : ''}{focus.manholeId ? ' · 检查井 #' + focus.manholeId : ''}{focus.segmentId || focus.pipeId ? ' · 管段 #' + (focus.segmentId || focus.pipeId) : ''}{focus.zoneId ? ' · 片区 #' + focus.zoneId : ''}</span>
      {focus.from && <button type="button" className="hud-btn ghost sm" onClick={focus.returnToFrom}>返回原页面</button>}
      <button type="button" className="hud-btn ghost sm" onClick={focus.clearFocus}>清除聚焦</button>
    </div>}
    <HudStage bg={mapView}>
      <HudCols key={panelsOpen ? 'open' : 'closed'} width={COL_WIDTH}
        left={panelsOpen ? left : null}
        right={panelsOpen ? right : null} />
      <div className="drh-mid" style={{ left: panelsOpen ? COL_WIDTH + 14 : 14, right: panelsOpen ? COL_WIDTH + 14 : 14 }}>
        <HudKpis>
          <HudKpi k="管网总长" icon="pipe" v={st ? totalLen : null} unit="km" sub={`检查井 ${fmt(st?.manholes, 0)} 座 · 平均充满度 ${an?.fullness?.avg != null ? fmt(an.fullness.avg * 100, 0) + '%' : '--'}`} />
          <HudKpi k="污水 / 雨水管" icon="cloudRain" kind="dual" sv={[{ k: '污水', v: st ? len('WS') : null, unit: 'km', color: NET_COLOR.WS }, { k: '雨水', v: st ? len('YS') : null, unit: 'km', color: NET_COLOR.YS }]} />
          <HudKpi k="结构异常" icon="alert" v={dg?.totalIssues} n={0} unit="处" color="var(--hud-orange)" glow="warn" sub={`环网 ${dg?.summary?.loop_ring ?? '--'} · 流向 ${dg?.summary?.flow_anomaly ?? '--'} · 逆坡 ${dg?.summary?.reverse_slope ?? '--'}`} />
          <HudKpi k="混错接销号率" icon="checkSq" v={an?.crossConnect?.closeRate} n={1} unit="%" color="var(--hud-ok)" sub={`已销号 ${an?.crossConnect?.closed ?? '--'}/${an?.crossConnect?.total ?? '--'} 处`} />
          <HudKpi k="感知告警" icon="activity" v={sensors.data?.summary ? ['cover', 'gas', 'quality'].reduce((sum, kind) => sum + (Number(sensors.data.summary[kind]?.alarm) || 0), 0) : null} n={0} unit="点" color="var(--hud-danger)" glow="danger" sub={`井盖 ${sensors.data?.summary?.cover?.alarm ?? '--'} · 气体 ${sensors.data?.summary?.gas?.alarm ?? '--'} · 水质 ${sensors.data?.summary?.quality?.alarm ?? '--'}`} />
        </HudKpis>
        <div className="drh-row">
          <div className="drh-float" style={{ flex: 1, padding: '6px 10px' }}>
            <div className="row" style={{ justifyContent: 'space-between', alignItems: 'flex-start', gap: 10, flexWrap: 'wrap' }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                <button type="button" className="hud-btn sm" style={{ pointerEvents: 'auto' }} onClick={() => { clearMapState(); setStageMode('3d') }}>🕳️ 地下管网 3D 透视</button>
                <button type="button" className="hud-btn ghost sm" onClick={() => setPanelsOpen(v => !v)} aria-pressed={!panelsOpen}>
                  {panelsOpen ? '收起两侧面板' : '展开两侧面板'}
                </button>
                <div className="row" aria-label="雨污分流透视切换条" style={{ gap: 6, flexWrap: 'wrap' }}><span className="t-muted">分流</span><HudSeg items={[{ k: 'all', t: '全部' }, { k: 'WS', t: '污水' }, { k: 'YS', t: '雨水' }, { k: 'mixed', t: '混错接' }]} value={perspective} onChange={setPerspective} /></div>
              </div>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                <div className="row" style={{ gap: 6, flexWrap: 'wrap', minWidth: 0 }}><span className="t-muted">着色</span><HudSeg items={[{ k: 'kind', t: '类型' }, { k: 'risk', t: '风险' }, { k: 'fullness', t: '充满度' }, { k: 'silt', t: '淤积' }, { k: 'health', t: '片区健康' }]} value={mode} onChange={setMode} /></div>
                <span className="t-muted" style={{ flex: '1 1 220px', minWidth: 180, whiteSpace: 'normal', lineHeight: 1.5 }}><Icon n="layers" s={12} c="var(--hud-primary)" /> L{drainageLod(info.z)} · z<span className="num">{fmt(info.z, 1)}</span> · ≥DN<span className="num">{info.minD}</span> · <b className="num t-cyan">{fmt(info.n, 0)}</b>段{info.z >= MANHOLE_MIN_Z ? ` · 井${fmt(mhList.length, 0)}${mhTrunc ? '+' : ''}` : ''}</span>
                <P5BPanel domain="drainage" topic="network" title="水力情景 · 管网养护" compact />
                <button type="button" className="hud-btn ghost sm" data-testid="map-legend" onClick={() => setLayersOpen(v => !v)} aria-expanded={layersOpen}>
                  {layersOpen ? '收起图层图例 ▴' : '图层与图例 ▾'}
                </button>
              </div>
            </div>
            {layersOpen && <>
              <div className="row" style={{ paddingTop: 6, borderTop: '1px solid rgba(148,195,240,.12)', gap: '6px 12px', flexWrap: 'wrap' }}>
                {[['WS', '污水'], ['YS', '雨水'], ['pump', '泵站'], ['out', '排口'], ['mh', '检查井'], ['cc', '混错接'], ['sensor', '井盖气体水质'], ['diag', '结构诊断']].map(([k, n]) =>
                  <label key={k} className="drh-chk"><input type="checkbox" checked={show[k]} onChange={e => setShow(s => ({ ...s, [k]: e.target.checked }))} />{n}</label>)}
              </div>
              <div className="row" style={{ gap: '6px 12px', flexWrap: 'wrap' }}>
                <span className="drh-lg"><i style={{ background: NET_COLOR.WS }} />污水</span><span className="drh-lg"><i style={{ background: NET_COLOR.YS }} />雨水</span>
                <span className="drh-lg">主干 DN1000+</span><span className="drh-lg">干管 DN600–800</span><span className="drh-lg">支管 DN300–400</span>
                <span className="drh-lg"><i style={{ background: '#3ff2ff' }} />环状/下游追溯</span><span className="drh-lg"><i style={{ background: '#ffb547' }} />上游支管</span>
                <span className="drh-lg"><i className="dot" style={{ background: '#ff8a3d' }} />追溯排水户</span>
                <span className="drh-lg"><i className="dot" style={{ background: '#b37feb' }} />气体/感知点</span>
                <CaliberNote text={an?.caliber} style={{ padding: '1px 6px' }} />
              </div>
            </>}
          </div>
        </div>
      </div>
      {mapDetail && <div className="hud-map-popup drh-pop drh-net-pop" role="dialog" aria-label="管网地图要素详情">
        <div className="drh-pop-h"><span>{mapDetail.title}</span><button type="button" className="drh-x" aria-label="关闭详情" onClick={() => setMapDetail(null)}><Icon n="x" s={14} /></button></div>
        <div className="drh-selection-grid">{mapDetail.fields.map(([label, value]) => <div className="drh-selection-cell" key={label}>{label}<b>{value == null || value === '' ? '--' : value}</b></div>)}</div>
      </div>}
      <QualityNodePopup sensor={selSensor} onClose={() => setSelSensor(null)} />
      <NetSegmentPopup selection={sel} onClose={() => { setSel(null); setProfileOpen(false) }} onOpenProfile={() => setProfileOpen(true)} />
      {sel && profileOpen && <Suspense fallback={null}><PipeProfileDrawer segment={{ id: sel.id, ...sel.segment, ...sel.trace?.segment }} manholes={mhList} onClose={() => setProfileOpen(false)} /></Suspense>}
    </HudStage>
  </>
}
