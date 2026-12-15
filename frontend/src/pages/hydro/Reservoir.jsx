import P5BPanel from '../drainage/P5BPanel'
import ChainBreadcrumb from '../../components/hud/ChainBreadcrumb'
import { useChainFocus } from '../../components/waterchain/useChainFocus'
// 水库闸泵（T23 C4：A 范式）：全屏水库闸泵一张图（点击水库看气泡）+ 顶部 5 KPI
// 左栏：水库水位与汛限清单 / 合计入出库流量推演 / 水库规模构成；右栏：单库水位-流量过程 / 闸站泵站运行清单（只读）
// 水库、闸站台账深链业务系统（/biz/equip/ledger）
// T24-F：地图由 Leaflet 迁移到 MapLibre 三维底座（Map3D）；水库为 extrusion 三维柱（柱高 = 蓄水率 rate，颜色按 HYD_STATE_C 状态），闸站泵站为圆点图层；选中水库另起描边环图层
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { Chart, fmt } from '../../components/ui'
import { HudStage, HudCols, HudPanel, HudKpis, HudKpi, HudAlertList, HudTag, HudDeepLink } from '../../components/hud'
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
  const [on, setOn] = useState({ res: true, gate: true })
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
    <HudPanel title="水库水位与汛限" icon="list" flex={1} ext={<SupRole perm={perm} />}>
      {ov.error ? <div className="hud-empty">{ov.error}</div> : <HudAlertList items={resItems} empty="暂无水库" onItem={a => pick(a.id)} />}
    </HudPanel>
    <HudPanel title="合计入 / 出库（48h + 推演 24h）" icon="activity" flex={0.85} bodyStyle={{ padding: '6px 8px' }}>
      {trendO ? (trend.length ? <Chart option={trendO} /> : <div className="hud-empty">暂无数据</div>) : hydLoading(ov)}
    </HudPanel>
    <F1Storage feat={curF} loading={ft.loading} error={ft.error} rule={ft.data?.rule} />
    <P5BPanel domain="hydro" topic="reservoir" title="一库一档态势 · 巡查与隐患" inline />
  </>

  const right = <>
    <HudPanel title={cur ? `${cur.name} · 水位与出入库过程` : '水位与出入库过程'} icon="chart" flex={1} bodyStyle={{ padding: '6px 8px' }}
      ext={ser.data && <span className="sup-ext">正常蓄水位 {fmt(ser.data.reservoir?.normal, 2)} m</span>}>
      {!cur ? (d ? <div className="hud-empty">暂无水库</div> : hydLoading(ov)) : serO ? <Chart option={serO} /> : hydLoading(ser)}
    </HudPanel>
    <F1GatePanel rows={gateRows} cur={curG} error={gf.error || ov.error} rule={gf.data?.rule}
      onPick={x => { setGid(x.id); if (x.lng && x.lat) m.flyTo([x.lng, x.lat]) }} />
  </>

  if (stageMode === '3d') return <div style={{ position: 'fixed', top: 122, left: 16, right: 16, bottom: 68, zIndex: 32, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)' }}>
    <Suspense fallback={<div className="m3d-loading">大坝枢纽模型加载中…</div>}><ReservoirDam3D reservoir={cur} feature={curF} gate={curG} series={ser.data} onClose={() => setStageMode('map')} /></Suspense>
    <button type="button" className="hyd-3d-pill" style={{ position: 'absolute', zIndex: 40, right: 16, top: '50%', transform: 'translateY(-50%)', boxShadow: '0 4px 18px rgba(0,0,0,.65)' }} onClick={() => setStageMode('map')}>🗺️ 返回 GIS 地图</button>
  </div>
  const stageBg = <ReservoirGisBg m={m} res={res} gates={gates} on={on} />
  return <HudStage bg={stageBg}>
    <ChainBreadcrumb upstreamTo="/hydro/flood" downstreamTo="/drainage/network" upstreamLabel="防汛调度" downstreamLabel="排水管网" style={{ position: 'absolute', zIndex: 60, top: 8, left: 18 }} />
    <div className="sup-a-top">{kpis}</div>
    <HudCols left={left} right={right} top={SUP_KPI_H} />
    <SupFloat pos="tl">
      <div className="hyd-3d-switch"><button className={stageMode === '3d' ? 'hyd-3d-pill active' : 'hyd-3d-pill'} onClick={() => setStageMode(stageMode === '3d' ? 'map' : '3d')}>{stageMode === '3d' ? '🗺️ GIS 地图' : '🏞️ 水库大坝 3D 枢纽'}</button></div>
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
  </HudStage>
}
