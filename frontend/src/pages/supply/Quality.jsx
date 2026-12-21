import { t29supfNumber, t29supfScalar, t29supfReadingText, t29supfState, t29supfValue } from './t29supf'
import { T29supfMeta, T29supfRowMeta, T29supfVerdict } from './t29supf-ui'
import { T29supfChart as Chart, T29supfKpi as HudKpi, T29supfBar as HudBar } from './t29supf-ui'
import P5BPanel from '../drainage/P5BPanel'
// 水质保障（T25）：Map3D 叠加连贯供水管网 + S08 末梢游离氯合格率与复测闭环台账 + S03/X44 出厂水 GB 5749 全项检核
import React, { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { DataTable, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudTag } from '../../components/hud'
import { addLineLayer, addPointLayer, bindInteraction, setData, startFlow, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { http, useApi } from '../../api'
import { supApi } from './api'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import QualityJourney from './pro/QualityJourney'
import { useStormSim } from '../../components/twin3d/stormSim'
import {
  SupKpi, SupSeg, SupRole, usePerm, supRateColor, SUP_C,
  SUP_LEGEND, supGrad, supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supLimit, supTs,
} from './common'
import { SupPanelMap3D, useSupMap3D, useSupFit3D, SUP_FIT_PAD_PANEL } from './stage3d'

const STORM_TIERS = [
  { tier: 1, key: 'clear', label: '1档·晴天基准', rainMmH: 0, durationH: 0, tag: 'green', turb: '1.0× 常规', flush: '24h 常规', peak: '常规稳压', rural: '常规巡检' },
  { tier: 2, key: 'light', label: '2档·小雨关注', rainMmH: 10, durationH: 1.0, tag: 'cyan', turb: '1.35× 预升投药', flush: '20h 预加速', peak: '末梢稳压 +0.01MPa', rural: '取水口拦截巡检' },
  { tier: 3, key: 'moderate', label: '3档·中雨警戒', rainMmH: 18, durationH: 1.5, tag: 'blue', turb: '1.85× 强化混凝', flush: '16h 反冲加密', peak: '清水池预蓄削峰 12%', rural: '村镇加氯 +15%' },
  { tier: 4, key: 'heavy', label: '4档·大雨响应', rainMmH: 38, durationH: 2.5, tag: 'yellow', turb: '2.60× 高浊拦截', flush: '12h 双倍反冲', peak: '高需水削峰调压 22%', rural: '山溪浅井防浊溢流' },
  { tier: 5, key: 'storm', label: '5档·暴雨应急', rainMmH: 50, durationH: 3.0, tag: 'orange', turb: '3.40× 应急投加', flush: '9h 轮冲加速', peak: '削峰 32%·备源待命', rural: '联村转供+强消毒' },
  { tier: 6, key: 'extreme', label: '6档·特大暴雨', rainMmH: 90, durationH: 4.5, tag: 'red', turb: '4.50× 极限降浊', flush: '6h 极速反冲', peak: '全链削峰 42%·切备源', rural: '村镇封源防汛保供' },
]
const resolveStormTier = (rainMmH = 0) => {
  const r = Number(rainMmH) || 0
  if (r <= 0) return STORM_TIERS[0]
  if (r < 15) return STORM_TIERS[1]
  if (r < 30) return STORM_TIERS[2]
  if (r < 45) return STORM_TIERS[3]
  if (r < 70) return STORM_TIERS[4]
  return STORM_TIERS[5]
}

const KIND = { source: ['cyan', '水源地'], factory: ['blue', '出厂水'], network: ['green', '管网水'], tap: ['gray', '末梢水'] }
const KIND_R = { source: 6.8, factory: 6.5, network: 5, tap: 4.2 }
const CLOSURE_ST = { open: ['red', '待处理'], flushing: ['orange', '冲洗中'], retesting: ['yellow', '待复测'], closed: ['green', '已闭环'] }
const rateCls = v => v == null ? 'muted' : v >= 99 ? 'ok' : v >= 95 ? 'warn' : 'danger'
const rateGlow = v => v == null || v >= 99 ? undefined : v >= 95 ? 'warn' : 'danger'
const QualityChain3D = lazy(() => import('./quality3d/QualityChain3D'))

function QualityGisMap({ all, netData, kind, cur, setSel, d }) {
  const m = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = m
  const allRef = useRef(all); allRef.current = all
  const landmarkRef = useRef(null)
  useEffect(() => {
    if (!ready || !map || !ml) return
    const cityStyle = applyCity3DStyle(map, { rivers: true, buildings: true, sky: true, light: true })
    const landmarks = addThreeLandmarkLayer(map, ml, 'sup-q-3d', { items: [], lowEnd: m.lowEnd }); landmarkRef.current = landmarks
    addLineLayer(map, 'q-pipe', { data: EMPTY_FC, colors: { trunk: '#38bdf8', branch: '#2dd4bf' }, widthStops: [[200, 1.1], [500, 2], [900, 3]], opacity: 0.4, flow: true })
    addPointLayer(map, 'q-sel', { data: EMPTY_FC, color: '#fff', radius: ['get', 'r'], opacity: 0, strokeColor: '#fff', strokeWidth: 2.5 })
    addPointLayer(map, 'q-pt', { data: EMPTY_FC, color: ['get', 'color'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 1.2, opacity: 1 })
    const stopFlow = startFlow(map, 'q-pipe-flow')
    const off = bindInteraction(map, ml, ['q-pt'], {
      tip: f => { const p = f.properties || {}, issues = p.issues ? String(p.issues) : ''; return '<b>' + escapeHtml(p.name) + '</b>（' + escapeHtml(p.kindText) + '）<br/>余氯 ' + escapeHtml(p.clText) + ' · 浊度 ' + escapeHtml(p.turbText) + ' · pH ' + escapeHtml(p.phText) + '<br/>判定 ' + escapeHtml(p.statusText) + (issues ? '<br/><span style="color:' + SUP_C.danger + '">' + escapeHtml(issues) + '</span>' : '') },
      onClick: f => { const p = allRef.current.find(x => String(x.id) === String(f.properties?.id)); if (p) setSel(p.id) },
    })
    return () => { stopFlow(); off(); landmarks.remove?.(); cityStyle.remove?.(); landmarkRef.current = null }
  }, [ready, map, ml, m.lowEnd, setSel])
  useEffect(() => {
    if (!ready || !map) return
    const pipes = (netData?.pipes || []).filter(p => p.path?.length > 1)
    setData(map, 'q-pipe', fc(pipes.map(p => ({ type: 'Feature', id: p.id, geometry: { type: 'LineString', coordinates: p.path }, properties: { id: p.id, kind: p.isTrunk ? 'trunk' : 'branch', d: p.diameter } }))))
  }, [ready, map, netData])
  useEffect(() => {
    if (!ready || !map) return
    const ok = all.filter(p => p.lat && p.lng && (!kind || p.kind === kind)), rank = p => p.issues?.length ? 1 : 0
    setData(map, 'q-pt', fc([...ok].sort((a, b) => rank(a) - rank(b)).map(p => {
      const missingMetric = (p.isSource ? ['turb', 'ph'] : ['cl', 'turb', 'ph']).find(key => t29supfValue(p.readings?.[key]) == null)
      const statusText = p.qualityOk == null ? '缺测（' + t29supfState(p.readings?.[missingMetric]) + '）' : p.qualityOk ? '合格' : '超标'
      return pointFeature(p.lng, p.lat, { id: p.id, name: p.name, kindText: KIND[p.kind]?.[1] || p.kind, cl: p.cl, turb: p.turb, ph: p.ph, clText: p.isSource ? '原水不适用' : t29supfReadingText(p.readings?.cl, 2, 'mg/L'), turbText: t29supfReadingText(p.readings?.turb, 2, 'NTU'), phText: t29supfReadingText(p.readings?.ph, 2), statusText, issues: (p.issues || []).join('、'), color: p.qualityOk == null ? SUP_C.muted : p.qualityOk ? SUP_C.ok : SUP_C.danger, r: KIND_R[p.kind] || 4.5 })
    })))
    landmarkRef.current?.update([...ok.filter(p => p.kind === 'factory').map(p => ({ lng: p.lng, lat: p.lat, kind: 'waterplant', name: p.plantName || p.name, state: p.qualityOk == null ? 'missing' : p.qualityOk ? 'normal' : 'alert', info: '出厂水 · 余氯 ' + t29supfReadingText(p.readings?.cl, 2, 'mg/L') + ' · 浊度 ' + t29supfReadingText(p.readings?.turb, 2, 'NTU') })), ...ok.filter(p => p.qualityOk === false).map(p => ({ lng: p.lng, lat: p.lat, kind: 'beacon', state: 'alert', name: p.name, info: p.issues.join('、') }))])
  }, [ready, map, all, d, kind])
  useEffect(() => {
    if (!ready || !map) return
    const p = cur && cur.lat && cur.lng && (!kind || cur.kind === kind) ? cur : null
    setData(map, 'q-sel', fc(p ? [pointFeature(p.lng, p.lat, { r: (KIND_R[p.kind] || 4.5) + 4 })] : []))
  }, [ready, map, cur?.id, kind])
  useSupFit3D(m, all.map(p => [p.lng, p.lat]), d && 'ok', { pad: SUP_FIT_PAD_PANEL })
  return <SupPanelMap3D m={m}><div className="sup-ovl bl"><div className="row"><span className="sup-lg"><i style={{ background: SUP_C.ok }} />合格</span><span className="sup-lg"><i style={{ background: SUP_C.danger }} />超标</span><span className="sup-lg"><i className="ln" style={{ background: '#2dd4bf' }} />供水管网</span></div></div></SupPanelMap3D>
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
export default function Quality() {
  const ov = useApi(() => supApi.quality(), [])
  const raw = useApi(() => supApi.rawWater(), [])
  const clRes = useApi(() => supApi.qualityClosure(), [])
  const net = useApi(() => supApi.network(), [])
  const perm = usePerm(supApi.perm)

  const d = ov.data
  const cd = clRes.data
  const k = d?.kpi || {}
  const ck = cd?.kpi || {}
  const lim = d?.limits || {}
  const qualityLimits = {
    clTap: t29supfNumber(lim.clTap) ?? 0.05,
    clFactory: t29supfNumber(lim.clFactory) ?? 0.3,
    turb: t29supfNumber(lim.turb) ?? 1.0,
  }
  const all = d?.list || []
  const closures = cd?.closures || []

  const sourceRows = useMemo(() => (raw.data?.sources || []).map(s => {
    const wc = t29supfNumber(s.waterClass)
    const known = s.source === 'measured' && s.isDemo !== true && wc != null
    const pass = known ? (wc >= 1 && wc <= 3 && !(s.issues?.length)) : null
    return {
      ...s,
      id: `source-${s.id}`,
      rawId: s.id,
      kind: 'source',
      unit: s.unit || s.river || s.sourceType || '原水水源',
      clMin: null,
      qualityOk: pass,
      isSource: true,
    }
  }), [raw.data?.sources])

  const allChain = useMemo(() => [...sourceRows, ...all], [sourceRows, all])

  const closureMap = useMemo(() => {
    const map = new Map()
    for (const c of closures) {
      if (c?.pointId == null) continue
      const prev = map.get(c.pointId)
      if (!prev || (prev.status === 'closed' && c.status !== 'closed')) map.set(c.pointId, c)
    }
    return map
  }, [closures])

  const [kind, setKind] = useState('')
  const [quickFilter, setQuickFilter] = useState('all') // all | attention | bad | recheck | missing
  const [rtab, setRtab] = useState('points') // points | closure | gb5749
  const [sel, setSel] = useState(null)
  const [metric, setMetric] = useState('cl')
  const [sceneMode, setSceneMode] = useState('pro')
  const [hideSide, setHideSide] = useState(false)
  const [stormOpen, setStormOpen] = useState(false)
  const storm = useStormSim()
  const stormRain = Number(storm.state?.rainMmH) || 0
  const stormActive = stormRain > 0 || Boolean(storm.state?.playing)
  const stormTier = resolveStormTier(stormRain)
  const applyStormTier = t => storm.setParams({ rainMmH: t.rainMmH, durationH: t.durationH, playing: t.rainMmH > 0 ? storm.state.playing : false })
  const pickQualityPoint = useCallback(point => setSel(point.id), [])

  const isPointBad = useCallback(p => p?.qualityOk === false, [])
  const isPointRecheck = useCallback(p => {
    if (!p) return false
    const cl = p.isSource ? null : closureMap.get(p.id)
    return Boolean((cl && cl.status !== 'closed') || p.issues?.length)
  }, [closureMap])
  const isPointMissing = useCallback(p => {
    if (!p) return false
    if (p.qualityOk == null) return true
    const keys = p.isSource ? ['turb', 'ph'] : ['cl', 'turb', 'ph']
    return keys.some(key => t29supfValue(p.readings?.[key]) == null)
  }, [])
  const matchesQuickFilter = useCallback((p, f) => {
    if (f === 'bad') return isPointBad(p)
    if (f === 'recheck') return isPointRecheck(p)
    if (f === 'missing') return isPointMissing(p)
    if (f === 'attention') return isPointBad(p) || isPointRecheck(p) || isPointMissing(p)
    return true
  }, [isPointBad, isPointRecheck, isPointMissing])

  const stageScoped = useMemo(() => {
    if (!kind) return allChain
    return allChain.filter(p => p.kind === kind)
  }, [allChain, kind])
  const badCount = useMemo(() => stageScoped.filter(isPointBad).length, [stageScoped, isPointBad])
  const recheckCount = useMemo(() => stageScoped.filter(isPointRecheck).length, [stageScoped, isPointRecheck])
  const missingCount = useMemo(() => stageScoped.filter(isPointMissing).length, [stageScoped, isPointMissing])
  const attentionCount = useMemo(() => stageScoped.filter(p => matchesQuickFilter(p, 'attention')).length, [stageScoped, matchesQuickFilter])

  const list = useMemo(() => stageScoped.filter(p => matchesQuickFilter(p, quickFilter)), [stageScoped, matchesQuickFilter, quickFilter])
  const mapPoints = useMemo(() => (kind === 'source' ? sourceRows : kind === '' ? allChain : all), [kind, sourceRows, allChain, all])
  const cur = allChain.find(p => p.id === sel) || list[0] || all[0] || sourceRows[0]
  const chainSummary = useMemo(() => {
    const rateOf = (rows, pred) => {
      const valid = rows.filter(pred.has)
      if (!valid.length) return null
      return (valid.filter(pred.ok).length / valid.length) * 100
    }
    const clRate = rateOf(all, {
      has: p => t29supfValue(p.readings?.cl) != null,
      ok: p => {
        const v = t29supfValue(p.readings?.cl)
        const min = t29supfNumber(p.clMin) ?? (p.kind === 'factory' ? qualityLimits.clFactory : qualityLimits.clTap)
        return v >= min
      },
    })
    const turbRate = rateOf(all, {
      has: p => t29supfValue(p.readings?.turb) != null,
      ok: p => t29supfValue(p.readings?.turb) <= qualityLimits.turb,
    })
    const phRate = rateOf(all, {
      has: p => t29supfValue(p.readings?.ph) != null,
      ok: p => { const v = t29supfValue(p.readings?.ph); return v >= 6.5 && v <= 8.5 },
    })
    const srcKnown = sourceRows.filter(s => s.qualityOk != null)
    const srcOk = srcKnown.filter(s => s.qualityOk).length
    return { clRate, turbRate, phRate, srcTotal: sourceRows.length, srcKnown: srcKnown.length, srcOk }
  }, [all, sourceRows, qualityLimits.clFactory, qualityLimits.clTap, qualityLimits.turb])
  const ser = useApi(() => {
    if (!cur) return Promise.resolve(null)
    return cur.isSource ? supApi.sourceSeries(cur.rawId) : supApi.qpSeries(cur.id)
  }, [cur?.id, cur?.isSource, cur?.rawId])

  const passO = useMemo(() => d && {
    animation: false, grid: { left: 40, right: 14, top: 22, bottom: 22 }, tooltip: { trigger: 'axis', valueFormatter: v => fmt(v, 1) + '%' }, legend: { show: false },
    xAxis: supTimeAxis(), yAxis: supValAxis('%', { max: 100 }),
    series: [supLine('综合合格率', (d.pass || []).map(r => [r.ts, t29supfScalar(r, 'rate')]), SUP_C.ok, { areaStyle: { color: supGrad('52,211,153', 0.25) } })],
  }, [d])

  const unitO = useMemo(() => d && {
    animation: false, grid: { left: 96, right: 46, top: 22, bottom: 20 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supValAxis('', { scale: false }),
    yAxis: { ...supCatAxis((d.byUnit || []).map(x => x.name)), inverse: true },
    series: [supBar('末梢平均余氯', (d.byUnit || []).map(x => { const value = t29supfNumber(x.tapCl) ?? t29supfValue(x.tapCl); return { value, itemStyle: { borderRadius: [0, 3, 3, 0], color: value == null ? SUP_C.muted : value < qualityLimits.clTap ? SUP_C.danger : value < qualityLimits.clTap * 2 ? SUP_C.warn : SUP_C.ok } } }), SUP_C.ok,
      { barMaxWidth: 12, label: { show: true, position: 'right', color: SUP_C.t2, fontSize: 11, formatter: p => fmt(p.value, 2) }, markLine: { ...supLimit(qualityLimits.clTap, '下限 ' + qualityLimits.clTap), data: [{ xAxis: qualityLimits.clTap }],
        label: { color: SUP_C.danger, formatter: '下限 ' + qualityLimits.clTap, position: 'start', fontSize: 11 } } })],
  }, [d, qualityLimits.clTap])

  const serO = useMemo(() => {
    const s = ser.data
    if (!s) return null
    const x = s.series || []
    const base = { animation: false, grid: { left: 48, right: 50, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' }, xAxis: supTimeAxis('{dd}日{HH}时') }
    if (cur?.isSource) {
      if (metric === 'ph') return { ...base,
        yAxis: supValAxis('pH', { min: 6, max: 9, scale: false }),
        series: [supLine('原水 pH', x.map(r => [r.ts, t29supfScalar(r, 'ph')]), SUP_C.ai, { markLine: { ...supLimit(6.5, '6.5~8.5'), data: [{ yAxis: 6.5 }, { yAxis: 8.5 }], label: { color: SUP_C.warn, fontSize: 11, position: 'insideEndTop' } } })] }
      if (metric === 'turb') return { ...base,
        yAxis: supValAxis('原水浊度 NTU'),
        series: [supLine('原水浊度', x.map(r => [r.ts, t29supfScalar(r, 'turb')]), SUP_C.warn, { areaStyle: { color: supGrad('251,191,36', 0.18) } })] }
      return { ...base,
        yAxis: [supValAxis('浊度 NTU'), supValAxis('水温 ℃', { position: 'right', splitLine: { show: false } })],
        series: [
          supLine('原水浊度', x.map(r => [r.ts, t29supfScalar(r, 'turb')]), SUP_C.warn, { areaStyle: { color: supGrad('251,191,36', 0.18) } }),
          supLine('水温', x.map(r => [r.ts, t29supfScalar(r, 'temp')]), SUP_C.aqua, { yAxisIndex: 1 }),
        ] }
    }
    const clMin = t29supfNumber(s.clMin) ?? qualityLimits.clTap
    const turbMax = t29supfNumber(s.turbMax) ?? qualityLimits.turb
    if (metric === 'ph') return { ...base,
      yAxis: supValAxis('pH', { min: 6, max: 9, scale: false }),
      series: [supLine('pH', x.map(r => [r.ts, t29supfScalar(r, 'ph')]), SUP_C.ai, { markLine: { ...supLimit(6.5, '6.5'), data: [{ yAxis: 6.5 }, { yAxis: 8.5 }], label: { color: SUP_C.danger, fontSize: 11, position: 'insideEndTop' } } })] }
    if (metric === 'turb') return { ...base,
      yAxis: supValAxis('浊度 NTU'),
      series: [supLine('浊度', x.map(r => [r.ts, t29supfScalar(r, 'turb')]), SUP_C.warn, { markLine: supLimit(turbMax, '浊度上限 ' + turbMax, SUP_C.orange) })] }
    return { ...base,
      yAxis: [supValAxis('余氯 mg/L'), supValAxis('浊度 NTU', { position: 'right', splitLine: { show: false } })],
      series: [
        supLine('余氯', x.map(r => [r.ts, t29supfScalar(r, 'cl')]), SUP_C.ok, { areaStyle: { color: supGrad('52,211,153', 0.2) }, markLine: supLimit(clMin, '余氯下限 ' + clMin) }),
        supLine('浊度', x.map(r => [r.ts, t29supfScalar(r, 'turb')]), SUP_C.warn, { yAxisIndex: 1, markLine: supLimit(turbMax, '浊度上限 ' + turbMax, SUP_C.orange) }),
      ] }
  }, [ser.data, cur?.isSource, metric, qualityLimits.clTap, qualityLimits.turb])

  const pointState = row => {
    const readings = Object.values(row?.readings || {})
    const measured = readings.filter(reading => t29supfValue(reading) != null).length
    if (row?.qualityOk == null) return { text: '待监测', color: SUP_C.muted }
    if (!readings.length || measured === readings.length) return { text: '实测', color: row.qualityOk ? SUP_C.ok : SUP_C.danger }
    return { text: `${measured}/${readings.length}实测`, color: SUP_C.warn }
  }

  const cols = [
    { k: 'name', t: '监测点', r: r => <span className="sup-ell" style={{ maxWidth: 130 }} title={r.unit || r.name}>{r.name}</span> },
    { k: 'kind', t: '环节', w: 58, r: r => <HudTag c={KIND[r.kind]?.[0]}>{KIND[r.kind]?.[1] || r.kind}</HudTag> },
    { k: 'cl', t: '余氯', w: 46, r: r => <span className="num" style={{ color: !r.isSource && r.cl != null && r.clMin != null && r.cl < r.clMin ? SUP_C.danger : undefined }}>{r.isSource ? '--' : fmt(r.cl, 2)}</span> },
    { k: 'turb', t: '浊度', w: 46, r: r => <span className="num" style={{ color: !r.isSource && r.turb != null && r.turb > lim.turb ? SUP_C.danger : undefined }}>{fmt(r.turb, 2)}</span> },
    { k: 'issues', t: '判定', r: r => { const state = pointState(r); const recheck = isPointRecheck(r); return <span style={{ display: 'inline-flex', alignItems: 'center', gap: 5, whiteSpace: 'nowrap' }}><T29supfVerdict value={r.qualityOk} row={r} />{recheck && <HudTag c="amber">复核</HudTag>}<span title="测点采集状态" style={{ color: state.color, fontSize: 11 }}>● {state.text}</span></span> } },
  ]

  const clCols = [
    { k: 'pointName', t: '不合格点位', r: r => <span className="sup-ell" style={{ maxWidth: 115 }} title={r.actionTaken}>{r.pointName}</span> },
    { k: 'factor', t: '超标项', w: 68, r: r => <span>{r.factor} {fmt(r.initVal, 2)}</span> },
    { k: 'retestVal', t: '复测', w: 54, r: r => <span className="num">{r.status === 'closed' ? fmt(r.retestVal, 2) : '--'}</span> },
    { k: 'closeHours', t: '闭环时长', w: 60, r: r => <span className="num">{r.closeHours ? fmt(r.closeHours, 1) + 'h' : '--'}</span> },
    { k: 'status', t: '状态', w: 62, r: r => <><HudTag c="gray">{CLOSURE_ST[r.status]?.[1] || r.status}</HudTag><T29supfMeta meta={r} /></> },
  ]

  const gbCols = [
    { k: 'plantName', t: '水厂', r: r => <span className="sup-ell" style={{ maxWidth: 85 }}>{r.plantName}</span> },
    { k: 'itemName', t: 'GB 5749 指标' },
    { k: 'value', t: '记录值', w: 62, r: r => <span className="num" style={{ color: r.source === 'measured' && r.pass === false ? SUP_C.danger : undefined }}>{fmt(r.value, 2)}</span> },
    { k: 'limitText', t: '限值', w: 72, r: r => <span className="num sup-mute">{r.limitText}</span> },
    { k: 'pass', t: '判定', w: 50, r: r => <><T29supfVerdict value={r.pass} row={r} /><T29supfMeta meta={r} /></> },
  ]

  const loading = (q, t = q.loading ? '加载中…' : '暂无带来源的历史') => <div className={q.error ? 'hud-empty' : 'loading'}>{q.error || t}</div>
  const grp = d?.groupBy || '下级单位'
  const rc = k.rate != null ? supRateColor(k.rate) : undefined

  return <div className="sup-ce sup-l02-stage sup-quality-page">
    <div className="sup-fbar sup-src-toolbar">
      <div className="sup-src-toolbar-l">
        <span className="sup-mute">全链环节</span>
        <SupSeg value={kind} onChange={setKind} options={[['', '全部'], ['source', '水源'], ['factory', '出厂'], ['network', '管网'], ['tap', '末梢']]} />
        <SupSeg value={quickFilter} onChange={setQuickFilter} options={[['all', '全部'], ['attention', `超标/复核/缺测 ${attentionCount}`], ['bad', `超标 ${badCount}`], ['recheck', `复核 ${recheckCount}`], ['missing', `缺测 ${missingCount}`]]} />
      </div>
      <div className="sup-src-toolbar-r">
        <P5BPanel domain="supply" topic="quality" title="水质投诉热力 · 低余氯对照" compact />
        <T29supfMeta data={d} label="数据口径" />
        <button type="button" className={'sup-8pill' + (stormActive || stormOpen ? ' on' : '')} onClick={() => setStormOpen(v => !v)}>暴雨推演{stormActive ? `(${stormTier.tier}档)` : ''}</button>
      </div>
    </div>

    <HudKpis>
      <HudKpi kind="dual" k="监测点 / 当前超标" icon="pin" n={0} sv={[
        { k: '出厂/管网/末梢', v: k.points, unit: '个' },
        { k: '当前超标', v: k.known > 0 ? k.over : null, unit: '点', color: k.over ? SUP_C.danger : k.known > 0 ? SUP_C.ok : SUP_C.muted },
      ]} />
      <HudKpi kind="gauge" k="综合水质合格率" icon="shield" v={k.rate} unit="%" n={1} pct={k.rate} ringColor={rc} color={rc} sub="GB 5749-2022" glow={rateGlow(k.rate)} />
      <SupKpi k="末梢游离氯合格率" icon="check" v={ck.tapClRate != null ? fmt(ck.tapClRate, 1) : null} unit="%"
        c={ck.tapClRate != null ? supRateColor(ck.tapClRate) : undefined} sub={`末梢 ≥0.05 mg/L (${ck.tapPoints ?? '--'}点)`} />
      <HudKpi kind="dual" k="末梢异常闭环时效" icon="clock" n={1} glow={ck.openClosures ? 'warn' : undefined} sv={[
        { k: '平均闭环时长', v: ck.avgCloseHour, unit: 'h', color: SUP_C.aqua },
        { k: '待处置闭环', v: ck.openClosures, unit: '件', n: 0, color: ck.openClosures ? SUP_C.orange : SUP_C.ok },
      ]} />
      <SupKpi k="出厂全项化验合格率" icon="flask" v={ck.labPassRate != null ? fmt(ck.labPassRate, 1) : null} unit="%"
        c={ck.labFailCount ? SUP_C.warn : SUP_C.ok} sub={`GB 5749-2022 · 超标 ${ck.labFailCount ?? '--'} 项`} />
    </HudKpis>

    {((stormActive && sceneMode !== 'chain') || stormOpen) && <div className="sup-8bar" style={{ flex: 'none', justifyContent: 'space-between', borderColor: 'rgba(56,189,248,.45)' }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
        <HudTag c={stormTier.tag}>{stormTier.label}</HudTag>
        <b style={{ color: '#e0f2fe' }}>本地暴雨供水保障推演（非实测）</b>
        <span className="sup-mute">降雨 {Math.round(stormRain)} mm/h · 历时 {(storm.state?.durationH || 0).toFixed(1)}h · 原水浊度{stormTier.turb} · 滤池反冲洗{stormTier.flush} · {stormTier.peak} · 村镇{stormTier.rural}（不覆盖在线实测与 GB 5749 化验缺测态）</span>
      </div>
      <div style={{ display: 'flex', alignItems: 'center', gap: 4, flexWrap: 'wrap' }}>
        {STORM_TIERS.map(t => <button key={t.key} type="button" className={'sup-8pill' + (stormTier.tier === t.tier ? ' on' : '')} onClick={() => applyStormTier(t)}>{t.tier}档</button>)}
        {!stormActive && <button type="button" className="sup-8pill" onClick={() => setStormOpen(false)}>收起</button>}
      </div>
    </div>}

    <div className={'sup-grid sup-quality-grid' + (hideSide ? ' hide-side' : '')}>
      <HudPanel title={sceneMode === 'gis' ? '水质点位与管网' : sceneMode === 'pro' ? '四级水质保障链' : '全流程水质剖面'} icon="map" ext={<><SupSeg value={sceneMode} onChange={setSceneMode} options={[["pro", "达标漏斗"], ["gis", "GIS"], ["chain", "水质链 3D"]]} /><button type="button" className={'sup-8pill' + (hideSide ? ' on' : '')} onClick={() => setHideSide(v => !v)}>{hideSide ? '展开右侧栏' : '收起右侧栏'}</button></>} noPad style={{ gridRow: hideSide ? 'span 1' : 'span 2' }}>
        {sceneMode === 'pro' ? <QualityJourney points={all} rawData={raw.data} rawError={raw.error} onStage={stageKind => { setKind(stageKind); setQuickFilter('all'); setSel(null); setRtab('points') }} /> : sceneMode === 'gis' ? <QualityGisMap all={mapPoints} netData={net.data} kind={kind} cur={cur} setSel={setSel} d={d} /> : <Suspense fallback={<div className="quality-chain-loading">三维场景加载中…</div>}><QualityChain3D points={all} limits={lim} dataMeta={d?.dataMeta} selectedId={cur?.id} metric={metric} onPickPoint={pickQualityPoint} onClose={() => setSceneMode('pro')} /></Suspense>}
      </HudPanel>

      {!hideSide && <>
    <T58Posture path="/cockpit/sector/supply-deep" title="供水工艺态势 · T48–T50" items={[["filterDisinfect","滤池反冲洗 / 消毒 CT"],["gb5749Reports","GB 5749 全分析"],["burstSimulations","爆管关阀仿真"]]} />
      <HudPanel title={rtab === 'points' ? '监测点判定（GB 5749-2022）' : rtab === 'closure' ? '末梢不合格闭环台账' : '出厂水 GB 5749-2022 全项'} icon="list"
        ext={<SupSeg value={rtab} onChange={setRtab} options={[['points', `点位判定(${list.length})`], ['closure', `闭环(${ck.openClosures ?? '--'})`], ['gb5749', 'GB 5749']]} />}>
        {rtab === 'points' && <div className="sup-tb"><DataTable columns={cols} rows={d ? list : undefined} onRow={r => setSel(r.id)} selected={cur?.id} /></div>}
        {rtab === 'closure' && <div className="sup-tb"><DataTable columns={clCols} rows={cd?.closures} rowKey="id" onRow={r => setSel(r.pointId)} /></div>}
        {rtab === 'gb5749' && <div className="sup-tb"><DataTable columns={gbCols} rows={(cd?.labItems || []).slice(0, 60)} rowKey="id" /></div>}
      </HudPanel>

      <HudPanel title="GB 5749-2022 分类合格与全链预警" icon="chart" ext={<SupRole perm={perm} />} bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        {!d ? loading(ov) : <>
          <div className="sup-warn-grid" style={{ flex: 'none' }}>
            <div className={'sup-warn-pill ' + rateCls(chainSummary.clRate)}><span>游离氯(出厂/末梢)</span><b>{chainSummary.clRate != null ? `${fmt(chainSummary.clRate, 1)}%` : '--'}</b></div>
            <div className={'sup-warn-pill ' + rateCls(chainSummary.turbRate)}><span>浊度 ≤{fmt(qualityLimits.turb, 1)} NTU</span><b>{chainSummary.turbRate != null ? `${fmt(chainSummary.turbRate, 1)}%` : '--'}</b></div>
            <div className={'sup-warn-pill ' + rateCls(chainSummary.phRate)}><span>pH (6.5–8.5)</span><b>{chainSummary.phRate != null ? `${fmt(chainSummary.phRate, 1)}%` : '--'}</b></div>
            <div className="sup-warn-pill"><span>水源Ⅲ类达标</span><b>{chainSummary.srcKnown ? `${chainSummary.srcOk}/${chainSummary.srcTotal} 处` : `共 ${chainSummary.srcTotal} 处`}</b></div>
          </div>
          <div style={{ flex: 'none' }}>{(d.byKind || []).map(x => <HudBar key={x.kind} name={x.name} v={x.rate} max={100} unit="%" c={rateCls(x.rate)} />)}</div>
          <div style={{ flex: 1, minHeight: 0 }}>{d.pass?.length ? <Chart option={passO} /> : <div className="hud-empty">暂无带来源的历史</div>}</div>
        </>}
      </HudPanel>

      <HudPanel title={cur ? `${cur.name} · 近 48h` : '监测曲线'} icon="activity" bodyStyle={{ padding: '6px 8px' }}
        ext={<div style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          {cur?.isSource && <HudTag c="cyan">原水地表Ⅲ类口径 · 不套用余氯限值</HudTag>}
          <SupSeg value={metric} onChange={setMetric} options={cur?.isSource ? [['cl', '浊度/水温'], ['turb', '浊度'], ['ph', 'pH']] : [['cl', '余氯'], ['turb', '浊度'], ['ph', 'pH']]} />
        </div>}>
        <T29supfRowMeta row={ser.data?.point || cur} />{!cur ? (d ? <div className="hud-empty">暂无监测点</div> : loading(ov)) : serO ? <Chart option={serO} /> : loading(ser)}
      </HudPanel>
      <HudPanel title={`按${grp}末梢平均余氯`} icon="drop" ext={<span className="sup-ext">末梢≥0.05 · 出厂≥0.3 · 浊度≤1.0</span>} bodyStyle={{ padding: '6px 8px' }}>
        {unitO ? (d.byUnit?.length ? <Chart option={unitO} /> : <div className="hud-empty">暂无带来源的历史</div>) : loading(ov)}
      </HudPanel>
      </>}
    </div>
  </div>
}
