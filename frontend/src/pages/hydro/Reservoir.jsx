import P5BPanel from '../drainage/P5BPanel'
import ChainBreadcrumb from '../../components/hud/ChainBreadcrumb'
import { useChainFocus } from '../../components/waterchain/useChainFocus'
// 水库闸泵（T23 C4：A 范式）：全屏水库闸泵一张图（点击水库看气泡）+ 顶部 5 KPI
// 左栏：水库水位与汛限清单 / 合计入出库流量推演 / 水库规模构成；右栏：单库水位-流量过程 / 闸站泵站运行清单（只读）
// 水库、闸站台账深链业务系统（/biz/equip/ledger）
// T24-F：地图由 Leaflet 迁移到 MapLibre 三维底座（Map3D）；水库为 extrusion 三维柱（柱高 = 蓄水率 rate，颜色按 HYD_STATE_C 状态），闸站泵站为圆点图层；选中水库另起描边环图层
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { Chart, fmt } from '../../components/ui'
import { HudStage, HudPanel, HudKpis, HudKpi, HudTag, HudDeepLink, Icon } from '../../components/hud'
import { useStormSim } from '../../components/twin3d/stormSim'
import Map3D from '../../components/map3d/Map3D'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import { addExtrusionLayer, addPointLayer, bindInteraction, circlePolygon, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { SUP_KPI_H } from '../supply/common'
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

const isReservoirFocus = r => Boolean(
  r && (r.state === '超设计' || r.state === '超汛限' || r.state === '临近汛限' || (r.gap != null && Number(r.gap) > -0.3))
)

const RESERVOIR_STATE_RANK = { 超设计: 4, 超汛限: 3, 临近汛限: 2, 正常: 1 }

function downloadReservoirCsv(filename, headers, rows) {
  const esc = v => {
    const s = v == null ? '' : String(v)
    return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
  }
  const lines = [headers.map(esc).join(','), ...rows.map(r => r.map(esc).join(','))]
  const blob = new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

function ReservoirLevelProfile({ cur, levels }) {
  const dead = levels?.dead
  const level = cur?.level
  const floodLimit = levels?.floodLimit ?? cur?.floodLimit
  const design = levels?.design ?? cur?.design
  const check = levels?.check
  const margin = Number.isFinite(Number(floodLimit)) && Number.isFinite(Number(level))
    ? Number(floodLimit) - Number(level)
    : (cur?.gap != null ? -Number(cur.gap) : null)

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
  const overDesign = Number.isFinite(Number(design)) && Number.isFinite(Number(level)) && Number(level) > Number(design)
  const overLimit = margin != null && margin < 0
  const nearLimit = margin != null && margin >= 0 && (margin <= 0.3 || cur?.state === '临近汛限')
  const marginTagC = (overDesign || cur?.state === '超设计') ? 'red' : overLimit ? 'orange' : nearLimit ? 'amber' : 'green'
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
        <span style={{ fontSize: 11.5, fontWeight: 600, color: '#cbd5e1' }}>特征水位剖面条</span>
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
    </div>
  )
}

const STORM_TIERS = [
  { key: 'clear', label: '晴天基准', rainMmH: 0, durationH: 0, preset: 'clear' },
  { key: 'light', label: '小雨', rainMmH: 8, durationH: 1.0 },
  { key: 'moderate', label: '中雨', rainMmH: 18, durationH: 1.5, preset: 'moderate' },
  { key: 'large', label: '大雨', rainMmH: 32, durationH: 2.5 },
  { key: 'heavy', label: '大暴雨', rainMmH: 50, durationH: 3.0, preset: 'heavy' },
  { key: 'extreme', label: '特大暴雨', rainMmH: 90, durationH: 4.5, preset: 'extreme' },
]

function stormTierKey(rainMmH) {
  if (rainMmH <= 0) return 'clear'
  if (rainMmH < 13) return 'light'
  if (rainMmH < 25) return 'moderate'
  if (rainMmH < 42) return 'large'
  if (rainMmH < 70) return 'heavy'
  return 'extreme'
}

function stormDispatchReadout(hydraulics) {
  const rainIntensity = hydraulics?.rainIntensity ?? 0
  const inflowMult = hydraulics?.hydro?.reservoirInflowMult ?? 1
  const gateOpenPct = rainIntensity > 0 ? Math.round((hydraulics?.hydro?.gateOpenSuggest ?? 0.05) * 100) : 0
  const riverBackwaterM = hydraulics?.flood?.riverBackwaterM ?? 0
  const seepageLiftM = Number((rainIntensity * 1.4 + riverBackwaterM * 0.45).toFixed(2))
  const channelRisk = rainIntensity >= 0.72 || riverBackwaterM >= 1.5
    ? { label: '漫溢高危', tone: 'red', color: SUP_C.danger }
    : rainIntensity >= 0.45 || riverBackwaterM >= 0.75
      ? { label: '超警演进', tone: 'orange', color: SUP_C.orange }
      : rainIntensity >= 0.15 || riverBackwaterM >= 0.2
        ? { label: '水位抬升', tone: 'amber', color: SUP_C.warn }
        : { label: '平稳可控', tone: 'green', color: SUP_C.ok }
  return { inflowMult, gateOpenPct, riverBackwaterM, seepageLiftM, channelRisk }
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
  const [stormOpen, setStormOpen] = useState(true)
  const [chartTab, setChartTab] = useState('reservoir')
  const [focusOnly, setFocusOnly] = useState(false)
  const [on, setOn] = useState({ res: true, gate: true })
  const storm = useStormSim()
  const stormInfo = useMemo(() => stormDispatchReadout(storm.hydraulics), [storm.hydraulics])
  const activeTier = stormTierKey(storm.state.rainMmH)
  const bothOpen = leftOpen && rightOpen
  const toggleBothPanels = () => {
    const next = !(leftOpen && rightOpen)
    setLeftOpen(next)
    setRightOpen(next)
  }
  const applyStormTier = tier => {
    if (tier.preset) storm.setPreset(tier.preset)
    else storm.setParams({ rainMmH: tier.rainMmH, durationH: tier.durationH })
  }
  const displayRes = useMemo(() => {
    const base = focusOnly ? res.filter(isReservoirFocus) : res
    return [...base].sort((a, b) => {
      const rankDiff = (RESERVOIR_STATE_RANK[b.state] || 0) - (RESERVOIR_STATE_RANK[a.state] || 0)
      if (rankDiff !== 0) return rankDiff
      return (Number(b.gap) || -999) - (Number(a.gap) || -999)
    })
  }, [res, focusOnly])
  const cur = res.find(r => r.id === sel) || displayRes[0] || res[0]
  const ser = useApi(() => cur ? hydApi.resSeries(cur.id) : Promise.resolve(null), [cur?.id])
  const ft = useApi(() => hydF1Api.features(), [])
  const gf = useApi(() => hydF1Api.gates(), [])
  const [gid, setGid] = useState(null)
  const fmap = useMemo(() => Object.fromEntries((ft.data?.reservoirs || []).map(r => [r.id, r])), [ft.data])
  const gmap = useMemo(() => Object.fromEntries((gf.data?.gates || []).map(g => [g.id, g])), [gf.data])
  const curF = cur && fmap[cur.id]
  const gateRows = d && gates.map(g => ({ ...g, f1: gmap[g.id] }))
  const curG = gateRows && (gateRows.find(g => g.id === gid) || gateRows.find(g => g.kind === '节制闸') || gateRows[0])
  const demoData = [d, ser.data, ft.data, gf.data].some(payload => !payload || payload.source !== '实测')
  const pick = id => { setSel(id); setPop(true) }
  const resRef = useRef([]); resRef.current = res
  const pickRef = useRef(pick); pickRef.current = pick

  const m = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = m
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
        const gateExtra = p.actualPct == null || p.actualPct === '' ? '' : `<br/>开度 ${escapeHtml(fmt(+p.actualPct, 1))}% · 指令差 ${escapeHtml(fmt(+p.diffPct, 1))} · 曲线泄量 ${escapeHtml(fmt(+p.curveFlow, 1))} m³/s<br/>远控只读，不下发`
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
    const r = s.reservoir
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

  const resOverCount = res.filter(r => r.state === '超汛限' || r.state === '超设计' || (r.gap != null && r.gap > 0)).length
  const resFocusCount = res.filter(isReservoirFocus).length
  const resSafeCount = Math.max(0, res.length - resOverCount)
  const resTone = r => r.state === '超设计' ? SUP_C.danger : (r.state === '超汛限' || (r.gap != null && r.gap > 0)) ? SUP_C.orange : r.state === '临近汛限' ? SUP_C.warn : SUP_C.ok
  const rc = k.rate != null ? (k.rate > 100 ? SUP_C.orange : SUP_C.aqua) : undefined
  const serRes = ser.data?.reservoir?.id === cur?.id ? ser.data.reservoir : null
  const curLevels = cur ? {
    dead: curF?.levels?.dead ?? serRes?.dead,
    floodLimit: curF?.levels?.floodLimit ?? serRes?.floodLimit ?? cur.floodLimit,
    normal: curF?.levels?.normal ?? serRes?.normal ?? cur.normal,
    design: curF?.levels?.design ?? serRes?.design ?? cur.design,
    check: curF?.levels?.check ?? serRes?.check,
    floodHigh: curF?.levels?.floodHigh,
  } : null

  const exportReservoirCsv = () => {
    const rows = displayRes.map(r => {
      const f = fmap[r.id]
      const lv = f?.levels || {}
      const margin = r.floodLimit != null && r.level != null
        ? (Number(r.floodLimit) - Number(r.level)).toFixed(2)
        : (r.gap != null ? (-Number(r.gap)).toFixed(2) : '')
      return [
        r.code || '',
        r.name || '',
        r.scale || '',
        r.unit || '',
        r.state || '',
        r.level != null ? Number(r.level).toFixed(2) : '',
        lv.dead != null ? Number(lv.dead).toFixed(2) : '',
        r.floodLimit != null ? Number(r.floodLimit).toFixed(2) : '',
        (lv.normal ?? r.normal) != null ? Number(lv.normal ?? r.normal).toFixed(2) : '',
        (lv.design ?? r.design) != null ? Number(lv.design ?? r.design).toFixed(2) : '',
        lv.check != null ? Number(lv.check).toFixed(2) : '',
        margin,
        r.storage != null ? Number(r.storage).toFixed(1) : '',
        r.capacity != null ? Number(r.capacity).toFixed(1) : '',
        r.rate != null ? Number(r.rate).toFixed(1) : '',
        r.inflow != null ? Number(r.inflow).toFixed(1) : '',
        r.outflow != null ? Number(r.outflow).toFixed(1) : '',
        f?.rainCapAvailMm != null ? Number(f.rainCapAvailMm).toFixed(1) : '',
        r.source === '实测' ? '实测数据' : '演示数据',
      ]
    })
    const day = new Date().toISOString().slice(0, 10)
    downloadReservoirCsv(
      `水库台账_${focusOnly ? '重点关注_' : ''}${day}.csv`,
      ['编码', '水库名称', '规模', '所属单位', '运行状态', '当前实测水位(m)', '死水位(m)', '汛限水位(m)', '正常蓄水位(m)', '设计洪水位(m)', '校核洪水位(m)', '距汛限安全余量(m)', '当前蓄水(万m³)', '总库容(万m³)', '蓄水率(%)', '入库流量(m³/s)', '出库流量(m³/s)', '可纳雨能力(mm)', '数据口径'],
      rows
    )
  }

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
                <button type="button" className="hyd-hud-collapse-btn" onClick={exportReservoirCsv} disabled={!displayRes.length}
                  style={{ height: 24, padding: '0 9px', fontSize: 11 }}>
                  <Icon n="file" s={12} />导出水库台账 CSV
                </button>
              </div>
              {!displayRes.length ? <div className="hud-empty">当前无超汛限或重点关注水库</div> : <div className="hyd-monitor-list">
                {displayRes.map(r => {
                  const f = fmap[r.id]
                  const tone = resTone(r)
                  const over = r.gap != null && r.gap > 0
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
                      <small style={{ color: tone, fontWeight: over ? 600 : 400 }}>{over ? `超汛限 +${fmt(r.gap, 2)} m` : `余量 ${fmt(Math.abs(r.gap || 0), 2)} m`}</small>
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
    <Suspense fallback={<div className="m3d-loading">大坝枢纽模型加载中…</div>}><ReservoirDam3D reservoir={cur} feature={curF} gate={curG} series={ser.data} onClose={() => setStageMode('map')} /></Suspense>
    <button type="button" className="hyd-3d-pill" style={{ position: 'absolute', zIndex: 40, left: 16, top: 56, boxShadow: '0 4px 18px rgba(0,0,0,.65)' }} onClick={() => setStageMode('map')}>🗺️ 返回 GIS 地图</button>
  </div>
  const stageBg = <ReservoirGisBg m={m} res={res} gates={gates} on={on} />
  const stormWidth = (leftOpen || rightOpen) ? 'min(820px, calc(100% - 864px))' : 'min(920px, calc(100% - 64px))'
  return <HudStage bg={stageBg}>
    <div className="hyd-hud-layer">
      <ChainBreadcrumb upstreamTo="/hydro/flood" downstreamTo="/drainage/network" upstreamLabel="防汛调度" downstreamLabel="排水管网" style={{ position: 'absolute', zIndex: 25, top: 0, left: 0, pointerEvents: 'auto' }} />
      <div className="sup-a-top" style={{ top: 34 }}>{kpis}</div>
      <div className="hud-cols" style={{ top: SUP_KPI_H + 34, bottom: 12 }}>
        {leftOpen && <div className="hud-col l" style={{ width: HUD_COL_W }}>{left}</div>}
        {rightOpen && <div className="hud-col r" style={{ width: HUD_COL_W }}>{right}</div>}
        <span className="hud-col-toggle l" style={{ left: leftOpen ? HUD_COL_W : 0 }} onClick={() => setLeftOpen(v => !v)} title={leftOpen ? '收起左侧面板' : '展开左侧面板'}>
          <Icon n={leftOpen ? 'chevLeft' : 'chevRight'} s={14} /></span>
        <span className="hud-col-toggle r" style={{ right: rightOpen ? HUD_COL_W : 0 }} onClick={() => setRightOpen(v => !v)} title={rightOpen ? '收起右侧面板' : '展开右侧面板'}>
          <Icon n={rightOpen ? 'chevRight' : 'chevLeft'} s={14} /></span>
      </div>
      <SupFloat pos="tl" style={{ top: 156, left: leftOpen ? HUD_COL_W + 20 : 24 }}>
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
      {pop && cur && <SupPop icon="drop" title={cur.name} sub={`${cur.code || ''} · ${cur.scale || ''} · ${cur.unit || ''}`} color={HYD_STATE_C[cur.state] || SUP_C.primary}
        style={{ top: 156, right: rightOpen ? HUD_COL_W + 20 : 24, width: 344, maxHeight: 'calc(100% - 200px - var(--hud-copilot-safe-h, 60px))' }}
        onClose={() => setPop(false)} rows={[
          ['状态', cur.state, HYD_STATE_C[cur.state]],
          ['库水位 / 汛限', `${fmt(cur.level, 2)} / ${fmt(cur.floodLimit, 2)} m`],
          ['距汛限', `${cur.gap > 0 ? '+' : ''}${fmt(cur.gap, 2)} m`, cur.gap > 0 ? SUP_C.orange : undefined],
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
          <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
            <button type="button" className="hyd-3d-pill" onClick={() => setStageMode('3d')}>🏞️ 水库大坝 3D 枢纽</button>
            <HudDeepLink to="/biz/equip/ledger" params={{ id: cur.id }}>去业务系统查看水库台账</HudDeepLink>
            <HudDeepLink to="/biz/equip/inspect" params={{ tab: 'records' }}>去业务系统办理巡查</HudDeepLink>
          </div>
        </div>} />}
      <section className="hyd-storm-card" style={{ width: stormWidth, bottom: 'calc(var(--hud-copilot-safe-h, 60px) + 16px)' }} aria-label="流域暴雨防洪调度推演">
        <div className="hyd-storm-head">
          <span className="hyd-storm-title"><i className="hyd-storm-dot" />流域暴雨防御推演</span>
          <span className="hyd-storm-notice">本地暴雨防洪推演，非实际水文测站报警</span>
          <div className="hyd-storm-actions">
            <span className="sup-mute num">{Math.round(storm.state.rainMmH)} mm/h · {storm.state.durationH.toFixed(1)}h</span>
            <button type="button" className="hyd-hud-collapse-btn" onClick={storm.togglePlay}>{storm.state.playing ? 'Ⅱ 暂停' : '▶ 演进'}</button>
            <button type="button" className="hyd-hud-collapse-btn" onClick={() => setStormOpen(v => !v)}>{stormOpen ? '收起' : '展开'}</button>
          </div>
        </div>
        {stormOpen && <>
          <div className="hyd-storm-tiers" role="group" aria-label="6 档暴雨情景">
            {STORM_TIERS.map(tier => {
              const tone = tier.rainMmH >= 70 ? ' danger' : tier.rainMmH >= 32 ? ' warn' : ''
              return <button key={tier.key} type="button" className={'hyd-storm-tier' + tone + (activeTier === tier.key ? ' on' : '')} onClick={() => applyStormTier(tier)}>{tier.label}</button>
            })}
          </div>
          <div className="hyd-storm-grid">
            <div className="hyd-storm-cell hi"><span>入库洪峰倍率</span><b style={{ color: SUP_C.aqua }}>{stormInfo.inflowMult.toFixed(2)}×</b><small>流域产流响应</small></div>
            <div className="hyd-storm-cell hi"><span>推荐水闸开度</span><b style={{ color: SUP_C.primary }}>{stormInfo.gateOpenPct}%</b><small>防洪调度建议·只读</small></div>
            <div className="hyd-storm-cell"><span>堤防浸润线渗压抬升</span><b style={{ color: stormInfo.seepageLiftM >= 1 ? SUP_C.orange : SUP_C.t2 }}>+{stormInfo.seepageLiftM.toFixed(2)} m</b><small>外江顶托 +{stormInfo.riverBackwaterM.toFixed(2)} m</small></div>
            <div className="hyd-storm-cell"><span>河道断面演进风险</span><div><HudTag c={stormInfo.channelRisk.tone}>{stormInfo.channelRisk.label}</HudTag></div><small>不污染实测水位与流量</small></div>
          </div>
        </>}
      </section>
    </div>
  </HudStage>
}
