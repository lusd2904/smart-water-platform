// 水雨情（T23 C4：A 范式）：全屏雨量分布一张图（1h/24h/72h/预报 24h，点击测站看气泡）+ 顶部 5 KPI
// 左栏：面雨量实况+预报 / 单站逐时过程 / 24h 降雨等级；右栏：测站 24h 雨量排名 / 下级单位面雨量对比 / 暴雨预警（只读 + 深链）
// T24-F：地图由 Leaflet 迁移到 MapLibre 三维底座（Map3D）；测站为 extrusion 三维柱（柱高 = 所选时段雨量，颜色按 24h 等级折算口径 hydRainColor）
//   雨量选 extrusion 而非 heat 热力图：热力图无命中图层，无法按测站 hover / 点击，且无法保持 hydRainColor 的等级配色口径；选中测站另起描边环图层
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { Chart, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudRankBar, HudStage, HudCols } from '../../components/hud'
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

  if (view === '3d') return <div className="hyd-3d-stage" style={{ position: 'fixed', top: 122, left: 16, right: 16, bottom: 68, zIndex: 32, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)' }}>
    <div style={{ position: 'absolute', zIndex: 40, top: 12, left: 16, pointerEvents: 'none' }}><HydroDataQuality value={d} /></div>
    <Suspense fallback={<div className="loading">IDW 三维等雨量场加载中…</div>}><RainField3D stations={sts} metric={metric} selectedStationId={sceneStationId === undefined ? cur?.id : sceneStationId} onPickStation={pick} /></Suspense>
    <button type="button" className="hyd-3d-pill" data-blockers="" style={{ position: 'absolute', zIndex: 40, right: 16, top: '50%', transform: 'translateY(-50%)', boxShadow: '0 4px 18px rgba(0,0,0,.65)' }} onClick={() => setView('map')}>🗺️ 返回 GIS 地图</button>
  </div>
  return <HudStage bg={<Map3D m={m} />}>
    <div className="sup-a-top">{kpis}</div>
    <HudCols left={left} right={right} top={112} />
    <SupFloat pos="tl">
      <div className="row"><HydroDataQuality value={d} /></div>
      <div className="row"><button type="button" className="hud-btn sm" onClick={() => setView(v => v === 'map' ? '3d' : 'map')}>{view === 'map' ? '🌧️ IDW 三维等雨量场' : '🗺️ 雨情地图'}</button></div>
      <div className="row"><span className="sup-mute">时段</span><SupSeg value={metric} onChange={setMetric} options={METRICS} /></div>
      <div className="row">{HYD_RAIN.map(([n, c]) => <span key={n} className="sup-lg"><i style={{ background: c }} />{n}</span>)}</div>
      <div className="row sup-mute">三维柱高 = 所选时段雨量 · 颜色按 24h 等级折算 · 点击测站查看详情</div>
    </SupFloat>
    {pop && cur && <SupPop icon="cloudRain" title={cur.name} sub={`${cur.code || ''} · ${cur.unit || ''} · ${cur.kind || ''}`} color={hydRainColor(cur.h24)}
      onClose={() => setPop(false)} rows={[
        ['数据来源 / 质量', <HydroDataQuality value={cur} compact />],
        ['1h 雨量', fmt(cur.h1, 1) + ' mm'],
        ['24h 雨量 · 等级', `${fmt(cur.h24, 1)} mm · ${cur.class || '--'}`, hydRainColor(cur.h24)],
        ['72h 雨量', fmt(cur.h72, 1) + ' mm'],
        ['预报 24h', fmt(cur.f24, 1) + ' mm', cur.f24 >= 25 ? SUP_C.warn : undefined],
      ]} />}
  </HudStage>
}
