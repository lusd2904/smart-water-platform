import P5BPanel from '../drainage/P5BPanel'
import ChainBreadcrumb from '../../components/hud/ChainBreadcrumb'
import { useChainFocus } from '../../components/waterchain/useChainFocus'
// 水库闸泵（T23 C4：A 范式）：全屏水库闸泵一张图（点击水库看气泡）+ 顶部 5 KPI
// 左栏：水库水位与汛限清单 / 合计入出库流量推演 / 水库规模构成；右栏：单库水位-流量过程 / 闸站泵站运行清单（只读）
// 水库、闸站台账深链业务系统（/biz/equip/ledger）
// T24-F：地图由 Leaflet 迁移到 MapLibre 三维底座（Map3D）；水库为 extrusion 三维柱（柱高 = 蓄水率 rate，颜色按 HYD_STATE_C 状态），闸站泵站为圆点图层；选中水库另起描边环图层
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { Chart, fmt } from '../../components/ui'
import { HudStage, HudPanel, HudKpis, HudKpi, HudAlertList, HudTag, HudDeepLink, Icon } from '../../components/hud'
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
  SupFloat, SupPop, SupKpi, SupRole, usePerm, SUP_C, SUP_LEGEND, supGrad,
  supTimeAxis, supValAxis, supLine,
} from '../supply/common'
import { useSupMap3D, useSupFit3D, SUP_FIT_PAD } from '../supply/stage3d'
import { HYD_STATE_C, hydStateTag, hydStateCls, hydMarks, hydNowMark, hydNow, hydLoading } from './common'

const CLS_LV = { bad: 1, fault: 1, warn: 2, offline: 3 }
const lvOf = s => CLS_LV[hydStateCls(s)] || 4
const stColor = s => HYD_STATE_C[s] || SUP_C.primary
const ReservoirDam3D = lazy(() => import('./dam3d/ReservoirDam3D'))
const HUD_COL_W = 404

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

const HYD_HUD_CSS = `
.hyd-hud-layer { --hud-glass: rgba(8, 22, 44, .54); --hud-glass-strong: rgba(9, 25, 50, .72); --hud-border: rgba(125, 211, 252, .22); }
.hyd-hud-layer .hud-panel, .hyd-hud-layer .hud-kpi, .hyd-hud-layer .sup-a-float {
  background: linear-gradient(155deg, rgba(10, 27, 54, .56), rgba(6, 17, 36, .46));
  border-color: rgba(125, 211, 252, .22);
  backdrop-filter: blur(16px) saturate(1.16);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, .08), 0 8px 26px rgba(2, 8, 20, .28);
}
.hyd-hud-layer .hud-panel-h { height: 38px; padding: 0 14px; }
.hyd-hud-layer .hud-panel-b { padding: 10px 14px; }
.hyd-hud-layer .hud-col { gap: 12px; }
.hyd-hud-layer .hud-kpis { gap: 14px; }
.hyd-hud-layer .hud-kpi { padding: 11px 16px; min-height: 90px; }
.hyd-hud-layer .hud-alert-row, .hyd-hud-layer .hyd-f1-layer { background: rgba(12, 32, 62, .44); }
.hyd-hud-layer .sup-a-float.tl { transition: left .22s ease, top .22s ease; max-width: min(460px, calc(100% - 48px)); }
.hyd-hud-layer .sup-a-pop { transition: right .22s ease, top .22s ease; max-height: calc(100% - 290px); overflow-y: auto; }
.hyd-hud-layer .hud-col-toggle { z-index: 24; transition: left .22s ease, right .22s ease; background: rgba(9, 25, 50, .74); }
.hyd-hud-collapse-btn {
  display: inline-flex; align-items: center; gap: 5px; height: 28px; padding: 0 10px; border-radius: 999px;
  border: 1px solid rgba(125, 211, 252, .34); background: rgba(10, 32, 60, .66); color: #cbeafe;
  font: 500 12px/1 var(--font-sans); cursor: pointer; white-space: nowrap; transition: border-color .15s, background .15s;
}
.hyd-hud-collapse-btn:hover, .hyd-hud-collapse-btn.on { border-color: #38bdf8; background: rgba(14, 78, 120, .62); color: #fff; }
.hyd-storm-card {
  position: absolute; left: 50%; bottom: 72px; transform: translateX(-50%); z-index: 21; pointer-events: auto;
  display: flex; flex-direction: column; gap: 8px; padding: 10px 14px; border-radius: 12px;
  border: 1px solid rgba(125, 211, 252, .26);
  background: linear-gradient(145deg, rgba(8, 22, 44, .64), rgba(6, 17, 36, .56));
  backdrop-filter: blur(18px) saturate(1.18);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, .08), 0 12px 32px rgba(2, 8, 20, .36);
  transition: width .22s ease;
}
.hyd-storm-head { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; min-width: 0; }
.hyd-storm-title { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; font-weight: 650; color: #e2f2ff; white-space: nowrap; }
.hyd-storm-dot { width: 7px; height: 7px; border-radius: 50%; background: #38bdf8; box-shadow: 0 0 8px rgba(56, 189, 248, .85); }
.hyd-storm-notice { font-size: 11px; color: #fde68a; background: rgba(251, 191, 36, .12); border: 1px solid rgba(251, 191, 36, .28); border-radius: 999px; padding: 1px 8px; white-space: nowrap; }
.hyd-storm-actions { margin-left: auto; display: inline-flex; align-items: center; gap: 6px; }
.hyd-storm-tiers { display: flex; align-items: center; gap: 5px; flex-wrap: wrap; }
.hyd-storm-tier {
  height: 25px; padding: 0 9px; border-radius: 6px; border: 1px solid rgba(148, 195, 240, .2);
  background: rgba(14, 34, 62, .52); color: #a9c4df; font: 500 11.5px/1 var(--font-sans); cursor: pointer; white-space: nowrap; transition: .15s;
}
.hyd-storm-tier:hover, .hyd-storm-tier.on { border-color: rgba(56, 189, 248, .65); background: rgba(14, 108, 142, .45); color: #f0f9ff; }
.hyd-storm-tier.warn.on { border-color: rgba(251, 146, 60, .7); background: rgba(154, 52, 18, .48); }
.hyd-storm-tier.danger.on { border-color: rgba(248, 113, 113, .75); background: rgba(127, 29, 29, .54); }
.hyd-storm-grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; }
.hyd-storm-cell {
  display: flex; flex-direction: column; gap: 2px; padding: 6px 9px; border-radius: 8px;
  background: rgba(10, 26, 52, .46); border: 1px solid rgba(148, 195, 240, .12); min-width: 0;
}
.hyd-storm-cell.hi { border-color: rgba(56, 189, 248, .36); background: rgba(14, 48, 86, .48); }
.hyd-storm-cell span { font-size: 11px; color: #8aa7c4; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.hyd-storm-cell b { font: 700 15px/1.2 var(--font-num); font-variant-numeric: tabular-nums; color: #f8fafc; white-space: nowrap; }
.hyd-storm-cell small { font-size: 10.5px; color: #7f9bb8; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
`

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
  const cur = res.find(r => r.id === sel) || res[0]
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
    return {
      grid: { left: 48, right: 52, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
      xAxis: supTimeAxis('{dd}日{HH}时'),
      yAxis: [supValAxis('水位 m', {
        min: v => Math.floor(Math.min(v.min, fl, lv.dead ?? v.min) - 0.4),
        max: v => Math.ceil(Math.max(v.max, ds, lv.check ?? ds, lv.floodHigh ?? ds) + 0.3),
      }),
        supValAxis('m³/s', { position: 'right', splitLine: { show: false }, scale: false })],
      series: [
        supLine('库水位', s.series.map(x => [x.ts, x.level]), SUP_C.aqua, {
          areaStyle: { color: supGrad('45,212,191', 0.2), origin: 'start' },
          markLine: hydMarks([
            ['yAxis', fl, '汛限 ' + fmt(fl, 2), SUP_C.warn],
            ['yAxis', lv.normal, '正常蓄 ' + fmt(lv.normal, 2), SUP_C.aqua],
            ['yAxis', lv.floodHigh, '防洪高 ' + fmt(lv.floodHigh, 2), SUP_C.orange],
            ['yAxis', ds, '设计 ' + fmt(ds, 2), SUP_C.danger],
            ['yAxis', lv.check, '校核 ' + fmt(lv.check, 2), '#fca5a5'],
            hydNowMark(hydNow(s.series)),
          ]),
        }),
        supLine('入库流量', s.series.map(x => [x.ts, x.inflow]), SUP_C.ok, { yAxisIndex: 1, lineStyle: { color: SUP_C.ok, width: 1.5 } }),
        supLine('出库流量', s.series.map(x => [x.ts, x.outflow]), SUP_C.orange, { yAxisIndex: 1, lineStyle: { color: SUP_C.orange, width: 1.5, type: 'dashed' } }),
      ],
    }
  }, [ser.data, curF])

  const trend = d?.trend || []
  const trendO = useMemo(() => d && {
    grid: { left: 48, right: 56, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
    xAxis: supTimeAxis('{dd}日{HH}时'),
    yAxis: [supValAxis('m³/s', { scale: false }), supValAxis('蓄水 亿m³', { position: 'right', splitLine: { show: false } })],
    series: [
      supLine('合计入库', trend.map(x => [x.ts, x.inflow]), SUP_C.ok, { areaStyle: { color: supGrad('52,211,153', 0.22) }, markLine: hydMarks([hydNowMark(hydNow(trend))]) }),
      supLine('合计出库', trend.map(x => [x.ts, x.outflow]), SUP_C.orange),
      supLine('总蓄水', trend.map(x => [x.ts, x.storage]), SUP_C.ai, { yAxisIndex: 1, lineStyle: { color: SUP_C.ai, width: 1.5, type: 'dashed' } }),
    ],
  }, [d])

  const resItems = d && res.map(r => {
    const f = fmap[r.id]
    return {
      id: r.id, lv: lvOf(r.state), tag: hydStateTag(r.state),
      title: `${r.name} · 水位 ${fmt(r.level, 2)} m · 距汛限 ${r.gap > 0 ? '+' : ''}${fmt(r.gap, 2)}${f ? ` · 纳雨 ${fmt(f.rainCapAvailMm, 1)} mm` : ''}`,
      time: `${r.scale || ''} · ${fmt(r.rate, 1)}%`,
    }
  })
  const rc = k.rate != null ? (k.rate > 100 ? SUP_C.orange : SUP_C.aqua) : undefined

  const kpis = <HudKpis>
    <SupKpi k="水库" icon="drop" v={k.reservoirs} unit="座" sub={`超汛限 ${k.overLimit ?? '--'} 座`} c={k.overLimit ? SUP_C.warn : undefined} glow={k.overLimit ? 'warn' : undefined} />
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
    <HudPanel title="水库水位与汛限" icon="list" flex={0.95} ext={<SupRole perm={perm} />}>
      {ov.error ? <div className="hud-empty">{ov.error}</div> : <HudAlertList items={resItems} empty="暂无水库" onItem={a => pick(a.id)} />}
    </HudPanel>
    <HudPanel title="合计入 / 出库（48h + 推演 24h）" icon="activity" flex={0.8} bodyStyle={{ padding: '6px 8px' }}>
      {trendO ? (trend.length ? <Chart option={trendO} /> : <div className="hud-empty">暂无数据</div>) : hydLoading(ov)}
    </HudPanel>
    <F1Storage feat={curF} loading={ft.loading} error={ft.error} rule={ft.data?.rule} />
    <P5BPanel domain="hydro" topic="reservoir" title="一库一档态势 · 巡查与隐患" inline />
  </>

  const right = <>
    <HudPanel title={cur ? `${cur.name} · 水位与出入库过程` : '水位与出入库过程'} icon="chart" flex={0.95} bodyStyle={{ padding: '6px 8px' }}
      ext={ser.data && <span className="sup-ext">正常蓄水位 {fmt(ser.data.reservoir?.normal, 2)} m</span>}>
      {!cur ? (d ? <div className="hud-empty">暂无水库</div> : hydLoading(ov)) : serO ? <Chart option={serO} /> : hydLoading(ser)}
    </HudPanel>
    <F1GatePanel rows={gateRows} cur={curG} error={gf.error || ov.error} rule={gf.data?.rule}
      onPick={x => { setGid(x.id); if (x.lng && x.lat) m.flyTo([x.lng, x.lat]) }} />
  </>

  if (stageMode === '3d') return <div className="hyd-3d-stage" style={{ position: 'fixed', top: 122, left: 16, right: 16, bottom: 20, zIndex: 32, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)' }}>
    <Suspense fallback={<div className="m3d-loading">大坝枢纽模型加载中…</div>}><ReservoirDam3D reservoir={cur} feature={curF} gate={curG} series={ser.data} onClose={() => setStageMode('map')} /></Suspense>
    <button type="button" className="hyd-3d-pill" style={{ position: 'absolute', zIndex: 40, left: 16, top: 56, boxShadow: '0 4px 18px rgba(0,0,0,.65)' }} onClick={() => setStageMode('map')}>🗺️ 返回 GIS 地图</button>
  </div>
  const stageBg = <ReservoirGisBg m={m} res={res} gates={gates} on={on} />
  const stormWidth = bothOpen ? 'min(860px, calc(100% - 844px))' : (leftOpen || rightOpen) ? 'min(860px, calc(100% - 448px))' : 'min(920px, calc(100% - 64px))'
  return <HudStage bg={stageBg}>
    <div className="hyd-hud-layer" style={{ position: 'absolute', inset: 0, pointerEvents: 'none' }}>
      <style>{HYD_HUD_CSS}</style>
      <ChainBreadcrumb upstreamTo="/hydro/flood" downstreamTo="/drainage/network" upstreamLabel="防汛调度" downstreamLabel="排水管网" style={{ position: 'absolute', zIndex: 25, top: 0, left: 0, pointerEvents: 'auto' }} />
      <div className="sup-a-top" style={{ top: 34 }}>{kpis}</div>
      <div className="hud-cols" style={{ top: SUP_KPI_H + 34, bottom: 0 }}>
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
          <span className="sup-lg"><i style={{ background: SUP_C.warn }} />临近汛限/检修/超汛限</span>
          <span className="sup-lg"><i style={{ background: SUP_C.danger }} />超设计/故障</span>
          <span className="sup-lg"><i style={{ background: SUP_C.muted }} />备用</span>
        </div>
        <div className="row sup-mute">GIS 地图含水库大坝与闸站三维地标 · 点击水库查看详情</div>
        <div className="row sup-mute">闸泵 <b className="num" style={{ color: SUP_C.aqua }}>{k.running ?? '--'}</b>/{k.gates ?? '--'} 运行 · 机组 {k.unitsOn ?? '--'}/{k.units ?? '--'} · 抽排 {fmt(k.pump, 1)} m³/s
          {k.fault ? <HudTag c="red">故障 {k.fault}</HudTag> : null}</div>
        <div className="row sup-mute">闸门远控只读，不下发。纳雨能力按防洪高库容与库容曲线插值。</div>
      </SupFloat>
      {pop && cur && <SupPop icon="drop" title={cur.name} sub={`${cur.code || ''} · ${cur.scale || ''} · ${cur.unit || ''}`} color={HYD_STATE_C[cur.state] || SUP_C.primary}
        style={{ top: 156, right: rightOpen ? HUD_COL_W + 20 : 24 }}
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
        foot={<div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}><button type="button" className="hyd-3d-pill" onClick={() => setStageMode('3d')}>🏞️ 水库大坝 3D 枢纽</button><HudDeepLink to="/biz/equip/ledger" params={{ id: cur.id }}>去业务系统查看水库台账</HudDeepLink><HudDeepLink to="/biz/equip/inspect" params={{ tab: 'records' }}>去业务系统办理巡查</HudDeepLink></div>} />}
      <section className="hyd-storm-card" style={{ width: stormWidth }} aria-label="流域暴雨防洪调度推演">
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
