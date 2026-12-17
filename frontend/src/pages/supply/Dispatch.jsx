import { t29supfScalar, t29supfReadingText } from './t29supf'
import { T29supfMeta, T29supfVerdict } from './t29supf-ui'
import { t29supfNumber, t29supfSum, t29supfMax } from './t29supf'
import { T29supfChart as Chart, T29supfKpi as HudKpi, T29supfBar as HudBar, T29supfKv as HudKv } from './t29supf-ui'
import P5BPanel from '../drainage/P5BPanel'
// 供水调度（T25）：X49 原水四类调度(指挥/日常/模拟/紧急) + S09 历史需水预测误差与多方案对比 +
// S10 应急与备用水源 Map3D 联动；全页仅做只读方案模拟与调度指令草稿生成（不写 PLC）
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { DataTable, Pager, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudTag, HudAlertList } from '../../components/hud'
import { addExtrusionLayer, addLineLayer, addPointLayer, bindInteraction, circlePolygon, setData, startFlow, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { supApi } from './api'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import EightMapsBar from './EightMapsBar'
import DemandDispatch, { DispatchNavigator } from './pro/DemandDispatch'
import { number as engNumber, planReservoir } from './pro/engineering'
import { useStormSim } from '../../components/twin3d/stormSim'
import {
  SupKpi, SupSeg, SupAi, SupRole, usePerm, useSupToast, supStatusTag, supLoadColor, SUP_C,
  SUP_LEGEND, supGrad, supTimeAxis, supValAxis, supLine, supLimit, supTs,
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

export const SUP_DISP_ST = { draft: ['gray', '草稿·待审核'], issued: ['blue', '已下发'], executing: ['orange', '执行中'], done: ['green', '已完成'], rejected: ['red', '已驳回'] }
const DISP_LV = { draft: 3, issued: 2, executing: 2, rejected: 1 }
const loadCls = v => v == null ? 'muted' : v > 100 ? 'danger' : v > 75 ? 'warn' : 'ok'
const PRESS_MIN = 0.28
const DISP_PLAN_CFG = { depth: 6, low: 1.8, high: 5.4, strength: 0.6 }
const asPlanNum = value => engNumber(value) ?? engNumber(value?.value)
const asPlanTs = value => {
  const numeric = asPlanNum(value)
  if (numeric != null) return numeric
  const parsed = Date.parse(value)
  return Number.isFinite(parsed) ? parsed : null
}
const touPeriod = hour => {
  if (hour >= 0 && hour < 8) return '谷电'
  if ((hour >= 8 && hour < 12) || (hour >= 17 && hour < 21)) return '峰电'
  return '平电'
}
const fmtHourSlot = (ts, fallbackHour) => {
  if (ts == null) return `${String(fallbackHour).padStart(2, '0')}:00`
  const dt = new Date(ts)
  const pad = n => String(n).padStart(2, '0')
  return `${dt.getFullYear()}-${pad(dt.getMonth() + 1)}-${pad(dt.getDate())} ${pad(dt.getHours())}:00`
}
const csvCell = value => {
  const text = value == null ? '' : String(value)
  return /[",\r\n]/.test(text) ? `"${text.replace(/"/g, '""')}"` : text
}
const downloadCsv = (filename, headers, rows) => {
  const lines = [headers.map(csvCell).join(','), ...rows.map(r => r.map(csvCell).join(','))]
  const blob = new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

function EmergencyMapPanel({ em, rawPipes }) {
  const emMap = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = emMap
  const landmarkRef = useRef(null)
  useEffect(() => {
    if (!ready || !map || !ml) return
    const cityStyle = applyCity3DStyle(map, { rivers: true, buildings: true, sky: true, light: true })
    const landmarks = addThreeLandmarkLayer(map, ml, 'sup-disp-3d', { items: [], lowEnd: emMap.lowEnd })
    landmarkRef.current = landmarks
    addLineLayer(map, 'em-pipe', { data: EMPTY_FC, colors: { normal: '#38bdf8', backup: '#fb923c' }, widthStops: [[800, 2.5], [1400, 4]], opacity: 0.9, flow: true })
    addExtrusionLayer(map, 'em-plant', { data: EMPTY_FC, heightProp: 'h', color: SUP_C.aqua, opacity: 0.88 })
    addPointLayer(map, 'em-src', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 1.5, opacity: 1 })
    const sFlow = startFlow(map, 'em-pipe-flow')
    const off = bindInteraction(map, ml, ['em-src', 'em-plant'], {
      tip: f => `<b>${escapeHtml(f.properties?.name)}</b><br/>${escapeHtml(f.properties?.info || '')}`,
    })
    return () => { sFlow(); off(); landmarks.remove?.(); cityStyle.remove?.(); landmarkRef.current = null }
  }, [ready, map, ml, emMap.lowEnd])

  useEffect(() => {
    if (!ready || !map) return
    const rPipes = rawPipes || []
    setData(map, 'em-pipe', fc(rPipes.filter(p => p.path?.length > 1).map(p => ({
      type: 'Feature', id: p.id, geometry: { type: 'LineString', coordinates: p.path },
      properties: { id: p.id, kind: p.status === 'backup' ? 'backup' : 'normal', d: p.diameter },
    }))))
    setData(map, 'em-plant', fc((em?.plants || []).filter(p => p.lng && p.lat).map(p => circlePolygon(p.lng, p.lat, 380, {
      name: p.name, info: `供水规模 ${fmt(p.capacity, 0)} 万m³/d`, h: 360,
    }))))
    setData(map, 'em-src', fc([
      ...(em?.sources || []).filter(s => s.lng && s.lat).map(s => pointFeature(s.lng, s.lat, {
        name: s.name, info: `${s.kind} · ${s.switchStatus} · 余量 ${fmt(s.remainWanM3, 0)} 万m³`,
        c: s.kind === '应急备用' ? SUP_C.orange : SUP_C.primary, r: s.kind === '应急备用' ? 9 : 7,
      })),
      ...(em?.plans || []).filter(p => p.lng && p.lat).map(p => pointFeature(p.lng, p.lat, {
        name: p.name, info: `应急可用 ${fmt(p.availWanM3, 0)} 万m³ (${fmt(p.supplyDays, 1)}天) · 切换 ${p.switchMin}min`,
        c: SUP_C.muted, r: 6,
      })),
    ]))
    landmarkRef.current?.update([
      ...(em?.plants || []).filter(p => p.lng && p.lat).map(p => ({
        lng: p.lng, lat: p.lat, kind: 'waterplant', name: p.name, state: 'normal',
        info: `供水规模 ${fmt(p.capacity, 0)} 万m³/d`,
      })),
      ...(em?.sources || []).filter(s => s.lng && s.lat).map(s => ({
        lng: s.lng, lat: s.lat, kind: s.kind === '应急备用' ? 'waterplant' : 'pump', name: s.name,
        state: s.switchStatus, info: `${s.kind} · ${s.switchStatus} · 余量 ${fmt(s.remainWanM3, 0)} 万m³`,
      })),
      ...(em?.plans || []).filter(p => p.lng && p.lat).map(p => ({
        lng: p.lng, lat: p.lat, kind: 'beacon', state: 'missing', name: p.name,
        info: `应急可用 ${fmt(p.availWanM3, 0)} 万m³ · 切换 ${p.switchMin}min`,
      })),
    ])
  }, [ready, map, em, rawPipes])

  const emFitPts = useMemo(() => (em?.sources || []).map(s => [s.lng, s.lat]), [em])
  useSupFit3D(emMap, emFitPts, em ? 'ok' : '', { pad: SUP_FIT_PAD_PANEL })

  return <HudPanel title="应急与备用水源一张图(S10 · X49 紧急调度)" icon="map" noPad style={{ gridColumn: 'span 2' }}>
    <SupPanelMap3D m={emMap}>
      <div className="sup-ovl bl"><div className="row">
        <span className="sup-lg"><i style={{ background: SUP_C.primary }} />主水源</span>
        <span className="sup-lg"><i style={{ background: SUP_C.orange }} />应急备用水源</span>
        <span className="sup-lg"><i className="sq" style={{ background: SUP_C.aqua }} />水厂</span>
        <span className="sup-lg"><i style={{ background: SUP_C.danger }} />应急加压预案点</span>
      </div></div>
    </SupPanelMap3D>
  </HudPanel>
}

export default function Dispatch() {
  const [ver, setVer] = useState(0)
  const [rawMode, setRawMode] = useState('command') // command | daily | simulate | emergency
  const ov = useApi(() => supApi.dispatch(), [])
  const enh = useApi(() => supApi.dispatchEnhanced(), [])
  const raw = useApi(() => supApi.rawWater(), [])
  const perm = usePerm(supApi.perm)
  const caps = perm.caps || {}

  const d = ov.data
  const ed = enh.data
  const plants = d?.plants || []
  const sugs = d?.suggestions || []
  const [sel, setSel] = useState(null)
  const cur = plants.find(p => p.id === sel) || plants.at(0)
  const [st, setSt] = useState('')
  const [page, setPage] = useState(1)
  const orders = useApi(() => supApi.dispOrders({ page, size: 6, status: st }), [page, st, ver])

  // S09/X49 只读模拟参数
  const [simCfg, setSimCfg] = useState({ pressDeltaMpa: 0.02, valleyCutPump: true, useBackupSource: false, backupRatioPct: 20 })
  const [simRes, setSimRes] = useState(null)
  const [simBusy, setSimBusy] = useState(false)

  const [busy, setBusy] = useState(false)
  const [ask, setAsk] = useState(null)
  const [confirmDraft, setConfirmDraft] = useState(null)
  const [emergencyPlanId, setEmergencyPlanId] = useState(null)
  const [drafted, setDrafted] = useState({})
  const [hideSide, setHideSide] = useState(false)
  const [stormOpen, setStormOpen] = useState(false)
  const storm = useStormSim()
  const stormRain = Number(storm.state?.rainMmH) || 0
  const stormActive = stormRain > 0 || Boolean(storm.state?.playing)
  const stormTier = resolveStormTier(stormRain)
  const applyStormTier = t => storm.setParams({ rainMmH: t.rainMmH, durationH: t.durationH, playing: t.rainMmH > 0 ? storm.state.playing : false })
  const [toast, say] = useSupToast()

  const runSim = cfg => {
    setSimBusy(true)
    supApi.dispatchSimulate({ mode: rawMode, ...cfg }).then(setSimRes).catch(e => say('模拟失败：' + e.message, true)).finally(() => setSimBusy(false))
  }
  useEffect(() => {
    if (rawMode === 'simulate' && !simRes) runSim(simCfg)
    // eslint-disable-next-line
  }, [rawMode])

  const total = d?.total || []
  const tsA = total.filter(x => x.actual != null).map(x => x.ts)
  const tsF = total.filter(x => x.forecast != null).slice(0, 24).map(x => x.ts)
  const sum = (arr, f) => t29supfSum(arr.map(f))
  const capH = sum(plants, p => t29supfNumber(p.capacity) == null ? null : p.capacity * 1e4 / 24)
  const fVals = total.map(x => x.forecast).filter(v => v != null)
  const fPeak = fVals.length ? t29supfMax(fVals) : null
  const peakRate = capH > 0 && fPeak != null ? fPeak / capH * 100 : null
  const minP = plants.filter(p => p.minPress != null).reduce((a, p) => (!a || p.minPress < a.minPress ? p : a), null)

  const draftTargets = (reason, targets, key) => {
    if (busy || !targets?.length) return
    setBusy(true)
    supApi.dispCreate({ reason, fromAi: true, targets })
      .then(r => {
        say(`已起草调度指令 ${(r || []).map(o => o.code).join('、')}，待集团审核下发`)
        if (key != null) setDrafted(x => ({ ...x, [key]: (r || []).map(o => o.code).join('、') || true }))
        setSt(''); setPage(1); setVer(v => v + 1)
      })
      .catch(e => say('起草失败：' + e.message, true)).finally(() => { setBusy(false); setAsk(null); setConfirmDraft(null) })
  }

  const plantO = useMemo(() => cur && {
    animation: false, grid: { left: 52, right: 20, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', valueFormatter: v => v == null ? '--' : fmt(v, 0) + ' m³/h' },
    xAxis: supTimeAxis('{dd}日{HH}时'), yAxis: supValAxis('m³/h'),
    series: [
      supLine('实际', (cur.actual || []).map((v, i) => [tsA[i], v]), SUP_C.primary, { areaStyle: { color: supGrad('56,189,248', 0.25) } }),
      supLine('预测', (cur.forecast || []).map((v, i) => [tsF[i], v]), SUP_C.warn, { lineStyle: { color: SUP_C.warn, type: 'dashed', width: 2 },
        markLine: supLimit(cur.capH, '设计能力 ' + fmt(cur.capH, 0), SUP_C.orange) }),
    ],
  }, [cur?.id, d])

  const simO = useMemo(() => {
    const rows = simRes?.series
    if (!rows?.length) return null
    return {
      animation: false, grid: { left: 48, right: 48, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
      xAxis: supTimeAxis('{dd}日{HH}时'),
      yAxis: [supValAxis('MPa'), supValAxis('电耗 kWh', { position: 'right', splitLine: { show: false } })],
      series: [
        supLine('基准压力', rows.map(r => [r.ts, t29supfScalar(r, 'basePress')]), SUP_C.muted, { lineStyle: { color: SUP_C.muted, type: 'dashed', width: 1.5 } }),
        supLine('模拟压力', rows.map(r => [r.ts, t29supfScalar(r, 'simPress')]), SUP_C.aqua, { markLine: supLimit(PRESS_MIN, '下限 0.28') }),
        supLine('模拟电耗', rows.map(r => [r.ts, t29supfScalar(r, 'simKwh')]), SUP_C.warn, { yAxisIndex: 1 }),
      ],
    }
  }, [simRes])

  const loading = (q, t = q.loading ? '加载中…' : '暂无带来源的历史') => <div className={q.error ? 'hud-empty' : 'loading'}>{q.error || t}</div>
  const orderItems = orders.data && (orders.data.list || []).map(r => ({
    id: r.id, lv: DISP_LV[r.status] || 4, status: r.status,
    tag: r.fromAi ? <HudTag c="ai">AI</HudTag> : <HudTag c="cyan">人工</HudTag>,
    title: `${r.code} · ${r.targetName} · ${r.command || ''}`, time: supTs(r.createdAt),
  }))
  const pc = peakRate != null ? supLoadColor(peakRate) : undefined
  const lowP = minP?.minPress != null && minP.minPress < PRESS_MIN
  const fcEval = ed?.forecastEval || {}
  const em = ed?.emergency || {}
  const selectedEmergencyPlan = (em.plans || []).find(plan => String(plan.id) === String(emergencyPlanId))
  useEffect(() => {
    if (emergencyPlanId == null && em.plans?.length) setEmergencyPlanId(em.plans.at(0)?.id)
  }, [emergencyPlanId, em.plans])

  const dispatchPlanInfo = useMemo(() => {
    const hours = tsF.map(asPlanTs)
    const validHours = hours.length === 24 && hours.every((ts, i) => ts != null && (i === 0 || ts - hours[i - 1] === 3600000))
    if (!validHours || !cur) return null
    const demand = (cur.forecast || []).map(asPlanNum)
    const capacity = asPlanNum(cur.capH)
    const volume = asPlanNum(cur.tankM3)
    const initialPct = asPlanNum(cur.tank)
    const plan = planReservoir({ demand, capacity, volume, initialPct, ...DISP_PLAN_CFG })
    if (!plan) return null
    const peakDemand = Math.max(...plan.rows.map(r => r.demand))
    const peakSupply = Math.max(...plan.rows.map(r => r.supply))
    const peakReductionPct = peakDemand > 0 ? (plan.peakReduction / peakDemand) * 100 : 0
    let valleyStoreM3 = 0
    let peakShaveM3 = 0
    const rows = plan.rows.map((r, i) => {
      const ts = hours[i]
      const clockHour = ts != null ? new Date(ts).getHours() : r.hour
      const period = touPeriod(clockHour)
      const levelBefore = plan.levels[i]
      const levelAfter = plan.levels[i + 1]
      const levelDelta = levelAfter - levelBefore
      if (period === '谷电') valleyStoreM3 += r.delta
      if (period === '峰电') peakShaveM3 -= r.delta
      return { ...r, ts, clockHour, period, levelBefore, levelAfter, levelDelta }
    })
    const ecoPlan = (ed?.plans || []).find(p => p.key === 'valley_eco')
    const basePlan = (ed?.plans || []).find(p => p.key === 'baseline')
    const ecoSavePct = engNumber(ecoPlan?.savePct)
    const ecoSaveKwh = engNumber(basePlan?.totalKwh) != null && engNumber(ecoPlan?.totalKwh) != null
      ? Math.max(0, Number(basePlan.totalKwh) - Number(ecoPlan.totalKwh))
      : null
    return {
      plan,
      rows,
      peakDemand,
      peakSupply,
      peakReduction: plan.peakReduction,
      peakReductionPct,
      valleyStoreM3: Math.max(0, valleyStoreM3),
      peakShaveM3: Math.max(0, peakShaveM3),
      ecoSavePct,
      ecoSaveKwh,
    }
  }, [cur, tsF, ed?.plans])

  const exportDispatchCsv = () => {
    if (!dispatchPlanInfo) { say('当前水厂缺少完整 24h 预测或液位参数，暂无法导出调度方案 CSV', true); return }
    const headers = ['时段(0-23h)', '对应时刻', '电价时段(参考)', '逐时需水量(m³/h)', '优化供水量(m³/h)', '蓄放水变化(m³/h)', '清水池水位变化(m)', '小时末水位(m)', '清水池储量(m³)', '是否满足安全液位窗约束']
    const rows = dispatchPlanInfo.rows.map(r => [
      r.hour,
      fmtHourSlot(r.ts, r.hour),
      r.period,
      r.demand.toFixed(1),
      r.supply.toFixed(1),
      r.delta.toFixed(1),
      r.levelDelta.toFixed(3),
      r.levelAfter.toFixed(3),
      r.storage.toFixed(1),
      r.unsafe ? '否(越限)' : '是',
    ])
    const day = new Date().toISOString().slice(0, 10)
    const tag = String(cur?.code || cur?.name || 'plant').replace(/[^\w\u4e00-\u9fa5-]+/g, '_')
    downloadCsv(`dispatch_24h_plan_${tag}_${day}.csv`, headers, rows)
    say(`已导出 ${cur?.name || '当前水厂'} 24h 调度方案 CSV（24 条逐时记录）`)
  }

  const op = (s, i) => {
    if (drafted[i]) return <><HudTag c="green">已起草 · 待审核</HudTag><span className="sup-mute sup-ell" style={{ maxWidth: 160 }}>{drafted[i]}</span></>
    if (!caps.dispCreate) return <span className="sup-hint">当前角色（{perm.levelName || '--'}）不可起草，需区域级及以上</span>
    if (ask === i) return <>
      <button className="hud-btn ai sm" disabled={busy} onClick={() => draftTargets(s.conclusion, s.targets.map(t => ({ type: t.type, id: t.id, command: t.command })), i)}>{busy ? '提交中…' : '确认生成草稿'}</button>
      <button className="hud-btn ghost sm" disabled={busy} onClick={() => setAsk(null)}>取消</button>
    </>
    return <button className="hud-btn ai sm" disabled={busy} onClick={() => setAsk(i)}>采纳 · 生成草稿</button>
  }

  const evalCols = [
    { k: 'statDate', t: '日期' },
    { k: 'forecastM3d', t: '预测 m³', r: r => <span className="num">{fmt(r.forecastM3d, 0)}</span> },
    { k: 'actualM3d', t: '实际 m³', r: r => <span className="num">{fmt(r.actualM3d, 0)}</span> },
    { k: 'mapePct', t: 'MAPE%', r: r => <span className="num" style={{ color: r.mapePct == null ? SUP_C.muted : r.mapePct > 4 ? SUP_C.warn : SUP_C.ok }}>{fmt(r.mapePct, 2)}%</span> },
    { k: 'maeM3h', t: 'MAE(m³/h)', r: r => <span className="num">{fmt(r.maeM3h, 1)}</span> },
  ]

  const emCols = [
    { k: 'select', t: '选择', r: r => <button type="button" className={'hud-btn sm' + (String(r.id) === String(emergencyPlanId) ? ' on' : '')} onClick={() => setEmergencyPlanId(r.id)}>{String(r.id) === String(emergencyPlanId) ? '已选' : '选此预案'}</button> },
    { k: 'name', t: '应急预案(S10)', r: r => <span className="sup-ell" style={{ maxWidth: 130 }}>{r.name}<T29supfMeta meta={r} /></span> },
    { k: 'backupSourceName', t: '备用水源' },
    { k: 'availWanM3', t: '可用万m³', r: r => <span className="num t-aqua">{fmt(r.availWanM3, 0)}</span> },
    { k: 'supplyDays', t: '支撑天数', r: r => <span className="num">{fmt(r.supplyDays, 1)}天</span> },
    { k: 'switchMin', t: '切换', r: r => <span className="num">{r.switchMin}min</span> },
  ]

  return <div className="sup-ce sup-l02-stage sup-dispatch-page">
    {toast}
    <EightMapsBar active="dispatch" extra={<>
      <span className="sup-mute" style={{ marginLeft: 8 }}>原水四类调度(X49)</span>
      <SupSeg value={rawMode} onChange={setRawMode} options={[['command', '调度指挥'], ['daily', '日常调度'], ['simulate', '模拟调度'], ['emergency', '紧急调度']]} />
      <P5BPanel domain="supply" topic="dispatch" title="用水大户 · 经营效益 · 热线" compact />
    </>} />

    <HudKpis>
      <SupKpi k="总设计能力" icon="factory" v={d ? fmt(capH, 0) : null} unit="m³/h" sub={`${plants.length} 座水厂`} />
      <HudKpi kind="gauge" k="高峰预测负荷率" icon="gauge" v={peakRate} unit="%" n={1} pct={peakRate} ringColor={pc} color={pc}
        sub={`未来24h高峰 ${d ? fmt(fPeak, 0) : '--'} m³/h`} />
      <SupKpi k="7日需水预测误差(S09)" icon="activity" v={fcEval.avgMapePct != null ? fmt(fcEval.avgMapePct, 2) : null} unit="%" c={SUP_C.aqua}
        sub={`平均偏差 MAE ${fmt(fcEval.avgMaeM3h, 1)} m³/h`} />
      <SupKpi k="最不利点预测压力" icon="gauge" v={minP ? fmt(minP.minPress, 3) : null} unit="MPa" c={minP ? (lowP ? SUP_C.danger : SUP_C.ok) : undefined}
        sub={minP ? `${minP.minPressDma || ''} ${minP.minPressAt || ''}` : ''} glow={lowP ? 'danger' : undefined} />
      <SupKpi k="应急备用水源可用(S10)" icon="shield" v={em.totalAvailWanM3 != null ? fmt(em.totalAvailWanM3, 0) : null} unit="万m³" c={SUP_C.ok}
        sub={`预案 ${em.planCount ?? '--'} 项 · 可联动应急加压`} />
    </HudKpis>

    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap', flex: 'none' }}>
      <DispatchNavigator />
      <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
        <T29supfMeta data={d} label="数据口径" />
        <button type="button" className={'sup-8pill' + (stormActive || stormOpen ? ' on' : '')} onClick={() => setStormOpen(v => !v)}>暴雨推演{stormActive ? `(${stormTier.tier}档)` : ''}</button>
        <button type="button" className={'sup-8pill' + (hideSide ? ' on' : '')} onClick={() => setHideSide(v => !v)}>{hideSide ? '展开右侧栏' : '收起右侧栏'}</button>
      </div>
    </div>
    {((stormActive && rawMode !== 'emergency') || stormOpen) && <div className="sup-8bar" style={{ flex: 'none', justifyContent: 'space-between', borderColor: 'rgba(56,189,248,.45)' }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
        <HudTag c={stormTier.tag}>{stormTier.label}</HudTag>
        <b style={{ color: '#e0f2fe' }}>本地暴雨供水保障推演（非实测）</b>
        <span className="sup-mute">降雨 {Math.round(stormRain)} mm/h · 历时 {(storm.state?.durationH || 0).toFixed(1)}h · {stormTier.peak} · 厂负荷推演 +{Math.round(storm.hydraulics?.dispatch?.plantLoadBoostPct || 0)}% · 原水浊度{stormTier.turb} · 滤池反冲洗{stormTier.flush} · 村镇{stormTier.rural}（不覆盖真实预测误差与调度指令）</span>
      </div>
      <div style={{ display: 'flex', alignItems: 'center', gap: 4, flexWrap: 'wrap' }}>
        {STORM_TIERS.map(t => <button key={t.key} type="button" className={'sup-8pill' + (stormTier.tier === t.tier ? ' on' : '')} onClick={() => applyStormTier(t)}>{t.tier}档</button>)}
        {!stormActive && <button type="button" className="sup-8pill" onClick={() => setStormOpen(false)}>收起</button>}
      </div>
    </div>}
    <div className={'sup-grid sup-disp-grid' + (hideSide ? ' hide-side' : '')}>
      {rawMode === 'emergency' ? <>
        <EmergencyMapPanel em={ed?.emergency} rawPipes={raw.data?.rawPipes} />
        <HudPanel title="备用水源与应急加压预案台账(S10)" icon="shield" style={{ gridColumn: 'span 2' }}
          ext={caps.dispCreate && cur && selectedEmergencyPlan && <button className="hud-btn ai sm" disabled={busy}
            onClick={() => setConfirmDraft({ key: 'em_0', title: '应急切换草稿', plantName: cur.name, sourceName: selectedEmergencyPlan.backupSourceName, reason: `应急调度启动：启用 ${selectedEmergencyPlan.backupSourceName}（可用 ${fmt(selectedEmergencyPlan.availWanM3, 0)} 万m³）`, targets: [{ type: 'plant', id: cur.id, command: `紧急切换至 ${selectedEmergencyPlan.backupSourceName} 并启动应急加压 ${selectedEmergencyPlan.emergencyBoosters} 套` }] })}>
            {drafted.em_0 ? '已起草 ' + drafted.em_0 : '生成应急切换草稿'}
          </button>}>
          <T29supfMeta meta={em} /><div className="sup-tb"><DataTable columns={emCols} rows={em.plans} rowKey="id" /></div>
        </HudPanel>
      </> : rawMode === 'simulate' ? <>
        <HudPanel title="只读调度沙盘模拟(S09 · X49 模拟调度 · 不写PLC)" icon="sliders" style={{ gridColumn: 'span 2' }}
          ext={<button className="hud-btn ai sm" disabled={simBusy} onClick={() => runSim(simCfg)}>{simBusy ? '推演中…' : '重新推演'}</button>}>
          <div className="sup-sim-form" style={{ marginBottom: 8 }}>
            <label>出厂压力调节 ({simCfg.pressDeltaMpa >= 0 ? '+' : ''}{simCfg.pressDeltaMpa.toFixed(2)} MPa)
              <input type="range" min="-0.04" max="0.06" step="0.01" value={simCfg.pressDeltaMpa}
                onChange={e => { const c = { ...simCfg, pressDeltaMpa: Number(e.target.value) }; setSimCfg(c); runSim(c) }} />
            </label>
            <label>备用水源配比 ({simCfg.useBackupSource ? simCfg.backupRatioPct + '%' : '未启用'})
              <div style={{ display: 'flex', gap: 10, alignItems: 'center' }}>
                <input type="checkbox" checked={simCfg.valleyCutPump} onChange={e => { const c = { ...simCfg, valleyCutPump: e.target.checked }; setSimCfg(c); runSim(c) }} /> 0–5时低谷减泵
                <input type="checkbox" checked={simCfg.useBackupSource} onChange={e => { const c = { ...simCfg, useBackupSource: e.target.checked }; setSimCfg(c); runSim(c) }} /> 备用切换
              </div>
            </label>
          </div>
          {simRes && <HudKv cols={4} items={[
            { k: '基准 / 模拟电耗', v: `${fmt(simRes.baseKwh, 0)} / ${fmt(simRes.simKwh, 0)}`, unit: 'kWh' },
            { k: '预计节电率', v: simRes.savePct, unit: '%', n: 2, color: simRes.savePct == null ? SUP_C.muted : simRes.savePct >= 0 ? SUP_C.ok : SUP_C.warn },
            { k: '模拟最不利压力', v: simRes.simMinPress, unit: 'MPa', n: 3, color: simRes.simMinPress == null ? SUP_C.muted : simRes.simMinPress >= PRESS_MIN ? SUP_C.ok : SUP_C.danger },
            { k: '安全校核', v: simRes.safeCheck == null ? '缺测 · 暂无评估' : simRes.safeCheck ? '通过' : '越限', color: simRes.safeCheck == null ? SUP_C.muted : simRes.safeCheck ? SUP_C.ok : SUP_C.danger },
          ]} />}
          <div style={{ flex: 1, minHeight: 140, marginTop: 6 }}>{simO ? <Chart option={simO} /> : <div className="hud-empty">暂无带来源的历史 · 未建立可信模型，暂无评估</div>}</div>
        </HudPanel>
        <HudPanel title={cur ? `${cur.name} · 实际与预测` : '水厂实际与预测'} icon="chart" style={{ gridColumn: 'span 2' }} bodyStyle={{ padding: '6px 8px' }}>
          {plantO ? <Chart option={plantO} /> : loading(ov)}
        </HudPanel>
      </> : <>
        <HudPanel title={rawMode === 'daily' ? '需水预测误差评估(S09) · 全域 24h 负荷' : '需水预测削峰填谷 · 清水池安全蓄水窗'}
          icon="activity" style={{ gridColumn: 'span 2' }} bodyStyle={{ padding: '6px 8px', display: 'flex', flexDirection: 'column', gap: 6 }}
          ext={<button type="button" className="hud-btn sm" disabled={!dispatchPlanInfo} onClick={exportDispatchCsv}
            title={dispatchPlanInfo ? `导出 ${cur?.name || '当前水厂'} 0~23h 质量守恒调度方案` : '缺少完整 24h 预测或液位参数'}>导出 24h 调度方案 CSV</button>}>
          <div style={{ flex: 1, minHeight: 0 }}>
            {rawMode === 'daily'
              ? <div className="sup-tb"><DataTable columns={evalCols} rows={(fcEval.records || []).slice(0, 12)} rowKey="id" /></div>
              : (d ? <DemandDispatch plant={cur} timestamps={tsF} /> : loading(ov))}
          </div>
          {dispatchPlanInfo && <div style={{
            flex: 'none', display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: '4px 12px',
            padding: '6px 10px', borderRadius: 7, fontSize: 11.5, lineHeight: 1.45,
            border: dispatchPlanInfo.plan.violations ? '1px solid rgba(251,191,36,.48)' : '1px solid rgba(45,212,191,.42)',
            background: dispatchPlanInfo.plan.violations ? 'linear-gradient(90deg, rgba(113,80,15,.22), rgba(8,27,50,.72))' : 'linear-gradient(90deg, rgba(13,75,77,.32), rgba(8,27,50,.72))',
          }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <HudTag c={dispatchPlanInfo.plan.violations ? 'yellow' : 'green'}>
                {dispatchPlanInfo.plan.violations ? `安全窗越限 ${dispatchPlanInfo.plan.violations} 时点` : '安全液位窗全满足(1.8–5.4m)'}
              </HudTag>
              <span>本轮削峰量 <b className="num" style={{ color: SUP_C.aqua, fontSize: 13 }}>{fmt(dispatchPlanInfo.peakReduction, 1)} m³/h</b>
                <small style={{ color: '#94b2d0', marginLeft: 4 }}>（降幅 {fmt(dispatchPlanInfo.peakReductionPct, 1)}% · 峰需 {fmt(dispatchPlanInfo.peakDemand, 0)} → 优化 {fmt(dispatchPlanInfo.peakSupply, 0)}）</small>
              </span>
            </div>
            <div style={{ color: '#cbd5e1' }}>
              <b style={{ color: SUP_C.warn }}>峰谷平套利/节能提示：</b>
              <span>谷电(00–07时)预蓄 <b className="num" style={{ color: SUP_C.primary }}>{fmt(dispatchPlanInfo.valleyStoreM3, 0)} m³</b>，峰电(08–11/17–20时)放水削峰 <b className="num" style={{ color: SUP_C.ok }}>{fmt(dispatchPlanInfo.peakShaveM3, 0)} m³</b></span>
              {dispatchPlanInfo.ecoSavePct != null
                ? <span> · 峰谷错峰预计节电 <b className="num" style={{ color: SUP_C.ok }}>{fmt(dispatchPlanInfo.ecoSavePct, 1)}%</b>{dispatchPlanInfo.ecoSaveKwh != null ? `（约 ${fmt(dispatchPlanInfo.ecoSaveKwh, 0)} kWh/d）` : ''}</span>
                : <span> · 建议谷段满蓄、峰段降频错峰套利</span>}
            </div>
          </div>}
        </HudPanel>

        <HudPanel title="多方案压力与电耗对比(S09)" icon="layers" ext={<SupRole perm={perm} />}>
          <div className="sup-plan-grid">
            {(ed?.plans || []).map((pl, idx) => {
              const saveColor = pl.savePct == null ? SUP_C.muted : pl.savePct <= 0 ? SUP_C.ok : SUP_C.warn
              return <div key={pl.key} className={'sup-plan' + (idx === 1 ? ' hi' : '')}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <b>{pl.name}</b><span style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}><b className="num" style={{ color: saveColor }}>{fmt(pl.savePct, 1)}%</b><HudTag c={saveColor === SUP_C.ok ? 'green' : idx === 1 ? 'cyan' : 'gray'}>{pl.tag}</HudTag></span>
              </div>
              <div>高峰最不利压力：<b className="num" style={{ color: pl.peakMinPress == null ? SUP_C.muted : pl.peakMinPress < PRESS_MIN ? SUP_C.danger : SUP_C.ok }}>{fmt(pl.peakMinPress, 3)} MPa</b></div>
              <div>24h 总电耗：<b className="num">{fmt(pl.totalKwh, 0)} kWh</b>（{fmt(pl.kwhPerM3, 3)}/m³）</div>
              <div>较基准节电：<b className="num" style={{ color: saveColor }}>{fmt(pl.savePct, 1)}%</b></div>
              <div className="sup-mute">{pl.summary}</div>
              {pl.draftTarget?.id && caps.dispCreate && <button className="hud-btn ai sm" disabled={busy}
                onClick={() => draftTargets(pl.name + '：' + pl.summary, [{ type: pl.draftTarget.type, id: pl.draftTarget.id, command: pl.draftTarget.command }], 'plan_' + pl.key)}>
                {drafted['plan_' + pl.key] ? '已起草 ' + drafted['plan_' + pl.key] : '采纳方案生成草稿'}
              </button>}
            </div>
            })}
          </div>
          <div className="sup-cards" style={{ gridTemplateColumns: 'repeat(4,minmax(0,1fr))', marginTop: 8 }}>
            {plants.slice(0, 4).map(p => <div key={p.id} className={'sup-card' + (cur?.id === p.id ? ' on' : '')} onClick={() => setSel(p.id)}>
              <div className="t"><b title={p.name}>{p.name}</b></div>
              <HudBar v={p.peakRate} max={100} unit="%" n={0} c={loadCls(p.peakRate)} />
              <div className="d">泵 {t29supfReadingText(p.readings?.pumpsOn, 0, '台')} · 清水池 {t29supfReadingText(p.readings?.tankPct, 0, '%')}</div>
            </div>)}
          </div>
        </HudPanel>

        <HudPanel title={cur ? `${cur.name} · 实际与预测` : '水厂实际与预测'} icon="chart" bodyStyle={{ padding: '6px 8px' }}
          ext={cur && <span className="sup-ext">预测高峰 {cur.peakAt} · {fmt(cur.peak, 0)} m³/h</span>}>
          {plantO ? <Chart option={plantO} /> : loading(ov)}
        </HudPanel>
      </>}

      {!hideSide && <div className="sup-col" style={{ gridRow: '1 / span 2', gridColumn: 3 }}>
        <HudPanel title="AI 调度指挥(仅生成草稿)" ai flex={1.2} ext={<span className="sup-ext">{d ? `${sugs.length} 条 · 起草后人工审核` : ''}</span>}>
          {simRes && rawMode === 'simulate' && <div className="sup-card on" style={{ marginBottom: 8 }}>
            <div className="t"><b>当前模拟推演结果</b><T29supfVerdict value={simRes.safeCheck} good="安全通过" bad="压力越限" /></div>
            <div className="d">{simRes.suggestedCmd}</div>
            <div className="d">节电 {fmt(simRes.savePct, 1)}% · {simRes.safeDetail}</div>
            {caps.dispCreate && cur && simRes.safeCheck === true && <button className="hud-btn ai sm" style={{ marginTop: 6 }} disabled={busy}
              onClick={() => setConfirmDraft({ key: 'sim', title: '模拟调度草稿', plantName: cur.name, sourceName: simCfg.useBackupSource ? selectedEmergencyPlan?.backupSourceName || '未指定备用水源' : '当前水源', reason: '模拟调度推演采纳', targets: [{ type: 'plant', id: cur.id, command: simRes.suggestedCmd }] })}>
              {drafted.sim ? '已起草 ' + drafted.sim : '采纳模拟参数生成草稿'}
            </button>}
          </div>}
          {!d ? loading(ov, '研判中…') : !sugs.length ? <div className="hud-empty">缺少可信历史与预测模型，暂无调度建议</div>
            : sugs.map((s, i) => <SupAi key={i} ai={s} style={{ marginBottom: 8 }}
              extra={<>{op(s, i)}<span className="sup-mute sup-ell" style={{ maxWidth: 180 }}>{(s.targets || []).map(t => t.name).join('、')}</span></>} />)}
        </HudPanel>
        <HudPanel title="调度指令（只读）" icon="dispatch" flex={1}
          ext={<SupSeg value={st} onChange={v => { setSt(v); setPage(1) }} options={[['', '全部'], ['draft', '待审核'], ['issued', '已下发'], ['executing', '执行中'], ['done', '已完成']]} />}>
          {orders.error ? <div className="hud-empty">{orders.error}</div> : <>
            <HudAlertList items={orderItems} empty="暂无调度指令" act={a => supStatusTag(SUP_DISP_ST, a.status)}
              deep={{ to: '/biz/order/dispatch', params: { status: st }, text: '去业务系统审核下发调度指令' }} />
            {orders.data?.total > 6 && <Pager page={page} size={6} total={orders.data.total} onChange={setPage} />}
          </>}
        </HudPanel>
      </div>}
    </div>
    {confirmDraft && <div role="dialog" aria-modal="true" aria-label="确认生成调度草稿" style={{ position: 'fixed', inset: 0, zIndex: 60, display: 'grid', placeItems: 'center', background: 'rgba(1,8,20,.76)' }}><div style={{ minWidth: 320, padding: 20, border: '1px solid rgba(56,189,248,.45)', borderRadius: 12, background: '#07172b', boxShadow: '0 18px 54px rgba(0,0,0,.55)' }}><b>{confirmDraft.title}</b><p>目标水厂：{confirmDraft.plantName}</p><p>备用源：{confirmDraft.sourceName}</p><div><button className="hud-btn ai sm" disabled={busy} onClick={() => draftTargets(confirmDraft.reason, confirmDraft.targets, confirmDraft.key)}>确认生成草稿</button><button className="hud-btn ghost sm" disabled={busy} onClick={() => setConfirmDraft(null)}>取消</button></div></div></div>}
  </div>
}
