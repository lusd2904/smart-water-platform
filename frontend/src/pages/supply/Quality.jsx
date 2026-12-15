import P5BPanel from '../drainage/P5BPanel'
// 水质保障（T25）：Map3D 叠加连贯供水管网 + S08 末梢游离氯合格率与复测闭环台账 + S03/X44 出厂水 GB 5749 全项检核
import React, { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Chart, DataTable, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudTag, HudBar, HudDeepLink } from '../../components/hud'
import { addLineLayer, addPointLayer, bindInteraction, setData, startFlow, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { supApi } from './api'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import EightMapsBar from './EightMapsBar'
import QualityJourney from './pro/QualityJourney'
import {
  SupKpi, SupSeg, SupRole, usePerm, supRateColor, SUP_C,
  SUP_LEGEND, supGrad, supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supLimit, supTs,
} from './common'
import { SupPanelMap3D, useSupMap3D, useSupFit3D, SUP_FIT_PAD_PANEL } from './stage3d'

const KIND = { factory: ['blue', '出厂水'], network: ['green', '管网水'], tap: ['gray', '末梢水'] }
const KIND_R = { factory: 6.5, network: 5, tap: 4.2 }
const CLOSURE_ST = { open: ['red', '待处理'], flushing: ['orange', '冲洗中'], retesting: ['yellow', '待复测'], closed: ['green', '已闭环'] }
const rateCls = v => v >= 99 ? 'ok' : v >= 95 ? 'warn' : 'danger'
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
      tip: f => { const p = f.properties || {}, issues = p.issues ? String(p.issues) : ''; return '<b>' + escapeHtml(p.name) + '</b>（' + escapeHtml(p.kindText) + '）<br/>余氯 ' + escapeHtml(fmt(+p.cl, 2)) + ' · 浊度 ' + escapeHtml(fmt(+p.turb, 2)) + ' NTU · pH ' + escapeHtml(fmt(+p.ph, 2)) + (issues ? '<br/><span style="color:' + SUP_C.danger + '">' + escapeHtml(issues) + '</span>' : '') },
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
    setData(map, 'q-pt', fc([...ok].sort((a, b) => rank(a) - rank(b)).map(p => pointFeature(p.lng, p.lat, { id: p.id, name: p.name, kindText: KIND[p.kind]?.[1] || p.kind, cl: p.cl, turb: p.turb, ph: p.ph, issues: (p.issues || []).join('、'), color: p.issues?.length ? SUP_C.danger : SUP_C.ok, r: KIND_R[p.kind] || 4.5 }))))
    landmarkRef.current?.update([...ok.filter(p => p.kind === 'factory').map(p => ({ lng: p.lng, lat: p.lat, kind: 'waterplant', name: p.plantName || p.name, state: 'normal', info: '出厂水 · 余氯 ' + fmt(p.cl, 2) + ' · 浊度 ' + fmt(p.turb, 2) + ' NTU' })), ...ok.filter(p => p.issues?.length).map(p => ({ lng: p.lng, lat: p.lat, kind: 'beacon', state: 'alert', name: p.name, info: p.issues.join('、') }))])
  }, [ready, map, all, d, kind])
  useEffect(() => {
    if (!ready || !map) return
    const p = cur && cur.lat && cur.lng && (!kind || cur.kind === kind) ? cur : null
    setData(map, 'q-sel', fc(p ? [pointFeature(p.lng, p.lat, { r: (KIND_R[p.kind] || 4.5) + 4 })] : []))
  }, [ready, map, cur?.id, kind])
  useSupFit3D(m, all.map(p => [p.lng, p.lat]), d && 'ok', { pad: SUP_FIT_PAD_PANEL })
  return <SupPanelMap3D m={m}><div className="sup-ovl bl"><div className="row"><span className="sup-lg"><i style={{ background: SUP_C.ok }} />合格</span><span className="sup-lg"><i style={{ background: SUP_C.danger }} />超标</span><span className="sup-lg"><i className="ln" style={{ background: '#2dd4bf' }} />供水管网</span></div></div></SupPanelMap3D>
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
  const all = d?.list || []

  const [kind, setKind] = useState('')
  const [onlyBad, setOnlyBad] = useState(false)
  const [rtab, setRtab] = useState('points') // points | closure | gb5749
  const [sel, setSel] = useState(null)
  const [metric, setMetric] = useState('cl')
  const [sceneMode, setSceneMode] = useState('pro')
  const pickQualityPoint = useCallback(point => setSel(point.id), [])

  const list = useMemo(() => all.filter(p => (!kind || p.kind === kind) && (!onlyBad || p.issues?.length)), [all, kind, onlyBad])
  const cur = all.find(p => p.id === sel) || list[0] || all[0]
  const ser = useApi(() => cur ? supApi.qpSeries(cur.id) : Promise.resolve(null), [cur?.id])


  const passO = useMemo(() => d && {
    grid: { left: 40, right: 14, top: 22, bottom: 22 }, tooltip: { trigger: 'axis', valueFormatter: v => fmt(v, 1) + '%' }, legend: { show: false },
    xAxis: supTimeAxis(), yAxis: supValAxis('%', { max: 100 }),
    series: [supLine('综合合格率', (d.pass || []).map(r => [r.ts, r.rate]), SUP_C.ok, { areaStyle: { color: supGrad('52,211,153', 0.25) } })],
  }, [d])

  const unitO = useMemo(() => d && {
    grid: { left: 76, right: 46, top: 22, bottom: 20 }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supValAxis('', { scale: false }),
    yAxis: { ...supCatAxis((d.byUnit || []).map(x => x.name)), inverse: true },
    series: [supBar('末梢平均余氯', (d.byUnit || []).map(x => ({ value: x.tapCl, itemStyle: { borderRadius: [0, 3, 3, 0], color: x.tapCl < lim.clTap ? SUP_C.danger : x.tapCl < lim.clTap * 2 ? SUP_C.warn : SUP_C.ok } })), SUP_C.ok,
      { barMaxWidth: 12, label: { show: true, position: 'right', color: SUP_C.t2, fontSize: 11, formatter: p => fmt(p.value, 2) }, markLine: { ...supLimit(lim.clTap, '下限 ' + lim.clTap), data: [{ xAxis: lim.clTap }],
        label: { color: SUP_C.danger, formatter: '下限 ' + lim.clTap, position: 'start', fontSize: 11 } } })],
  }, [d])

  const serO = useMemo(() => {
    const s = ser.data
    if (!s) return null
    const x = s.series
    const base = { grid: { left: 48, right: 50, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' }, xAxis: supTimeAxis('{dd}日{HH}时') }
    if (metric === 'ph') return { ...base,
      yAxis: supValAxis('pH', { min: 6, max: 9, scale: false }),
      series: [supLine('pH', x.map(r => [r.ts, r.ph]), SUP_C.ai, { markLine: { ...supLimit(6.5, '6.5'), data: [{ yAxis: 6.5 }, { yAxis: 8.5 }], label: { color: SUP_C.danger, fontSize: 11, position: 'insideEndTop' } } })] }
    if (metric === 'turb') return { ...base,
      yAxis: supValAxis('浊度 NTU'),
      series: [supLine('浊度', x.map(r => [r.ts, r.turb]), SUP_C.warn, { markLine: supLimit(s.turbMax, '浊度上限 ' + s.turbMax, SUP_C.orange) })] }
    return { ...base,
      yAxis: [supValAxis('余氯 mg/L'), supValAxis('浊度 NTU', { position: 'right', splitLine: { show: false } })],
      series: [
        supLine('余氯', x.map(r => [r.ts, r.cl]), SUP_C.ok, { areaStyle: { color: supGrad('52,211,153', 0.2) }, markLine: supLimit(s.clMin, '余氯下限 ' + s.clMin) }),
        supLine('浊度', x.map(r => [r.ts, r.turb]), SUP_C.warn, { yAxisIndex: 1, markLine: supLimit(s.turbMax, '浊度上限 ' + s.turbMax, SUP_C.orange) }),
      ] }
  }, [ser.data, metric])

  const cols = [
    { k: 'name', t: '监测点', r: r => <span className="sup-ell" style={{ maxWidth: 130 }} title={`${r.code} · ${r.unit}`}>{r.name}</span> },
    { k: 'kind', t: '类型', w: 58, r: r => <HudTag c={KIND[r.kind]?.[0]}>{KIND[r.kind]?.[1] || r.kind}</HudTag> },
    { k: 'cl', t: '余氯', w: 46, r: r => <span className="num" style={{ color: r.cl < r.clMin ? SUP_C.danger : undefined }}>{fmt(r.cl, 2)}</span> },
    { k: 'turb', t: '浊度', w: 46, r: r => <span className="num" style={{ color: r.turb > lim.turb ? SUP_C.danger : undefined }}>{fmt(r.turb, 2)}</span> },
    { k: 'issues', t: '判定', r: r => r.issues?.length ? <span className="sup-tags">{r.issues.map(x => <HudTag key={x} c="red">{x}</HudTag>)}</span> : <HudTag c="green">合格</HudTag> },
  ]

  const clCols = [
    { k: 'pointName', t: '不合格点位(S08)', r: r => <span className="sup-ell" style={{ maxWidth: 115 }} title={r.actionTaken}>{r.pointName}</span> },
    { k: 'factor', t: '超标项', w: 68, r: r => <span>{r.factor} {fmt(r.initVal, 2)}</span> },
    { k: 'retestVal', t: '复测', w: 54, r: r => <span className="num">{r.status === 'closed' ? fmt(r.retestVal, 2) : '--'}</span> },
    { k: 'closeHours', t: '闭环时长', w: 60, r: r => <span className="num">{r.closeHours ? fmt(r.closeHours, 1) + 'h' : '--'}</span> },
    { k: 'status', t: '状态', w: 62, r: r => <HudTag c={CLOSURE_ST[r.status]?.[0] || 'gray'}>{CLOSURE_ST[r.status]?.[1] || r.status}</HudTag> },
  ]

  const gbCols = [
    { k: 'plantName', t: '水厂', r: r => <span className="sup-ell" style={{ maxWidth: 85 }}>{r.plantName}</span> },
    { k: 'itemName', t: 'GB 5749 指标' },
    { k: 'value', t: '实测', w: 62, r: r => <span className="num" style={{ color: r.pass ? undefined : SUP_C.danger }}>{fmt(r.value, 2)}</span> },
    { k: 'limitText', t: '限值', w: 72, r: r => <span className="num sup-mute">{r.limitText}</span> },
    { k: 'pass', t: '判定', w: 50, r: r => r.pass ? <HudTag c="green">合</HudTag> : <HudTag c="red">超</HudTag> },
  ]

  const loading = (q, t = '加载中…') => <div className={q.error ? 'hud-empty' : 'loading'}>{q.error || t}</div>
  const grp = d?.groupBy || '下级单位'
  const rc = k.rate != null ? supRateColor(k.rate) : undefined

  return <div className="sup-ce">
    <div style={{ position: 'absolute', top: 74, right: 18, zIndex: 5 }}><HudTag c="yellow">ext_seed 演示口径 · 非考核</HudTag></div>
    <EightMapsBar active="quality" extra={<>
      <span className="sup-mute" style={{ marginLeft: 8 }}>点位</span>
      <SupSeg value={kind} onChange={setKind} options={[['', '全部'], ['factory', '出厂'], ['network', '管网'], ['tap', '末梢']]} />
      <SupSeg value={onlyBad ? 'bad' : 'all'} onChange={v => setOnlyBad(v === 'bad')} options={[['all', '全部'], ['bad', `超标 ${k.over || 0}`]]} />
      <P5BPanel domain="supply" topic="quality" title="水质投诉热力 · 低余氯对照" compact />
    </>} />

    <HudKpis>
      <HudKpi kind="dual" k="监测点 / 当前超标" icon="pin" n={0} sv={[
        { k: '出厂/管网/末梢', v: k.points, unit: '个' },
        { k: '当前超标', v: k.over, unit: '点', color: k.over ? SUP_C.danger : SUP_C.ok },
      ]} />
      <HudKpi kind="gauge" k="综合水质合格率" icon="shield" v={k.rate} unit="%" n={1} pct={k.rate} ringColor={rc} color={rc} sub="GB 5749-2022" glow={rateGlow(k.rate)} />
      <SupKpi k="末梢游离氯合格率(S08)" icon="check" v={ck.tapClRate != null ? fmt(ck.tapClRate, 1) : null} unit="%"
        c={ck.tapClRate != null ? supRateColor(ck.tapClRate) : undefined} sub={`末梢 ≥0.05 mg/L (${ck.tapPoints ?? '--'}点)`} />
      <HudKpi kind="dual" k="末梢闭环时效(S08)" icon="clock" n={1} glow={ck.openClosures ? 'warn' : undefined} sv={[
        { k: '平均闭环时长', v: ck.avgCloseHour, unit: 'h', color: SUP_C.aqua },
        { k: '待处置闭环', v: ck.openClosures, unit: '件', n: 0, color: ck.openClosures ? SUP_C.orange : SUP_C.ok },
      ]} />
      <SupKpi k="出厂全项化验合格率(S03)" icon="flask" v={ck.labPassRate != null ? fmt(ck.labPassRate, 1) : null} unit="%"
        c={ck.labFailCount ? SUP_C.warn : SUP_C.ok} sub={`GB 5749 全项 · 超标 ${ck.labFailCount ?? 0} 项`} />
    </HudKpis>

    <div className="sup-grid" style={{ gridTemplateColumns: '1.2fr 1.1fr 0.95fr', gridTemplateRows: 'minmax(0,1fr) minmax(0,1fr)' }}>
      <HudPanel title={sceneMode === 'gis' ? '水质点位与管网' : sceneMode === 'pro' ? '四级水质保障链' : '全流程水质剖面'} icon="map" ext={<SupSeg value={sceneMode} onChange={setSceneMode} options={[["pro", "达标漏斗"], ["gis", "GIS"], ["chain", "水质链 3D"]]} />} noPad style={{ gridRow: 'span 2' }}>
        {sceneMode === 'pro' ? <QualityJourney points={all} rawData={raw.data} rawError={raw.error} onStage={kind => { setKind(kind); setOnlyBad(false); setSel(null); setRtab('points') }} /> : sceneMode === 'gis' ? <QualityGisMap all={all} netData={net.data} kind={kind} cur={cur} setSel={setSel} d={d} /> : <Suspense fallback={<div className="quality-chain-loading">三维场景加载中…</div>}><QualityChain3D points={all} limits={lim} selectedId={cur?.id} metric={metric} onPickPoint={pickQualityPoint} onClose={() => setSceneMode('pro')} /></Suspense>}
      </HudPanel>

      <HudPanel title={rtab === 'points' ? '监测点判定' : rtab === 'closure' ? '末梢不合格闭环台账(S08)' : '出厂水 GB 5749 全项(S03/X44)'} icon="list"
        ext={<SupSeg value={rtab} onChange={setRtab} options={[['points', '点位判定'], ['closure', `闭环(${ck.openClosures ?? 0})`], ['gb5749', 'GB 5749']]} />}>
        {rtab === 'points' && <>
          <div className="sup-tb"><DataTable columns={cols} rows={d ? list : undefined} onRow={r => setSel(r.id)} selected={cur?.id} /></div>
          {cur?.issues?.length > 0 && <HudDeepLink to="/biz/work/alarms" params={{ id: cur.id }}>去业务系统处置水质超标</HudDeepLink>}
        </>}
        {rtab === 'closure' && <>
          <div className="sup-tb"><DataTable columns={clCols} rows={cd?.closures} rowKey="id" onRow={r => setSel(r.pointId)} /></div>
          <HudDeepLink to="/biz/work/alarms" params={{ kind: 'quality-closure' }}>去业务系统完成复测销号</HudDeepLink>
        </>}
        {rtab === 'gb5749' && <div className="sup-tb"><DataTable columns={gbCols} rows={(cd?.labItems || []).slice(0, 60)} rowKey="id" /></div>}
      </HudPanel>

      <HudPanel title="分类合格率 · 近 24h 综合合格率" icon="chart" ext={<SupRole perm={perm} />} bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        {!d ? loading(ov) : <>
          <div style={{ flex: 'none' }}>{(d.byKind || []).map(x => <HudBar key={x.kind} name={x.name} v={x.rate} max={100} unit="%" c={rateCls(x.rate)} />)}</div>
          <div style={{ flex: 1, minHeight: 0 }}>{d.pass?.length ? <Chart option={passO} /> : <div className="hud-empty">暂无数据</div>}</div>
        </>}
      </HudPanel>

      <HudPanel title={cur ? `${cur.name} · 近 48h` : '监测曲线'} icon="activity" bodyStyle={{ padding: '6px 8px' }}
        ext={<SupSeg value={metric} onChange={setMetric} options={[['cl', '余氯'], ['turb', '浊度'], ['ph', 'pH']]} />}>
        {!cur ? (d ? <div className="hud-empty">暂无监测点</div> : loading(ov)) : serO ? <Chart option={serO} /> : loading(ser)}
      </HudPanel>
      <HudPanel title={`按${grp}末梢平均余氯`} icon="drop" ext={<span className="sup-ext">≥0.05 mg/L</span>} bodyStyle={{ padding: '6px 8px' }}>
        {unitO ? (d.byUnit?.length ? <Chart option={unitO} /> : <div className="hud-empty">暂无数据</div>) : loading(ov)}
      </HudPanel>
    </div>
  </div>
}
