// 水雨情（T23 C4：A 范式）：全屏雨量分布一张图（1h/24h/72h/预报 24h，点击测站看气泡）+ 顶部 5 KPI
// 左栏：面雨量实况+预报 / 单站逐时过程 / 24h 降雨等级；右栏：测站 24h 雨量排名 / 下级单位面雨量对比 / 暴雨预警（只读 + 深链）
// T24-F：地图由 Leaflet 迁移到 MapLibre 三维底座（Map3D）；测站为 extrusion 三维柱（柱高 = 所选时段雨量，颜色按 24h 等级折算口径 hydRainColor）
//   雨量选 extrusion 而非 heat 热力图：热力图无命中图层，无法按测站 hover / 点击，且无法保持 hydRainColor 的等级配色口径；选中测站另起描边环图层
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { Chart, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudRankBar, HudStage, HudTag, Icon } from '../../components/hud'
import { useStormSim } from '../../components/twin3d/stormSim'
import { addExtrusionLayer, addPointLayer, bindInteraction, circlePolygon, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { hydApi } from './api'
import { hydF1Api } from './api_f1'
import { F1Defense } from './f1'
import { HydroDataQuality } from './hydro_quality'
import {
  SupFloat, SupPop, SupKpi, SupSeg, SupRole, usePerm, SUP_C, SUP_LEGEND,
  supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supPie,
} from '../supply/common'
import { useSupMap3D, useSupFit3D, SUP_FIT_PAD } from '../supply/stage3d'
import Map3D from '../../components/map3d/Map3D'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import { HYD_RAIN, HYD_RAIN_C, hydRainColor, hydMarks, hydNowMark, hydNow, HydAlarms, hydLoading } from './common'

const METRICS = [['h1', '1h'], ['h24', '24h'], ['h72', '72h'], ['f24', '预报24h']]
const FC_C = 'rgba(167,139,250,.7)'
const rainCls = v => v >= 50 ? 'danger' : v >= 25 ? 'warn' : 'ok'
// 柱高 = 雨量(mm) × 系数（米）；1h 量级小，系数更大以便与 24h 视觉可比
const RAIN_H = { h1: 700, h24: 90, h72: 35, f24: 90 }
const RAIN_R = 500
// 颜色口径同原页面：1h ×8、72h ÷2、其余原值
const metricColor = (metric, v) => hydRainColor(metric === 'h1' ? v * 8 : metric === 'h72' ? v / 2 : v)
const RainField3D = lazy(() => import('./safety3d/RainField3D'))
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
    ? { label: '漫溢高危', tone: 'red' }
    : rainIntensity >= 0.45 || riverBackwaterM >= 0.75
      ? { label: '超警演进', tone: 'orange' }
      : rainIntensity >= 0.15 || riverBackwaterM >= 0.2
        ? { label: '水位抬升', tone: 'amber' }
        : { label: '平稳可控', tone: 'green' }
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
.hyd-hud-layer .sup-a-float.tl { transition: left .22s ease; max-width: min(470px, calc(100% - 48px)); }
.hyd-hud-layer .sup-a-pop { transition: right .22s ease; max-height: calc(100% - 260px); overflow-y: auto; }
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

export default function Rain() {
  const ov = useApi(() => hydApi.rain(), [])
  const defense = useApi(() => hydF1Api.defense(), [])
  const perm = usePerm(hydApi.perm)
  const d = ov.data
  const k = d?.kpi || {}
  const sts = d?.stations || []
  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
  const [sceneStationId, setSceneStationId] = useState(undefined)
  const [metric, setMetric] = useState('h24')
  const [view, setView] = useState('map')
  const [leftOpen, setLeftOpen] = useState(true)
  const [rightOpen, setRightOpen] = useState(true)
  const [stormOpen, setStormOpen] = useState(true)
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
  const cur = sts.find(s => s.id === sel) || sts[0]
  const ser = useApi(() => cur ? hydApi.stationSeries(cur.id) : Promise.resolve(null), [cur?.id])
  const pick = id => { setSel(id); setPop(id != null); setSceneStationId(id) }
  const stsRef = useRef([]); stsRef.current = sts
  const pickRef = useRef(pick); pickRef.current = pick

  const m = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = m

  useEffect(() => {
    if (!ready || !map || !ml) return
    const city = applyCity3DStyle(map)
    return () => city.remove()
  }, [ready, map, ml])

  useEffect(() => {
    if (!ready || !map || !ml) return
    const layer = addThreeLandmarkLayer(map, ml, 'hyd-rain-stations-3d', { items: sts.filter(s => s.lat && s.lng).map(s => ({ id: s.id, name: s.name, lng: s.lng, lat: s.lat, kind: 'beacon', state: s.class || '' })) })
    return () => layer.remove()
  }, [ready, map, ml, sts])

  // 图层只建一次（数据为空），之后只 setData；tip 的 HTML 先 escapeHtml；点击沿用原 pick（选中 + 气泡）
  useEffect(() => {
    if (!ready || !map || !ml) return
    addPointLayer(map, 'rain-sel', { data: EMPTY_FC, color: '#ffffff', radius: 16, opacity: 0, strokeColor: '#ffffff', strokeWidth: 2.5 })
    addExtrusionLayer(map, 'rain-st', { data: EMPTY_FC, heightProp: 'h', color: ['get', 'color'], opacity: 0.8 })
    const off = bindInteraction(map, ml, ['rain-st'], {
      tip: f => {
        const p = f.properties || {}
        return `<b>${escapeHtml(p.name)}</b>（${escapeHtml(p.unit)}）<br/>1h ${escapeHtml(fmt(p.h1, 1))} mm · 24h ${escapeHtml(fmt(p.h24, 1))} mm · ${escapeHtml(p.cls)}<br/>72h ${escapeHtml(fmt(p.h72, 1))} mm · 预报 24h ${escapeHtml(fmt(p.f24, 1))} mm`
      },
      onClick: f => {
        const id = f.properties?.id
        if (id == null) return
        const s = stsRef.current.find(x => String(x.id) === String(id))
        if (s) pickRef.current(s.id)
      },
    })
    return () => off()
  }, [ready, map, ml])

  // 数据 / 时段切换 → 只 setData（不重建图层）
  useEffect(() => {
    if (!ready || !map) return
    const ok = sts.filter(s => s.lat && s.lng && s[metric] != null && s.quality !== 'missing')
    setData(map, 'rain-st', fc(ok.map(s => {
      const v = s[metric]
      return circlePolygon(s.lng, s.lat, RAIN_R, {
        id: s.id, name: s.name, unit: s.unit, cls: s.class, h1: s.h1, h24: s.h24, h72: s.h72, f24: s.f24,
        color: metricColor(metric, v), h: v * RAIN_H[metric],
      })
    })))
  }, [ready, map, d, metric])

  useEffect(() => {
    if (!ready || !map) return
    const c = cur && cur.lat && cur.lng ? cur : null
    setData(map, 'rain-sel', fc(c ? [pointFeature(c.lng, c.lat, {})] : []))
  }, [ready, map, d, cur?.id])

  useSupFit3D(m, sts.map(s => [s.lng, s.lat]), d && 'ok', { pad: SUP_FIT_PAD })

  const areaO = useMemo(() => d && {
    grid: { left: 46, right: 52, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
    xAxis: supTimeAxis('{dd}日{HH}时'),
    yAxis: [supValAxis('mm/h', { scale: false }), supValAxis('累计 mm', { position: 'right', splitLine: { show: false }, scale: false })],
    series: [
      supBar('面雨量', (d.trend || []).map(r => ({ value: [r.ts, r.rain], itemStyle: { color: r.fc ? FC_C : SUP_C.primary } })), SUP_C.primary,
        { barMaxWidth: 8, markLine: hydMarks([hydNowMark(hydNow(d.trend))]) }),
      supLine('累计面雨量', (d.trend || []).map(r => [r.ts, r.cum]), SUP_C.warn, { yAxisIndex: 1 }),
    ],
  }, [d])

  const serO = useMemo(() => {
    const s = ser.data?.series
    if (!s) return null
    return {
      grid: { left: 44, right: 52, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
      xAxis: supTimeAxis('{dd}日{HH}时'),
      yAxis: [supValAxis('mm', { scale: false }), supValAxis('累计 mm', { position: 'right', splitLine: { show: false }, scale: false })],
      series: [
        supBar('逐时雨量', s.map(r => ({ value: [r.ts, r.rain], itemStyle: { color: r.fc ? FC_C : hydRainColor(r.rain * 8) } })), SUP_C.primary,
          { barMaxWidth: 6, markLine: hydMarks([hydNowMark(hydNow(s))]) }),
        supLine('累计', s.map(r => [r.ts, r.cum]), SUP_C.aqua, { yAxisIndex: 1 }),
      ],
    }
  }, [ser.data])

  const cls = (d?.classes || []).filter(x => x.n)
  const clsO = useMemo(() => d && supPie(cls.map(x => ({ name: x.k, value: x.n, itemStyle: { color: HYD_RAIN_C[x.k] } })),
    { center: ['30%', '52%'], radius: ['42%', '68%'] }), [d])

  const units = d?.byUnit || []
  const unitO = useMemo(() => d && {
    grid: { left: 36, right: 8, top: 26, bottom: 36 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supCatAxis(units.map(x => x.name), { interval: 0, rotate: units.length > 4 ? 30 : 0 }),
    yAxis: supValAxis('mm', { scale: false }),
    series: [supBar('24h 实况', units.map(x => x.h24), SUP_C.primary, { barMaxWidth: 12 }), supBar('预报 24h', units.map(x => x.f24), SUP_C.ai, { barMaxWidth: 12 })],
  }, [d])

  const rank = d && sts.map(s => ({ id: s.id, name: s.name, v: s.h24, c: s.h24 == null ? undefined : rainCls(s.h24) }))
  const alarms = d?.alarms

  const kpis = <HudKpis>
    <SupKpi k="雨量 / 水文站" icon="pin" v={k.stations} unit="个" sub={`正在降雨 ${k.raining ?? '--'} 站`} />
    <SupKpi k="24h 平均雨量" icon="cloudRain" v={k.avg24 != null ? fmt(k.avg24, 1) : null} unit="mm" c={k.avg24 != null ? hydRainColor(k.avg24) : undefined} />
    <SupKpi k="24h 最大雨量" icon="drop" v={k.max24 != null ? fmt(k.max24, 1) : null} unit="mm" c={k.max24 != null ? hydRainColor(k.max24) : undefined} sub={k.maxName}
      glow={k.max24 >= 50 ? 'danger' : k.max24 >= 25 ? 'warn' : undefined} />
    <HudKpi kind="dual" k="预报 24h 雨量" icon="wave" sv={[
      { k: '全域平均', v: k.avgF24, unit: 'mm', n: 1, color: SUP_C.ai },
      { k: '单站最大', v: k.maxF24, unit: 'mm', n: 1, color: k.maxF24 != null ? hydRainColor(k.maxF24) : undefined },
    ]} />
    <SupKpi k="暴雨预警" icon="alert" v={alarms ? alarms.length : null} unit="条" c={alarms?.length ? SUP_C.danger : SUP_C.ok} sub="24h ≥25mm 或预报 ≥25mm"
      glow={alarms?.length ? 'danger' : undefined} />
  </HudKpis>

  const left = <>
    <F1Defense q={defense} />
    <HudPanel title="面雨量 · 48h 实况与 24h 预报" icon="cloudRain" flex={0.85} bodyStyle={{ padding: '6px 8px' }} ext={<span className="sup-ext">蓝实况 · 紫预报</span>}>
      {areaO ? (d.trend?.length ? <Chart option={areaO} /> : <div className="hud-empty">暂无数据</div>) : hydLoading(ov)}
    </HudPanel>
    <HudPanel title={cur ? `${cur.name} · 逐时雨量` : '逐时雨量'} icon="activity" flex={0.85} bodyStyle={{ padding: '6px 8px' }}
      ext={cur && <span className="sup-ext">72h {fmt(cur.h72, 1)} mm</span>}>
      {!cur ? (d ? <div className="hud-empty">暂无测站</div> : hydLoading(ov)) : serO ? <Chart option={serO} /> : hydLoading(ser)}
    </HudPanel>
    <HudPanel title="24h 降雨等级（站）" icon="layers" flex={0.58} bodyStyle={{ padding: 4 }}>
      {clsO ? (cls.length ? <Chart option={clsO} /> : <div className="hud-empty">暂无数据</div>) : hydLoading(ov)}
    </HudPanel>
  </>

  const right = <>
    <HudPanel className="hyd-rain-rank" title="测站 24h 雨量排名" icon="list" flex={1.2} ext={<SupRole perm={perm} />}>
      {ov.error ? <div className="hud-empty">{ov.error}</div>
        : <HudRankBar items={rank} unit="mm" n={1} avg onItem={x => { pick(x.id); const s = sts.find(y => y.id === x.id); if (s?.lng && s?.lat) m.flyTo([s.lng, s.lat]) }} empty="暂无测站数据" />}
    </HudPanel>
    <HudPanel title={`各${d?.groupBy || '单位'}面雨量`} icon="chart" flex={0.85} bodyStyle={{ padding: 4 }}>
      {unitO ? (units.length ? <Chart option={unitO} /> : <div className="hud-empty">暂无数据</div>) : hydLoading(ov)}
    </HudPanel>
    <HudPanel title="暴雨预警" icon="bell" flex={0.85}>
      <HydAlarms list={alarms} empty="当前无暴雨预警" deep={{ to: '/biz/work/alarms', params: { kind: 'rain' }, text: '去业务系统处置暴雨预警' }} />
    </HudPanel>
  </>

  if (view === '3d') return <div className="hyd-3d-stage" style={{ position: 'fixed', top: 122, left: 16, right: 16, bottom: 20, zIndex: 32, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)' }}>
    <div data-blockers="" style={{ position: 'absolute', zIndex: 40, top: storm.state.rainMmH > 0 ? 148 : 112, left: 12, display: 'flex', alignItems: 'center', gap: 10, padding: '4px 10px', borderRadius: 999, background: 'rgba(5,19,32,.84)', border: '1px solid rgba(102,174,202,.32)', backdropFilter: 'blur(10px)' }}>
      <HydroDataQuality value={d} />
      <button type="button" className="hyd-3d-pill" style={{ minHeight: 26, padding: '3px 10px', fontSize: 11.5 }} onClick={() => setView('map')}>🗺️ 返回 GIS 地图</button>
    </div>
    <Suspense fallback={<div className="loading">IDW 三维等雨量场加载中…</div>}><RainField3D stations={sts} metric={metric} selectedStationId={sceneStationId === undefined ? cur?.id : sceneStationId} onPickStation={pick} /></Suspense>
  </div>
  const stormWidth = bothOpen ? 'min(860px, calc(100% - 844px))' : (leftOpen || rightOpen) ? 'min(860px, calc(100% - 448px))' : 'min(920px, calc(100% - 64px))'
  return <HudStage bg={<Map3D m={m} />}>
    <div className="hyd-hud-layer" style={{ position: 'absolute', inset: 0, pointerEvents: 'none' }}>
      <style>{HYD_HUD_CSS}</style>
      <div className="sup-a-top">{kpis}</div>
      <div className="hud-cols" style={{ top: 106, bottom: 0 }}>
        {leftOpen && <div className="hud-col l" style={{ width: HUD_COL_W }}>{left}</div>}
        {rightOpen && <div className="hud-col r" style={{ width: HUD_COL_W }}>{right}</div>}
        <span className="hud-col-toggle l" style={{ left: leftOpen ? HUD_COL_W : 0 }} onClick={() => setLeftOpen(v => !v)} title={leftOpen ? '收起左侧面板' : '展开左侧面板'}>
          <Icon n={leftOpen ? 'chevLeft' : 'chevRight'} s={14} /></span>
        <span className="hud-col-toggle r" style={{ right: rightOpen ? HUD_COL_W : 0 }} onClick={() => setRightOpen(v => !v)} title={rightOpen ? '收起右侧面板' : '展开右侧面板'}>
          <Icon n={rightOpen ? 'chevRight' : 'chevLeft'} s={14} /></span>
      </div>
      <SupFloat pos="tl" style={{ top: 116, left: leftOpen ? HUD_COL_W + 20 : 24 }}>
        <div className="row"><HydroDataQuality value={d} /></div>
        <div className="row" style={{ gap: 8 }}>
          <button type="button" className="hud-btn sm" onClick={() => setView(v => v === 'map' ? '3d' : 'map')}>{view === 'map' ? '🌧️ IDW 三维等雨量场' : '🗺️ 雨情地图'}</button>
          <button type="button" className={'hyd-hud-collapse-btn' + (!bothOpen ? ' on' : '')} onClick={toggleBothPanels}>{bothOpen ? '收起两侧 · 全屏三维' : '展开两侧面板'}</button>
        </div>
        <div className="row"><span className="sup-mute">时段</span><SupSeg value={metric} onChange={setMetric} options={METRICS} /></div>
        <div className="row">{HYD_RAIN.map(([n, c]) => <span key={n} className="sup-lg"><i style={{ background: c }} />{n}</span>)}</div>
        <div className="row sup-mute">三维柱高 = 所选时段雨量 · 颜色按 24h 等级折算 · 点击测站查看详情</div>
      </SupFloat>
      {pop && cur && <SupPop icon="cloudRain" title={cur.name} sub={`${cur.code || ''} · ${cur.unit || ''} · ${cur.kind || ''}`} color={hydRainColor(cur.h24)}
        style={{ top: 116, right: rightOpen ? HUD_COL_W + 20 : 24 }}
        onClose={() => setPop(false)} rows={[
          ['数据来源 / 质量', <HydroDataQuality value={cur} compact />],
          ['1h 雨量', fmt(cur.h1, 1) + ' mm'],
          ['24h 雨量 · 等级', `${fmt(cur.h24, 1)} mm · ${cur.class || '--'}`, hydRainColor(cur.h24)],
          ['72h 雨量', fmt(cur.h72, 1) + ' mm'],
          ['预报 24h', fmt(cur.f24, 1) + ' mm', cur.f24 >= 25 ? SUP_C.warn : undefined],
        ]} />}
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
            <div className="hyd-storm-cell"><span>推荐水闸开度</span><b style={{ color: SUP_C.primary }}>{stormInfo.gateOpenPct}%</b><small>防洪调度建议·只读</small></div>
            <div className="hyd-storm-cell"><span>堤防浸润线渗压抬升</span><b style={{ color: stormInfo.seepageLiftM >= 1 ? SUP_C.orange : SUP_C.t2 }}>+{stormInfo.seepageLiftM.toFixed(2)} m</b><small>外江顶托 +{stormInfo.riverBackwaterM.toFixed(2)} m</small></div>
            <div className="hyd-storm-cell hi"><span>河道断面演进风险</span><div><HudTag c={stormInfo.channelRisk.tone}>{stormInfo.channelRisk.label}</HudTag></div><small>不污染实测雨量口径</small></div>
          </div>
        </>}
      </section>
    </div>
  </HudStage>
}
