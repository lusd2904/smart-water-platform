// 堤防河湖（T23 C4：A 范式·瘦身）：全屏堤防河湖一张图（颜色=水位状态，点击堤段看气泡）+ 顶部 5 KPI
// 左栏：堤段水位清单（距警戒）/ 单段水位过程（72h + 预报 24h）；右栏：险情台账（只读）/ 近 30 日险情发现
// T22-2：险情上报 → 处置 → 销号在业务系统 › 安全应急 › 堤防险情办理（/biz/safety/levee），此处只读 + 深链
// T24-F：地图由 Leaflet 迁移到 MapLibre 三维底座（Map3D）；堤段接口只有两端点坐标，故以两端点连线示意堤线（非真实堤线走向），
//   颜色按 HYD_STATE_C 状态；选中堤段另起一个描边线图层；有未销号险情的堤段在连线中点画红点
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { Chart, fmt } from '../../components/ui'
import { HudStage, HudCols, HudPanel, HudKpis, HudAlertList, HudTag, HudDeepLink } from '../../components/hud'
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
import { HYD_STATE_C, hydStateTag, hydMarks, hydNowMark, hydNow, hydLoading } from './common'

export const HYD_HAZ_ST = { reported: ['yellow', '已上报'], handling: ['orange', '处置中'], closed: ['gray', '已销号'] }
const GRADE_LV = { 重大: 1, 较大: 2, 一般: 3 }
const STATE_LV = { 超保证: 1, 超设计: 1, 超警戒: 2, 接近警戒: 3 }
const SEVERE = ['管涌', '滑坡', '漫溢']
// 线宽：addLineLayer 按属性 d 插值；d=0 普通 4px，d=1 选中 6px
const LINE_W = [[0, 4], [1, 6]]
const Levee3D = lazy(() => import('./levee3d/Levee3D'))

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
    const hiNums = [...lvNums]
    if (Number.isFinite(l?.guard)) hiNums.push(l.guard)
    const lvLoRaw = (lvNums.length ? Math.min(...lvNums) : 2.5) - 0.2
    const lvHiRaw = (hiNums.length ? Math.max(...hiNums) : 4.0) + 0.15
    const lvStep = (lvHiRaw - lvLoRaw) > 1.6 ? 0.5 : 0.3
    const lvMin = Number((Math.floor(lvLoRaw / lvStep) * lvStep).toFixed(2))
    const lvMax = Number((Math.ceil(lvHiRaw / lvStep) * lvStep).toFixed(2))
    const rainPeak = Math.max(0, ...(s.series || []).map(x => Number(x.rain) || 0))
    const rainStep = rainPeak * 2.5 > 20 ? 10 : 5
    const rainMax = Math.max(rainStep * 2, Math.ceil((rainPeak * 2.5) / rainStep) * rainStep)
    return {
      grid: { left: 52, right: 18, top: 40, bottom: 28, containLabel: true }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
      xAxis: supTimeAxis('{dd}日{HH}时'),
      yAxis: [supValAxis('水位 m', { min: lvMin, max: lvMax, interval: lvStep }),
        supValAxis('雨量 mm', {
          position: 'right', splitLine: { show: false }, scale: false, inverse: true,
          nameLocation: 'start', nameGap: 22,
          nameTextStyle: { color: '#7f9bb8', fontSize: 11 },
          axisLabel: { color: '#7f9bb8', fontSize: 11, margin: 8 },
          min: 0, max: rainMax, interval: rainStep,
        })],
      series: [
        supLine('河湖水位', s.series.map(x => [x.ts, x.level]), SUP_C.aqua, {
          markLine: hydMarks([['yAxis', l.warn, '警戒 ' + fmt(l.warn, 2), SUP_C.warn], ['yAxis', l.guard, '保证 ' + fmt(l.guard, 2), SUP_C.danger], hydNowMark(hydNow(s.series))]),
        }),
        supBar('雨量', s.series.map(x => [x.ts, x.rain]), 'rgba(56,189,248,.55)', { yAxisIndex: 1, barMaxWidth: 5 }),
      ],
    }
  }, [ser.data])

  const daily = d?.daily || []
  const dailyO = useMemo(() => d && {
    grid: { left: 30, right: 8, top: 16, bottom: 22 }, tooltip: { trigger: 'axis' }, legend: { show: false },
    xAxis: supCatAxis(daily.map(x => x.date)), yAxis: supValAxis('', { scale: false, minInterval: 1 }),
    series: [supBar('发现险情', daily.map(x => x.n), SUP_C.orange, { barMaxWidth: 8 })],
  }, [d])

  const leveeItems = d && ls.map(l => ({
    id: l.id, lv: STATE_LV[l.state] || 4, tag: hydStateTag(l.state),
    title: `${l.name} · 水位 ${fmt(l.level, 2)} m · 距警戒 ${l.gap > 0 ? '+' : ''}${fmt(l.gap, 2)}${l.open ? ` · 险情 ${l.open}` : ''}`,
    time: `巡查 ${l.patrolDays ?? '--'} 天前`,
  }))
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
    <HudPanel title="堤段水位（距警戒）" icon="list" flex={1.1} ext={<SupRole perm={perm} />}>
      {ov.error ? <div className="hud-empty">{ov.error}</div> : <HudAlertList items={leveeItems} empty="暂无堤段" onItem={a => pick(a.id)} />}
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

  if (stageMode === '3d') return <div style={{ position: 'fixed', top: 122, left: 16, right: 16, bottom: 68, zIndex: 32, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)' }}>
    <div style={{ position: 'absolute', zIndex: 40, top: 12, left: 16, pointerEvents: 'none' }}><HydroDataQuality value={d} /></div>
    <Suspense fallback={<div className="m3d-loading">堤防渗压模型加载中…</div>}><Levee3D levee={cur} hazards={hz.data?.list} defense={defQ.data} onClose={() => setStageMode('map')} /></Suspense>
    <button type="button" className="hyd-3d-pill" style={{ position: 'absolute', zIndex: 40, right: 16, top: '50%', transform: 'translateY(-50%)', boxShadow: '0 4px 18px rgba(0,0,0,.65)' }} onClick={() => setStageMode('map')}>🗺️ 返回 GIS 地图</button>
  </div>
  const stageBg = <LeveeGisBg m={m} ls={ls} hazards={hz.data?.list} />
  return <HudStage bg={stageBg}>
    <div className="sup-a-top">{kpis}</div>
    <HudCols left={left} right={right} top={SUP_KPI_H} />
    <SupFloat pos="tl">
      <div className="row"><HydroDataQuality value={d} /></div>
      <div className="row">
        <button className="hyd-3d-pill" onClick={() => setStageMode(stageMode === '3d' ? 'map' : '3d')}>{stageMode === '3d' ? '🗺️ GIS 地图' : '🧱 堤防渗压剖切 3D'}</button>
        <SupSeg value={view} onChange={setView} options={[['live', '态势'], ['defense', '警戒保证']]} />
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
  </HudStage>
}
