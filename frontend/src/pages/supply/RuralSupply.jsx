// X46 农村供水视图（单村/联村水站）：A 范式全屏 Map3D + 供水主干叠加 + 单站水压/流量/余氯/浊度 24h 曲线
import React, { Suspense, lazy, useEffect, useMemo, useRef, useState } from 'react'
import { Chart, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudTag, HudAlertList, HudKv, HudDeepLink } from '../../components/hud'
import { addLineLayer, addPointLayer, bindInteraction, setData, setVisible, startFlow, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { supApi } from './api'
import EightMapsBar from './EightMapsBar'
import { SupFloat, SupPop, SupKpi, SupSeg, SUP_C, SUP_LEGEND, supTimeAxis, supValAxis, supLine, supLimit, supGrad } from './common'
import { useSupMap3D, useSupFit3D, SUP_FIT_PAD } from './stage3d'
import { HudStage, HudCols } from '../../components/hud'
import Map3D from '../../components/map3d/Map3D'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'

const RuralSupply3D = lazy(() => import('./rural3d/RuralSupply3D'))

const ST_COLOR = { running: SUP_C.ok, warn: SUP_C.warn, offline: SUP_C.muted, fault: SUP_C.danger }
const ST_TAG = { running: ['green', '正常'], warn: ['yellow', '预警'], offline: ['gray', '离线'], fault: ['red', '故障'] }

function RuralSupplyGisBg({ list, netData, showPipe, cur, pickRef, mapRef }) {
  const m = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = m
  const landmarkRef = useRef(null)
  useEffect(() => { mapRef.current = m; return () => { mapRef.current = null } }, [m, mapRef])
  useEffect(() => {
    if (!ready || !map || !ml) return
    const city = applyCity3DStyle(map)
    addLineLayer(map, 'rs-pipe', { data: EMPTY_FC, colors: { trunk: '#38bdf8', branch: '#2dd4bf' }, widthStops: [[200, 1.2], [500, 2.4], [900, 3.6]], opacity: 0.45, flow: true })
    addPointLayer(map, 'rs-sel', { data: EMPTY_FC, color: '#ffffff', radius: 13, opacity: 0, strokeColor: '#ffffff', strokeWidth: 2.5 })
    addPointLayer(map, 'rs-pt', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 1.5, opacity: 0.96 })
    const stopFlow = startFlow(map, 'rs-pipe-flow')
    const off = bindInteraction(map, ml, ['rs-pt'], {
      tip: f => { const p = f.properties || {}; return '<b>' + escapeHtml(p.name) + '</b>（' + escapeHtml(p.kind) + '）<br/>' + escapeHtml(p.town) + ' · ' + escapeHtml(p.sourceType) + '<br/>压力 ' + fmt(+p.pressMPa, 3) + ' MPa · 余氯 ' + fmt(+p.cl, 2) + ' mg/L · 浊度 ' + fmt(+p.turb, 2) + ' NTU' },
      onClick: f => { const id = f.properties?.id; if (id != null) pickRef.current(Number(id)) },
    })
    landmarkRef.current = addThreeLandmarkLayer(map, ml, 'sup-rural-3d', { items: [] })
    return () => { city.remove(); landmarkRef.current?.remove(); landmarkRef.current = null; stopFlow(); off() }
  }, [ready, map, ml, pickRef])
  useEffect(() => {
    if (!ready || !map) return
    const pipes = (netData?.pipes || []).filter(p => p.path?.length > 1)
    setData(map, 'rs-pipe', fc(pipes.map(p => ({ type: 'Feature', id: p.id, geometry: { type: 'LineString', coordinates: p.path }, properties: { id: p.id, kind: p.isTrunk ? 'trunk' : 'branch', d: p.diameter } }))))
    setVisible(map, ['rs-pipe-base', 'rs-pipe-flow'], showPipe)
  }, [ready, map, netData, showPipe])
  useEffect(() => {
    if (!ready || !map) return
    setData(map, 'rs-pt', fc(list.filter(s => s.lng && s.lat).map(s => pointFeature(s.lng, s.lat, { id: s.id, name: s.name, kind: s.kind, town: s.town, sourceType: s.sourceType, pressMPa: s.pressMPa, cl: s.cl, turb: s.turb, c: ST_COLOR[s.status] || SUP_C.primary, r: s.kind === '联村水站' ? 7 : 5 }))))
  }, [ready, map, list])
  useEffect(() => {
    if (!ready || !map) return
    setData(map, 'rs-sel', fc(cur?.lng && cur?.lat ? [pointFeature(cur.lng, cur.lat, {})] : []))
  }, [ready, map, cur])
  useEffect(() => {
    if (!ready || !map || !ml) return
    const items = list.filter(s => s.lng && s.lat).map(s => ({ lng: s.lng, lat: s.lat, kind: s.kind === '联村水站' ? 'pump' : 'rural', state: s.status, name: s.name }))
    landmarkRef.current?.update(items)
  }, [ready, map, ml, list])
  useSupFit3D(m, list.map(s => [s.lng, s.lat]), list.length ? 'ok' : '', { pad: SUP_FIT_PAD })
  return <Map3D m={m} />
}

export default function RuralSupply() {
  const [kind, setKind] = useState('')
  const [town, setTown] = useState('')
  const [showPipe, setShowPipe] = useState(true)
  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
  const [viewMode, setViewMode] = useState('map')

  const res = useApi(() => supApi.ruralSupply({ kind, town }), [kind, town])
  const net = useApi(() => supApi.network(), [])
  const d = res.data
  const k = d?.kpi || {}
  const list = d?.stations || []
  const cur = list.find(x => x.id === sel) || list[0]
  const ser = useApi(() => cur ? supApi.ruralSupplySeries(cur.id) : Promise.resolve(null), [cur?.id])

  const mapRef = useRef(null)
  const pick = id => { setSel(id); setPop(true) }
  const pickRef = useRef(pick); pickRef.current = pick

  const serO = useMemo(() => {
    const rows = ser.data?.series
    if (!rows?.length) return null
    return {
      grid: { left: 46, right: 46, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
      xAxis: supTimeAxis(),
      yAxis: [supValAxis('MPa'), supValAxis('余氯 mg/L', { position: 'right', splitLine: { show: false } })],
      series: [
        supLine('水压', rows.map(r => [r.ts, r.pressMPa]), SUP_C.aqua, { areaStyle: { color: supGrad('45,212,191', 0.22) }, markLine: supLimit(0.18, '农饮下限 0.18', SUP_C.orange) }),
        supLine('余氯', rows.map(r => [r.ts, r.cl]), SUP_C.ok, { yAxisIndex: 1, markLine: supLimit(0.05, '末梢 ≥0.05') }),
      ],
    }
  }, [ser.data])

  const kpis = <HudKpis>
    <SupKpi k="农村供水站" icon="drop" v={k.total} n={0} unit="座" sub={`单村 ${k.singleCount ?? '--'} · 联村 ${k.multiCount ?? '--'}`} />
    <SupKpi k="供水规模 / 户数" icon="users" v={k.capacityM3d != null ? fmt(k.capacityM3d, 0) : null} unit="m³/d" sub={`受益 ${fmt(k.households, 0)} 户`} />
    <HudKpi kind="gauge" k="在线率" icon="activity" v={k.onlineRate} pct={k.onlineRate} n={1} unit="%" ringColor="var(--hud-ok)" sub="农村终端在线" />
    <HudKpi kind="gauge" k="水质达标率" icon="shield" v={k.qualityRate} pct={k.qualityRate} n={1} unit="%" ringColor="var(--hud-primary)" sub="余氯≥0.05 · 浊度≤1.0" />
    <SupKpi k="异常水站" icon="alert" v={k.issueCount} n={0} unit="座" c={k.issueCount ? SUP_C.warn : SUP_C.ok} glow={k.issueCount ? 'warn' : undefined} sub="水压低/余氯不足/故障" />
  </HudKpis>

  const items = list.map(s => ({
    id: s.id, lv: s.status === 'fault' ? 1 : s.status === 'warn' ? 2 : 4,
    tag: <HudTag c={ST_TAG[s.status]?.[0] || 'gray'}>{ST_TAG[s.status]?.[1] || s.status}</HudTag>,
    title: `${s.name} · ${s.kind} · ${s.town}`,
    time: `${fmt(s.pressMPa, 2)} MPa · Cl ${fmt(s.cl, 2)}`,
  }))

  const left = <>
    <HudPanel title="类型与镇街筛选" icon="grid" flex="none">
      <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        <SupSeg value={kind} onChange={setKind} options={[['', '全部'], ['单村水站', '单村水站'], ['联村水站', '联村水站']]} />
        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
          <button className={'sup-8pill' + (!town ? ' on' : '')} onClick={() => setTown('')}>全部镇街</button>
          {(d?.towns || []).map(t => <button key={t} className={'sup-8pill' + (town === t ? ' on' : '')} onClick={() => setTown(t)}>{t}</button>)}
        </div>
      </div>
    </HudPanel>
    <HudPanel title="农村水站清单" icon="list" flex={1} ext={<span className="sup-ext">{list.length} 座</span>}>
      <HudAlertList items={items} onItem={a => { pick(a.id); const s = list.find(x => x.id === a.id); if (s?.lng && s?.lat) mapRef.current?.flyTo([s.lng, s.lat], 13) }} empty="暂无农村供水站" />
    </HudPanel>
  </>

  const right = <>
    <HudPanel title={cur ? `${cur.name} · 档案与指标` : '站点详情'} icon="drop" flex="none">
      {cur ? <HudKv cols={2} items={[
        { k: '水站类型', v: cur.kind }, { k: '水源方式', v: cur.sourceType },
        { k: '覆盖村落 / 户', v: `${cur.villages} 村 / ${cur.households} 户` }, { k: '设计规模', v: cur.designM3d, unit: 'm³/d', n: 0 },
        { k: '当前水压', v: cur.pressMPa, unit: 'MPa', n: 3, color: cur.pressMPa < 0.18 ? SUP_C.danger : SUP_C.ok },
        { k: '余氯 / 浊度', v: `${fmt(cur.cl, 2)} / ${fmt(cur.turb, 2)}` },
      ]} /> : <div className="hud-empty">请选择农村供水站</div>}
    </HudPanel>
    <HudPanel title={cur ? `${cur.name} · 近 24h 水压与余氯` : '监测曲线'} icon="activity" flex={1} bodyStyle={{ padding: '6px 8px' }}>
      {serO ? <Chart option={serO} /> : <div className="hud-empty">{ser.error || '加载中…'}</div>}
      <div className="sup-mute" style={{ paddingTop: 4 }}>{d?.caliber}</div>
    </HudPanel>
  </>

  const switchBtn = <button className={'sup-8pill' + (viewMode === '3d' ? ' on' : '')} onClick={() => setViewMode(viewMode === 'map' ? '3d' : 'map')}>{viewMode === 'map' ? '🏗️ 水站 3D 透视' : '返回城市地图'}</button>
  const safeStageStyle = { position: 'fixed', top: 122, left: 16, right: 16, bottom: 68, zIndex: 32, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)' }
  return <><HudStage bg={viewMode === 'map' ? <RuralSupplyGisBg list={list} netData={net.data} showPipe={showPipe} cur={cur} pickRef={pickRef} mapRef={mapRef} /> : null}>
    {viewMode === 'map' && <>
    {kpis && <div className="sup-a-top">{kpis}</div>}
    <HudCols left={left} right={right} top={112} />
    <EightMapsBar stage extra={switchBtn} />
    <SupFloat pos="tl" style={{ top: 162 }}>
      <div className="row">
        <label><input type="checkbox" checked={showPipe} onChange={e => setShowPipe(e.target.checked)} />叠加延伸管网</label>
        <span className="sup-lg"><i style={{ background: SUP_C.ok }} />正常</span>
        <span className="sup-lg"><i style={{ background: SUP_C.warn }} />预警</span>
        <span className="sup-lg"><i style={{ background: SUP_C.danger }} />故障</span>
        <span className="sup-mute">大点=联村水站 · 小点=单村水站</span>
      </div>
    </SupFloat>
    {pop && cur && <SupPop icon="drop" title={cur.name} sub={`${cur.kind} · ${cur.town}`} color={ST_COLOR[cur.status] || SUP_C.primary}
      onClose={() => setPop(false)} rows={[
        ['供水方式', cur.sourceType],
        ['覆盖规模', `${cur.villages} 村 · ${cur.households} 户 · ${fmt(cur.designM3d, 0)} m³/d`],
        ['实时水压 / 流量', `${fmt(cur.pressMPa, 3)} MPa · ${fmt(cur.flowM3h, 1)} m³/h`],
        ['余氯 / 浊度', `${fmt(cur.cl, 2)} mg/L · ${fmt(cur.turb, 2)} NTU`],
      ]} foot={<><button className="sup-8pill on" onClick={() => setViewMode('3d')}>🏗️ 水站 3D 透视</button><HudDeepLink to="/biz/work/alarms" params={{ kind: 'rural-supply', id: cur.id }}>去业务系统处置异常</HudDeepLink></>} />}
    </>}
  </HudStage>
    {viewMode === '3d' && <div role="dialog" aria-label="供水三维安全舞台" style={safeStageStyle}><Suspense fallback={<div className="loading">农村水站三维场景加载中…</div>}><RuralSupply3D station={cur} series={ser.data} onClose={() => setViewMode('map')} /></Suspense></div>}
  </>
}
