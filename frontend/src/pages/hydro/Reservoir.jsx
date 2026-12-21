import P5BPanel from '../drainage/P5BPanel'
import { useChainFocus } from '../../components/waterchain/useChainFocus'
// 水库闸泵（T23 C4：A 范式）：全屏水库闸泵一张图（点击水库看气泡）+ 顶部 5 KPI
// 左栏：水库水位与汛限清单 / 合计入出库流量推演；右栏：单库水位-流量过程 / 闸站泵站运行清单（只读）
// T24-F：地图由 Leaflet 迁移到 MapLibre 三维底座（Map3D）；水库为 extrusion 三维柱（柱高 = 蓄水率 rate，颜色按 HYD_STATE_C 状态），闸站泵站为圆点图层；选中水库另起描边环图层
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { Chart, fmt } from '../../components/ui'
import { HudStage, HudPanel, HudKpis, HudKpi, HudTag, Icon } from '../../components/hud'
import Map3D from '../../components/map3d/Map3D'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import { addExtrusionLayer, addPointLayer, bindInteraction, circlePolygon, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { http, useApi } from '../../api'
import { hydApi } from './api'
import { hydF1Api } from './api_f1'
import { F1Storage, F1GatePanel } from './f1'
import {
  SupFloat, SupPop, SupKpi, SupSeg, SupRole, usePerm, SUP_C, SUP_LEGEND, supGrad,
  supTimeAxis, supValAxis, supLine,
} from '../supply/common'
import { useSupMap3D, useSupFit3D, SUP_FIT_PAD } from '../supply/stage3d'
import { HYD_STATE_C, hydStateTag, hydMarks, hydNowMark, hydNow, hydLoading } from './common'

const stColor = s => HYD_STATE_C[s] || SUP_C.primary
const ReservoirDam3D = lazy(() => import('./dam3d/ReservoirDam3D'))
const HUD_COL_W = 404
const finiteValue = value => value != null && value !== '' && Number.isFinite(Number(value)) ? Number(value) : null
const reservoirMargin = reservoir => {
  const level = finiteValue(reservoir?.level)
  const floodLimit = finiteValue(reservoir?.floodLimit)
  return level != null && floodLimit != null ? floodLimit - level : null
}

const isReservoirFocus = r => {
  const margin = reservoirMargin(r)
  return Boolean(r && (r.state === '超设计' || r.state === '超汛限' || r.state === '临近汛限' || (margin != null && margin < 0.3)))
}

const RESERVOIR_STATE_RANK = { 超设计: 4, 超汛限: 3, 临近汛限: 2, 正常: 1 }
const metricValue = value => value && typeof value === 'object' ? (value.value ?? value.current ?? value.latest ?? value.reading) : value
const safetyMetric = (...sources) => {
  const raw = sources.find(value => metricValue(value) != null && metricValue(value) !== '')
  if (raw == null) return { value: null, unit: '', status: '--' }
  return {
    value: finiteValue(metricValue(raw)),
    unit: typeof raw === 'object' ? (raw.unit || '') : '',
    status: typeof raw === 'object' ? (raw.status || raw.state || (raw.exceeded ? '超历史极值' : '--')) : '--',
  }
}

function DamSafetyPosture({ reservoir, feature, series, points = [] }) {
  const pointRows = Array.isArray(points) ? points : []
  const measured = kind => pointRows.find(point => String(point.objectId ?? point.reservoirId ?? '') === String(reservoir?.id ?? '') && new RegExp(kind, 'i').test(String(point.kind || point.metric || point.name || '')))
  const source = feature?.safety || feature?.monitoring || reservoir?.safety || reservoir?.monitoring || series?.safety || series?.monitoring || {}
  const rows = [
    ['渗压', safetyMetric(measured('渗压|seepage|pore'), source.seepage, source.seepagePressure, reservoir?.seepage, feature?.seepage)],
    ['扬压力', safetyMetric(measured('扬压|uplift|pressure'), source.uplift, source.upliftPressure, reservoir?.uplift, feature?.uplift)],
    ['位移', safetyMetric(measured('位移|displacement|deform'), source.displacement, source.deformation, reservoir?.displacement, feature?.displacement)],
  ]
  return <div className="hyd-safety-posture">
    <div className="hyd-safety-posture-head"><b>大坝安全三线态势</b><span>监测值 · 缺测 --</span></div>
    <div className="hyd-safety-posture-grid">{rows.map(([label, item]) => (
      <div key={label} className="hyd-safety-posture-item">
        <span>{label}</span><b>{item.value == null ? '--' : fmt(item.value, 2)}{item.value == null || !item.unit ? '' : ' ' + item.unit}</b>
        <small>{item.status}</small>
      </div>
    ))}</div>
    <small className="hyd-business-note">渗压看水头变化，扬压力看坝基抬升作用，位移看变形趋势；状态以监测回传为准。</small>
  </div>
}

function ReservoirLevelProfile({ cur, levels }) {
  const dead = levels?.dead
  const level = cur?.level
  const floodLimit = levels?.floodLimit ?? cur?.floodLimit
  const design = levels?.design ?? cur?.design
  const check = levels?.check
  const margin = finiteValue(floodLimit) != null && finiteValue(level) != null
    ? Number(floodLimit) - Number(level) : null

  const nums = [dead, level, floodLimit, design, check]
    .map(v => (v == null || v === '' ? NaN : Number(v)))
    .filter(Number.isFinite)
  const rawMin = nums.length ? Math.min(...nums) : 0
  const rawMax = nums.length ? Math.max(...nums) : 10
  const span = Math.max(0.5, rawMax - rawMin)
  const lo = rawMin - span * 0.08
  const hi = rawMax + span * 0.08
  const pos = v => {
    const n = v == null || v === '' ? NaN : Number(v)
    return Number.isFinite(n) ? Math.max(2, Math.min(98, ((n - lo) / (hi - lo)) * 100)) : null
  }

  const levelPct = pos(level) ?? 0
  const overDesign = finiteValue(design) != null && finiteValue(level) != null && Number(level) > Number(design)
  const overLimit = margin != null && margin < 0
  const nearLimit = margin != null && margin >= 0 && (margin <= 0.3 || cur?.state === '临近汛限')
  const marginTagC = margin == null ? 'gray' : (overDesign || cur?.state === '超设计') ? 'red' : overLimit ? 'orange' : nearLimit ? 'amber' : 'green'
  const fillColor = marginTagC === 'red' ? SUP_C.danger : marginTagC === 'orange' ? SUP_C.orange : marginTagC === 'amber' ? SUP_C.warn : SUP_C.aqua
  const marginText = margin == null
    ? '距汛限 --'
    : margin < 0
      ? `超汛限 +${fmt(-margin, 2)} m`
      : `距汛限余量 +${fmt(margin, 2)} m`

  const markers = [
    { key: 'dead', label: '死水位', short: '死水位', val: dead, color: '#94a3b8' },
    { key: 'level', label: '当前实测水位', short: '实测', val: level, color: fillColor, active: true },
    { key: 'floodLimit', label: '汛限水位', short: '汛限', val: floodLimit, color: SUP_C.orange },
    { key: 'design', label: '设计洪水位', short: '设计', val: design, color: SUP_C.danger },
    { key: 'check', label: '校核洪水位', short: '校核', val: check, color: '#fda4af' },
  ]

  return (
    <div style={{
      padding: '8px 10px', borderRadius: 8,
      border: '1px solid rgba(125, 211, 252, .22)',
      background: 'rgba(8, 22, 44, .58)',
    }}>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
        <span style={{ fontSize: 11.5, fontWeight: 600, color: '#cbd5e1' }}>大坝断面 · 特征水位标尺</span>
        <HudTag c={marginTagC}>{marginText}</HudTag>
      </div>
      <div style={{
        position: 'relative', height: 12, borderRadius: 99,
        background: 'rgba(148,195,240,.12)', border: '1px solid rgba(148,195,240,.18)',
        margin: '8px 0 7px',
      }}>
        <div style={{
          width: `${levelPct}%`, height: '100%', borderRadius: 99,
          background: `linear-gradient(90deg, rgba(56,189,248,.45), ${fillColor})`,
        }} />
        {markers.filter(m => !m.active).map(m => {
          const p = pos(m.val)
          if (p == null) return null
          return <i key={m.key} title={`${m.label} ${fmt(m.val, 2)} m`} style={{
            position: 'absolute', left: `${p}%`, top: -2, width: 2, height: 14,
            background: m.color, borderRadius: 1, transform: 'translateX(-50%)',
          }} />
        })}
        {pos(level) != null && <i title={`当前实测水位 ${fmt(level, 2)} m`} style={{
          position: 'absolute', left: `${levelPct}%`, top: '50%', width: 10, height: 10,
          borderRadius: '50%', background: fillColor, border: '2px solid #ffffff',
          boxShadow: '0 0 8px rgba(56,189,248,.8)', transform: 'translate(-50%, -50%)',
        }} />}
      </div>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(5, minmax(0, 1fr))', gap: 4 }}>
        {markers.map(m => (
          <div key={m.key} title={`${m.label}：${m.val != null ? fmt(m.val, 2) + ' m' : '--'}`} style={{
            padding: '3px 4px', borderRadius: 5, textAlign: 'center',
            background: m.active ? 'rgba(56,189,248,.14)' : 'rgba(15,34,62,.5)',
            border: m.active ? `1px solid ${fillColor}88` : '1px solid rgba(148,195,240,.10)',
          }}>
            <div style={{ fontSize: 10, color: m.color, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>{m.short}</div>
            <div style={{ fontSize: 11, fontWeight: 650, color: '#f8fafc', fontFamily: 'var(--font-num)', fontVariantNumeric: 'tabular-nums', whiteSpace: 'nowrap' }}>
              {m.val != null ? fmt(m.val, 2) : '--'}
            </div>
          </div>
        ))}
      </div>
      <small className="hyd-business-note">安全裕度 = 汛限水位 − 实时库水位；负值表示超汛限。标尺按台账高程等比例展示。</small>
    </div>
  )
}

function ReservoirGisBg({ m, res, gates, on }) {
  const { map, ml, ready } = m
  useEffect(() => {
    if (!ready || !map || !ml) return
    const city = applyCity3DStyle(map)
    const items = [
      ...(on.res ? res.filter(r => r.lat && r.lng).map(r => ({ lng: r.lng, lat: r.lat, kind: 'dam', name: r.name, state: r.state, id: r.id })) : []),
      ...(on.gate ? gates.filter(g => g.lat && g.lng).map(g => ({ lng: g.lng, lat: g.lat, kind: 'gate', name: g.name, state: g.state, id: g.id })) : []),
    ]
    const layer = addThreeLandmarkLayer(map, ml, 'hyd-res-3d', { items })
    return () => { layer.remove(); city.remove() }
  }, [ready, map, ml, res, gates, on])
  useSupFit3D(m, [...res, ...gates].map(p => [p.lng, p.lat]), res.length && 'ok', { pad: SUP_FIT_PAD })
  return <Map3D m={m} />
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
export default function Reservoir() {
  const focus = useChainFocus()
  const ov = useApi(() => hydApi.reservoir(), [])
  const perm = usePerm(hydApi.perm)
  const d = ov.data
  const k = d?.kpi || {}
  const res = d?.reservoirs || []
  const gates = d?.gates || []
  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
  const [stageMode, setStageMode] = useState('map')
  const [leftOpen, setLeftOpen] = useState(true)
  const [rightOpen, setRightOpen] = useState(true)
  const [chartTab, setChartTab] = useState('reservoir')
  const [focusOnly, setFocusOnly] = useState(false)
  const [on, setOn] = useState({ res: true, gate: true })
  const bothOpen = leftOpen && rightOpen
  const toggleBothPanels = () => {
    const next = !(leftOpen && rightOpen)
    setLeftOpen(next)
    setRightOpen(next)
  }
  const displayRes = useMemo(() => {
    const base = focusOnly ? res.filter(isReservoirFocus) : res
    return [...base].sort((a, b) => {
      const rankDiff = (RESERVOIR_STATE_RANK[b.state] || 0) - (RESERVOIR_STATE_RANK[a.state] || 0)
      if (rankDiff !== 0) return rankDiff
      const marginA = reservoirMargin(a)
      const marginB = reservoirMargin(b)
      return (marginA ?? 999) - (marginB ?? 999)
    })
  }, [res, focusOnly])
  const cur = res.find(r => r.id === sel) || displayRes[0] || res[0]
  const ser = useApi(() => cur ? hydApi.resSeries(cur.id) : Promise.resolve(null), [cur?.id])
  const ft = useApi(() => hydF1Api.features(), [])
  const gf = useApi(() => hydF1Api.gates(), [])
  const safetyQ = useApi(() => hydF1Api.safety(), [])
  const [gid, setGid] = useState(null)
  const fmap = useMemo(() => Object.fromEntries((ft.data?.reservoirs || []).map(r => [r.id, r])), [ft.data])
  const gmap = useMemo(() => Object.fromEntries((gf.data?.gates || []).map(g => [g.id, g])), [gf.data])
  const curF = cur && fmap[cur.id]
  const safetyPoints = safetyQ.data?.points || []
  const curSafety = useMemo(() => safetyPoints.filter(point => String(point.objectId ?? point.reservoirId ?? '') === String(cur?.id ?? '')), [safetyPoints, cur?.id])
  const gateRows = d && gates.map(g => ({ ...g, f1: gmap[g.id] }))
  const curG = gateRows && (gateRows.find(g => g.id === gid) || gateRows.find(g => g.kind === '节制闸') || gateRows[0])
  const demoData = [d, ser.data, ft.data, gf.data].some(payload => !payload || payload.source !== '实测')

  const m = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = m
  const resRef = useRef([]); resRef.current = res
  const pick = id => {
    setSel(id)
    setPop(true)
    const r = resRef.current.find(x => String(x.id) === String(id))
    if (ready && map && r?.lng != null && r?.lat != null) m.flyTo([r.lng, r.lat], 12)
  }
  const pickRef = useRef(pick); pickRef.current = pick
  const appliedFocus = useRef('')
  useEffect(() => {
    const id = focus.reservoirId || focus.entityId
    if (!d || !id || appliedFocus.current === id) return
    const target = res.find(r => String(r.id) === id)
    if (!target) return
    appliedFocus.current = id
    setSel(target.id); setPop(true)
    if (ready && map && target.lng != null && target.lat != null) m.flyTo([target.lng, target.lat], 13)
  }, [d, res, focus.reservoirId, focus.entityId, ready, map, m])

  // 图层只建一次（数据为空），之后只 setData；tip 的 HTML 先 escapeHtml；点击沿用原 pick（选中 + 气泡）
  useEffect(() => {
    if (!ready || !map || !ml) return
    addPointLayer(map, 'res-sel', { data: EMPTY_FC, color: '#ffffff', radius: 20, opacity: 0, strokeColor: '#ffffff', strokeWidth: 2.5 })
    addExtrusionLayer(map, 'res-col', { data: EMPTY_FC, heightProp: 'h', color: ['get', 'color'], opacity: 0.85 })
    addPointLayer(map, 'gate-pt', { data: EMPTY_FC, color: ['get', 'color'], radius: 5.5, strokeColor: '#021028', strokeWidth: 1.5, opacity: 1 })
    const off = bindInteraction(map, ml, ['res-col', 'gate-pt'], {
      tip: f => {
        const p = f.properties || {}
        if (p.kind === 'res') return `<b>${escapeHtml(p.name)}</b>（${escapeHtml(p.scale)}）· ${escapeHtml(p.state)}<br/>水位 ${escapeHtml(fmt(+p.level, 2))} m · 汛限 ${escapeHtml(fmt(+p.floodLimit, 2))} m<br/>蓄水 ${escapeHtml(fmt(+p.storage, 0))} / ${escapeHtml(fmt(+p.capacity, 0))} 万m³<br/>入库 ${escapeHtml(fmt(+p.inflow, 1))} · 出库 ${escapeHtml(fmt(+p.outflow, 1))} m³/s${p.rainCap == null || p.rainCap === '' ? '' : `<br/>可纳雨 ${escapeHtml(fmt(+p.rainCap, 1))} mm`}`
        const gateExtra = p.actualPct == null || p.actualPct === '' ? '' : `<br/>开度 ${escapeHtml(fmt(+p.actualPct, 1))}% · 指令差 ${escapeHtml(fmt(+p.diffPct, 1))} · 理论泄流曲线（水位查算） ${escapeHtml(fmt(+p.curveFlow, 1))} m³/s<br/>下泄流量（实测） ${escapeHtml(fmt(+p.flow, 1))} m³/s · 远控只读，不下发`
        return `<b>${escapeHtml(p.name)}</b> · ${escapeHtml(p.state)}<br/>${escapeHtml(p.river)} · 开${escapeHtml(p.unitWord)} ${escapeHtml(p.on)}/${escapeHtml(p.units)}<br/>内河 ${escapeHtml(fmt(+p.inner, 2))} m（控制 ${escapeHtml(fmt(+p.target, 2))}）· 外河 ${escapeHtml(fmt(+p.outer, 2))} m<br/>流量 ${escapeHtml(fmt(+p.flow, 1))} m³/s${gateExtra}`
      },
      onClick: f => {
        const p = f.properties || {}
        if (p.kind !== 'res' || p.id == null) return
        const r = resRef.current.find(x => String(x.id) === String(p.id))
        if (r) pickRef.current(r.id)
      },
    })
    return () => off()
  }, [ready, map, ml])

  // 数据 / 图层开关变化 → 只 setData（关闭的类型不放入数据）
  useEffect(() => {
    if (!ready || !map) return
    const rs = on.res ? res.filter(r => r.lat && r.lng) : []
    setData(map, 'res-col', fc(rs.map(r => circlePolygon(r.lng, r.lat, 110, {
      kind: 'res', id: r.id, name: r.name, scale: r.scale, state: r.state, level: r.level, floodLimit: r.floodLimit,
      storage: r.storage, capacity: r.capacity, inflow: r.inflow, outflow: r.outflow,
      color: stColor(r.state), h: Math.max(8, Math.min(34, (r.rate || 0) * 0.28)), rainCap: fmap[r.id]?.rainCapAvailMm,
    }))))
    const gs = on.gate ? gates.filter(x => x.lat && x.lng) : []
    setData(map, 'gate-pt', fc(gs.map(x => pointFeature(x.lng, x.lat, {
      kind: 'gate', name: x.name, state: x.state, river: x.river || '', unitWord: x.kind === '节制闸' ? '孔' : '机',
      on: x.on, units: x.units, inner: x.inner, target: x.target, outer: x.outer, flow: x.flow,
      actualPct: gmap[x.id]?.actualPct, cmdPct: gmap[x.id]?.cmdPct, diffPct: gmap[x.id]?.diffPct, curveFlow: gmap[x.id]?.flow,
      color: stColor(x.state),
    }))))
  }, [ready, map, d, on, fmap, gmap])

  useEffect(() => {
    if (!ready || !map) return
    const c = on.res && cur && cur.lat && cur.lng ? cur : null
    setData(map, 'res-sel', fc(c ? [pointFeature(c.lng, c.lat, {})] : []))
  }, [ready, map, d, cur?.id, on.res])

  useSupFit3D(m, [...res, ...gates].map(p => [p.lng, p.lat]), d && 'ok', { pad: SUP_FIT_PAD })

  const serO = useMemo(() => {
    const s = ser.data
    if (!s) return null
    const r = s.reservoir || {}
    const lv = curF?.levels || {}
    const fl = lv.floodLimit ?? r.floodLimit
    const ds = lv.design ?? r.design
    const markRows = [
      ['yAxis', fl, '汛限 ' + fmt(fl, 2), SUP_C.orange, 'insideEndTop'],
      ['yAxis', lv.normal, '正常蓄 ' + fmt(lv.normal, 2), SUP_C.aqua, 'insideStartBottom'],
      ['yAxis', lv.floodHigh, '防洪高 ' + fmt(lv.floodHigh, 2), SUP_C.warn, 'insideStartTop'],
      ['yAxis', ds, '设计 ' + fmt(ds, 2), SUP_C.danger, 'insideEndTop'],
      ['yAxis', lv.check, '校核 ' + fmt(lv.check, 2), '#fca5a5', 'insideStartTop'],
    ].filter(x => x[1] != null).map(([ax, v, text, color, position]) => ({
      [ax]: v, lineStyle: { color, type: 'dashed' }, label: { color, formatter: text, position, fontSize: 11 },
    }))
    const nowTs = hydNow(s.series)
    if (nowTs != null) markRows.push({ xAxis: nowTs, lineStyle: { color: '#fde68a', type: 'dashed' }, label: { color: '#fde68a', formatter: '现在', position: 'insideMiddleBottom', fontSize: 11 } })
    return {
      animation: false,
      grid: { left: 12, right: 14, top: 44, bottom: 10, containLabel: true }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', confine: true },
      xAxis: supTimeAxis('{dd}日{HH}时'),
      yAxis: [supValAxis('水位 m', {
        min: v => Math.floor(Math.min(v.min, fl ?? v.min, lv.dead ?? v.min) - 0.4),
        max: v => Math.ceil(Math.max(v.max, ds ?? v.max, lv.check ?? v.max, lv.floodHigh ?? v.max) + 0.4),
      }),
        supValAxis('m³/s', { position: 'right', splitLine: { show: false }, scale: false })],
      series: [
        supLine('库水位', s.series.map(x => [x.ts, x.level]), SUP_C.aqua, {
          areaStyle: { color: supGrad('45,212,191', 0.2), origin: 'start' },
          markLine: { silent: true, symbol: 'none', data: markRows },
        }),
        supLine('入库流量', s.series.map(x => [x.ts, x.inflow]), SUP_C.ok, { yAxisIndex: 1, lineStyle: { color: SUP_C.ok, width: 1.5 } }),
        supLine('出库流量', s.series.map(x => [x.ts, x.outflow]), SUP_C.orange, { yAxisIndex: 1, lineStyle: { color: SUP_C.orange, width: 1.5, type: 'dashed' } }),
      ],
    }
  }, [ser.data, curF])

  const trend = d?.trend || []
  const trendO = useMemo(() => d && {
    animation: false,
    grid: { left: 12, right: 14, top: 44, bottom: 10, containLabel: true }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', confine: true },
    xAxis: supTimeAxis('{dd}日{HH}时'),
    yAxis: [supValAxis('m³/s', { scale: false }), supValAxis('蓄水 亿m³', { position: 'right', splitLine: { show: false } })],
    series: [
      supLine('合计入库', trend.map(x => [x.ts, x.inflow]), SUP_C.ok, { areaStyle: { color: supGrad('52,211,153', 0.22) }, markLine: hydMarks([hydNowMark(hydNow(trend))]) }),
      supLine('合计出库', trend.map(x => [x.ts, x.outflow]), SUP_C.orange),
      supLine('总蓄水', trend.map(x => [x.ts, x.storage]), SUP_C.ai, { yAxisIndex: 1, lineStyle: { color: SUP_C.ai, width: 1.5, type: 'dashed' } }),
    ],
  }, [d])

  const resOverCount = res.filter(r => r.state === '超汛限' || r.state === '超设计' || reservoirMargin(r) < 0).length
  const resFocusCount = res.filter(isReservoirFocus).length
  const resSafeCount = Math.max(0, res.length - resOverCount)
  const resTone = r => r.state === '超设计' ? SUP_C.danger : (r.state === '超汛限' || reservoirMargin(r) < 0) ? SUP_C.orange : r.state === '临近汛限' ? SUP_C.warn : SUP_C.ok
  const rc = k.rate != null ? (k.rate > 100 ? SUP_C.orange : SUP_C.aqua) : undefined
  const serRes = cur?.id != null && ser.data?.reservoir?.id === cur.id ? ser.data.reservoir : null
  const curLevels = cur ? {
    dead: curF?.levels?.dead ?? serRes?.dead,
    floodLimit: curF?.levels?.floodLimit ?? serRes?.floodLimit ?? cur.floodLimit,
    normal: curF?.levels?.normal ?? serRes?.normal ?? cur.normal,
    design: curF?.levels?.design ?? serRes?.design ?? cur.design,
    check: curF?.levels?.check ?? serRes?.check,
    floodHigh: curF?.levels?.floodHigh,
  } : null
  const curFloodMargin = finiteValue(curLevels?.floodLimit) != null && finiteValue(cur?.level) != null
    ? finiteValue(curLevels.floodLimit) - finiteValue(cur.level) : null

  const kpis = <HudKpis>
    <SupKpi k="水库" icon="drop" v={k.reservoirs} unit="座" sub={`正常 ${k.reservoirs != null && k.overLimit != null ? Math.max(0, k.reservoirs - k.overLimit) : '--'} · 超汛限 ${k.overLimit ?? '--'}`} c={k.overLimit ? SUP_C.orange : SUP_C.ok} glow={k.overLimit ? 'warn' : undefined} />
    <HudKpi kind="dual" k="当前蓄水 / 总库容" icon="db" n={0} sv={[
      { k: '当前蓄水', v: k.storage, unit: '万m³', color: SUP_C.aqua },
      { k: '总库容', v: k.capacity, unit: '万m³' },
    ]} />
    <HudKpi kind="gauge" k="蓄水率" icon="gauge" v={k.rate} unit="%" n={1} pct={k.rate} ringColor={rc} color={rc} sub="当前蓄水 / 总库容" glow={k.rate > 100 ? 'warn' : undefined} />
    <HudKpi kind="dual" k="合计入库 / 出库" icon="wave" n={1} sv={[
      { k: '入库', v: k.inflow, unit: 'm³/s', color: SUP_C.ok },
      { k: '出库', v: k.outflow, unit: 'm³/s', color: SUP_C.orange },
    ]} />
    <HudKpi kind="dual" k="闸站泵站" icon="pump" n={1} glow={k.fault ? 'danger' : undefined} sv={[
      { k: `运行 / 共 ${k.gates ?? '--'} 座`, v: k.running, unit: '座', n: 0, color: SUP_C.aqua },
      { k: k.fault ? `抽排 · 故障 ${k.fault}` : '抽排流量', v: k.pump, unit: 'm³/s', color: k.fault ? SUP_C.danger : undefined },
    ]} />
  </HudKpis>

  const left = <>
    <T58Posture path="/cockpit/sector/hydro-deep" title="水库安全与调度态势" items={[["damMonitorPoints","大坝渗压 / 位移测点"],["damIncidents","大坝险情处置"],["ecoFlows","生态流量记录"],["dispatchCommands","联合调度令"]]} />
    <HudPanel title="水库水位与汛限" icon="list" flex={0.95} bodyStyle={{ padding: '6px 8px' }}
      ext={<span style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
        {d && <span style={{ fontSize: 11 }}><b style={{ color: SUP_C.ok }}>安全 {resSafeCount}</b> · <b style={{ color: resOverCount ? SUP_C.orange : 'var(--hud-t3)' }}>超汛限 {resOverCount}</b></span>}
        <SupRole perm={perm} />
      </span>}>
      {ov.error ? <div className="hud-empty">{ov.error}</div>
        : !d ? hydLoading(ov)
          : !res.length ? <div className="hud-empty">暂无水库</div>
            : <>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, marginBottom: 6, flexWrap: 'wrap' }}>
                <button type="button" className={'hyd-hud-collapse-btn' + (focusOnly ? ' on' : '')} aria-pressed={focusOnly}
                  onClick={() => setFocusOnly(v => !v)}
                  style={{ height: 24, padding: '0 9px', fontSize: 11 }}>
                  超汛限/重点关注优先 ({resFocusCount})
                </button>
              </div>
              {!displayRes.length ? <div className="hud-empty">当前无超汛限或重点关注水库</div> : <div className="hyd-monitor-list">
                {displayRes.map(r => {
                  const f = fmap[r.id]
                  const tone = resTone(r)
                  const levelNum = finiteValue(r.level)
                  const floodLimitNum = finiteValue(r.floodLimit)
                  const measuredGap = levelNum != null && floodLimitNum != null ? floodLimitNum - levelNum : null
                  const over = measuredGap != null && measuredGap < 0
                  const pct = Math.max(0, Math.min(100, Number(r.rate) || 0))
                  return <div key={r.id} className={'hyd-monitor-row' + (r.id === cur?.id ? ' is-active' : '')}
                    style={over ? { borderColor: 'rgba(251,146,60,.48)', background: 'rgba(251,146,60,.10)' } : undefined}
                    onClick={() => pick(r.id)}>
                    {hydStateTag(r.state)}
                    <div className="hyd-monitor-main">
                      <div className="hyd-monitor-name">
                        <b title={r.name}>{r.name}</b>
                        <small>{r.scale || ''} · 蓄水 {fmt(r.rate, 1)}%</small>
                      </div>
                      <div className="hyd-monitor-sub">
                        库容 {fmt(r.storage, 0)}/{fmt(r.capacity, 0)} 万m³ · 汛限 {fmt(r.floodLimit, 2)} m{f ? ` · 纳雨 ${fmt(f.rainCapAvailMm, 1)} mm` : ''}
                      </div>
                      <div style={{ height: 3, borderRadius: 99, background: 'rgba(148,195,240,.14)', overflow: 'hidden', marginTop: 2 }}>
                        <div style={{ width: `${pct}%`, height: '100%', background: tone, borderRadius: 99 }} />
                      </div>
                    </div>
                    <div className="hyd-monitor-val">
                      <b>{fmt(r.level, 2)} m</b>
                      <small style={{ color: tone, fontWeight: over ? 600 : 400 }}>{measuredGap == null ? '距汛限 --' : measuredGap < 0 ? `超汛限 +${fmt(-measuredGap, 2)} m` : `余量 +${fmt(measuredGap, 2)} m`}</small>
                    </div>
                  </div>
                })}
              </div>}
            </>}
    </HudPanel>
    <F1Storage feat={curF} loading={ft.loading} error={ft.error} rule={ft.data?.rule} />
    <P5BPanel domain="hydro" topic="reservoir" title="一库一档态势 · 巡查与隐患" inline />
  </>

  const right = <>
    <HudPanel title={chartTab === 'reservoir' ? (cur ? `${cur.name} · 水位过程` : '单库水位过程') : '合计入 / 出库（48h + 推演 24h）'} icon="chart" flex={0.95} bodyStyle={{ padding: '6px 8px' }}
      ext={<SupSeg value={chartTab} onChange={setChartTab} options={[['reservoir', '单库过程'], ['total', '合计出入库']]} />}>
      {chartTab === 'reservoir'
        ? (!cur ? (d ? <div className="hud-empty">暂无水库</div> : hydLoading(ov)) : serO ? <Chart option={serO} /> : hydLoading(ser))
        : (trendO ? (trend.length ? <Chart option={trendO} /> : <div className="hud-empty">暂无数据</div>) : hydLoading(ov))}
    </HudPanel>
    <F1GatePanel rows={gateRows} cur={curG} error={gf.error || ov.error} rule={gf.data?.rule}
      onPick={x => { setGid(x.id); if (x.lng && x.lat) m.flyTo([x.lng, x.lat]) }} />
  </>

  if (stageMode === '3d') return <div className="hyd-3d-stage">
    <Suspense fallback={<div className="m3d-loading">大坝枢纽模型加载中…</div>}><ReservoirDam3D reservoir={cur} feature={curF} gate={curG} series={ser.data} safety={curSafety} onClose={() => setStageMode('map')} /></Suspense>
    <button type="button" className="hyd-3d-pill" style={{ position: 'absolute', zIndex: 40, left: 16, top: 56, boxShadow: '0 4px 18px rgba(0,0,0,.65)' }} onClick={() => setStageMode('map')}>🗺️ 返回 GIS 地图</button>
  </div>
  const stageBg = <ReservoirGisBg m={m} res={res} gates={gates} on={on} />
  return <HudStage bg={stageBg}>
    <div className="hyd-hud-layer">
      <div className="sup-a-top">{kpis}</div>
      <div className="hud-cols" style={{ top: 106, bottom: 12 }}>
        {leftOpen && <div className="hud-col l" style={{ width: HUD_COL_W }}>{left}</div>}
        {rightOpen && <div className="hud-col r" style={{ width: HUD_COL_W }}>{right}</div>}
        <span className="hud-col-toggle l" style={{ left: leftOpen ? HUD_COL_W : 0 }} onClick={() => setLeftOpen(v => !v)} title={leftOpen ? '收起左侧面板' : '展开左侧面板'}>
          <Icon n={leftOpen ? 'chevLeft' : 'chevRight'} s={14} /></span>
        <span className="hud-col-toggle r" style={{ right: rightOpen ? HUD_COL_W : 0 }} onClick={() => setRightOpen(v => !v)} title={rightOpen ? '收起右侧面板' : '展开右侧面板'}>
          <Icon n={rightOpen ? 'chevRight' : 'chevLeft'} s={14} /></span>
      </div>
      <SupFloat pos="tl" style={{ top: 116, left: leftOpen ? HUD_COL_W + 20 : 24 }}>
        <div className="hyd-3d-switch" style={{ gap: 8, flexWrap: 'wrap' }}>
          <button className={stageMode === '3d' ? 'hyd-3d-pill active' : 'hyd-3d-pill'} onClick={() => setStageMode(stageMode === '3d' ? 'map' : '3d')}>{stageMode === '3d' ? '🗺️ GIS 地图' : '🏞️ 水库大坝 3D 枢纽'}</button>
          <button type="button" className={'hyd-hud-collapse-btn' + (!bothOpen ? ' on' : '')} onClick={toggleBothPanels}>{bothOpen ? '收起两侧 · 全屏三维' : '展开两侧面板'}</button>
        </div>
        <div className="row"><HudTag c={demoData ? 'yellow' : 'green'}>{demoData ? '演示数据' : '实测数据'}</HudTag></div>
        <div className="row">
          <label><input type="checkbox" checked={on.res} onChange={e => setOn(x => ({ ...x, res: e.target.checked }))} /><span className="sup-lg"><i className="sq" style={{ background: SUP_C.aqua }} />水库</span></label>
          <label><input type="checkbox" checked={on.gate} onChange={e => setOn(x => ({ ...x, gate: e.target.checked }))} /><span className="sup-lg"><i style={{ background: SUP_C.primary }} />闸站泵站</span></label>
        </div>
        <div className="row">
          <span className="sup-lg"><i style={{ background: SUP_C.ok }} />正常/运行</span>
          <span className="sup-lg"><i style={{ background: SUP_C.warn }} />临近汛限/检修</span>
          <span className="sup-lg"><i style={{ background: SUP_C.orange }} />超汛限</span>
          <span className="sup-lg"><i style={{ background: SUP_C.danger }} />超设计/故障</span>
          <span className="sup-lg"><i style={{ background: SUP_C.muted }} />备用</span>
        </div>
        <div className="row sup-mute">GIS 地图含水库大坝与闸站三维地标 · 点击水库查看详情</div>
        <div className="row sup-mute">闸泵 <b className="num" style={{ color: SUP_C.aqua }}>{k.running ?? '--'}</b>/{k.gates ?? '--'} 运行 · 机组 {k.unitsOn ?? '--'}/{k.units ?? '--'} · 抽排 {fmt(k.pump, 1)} m³/s
          {k.fault ? <HudTag c="red">故障 {k.fault}</HudTag> : null}</div>
        <div className="row sup-mute">闸门远控只读，不下发。纳雨能力按防洪高库容与库容曲线插值。</div>
      </SupFloat>
      {pop && cur && <SupPop icon="drop" title={cur.name} sub={`${cur.scale || ''} · ${cur.unit || ''}`} color={HYD_STATE_C[cur.state] || SUP_C.primary}
        className="hyd-safe-popup"
        style={{ width: 372 }}
        onClose={() => setPop(false)} rows={[
          ['状态', cur.state, HYD_STATE_C[cur.state]],
          ['库水位 / 汛限', `${fmt(cur.level, 2)} / ${fmt(cur.floodLimit, 2)} m`],
          ['距汛限', curFloodMargin == null ? '--' : curFloodMargin < 0 ? `超汛限 +${fmt(-curFloodMargin, 2)} m` : `余量 +${fmt(curFloodMargin, 2)} m`, curFloodMargin < 0 ? SUP_C.orange : undefined],
          ['蓄水 / 库容', `${fmt(cur.storage, 0)} / ${fmt(cur.capacity, 0)} 万m³`],
          ['蓄水率', fmt(cur.rate, 1) + '%'],
          ['入库 / 出库', `${fmt(cur.inflow, 1)} / ${fmt(cur.outflow, 1)} m³/s`],
          ...(curF ? [
            ['防洪高水位', fmt(curF.levels?.floodHigh, 2) + ' m'],
            ['曲线库容 / 至防洪高剩余', `${fmt(curF.storageWan, 1)} / ${fmt(curF.remainToHighWan, 1)} 万m³`],
            ['可纳雨', fmt(curF.rainCapAvailMm, 1) + ' mm', curF.rainCapMm < 0 ? SUP_C.danger : SUP_C.aqua],
          ] : []),
        ]}
        foot={<div style={{ width: '100%', display: 'flex', flexDirection: 'column', gap: 10 }}>
          <ReservoirLevelProfile cur={cur} levels={curLevels} />
          <DamSafetyPosture reservoir={cur} feature={curF} series={ser.data} points={curSafety} />
          <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
            <button type="button" className="hyd-3d-pill" onClick={() => setStageMode('3d')}>🏞️ 水库大坝 3D 枢纽</button>
          </div>
        </div>} />}
    </div>
  </HudStage>
}
