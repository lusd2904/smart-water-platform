// 堤防河湖（T23 C4：A 范式·瘦身）：全屏堤防河湖一张图（颜色=水位状态，点击堤段看气泡）+ 顶部 5 KPI
// 左栏：堤段水位清单（距警戒）/ 单段水位过程（72h + 预报 24h）；右栏：险情台账（只读）/ 近 30 日险情发现
// T22-2：险情上报 → 处置 → 销号在业务系统 › 安全应急 › 堤防险情办理（/biz/safety/levee），此处只读 + 深链
// T24-F：地图由 Leaflet 迁移到 MapLibre 三维底座（Map3D）；堤段接口只有两端点坐标，故以两端点连线示意堤线（非真实堤线走向），
//   颜色按 HYD_STATE_C 状态；选中堤段另起一个描边线图层；有未销号险情的堤段在连线中点画红点
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { Chart, fmt } from '../../components/ui'
import { HudStage, HudPanel, HudKpis, HudAlertList, HudTag, HudDeepLink, Icon } from '../../components/hud'
import { useStormSim } from '../../components/twin3d/stormSim'
import Map3D from '../../components/map3d/Map3D'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import { addLineLayer, addPointLayer, bindInteraction, setData, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { hydApi } from './api'
import { hydF2 } from './api_f2'
import { F2DefenseLeft, F2DefenseRight, f2Dist } from './F2Levee'
import { HydroDataQuality } from './hydro_quality'
import './f2.css'
import {
  SupFloat, SupPop, SupKpi, SupSeg, SupRole, usePerm, supStatusTag, SUP_C, SUP_LEGEND,
  supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supTs,
} from '../supply/common'
import { useSupMap3D, useSupFit3D, SUP_FIT_PAD } from '../supply/stage3d'
import { SUP_KPI_H } from '../supply/common'
import { HYD_STATE_C, hydStateTag, hydNowMark, hydNow, hydLoading } from './common'

export const HYD_HAZ_ST = { reported: ['yellow', '已上报'], handling: ['orange', '处置中'], closed: ['gray', '已销号'] }
const GRADE_LV = { 重大: 1, 较大: 2, 一般: 3 }
const SEVERE = ['管涌', '滑坡', '漫溢']
// 线宽：addLineLayer 按属性 d 插值；d=0 普通 4px，d=1 选中 6px
const LINE_W = [[0, 4], [1, 6]]
const Levee3D = lazy(() => import('./levee3d/Levee3D'))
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

function LeveeGisBg({ m, ls, hazards }) {
  const { map, ml, ready } = m
  useEffect(() => {
    if (!ready || !map || !ml) return
    const city = applyCity3DStyle(map)
    const hazardItems = (hazards || []).filter(h => h.status !== 'closed').map(h => {
      const l = ls.find(x => String(x.id) === String(h.leveeId))
      return l && { lng: (+l.lng + +l.lng2) / 2, lat: (+l.lat + +l.lat2) / 2, kind: 'beacon', state: 'danger', name: h.kind || '堤防险情' }
    }).filter(Boolean)
    const layer = addThreeLandmarkLayer(map, ml, 'hyd-levee-3d', { items: hazardItems })
    return () => { layer.remove(); city.remove() }
  }, [ready, map, ml, ls, hazards])
  return <Map3D m={m} />
}

export default function Levee() {
  const ov = useApi(() => hydApi.levee(), [])
  const [view, setView] = useState('live')
  const defQ = useApi(() => hydF2.leveeDefense(), [])
  const perm = usePerm(hydApi.perm)
  const caps = perm.caps || {}
  const canBiz = caps.hazReport || caps.hazHandle || caps.hazClose
  const d = ov.data
  const k = d?.kpi || {}
  const ls = d?.levees || []
  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
  const [stageMode, setStageMode] = useState('map')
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
  const cur = ls.find(x => x.id === sel) || ls[0]
  const ser = useApi(() => cur ? hydApi.leveeSeries(cur.id) : Promise.resolve(null), [cur?.id])
  const [st, setSt] = useState('open')
  const hz = useApi(() => hydApi.hazards({ page: 1, size: 8, status: st }), [st])
  const pick = id => { setSel(id); setPop(true) }
  const lsRef = useRef([]); lsRef.current = ls
  const pickRef = useRef(pick); pickRef.current = pick

  const m = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = m

  // 图层只建一次（数据为空），之后只 setData；tip 的 HTML 先 escapeHtml；点击沿用原 pick（选中 + 气泡）
  useEffect(() => {
    if (!ready || !map || !ml) return
    // 选中描边线在最底，其上为堤线，再上为险情红点
    addLineLayer(map, 'lv-sel', { data: EMPTY_FC, colors: { s: '#ffffff' }, widthStops: [[0, 10], [1, 10]], opacity: 0.45, flow: false })
    const ln = addLineLayer(map, 'lv-line', { data: EMPTY_FC, colors: HYD_STATE_C, widthStops: LINE_W, opacity: 1, flow: false })
    addPointLayer(map, 'lv-open', { data: EMPTY_FC, color: SUP_C.danger, radius: 5, strokeColor: SUP_C.danger, strokeWidth: 2, opacity: 0.85 })
    const off = bindInteraction(map, ml, [ln.hitId], {
      tip: f => {
        const p = f.properties || {}
        return `<b>${escapeHtml(p.name)}</b>（${escapeHtml(p.grade)} 级 · ${escapeHtml(fmt(+p.lengthKm, 1))} km）· ${escapeHtml(p.kind)}<br/>水位 ${escapeHtml(fmt(p.level, 2))} m · 警戒 ${escapeHtml(fmt(+p.warn, 2))} · 保证 ${escapeHtml(fmt(+p.guard, 2))}<br/>险工险段 ${escapeHtml(p.riskPoints)} 处 · 未销号险情 ${escapeHtml(p.open)} 起 · 最近巡查 ${escapeHtml(p.lastPatrol)}<br/><span style="opacity:.7">堤线为两端点连线示意</span>`
      },
      onClick: f => {
        const id = f.properties?.id
        if (id == null) return
        const l = lsRef.current.find(x => String(x.id) === String(id))
        if (l) pickRef.current(l.id)
      },
    })
    return () => off()
  }, [ready, map, ml])

  // 数据 / 选中变化 → 只 setData（要素 kind = 状态名，供 addLineLayer 的 match 着色）
  useEffect(() => {
    if (!ready || !map) return
    const ok = ls.filter(l => l.lat && l.lng && l.lat2 && l.lng2)
    const seg = l => [[l.lng, l.lat], [l.lng2, l.lat2]]
    setData(map, 'lv-line', fc(ok.map(l => ({
      type: 'Feature', geometry: { type: 'LineString', coordinates: seg(l) },
      properties: {
        id: l.id, name: l.name, grade: l.grade, lengthKm: l.lengthKm, level: l.level, warn: l.warn, guard: l.guard,
        riskPoints: l.riskPoints, open: l.open, lastPatrol: l.lastPatrol, kind: l.state, d: l.id === cur?.id ? 1 : 0,
      },
    }))))
    setData(map, 'lv-open', fc(ok.filter(l => l.open > 0).map(l => pointFeature((l.lng + l.lng2) / 2, (l.lat + l.lat2) / 2, { id: l.id }))))
    const c = ok.find(l => l.id === cur?.id)
    setData(map, 'lv-sel', fc(c ? [{ type: 'Feature', geometry: { type: 'LineString', coordinates: seg(c) }, properties: { kind: 's', d: 1 } }] : []))
  }, [ready, map, d, cur?.id])

  useSupFit3D(m, ls.flatMap(l => [[l.lng, l.lat], [l.lng2, l.lat2]]), d && 'ok', { pad: SUP_FIT_PAD })

  const serO = useMemo(() => {
    const s = ser.data
    if (!s) return null
    const l = s.levee
    const lvNums = (s.series || []).filter(x => x.level != null).map(x => Number(x.level)).filter(Number.isFinite)
    if (Number.isFinite(l?.baseLv)) lvNums.push(l.baseLv)
    if (Number.isFinite(l?.warn)) lvNums.push(l.warn)
    const hiNums = [...lvNums]
    if (Number.isFinite(l?.guard)) hiNums.push(l.guard)
    const lvLoRaw = (lvNums.length ? Math.min(...lvNums) : 2.5) - 0.2
    const lvHiRaw = (hiNums.length ? Math.max(...hiNums) : 4.0) + 0.25
    const lvStep = (lvHiRaw - lvLoRaw) > 1.6 ? 0.5 : 0.3
    const lvMin = Number((Math.floor(lvLoRaw / lvStep) * lvStep).toFixed(2))
    const lvMax = Number((Math.ceil(lvHiRaw / lvStep) * lvStep).toFixed(2))
    const rainPeak = Math.max(0, ...(s.series || []).map(x => Number(x.rain) || 0))
    const rainStep = rainPeak * 2.5 > 20 ? 10 : 5
    const rainMax = Math.max(rainStep * 2, Math.ceil((rainPeak * 2.5) / rainStep) * rainStep)
    const markRows = [
      ['yAxis', l.warn, '警戒 ' + fmt(l.warn, 2) + ' m', SUP_C.orange, 'insideStartTop'],
      ['yAxis', l.guard, '保证 ' + fmt(l.guard, 2) + ' m', SUP_C.danger, 'insideEndTop'],
    ].filter(x => x[1] != null).map(([ax, v, text, color, position]) => ({
      [ax]: v, lineStyle: { color, type: 'dashed', width: 1.5 }, label: { color, formatter: text, position, fontSize: 11 },
    }))
    const nowTs = hydNow(s.series)
    if (nowTs != null) markRows.push({ xAxis: nowTs, lineStyle: { color: '#fde68a', type: 'dashed' }, label: { color: '#fde68a', formatter: '现在', position: 'insideMiddleBottom', fontSize: 11 } })
    return {
      animation: false,
      grid: { left: 12, right: 14, top: 46, bottom: 10, containLabel: true }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', confine: true },
      xAxis: supTimeAxis('{dd}日{HH}时'),
      yAxis: [supValAxis('水位 m', { min: lvMin, max: lvMax, interval: lvStep }),
        supValAxis('雨量 mm', {
          position: 'right', splitLine: { show: false }, scale: false, inverse: true,
          nameLocation: 'start', nameGap: 14,
          nameTextStyle: { color: '#7f9bb8', fontSize: 11 },
          axisLabel: { color: '#7f9bb8', fontSize: 11, margin: 8 },
          min: 0, max: rainMax, interval: rainStep,
        })],
      series: [
        supLine('河湖水位', s.series.map(x => [x.ts, x.level]), SUP_C.aqua, {
          markLine: { silent: true, symbol: 'none', data: markRows },
        }),
        supBar('雨量', s.series.map(x => [x.ts, x.rain]), 'rgba(56,189,248,.55)', { yAxisIndex: 1, barMaxWidth: 5 }),
      ],
    }
  }, [ser.data])

  const daily = d?.daily || []
  const dailyO = useMemo(() => d && {
    animation: false,
    grid: { left: 10, right: 12, top: 28, bottom: 8, containLabel: true }, tooltip: { trigger: 'axis', confine: true }, legend: { show: false },
    xAxis: supCatAxis(daily.map(x => x.date)), yAxis: supValAxis('起', { scale: false, minInterval: 1 }),
    series: [supBar('发现险情', daily.map(x => x.n), SUP_C.orange, { barMaxWidth: 8 })],
  }, [d])

  const leveeTone = l => l.state === '超保证' || l.state === '超设计' ? SUP_C.danger : l.state === '超警戒' ? SUP_C.orange : l.state === '接近警戒' ? SUP_C.warn : SUP_C.ok
  const hzItems = hz.data && (hz.data.list || []).map(r => ({
    id: r.id, lv: GRADE_LV[r.grade] || 3, status: r.status, leveeId: r.leveeId,
    tag: <HudTag c={SEVERE.includes(r.kind) ? 'red' : 'orange'}>{r.kind}</HudTag>,
    title: `${r.leveeName} ${r.location || ''} · ${r.grade || ''} · ${r.code}`, time: supTs(r.createdAt),
  }))

  const kpis = <HudKpis>
    <SupKpi k="堤防" icon="shield" v={k.levees} unit="段" sub={`堤线 ${k.length != null ? fmt(k.length, 1) : '--'} km`} />
    <SupKpi k="超警戒" icon="alert" v={k.overWarn} unit="段" c={k.overWarn ? SUP_C.orange : SUP_C.ok} glow={k.overWarn ? 'warn' : undefined} />
    <SupKpi k="超保证" icon="flag" v={k.overGuard} unit="段" c={k.overGuard ? SUP_C.danger : SUP_C.ok} glow={k.overGuard ? 'danger' : undefined} />
    <SupKpi k="未销号险情" icon="clipboard" v={k.open} unit="起" c={k.open ? SUP_C.warn : SUP_C.ok} sub={`险工险段 ${k.risk ?? '--'} 处`} glow={k.open ? 'warn' : undefined} />
    <SupKpi k="巡查超期" icon="clock" v={k.overdue} unit="段" c={k.overdue ? SUP_C.warn : SUP_C.ok} sub="超过 7 天未巡查" />
  </HudKpis>

  const liveLeft = <>
    <HudPanel title="堤段水位（警戒 / 保证标尺）" icon="list" flex={1.1} bodyStyle={{ padding: '6px 8px' }} ext={<SupRole perm={perm} />}>
      {ov.error ? <div className="hud-empty">{ov.error}</div>
        : !d ? hydLoading(ov)
          : !ls.length ? <div className="hud-empty">暂无堤段</div>
            : <div className="hyd-monitor-list">
              {ls.map(l => {
                const tone = leveeTone(l)
                const warn = Number(l.warn), guard = Number(l.guard), level = Number(l.level)
                const lo = Number.isFinite(warn) ? warn - 1.0 : 0
                const hi = Number.isFinite(guard) ? guard + 0.35 : lo + 2.0
                const span = Math.max(0.5, hi - lo)
                const pct = Number.isFinite(level) ? Math.max(0, Math.min(100, (level - lo) / span * 100)) : 0
                const warnPct = Number.isFinite(warn) ? Math.max(0, Math.min(100, (warn - lo) / span * 100)) : null
                const guardPct = Number.isFinite(guard) ? Math.max(0, Math.min(100, (guard - lo) / span * 100)) : null
                const overGuard = Number.isFinite(guard) && Number.isFinite(level) && level > guard
                const overWarn = l.gap != null && l.gap > 0
                return <div key={l.id} className={'hyd-monitor-row' + (l.id === cur?.id ? ' is-active' : '')}
                  style={overGuard ? { borderColor: 'rgba(248,113,113,.5)', background: 'rgba(248,113,113,.09)' } : overWarn ? { borderColor: 'rgba(251,146,60,.45)', background: 'rgba(251,146,60,.08)' } : undefined}
                  onClick={() => pick(l.id)}>
                  {hydStateTag(l.state)}
                  <div className="hyd-monitor-main">
                    <div className="hyd-monitor-name">
                      <b title={l.name}>{l.name}</b>
                      <small>{l.river || ''} · 巡查 {l.patrolDays ?? '--'}天前{l.open ? ` · 险情 ${l.open}` : ''}</small>
                    </div>
                    <div className="hyd-monitor-sub">
                      警戒 {fmt(l.warn, 2)} m · 保证 {fmt(l.guard, 2)} m · 堤顶 {fmt(l.crest, 2)} m
                    </div>
                    <div style={{ position: 'relative', height: 5, borderRadius: 99, background: 'rgba(148,195,240,.14)', marginTop: 3 }}>
                      <div style={{ width: `${pct}%`, height: '100%', background: tone, borderRadius: 99 }} />
                      {warnPct != null && <i title={`警戒 ${fmt(warn, 2)} m`} style={{ position: 'absolute', left: `${warnPct}%`, top: -2, width: 2, height: 9, background: SUP_C.orange, borderRadius: 1 }} />}
                      {guardPct != null && <i title={`保证 ${fmt(guard, 2)} m`} style={{ position: 'absolute', left: `${guardPct}%`, top: -2, width: 2, height: 9, background: SUP_C.danger, borderRadius: 1 }} />}
                    </div>
                  </div>
                  <div className="hyd-monitor-val">
                    <b>{fmt(l.level, 2)} m</b>
                    <small style={{ color: tone }}>{overGuard ? `超保证 +${fmt(level - guard, 2)} m` : overWarn ? `超警戒 +${fmt(l.gap, 2)} m` : `距警戒 ${fmt(l.gap, 2)} m`}</small>
                  </div>
                </div>
              })}
            </div>}
    </HudPanel>
    <HudPanel title={cur ? `${cur.name} · 水位过程` : '水位过程'} icon="activity" flex={1} bodyStyle={{ padding: '6px 8px' }}
      ext={ser.data && <span className="sup-ext">{ser.data.levee?.river} · 堤顶 {fmt(ser.data.levee?.crest, 2)} m</span>}>
      {!cur ? (d ? <div className="hud-empty">暂无堤段</div> : hydLoading(ov)) : serO ? <Chart option={serO} /> : hydLoading(ser)}
    </HudPanel>
  </>

  const liveRight = <>
    <HudPanel className="hyd-hz-panel" title="险情台账（只读）" icon="clipboard" flex={1.3}>
      <div className="hyd-hz-filter">
        <SupSeg value={st} onChange={setSt} options={[['open', '未销号'], ['reported', '已上报'], ['handling', '处置中'], ['closed', '已销号'], ['', '全部']]} />
      </div>
      {hz.error ? <div className="hud-empty">{hz.error}</div>
        : <HudAlertList items={hzItems} empty="暂无险情" act={a => supStatusTag(HYD_HAZ_ST, a.status)} onItem={a => a.leveeId && pick(a.leveeId)}
          deep={{ to: '/biz/safety/levee', params: { status: st }, text: canBiz ? '去业务系统上报 / 处置险情' : '去业务系统查看堤防险情' }} />}
    </HudPanel>
    <HudPanel title="近 30 日险情发现" icon="chart" flex={0.7} bodyStyle={{ padding: 4 }}>
      {dailyO ? (daily.length ? <Chart option={dailyO} /> : <div className="hud-empty">暂无数据</div>) : hydLoading(ov)}
    </HudPanel>
  </>

  const seg = (defQ.data?.segments || []).find(s => s.leveeId === cur?.id)
  const left = view === 'defense' ? <F2DefenseLeft q={defQ} onPick={pick} /> : liveLeft
  const right = view === 'defense' ? <F2DefenseRight q={defQ} /> : liveRight

  if (stageMode === '3d') return <div className="hyd-3d-stage">
    <div data-blockers="" style={{ position: 'absolute', zIndex: 40, top: 18, left: '50%', transform: 'translateX(-50%)', display: 'flex', alignItems: 'center', gap: 10, padding: '4px 10px', borderRadius: 999, background: 'rgba(5,17,31,.84)', border: '1px solid rgba(114,177,222,.28)', backdropFilter: 'blur(10px)' }}>
      <HydroDataQuality value={d} />
      <button type="button" className="hyd-3d-pill" style={{ minHeight: 26, padding: '3px 10px', fontSize: 11.5 }} onClick={() => setStageMode('map')}>🗺️ 返回 GIS 地图</button>
    </div>
    <Suspense fallback={<div className="m3d-loading">堤防渗压模型加载中…</div>}><Levee3D levee={cur} hazards={hz.data?.list} defense={defQ.data} onClose={() => setStageMode('map')} /></Suspense>
  </div>
  const stageBg = <LeveeGisBg m={m} ls={ls} hazards={hz.data?.list} />
  const stormWidth = (leftOpen || rightOpen) ? 'min(820px, calc(100% - 864px))' : 'min(920px, calc(100% - 64px))'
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
        <div className="row"><HydroDataQuality value={d} /></div>
        <div className="row" style={{ gap: 8 }}>
          <button className="hyd-3d-pill" onClick={() => setStageMode(stageMode === '3d' ? 'map' : '3d')}>{stageMode === '3d' ? '🗺️ GIS 地图' : '🧱 堤防渗压剖切 3D'}</button>
          <SupSeg value={view} onChange={setView} options={[['live', '态势'], ['defense', '警戒保证']]} />
          <button type="button" className={'hyd-hud-collapse-btn' + (!bothOpen ? ' on' : '')} onClick={toggleBothPanels}>{bothOpen ? '收起两侧 · 全屏三维' : '展开两侧面板'}</button>
          {view === 'defense' && <HudTag c="yellow">演示口径，非考核</HudTag>}
        </div>
        <div className="row">
          <span className="sup-lg"><i className="ln" style={{ background: SUP_C.ok }} />正常</span>
          <span className="sup-lg"><i className="ln" style={{ background: SUP_C.warn }} />接近警戒</span>
          <span className="sup-lg"><i className="ln" style={{ background: SUP_C.orange }} />超警戒</span>
          <span className="sup-lg"><i className="ln" style={{ background: SUP_C.danger }} />超保证</span>
          <span className="sup-lg"><i style={{ background: SUP_C.danger }} />有未销号险情</span>
        </div>
        <div className="row sup-mute">点击堤段查看详情 · 堤线为两端点连线示意</div>
      </SupFloat>
      {pop && cur && <SupPop icon="shield" title={cur.name} sub={`${cur.code || ''} · ${cur.unit || ''} · ${cur.grade} 级 · ${fmt(cur.lengthKm, 1)} km`} color={HYD_STATE_C[cur.state] || SUP_C.ok}
        style={{ top: 116, right: rightOpen ? HUD_COL_W + 20 : 24, maxHeight: 'calc(100% - 160px - var(--hud-copilot-safe-h, 60px))' }}
        onClose={() => setPop(false)} rows={[
          ['数据来源 / 质量', <HydroDataQuality value={cur} compact />],
          ['状态', cur.state, HYD_STATE_C[cur.state]],
          ['水位 / 警戒 / 保证', `${fmt(cur.level, 2)} / ${fmt(cur.warn, 2)} / ${fmt(cur.guard, 2)} m`],
          ...(seg ? [
            ['距警戒', f2Dist(seg.marginWarn, '警戒'), seg.overWarn ? SUP_C.orange : SUP_C.ok],
            ['距保证', f2Dist(seg.marginGuard, '保证'), seg.overGuard ? SUP_C.danger : SUP_C.ok],
            ['堤顶高程', `${fmt(seg.crest, 2)} m`],
          ] : [
            ['距警戒', `${cur.gap > 0 ? '+' : ''}${fmt(cur.gap, 2)} m`, cur.gap > 0 ? SUP_C.orange : undefined],
          ]),
          ['险工险段 · 未销号险情', `${cur.riskPoints ?? '--'} 处 · ${cur.open ?? 0} 起`, cur.open ? SUP_C.danger : undefined],
          ['最近巡查', `${cur.lastPatrol || '--'}（${cur.patrolDays ?? '--'} 天前）`, cur.patrolDays > 7 ? SUP_C.warn : undefined],
        ]}
        foot={<div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}><button className="hyd-3d-pill" onClick={() => setStageMode('3d')}>🧱 堤防渗压剖切 3D</button><HudDeepLink to="/biz/safety/levee" params={{ id: cur.id, leveeId: cur.id }}>{canBiz ? '去业务系统上报 / 处置险情' : '去业务系统查看堤防险情'}</HudDeepLink></div>} />}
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
            <div className="hyd-storm-cell"><span>入库洪峰倍率</span><b style={{ color: SUP_C.aqua }}>{stormInfo.inflowMult.toFixed(2)}×</b><small>流域产流响应</small></div>
            <div className="hyd-storm-cell"><span>推荐水闸开度</span><b style={{ color: SUP_C.primary }}>{stormInfo.gateOpenPct}%</b><small>防洪调度建议·只读</small></div>
            <div className="hyd-storm-cell hi"><span>堤防浸润线渗压抬升</span><b style={{ color: stormInfo.seepageLiftM >= 1 ? SUP_C.orange : SUP_C.warn }}>+{stormInfo.seepageLiftM.toFixed(2)} m</b><small>外江顶托 +{stormInfo.riverBackwaterM.toFixed(2)} m</small></div>
            <div className="hyd-storm-cell hi"><span>河道断面演进风险</span><div><HudTag c={stormInfo.channelRisk.tone}>{stormInfo.channelRisk.label}</HudTag></div><small>不污染实测水位口径</small></div>
          </div>
        </>}
      </section>
    </div>
  </HudStage>
}
