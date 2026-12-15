// X46 农村供水视图（单村/联村水站）：A 范式全屏 Map3D + 供水主干叠加 + 单站水压/流量/余氯/浊度 24h 曲线
import React, { Suspense, lazy, useEffect, useMemo, useRef, useState } from 'react'
import { Chart, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudTag, HudAlertList, HudKv, HudDeepLink } from '../../components/hud'
import { addLineLayer, addPointLayer, bindInteraction, setData, setVisible, startFlow, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { supApi } from './api'
import EightMapsBar from './EightMapsBar'
import { useStormSim } from '../../components/twin3d/stormSim'
import { SupFloat, SupPop, SupKpi, SupSeg, SUP_C, SUP_LEGEND, supTimeAxis, supValAxis, supLine, supLimit, supGrad } from './common'
import { useSupMap3D, useSupFit3D, SUP_FIT_PAD } from './stage3d'
import { HudStage, HudCols } from '../../components/hud'
import Map3D from '../../components/map3d/Map3D'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'

const RuralSupply3D = lazy(() => import('./rural3d/RuralSupply3D'))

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

const ST_COLOR = { running: SUP_C.ok, warn: SUP_C.warn, offline: SUP_C.muted, fault: SUP_C.danger }
const ST_TAG = { running: ['green', '正常'], warn: ['yellow', '预警'], offline: ['gray', '离线'], fault: ['red', '故障'] }
const QUALITY_LABEL = { good: '正常', stale: '过期', missing: '缺测' }

function displayReading(reading, digits = 2, unit = '') {
  if (!reading || reading.quality === 'missing' || reading.value == null) return '缺测'
  const value = typeof reading.value === 'number' ? fmt(reading.value, digits) : String(reading.value)
  const suffix = typeof reading.value === 'number' && unit ? ' ' + unit : ''
  return value + suffix + (reading.quality === 'stale' ? '（过期）' : '')
}

function ReadingCell({ reading, digits = 2, unit = '' }) {
  const collectedAt = reading?.collectedAt ? new Date(reading.collectedAt).toLocaleString('zh-CN', { hour12: false }) : '--'
  const label = QUALITY_LABEL[reading?.quality] || '状态未知'
  const source = reading?.source === 'ext_seed' ? '演示种子' : reading?.source || '来源未知'
  return <span title={source + ' · ' + label + ' · 采集时间 ' + collectedAt} style={{ display: 'inline-flex', flexDirection: 'column', gap: 2 }}>
    <b style={{ color: reading?.quality === 'missing' ? '#ffb3ad' : reading?.quality === 'stale' ? '#ffd17a' : undefined }}>{displayReading(reading, digits, unit)}</b>
    <small style={{ color: '#86a8bb', fontSize: 10 }}>{label} · {source} · {collectedAt}</small>
  </span>
}

function RuralSupplyGisBg({ list, netData, showPipe, cur, pickRef, mapRef, panelsOpen }) {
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
      tip: f => { const p = f.properties || {}; return '<b>' + escapeHtml(p.name) + '</b>（' + escapeHtml(p.kind) + '）<br/>' + escapeHtml(p.town) + ' · ' + escapeHtml(p.sourceType) + '<br/>压力 ' + escapeHtml(p.pressText) + ' · 余氯 ' + escapeHtml(p.clText) + ' · 浊度 ' + escapeHtml(p.turbText) },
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
    setData(map, 'rs-pt', fc(list.filter(s => s.lng && s.lat).map(s => pointFeature(s.lng, s.lat, {
      id: s.id, name: s.name, kind: s.kind, town: s.town, sourceType: s.sourceType,
      pressText: displayReading(s.readings?.pressMPa, 3, 'MPa'), clText: displayReading(s.readings?.cl, 2, 'mg/L'), turbText: displayReading(s.readings?.turb, 2, 'NTU'),
      c: ST_COLOR[s.status] || SUP_C.primary, r: s.kind === '联村水站' ? 7 : 5,
    }))))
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
  return <Map3D m={m} right={panelsOpen ? 452 : 24} />
}

export default function RuralSupply() {
  const [kind, setKind] = useState('')
  const [town, setTown] = useState('')
  const [showPipe, setShowPipe] = useState(true)
  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
  const [viewMode, setViewMode] = useState('map')
  const [adviceKind, setAdviceKind] = useState('')
  const [panelsOpen, setPanelsOpen] = useState(true)
  const [stormOpen, setStormOpen] = useState(false)
  const storm = useStormSim()
  const stormRain = Number(storm.state?.rainMmH) || 0
  const stormActive = stormRain > 0 || Boolean(storm.state?.playing)
  const stormTier = resolveStormTier(stormRain)
  const applyStormTier = t => storm.setParams({ rainMmH: t.rainMmH, durationH: t.durationH, playing: t.rainMmH > 0 ? storm.state.playing : false })

  const res = useApi(() => supApi.ruralSupply({ kind, town }), [kind, town])
  const net = useApi(() => supApi.network(), [])
  const d = res.data
  const k = d?.kpi || {}
  const list = d?.stations || []
  const cur = list.find(x => x.id === sel) || list[0]
  const ser = useApi(() => cur ? supApi.ruralSupplySeries(cur.id) : Promise.resolve(null), [cur?.id])
  const advice = cur && adviceKind ? {
    type: adviceKind === 'repair' ? '维修' : '巡检',
    title: cur.name + (adviceKind === 'leak' ? ' · 农村分区漏损核查' : adviceKind === 'repair' ? ' · 设备维修研判' : ' · 消毒与离线核查'),
    content: adviceKind === 'leak'
      ? '核实分区边界与进出水表计，复核夜间最小流量；现场确认漏点后在业务系统建维修工单。'
      : '先核查通讯、电源、消毒设备与投加记录，再现场复测余氯；由业务系统审核安排巡检或维修。',
  } : null
  const workParams = { plantId: cur?.plantId, kw: cur?.name, status: 'pending' }
  useEffect(() => { setAdviceKind('') }, [cur?.id])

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
        supLine('水压', rows.map(r => [r.ts, r.readings?.pressMPa?.quality === 'good' ? r.readings.pressMPa.value : null]), SUP_C.aqua, { connectNulls: false, areaStyle: { color: supGrad('45,212,191', 0.22) }, markLine: supLimit(0.18, '农饮下限 0.18', SUP_C.orange) }),
        supLine('余氯', rows.map(r => [r.ts, r.readings?.cl?.quality === 'good' ? r.readings.cl.value : null]), SUP_C.ok, { connectNulls: false, yAxisIndex: 1, markLine: supLimit(0.05, '末梢 ≥0.05') }),
      ],
    }
  }, [ser.data])

  const kpis = <HudKpis>
    <SupKpi k="农村供水站" icon="drop" v={k.total} n={0} unit="座" sub={`单村 ${k.singleCount ?? '--'} · 联村 ${k.multiCount ?? '--'}`} />
    <SupKpi k="供水规模 / 户数" icon="users" v={k.capacityM3d != null ? fmt(k.capacityM3d, 0) : null} unit="m³/d" sub={`受益 ${fmt(k.households, 0)} 户`} />
    <HudKpi kind="gauge" k="在线率" icon="activity" v={k.onlineRate} pct={k.onlineRate} n={1} unit="%" ringColor="var(--hud-ok)" sub="农村终端在线" />
    <HudKpi kind="gauge" k="水质达标率" icon="shield" v={k.qualityRate} pct={k.qualityRate} n={1} unit="%" ringColor="var(--hud-primary)" sub={'可评估 ' + (k.qualityKnown ?? '--') + ' 座 · 缺测/过期不参与'} />
    <SupKpi k="异常水站" icon="alert" v={k.issueCount} n={0} unit="座" c={k.issueCount ? SUP_C.warn : SUP_C.ok} glow={k.issueCount ? 'warn' : undefined} sub="告警 / 离线 / 缺测 / 过期" />
  </HudKpis>

  const items = list.map(s => ({
    id: s.id, lv: s.status === 'fault' ? 1 : s.status === 'warn' ? 2 : 4,
    tag: <HudTag c={ST_TAG[s.status]?.[0] || 'gray'}>{ST_TAG[s.status]?.[1] || s.status}</HudTag>,
    title: `${s.name} · ${s.kind} · ${s.town}`,
    time: displayReading(s.readings?.pressMPa, 2, 'MPa') + ' · Cl ' + displayReading(s.readings?.cl, 2) + (s.offline?.alertLevel !== 'none' ? ' · 离线' + s.offline?.alertLevel : ''),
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
        { k: '当前水压', v: <ReadingCell reading={cur.readings?.pressMPa} digits={3} unit="MPa" /> },
        { k: '供水流量', v: <ReadingCell reading={cur.readings?.flowM3h} digits={1} unit="m³/h" /> },
        { k: '余氯反馈', v: <ReadingCell reading={cur.disinfection?.residualMgL} unit="mg/L" /> },
        { k: '浊度', v: <ReadingCell reading={cur.readings?.turb} unit="NTU" /> },
        { k: '消毒设备状态', v: <ReadingCell reading={cur.disinfection?.equipmentStatus} /> },
        { k: '消毒投加量', v: <ReadingCell reading={cur.disinfection?.doseMgL} unit="mg/L" /> },
        { k: '连续离线', v: <ReadingCell reading={cur.offline?.duration} unit="h" /> },
        { k: '离线预警', v: cur.offline?.alertLevel === 'none' ? '在线' : cur.offline?.alertLevel || '--' },
      ]} /> : <div className="hud-empty">请选择农村供水站</div>}
      <div className="sup-mute">演示离线分级：&lt;2h 关注、2–8h 预警、≥8h 紧急。读数时间为模拟采样时间。</div>
      {cur && <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6, marginTop: 8 }}>
        <button className="sup-8pill" onClick={() => setAdviceKind('inspect')}>一键巡检建议</button>
        <button className="sup-8pill" onClick={() => setAdviceKind('repair')}>一键维修建议</button>
      </div>}
      {advice && <div role="status" style={{ marginTop: 8, padding: 8, border: '1px solid #8e703f', borderRadius: 6 }}>
        <b>{advice.title}</b><p>{advice.content}</p>
        <div className="sup-mute">仅生成处置建议；工单中心预填本站厂站与关键字筛选，由业务人员审核后建单。</div>
        <HudDeepLink to="/biz/order/workorders" params={workParams}>去业务系统查看巡检 / 维修工单</HudDeepLink>
      </div>}
    </HudPanel>
    <HudPanel title="农村分区漏损 · 演示推算" icon="drop" flex="none">
      {cur?.leakZone ? <>
        <div className="sup-mute">{cur.leakZone.name} · {cur.leakZone.code}</div>
        <HudKv cols={2} items={[
          { k: '分区进水量', v: <ReadingCell reading={cur.leakZone.inputM3d} digits={1} unit="m³/d" /> },
          { k: '分区出水量', v: <ReadingCell reading={cur.leakZone.outputM3d} digits={1} unit="m³/d" /> },
          { k: '漏损率（水量差）', v: <ReadingCell reading={cur.leakZone.lossRatePct} digits={1} unit="%" /> },
          { k: '夜间最小流量', v: <ReadingCell reading={cur.leakZone.nightMinFlowM3h} unit="m³/h" /> },
        ]} />
        <div className="sup-mute">漏损率=(进水−出水)/进水；≥10% 异常。固定演示分区，非城市 DMA；{cur.leakZone.caliber}</div>
        <HudTag c={cur.leakZone.abnormal ? 'yellow' : 'green'}>{cur.leakZone.abnormal ? '水量差异常 · 建议核查' : '演示水量差正常'}</HudTag>
        <button className="sup-8pill" onClick={() => setAdviceKind('leak')} style={{ marginTop: 6 }}>一键漏损巡检建议</button>
      </> : <div className="hud-empty">暂无农村分区</div>}
    </HudPanel>
    <HudPanel title={cur ? `${cur.name} · 近 24h 水压与余氯` : '监测曲线'} icon="activity" flex={1} bodyStyle={{ padding: '6px 8px' }}>
      {serO ? <Chart option={serO} /> : <div className="hud-empty">{ser.error || '加载中…'}</div>}
      <div className="sup-mute" style={{ paddingTop: 4 }}>{d?.caliber}</div>
    </HudPanel>
  </>

  const switchBtn = <button className={'sup-8pill' + (viewMode === '3d' ? ' on' : '')} onClick={() => setViewMode(viewMode === 'map' ? '3d' : 'map')}>{viewMode === 'map' ? '🏗️ 水站 3D 透视' : '返回城市地图'}</button>
  const safeStageStyle = { position: 'fixed', top: 122, left: 16, right: 16, bottom: 68, zIndex: 32, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)' }
  return <><HudStage bg={viewMode === 'map' ? <RuralSupplyGisBg list={list} netData={net.data} showPipe={showPipe} cur={cur} pickRef={pickRef} mapRef={mapRef} panelsOpen={panelsOpen} /> : null}>
    {viewMode === 'map' && <>
    {kpis && <div className="sup-a-top">{kpis}</div>}
    <HudCols left={panelsOpen ? left : null} right={panelsOpen ? right : null} top={112} />
    <EightMapsBar stage />
    <div style={{ position: 'absolute', top: 176, left: panelsOpen ? 440 : 20, right: panelsOpen ? 440 : 20, zIndex: 21, pointerEvents: 'none', display: 'flex', flexDirection: 'column', gap: 12 }}>
      {(stormActive || stormOpen) && <div className="sup-a-float" style={{ position: 'relative', left: 'auto', top: 'auto', maxWidth: '100%', borderColor: 'rgba(56,189,248,.45)' }}>
        <div className="row" style={{ justifyContent: 'space-between', gap: 8 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <HudTag c={stormTier.tag}>{stormTier.label}</HudTag>
            <b style={{ color: '#e0f2fe' }}>本地暴雨供水保障推演（非实测）</b>
            <span className="sup-mute">降雨 {Math.round(stormRain)} mm/h · 历时 {(storm.state?.durationH || 0).toFixed(1)}h · 村镇{stormTier.rural} · 原水浊度{stormTier.turb} · 滤池反冲洗{stormTier.flush} · {stormTier.peak}（绝不覆盖缺测/过期读数与演示分区口径）</span>
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 4, flexWrap: 'wrap' }}>
            {STORM_TIERS.map(t => <button key={t.key} type="button" className={'sup-8pill' + (stormTier.tier === t.tier ? ' on' : '')} onClick={() => applyStormTier(t)}>{t.tier}档</button>)}
            {!stormActive && <button type="button" className="sup-8pill" onClick={() => setStormOpen(false)}>收起</button>}
          </div>
        </div>
      </div>}
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 14, flexWrap: 'wrap' }}>
        <SupFloat pos="tl" style={{ position: 'relative', left: 'auto', top: 'auto', flex: '1 1 380px', maxWidth: panelsOpen ? (pop && cur ? 650 : 940) : 1120 }}>
          <div className="row" style={{ justifyContent: 'space-between', gap: 8 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
              {switchBtn}
              <HudTag c="yellow">演示数据 · ext_seed / 推算</HudTag>
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
              <button type="button" className={'sup-8pill' + (stormActive || stormOpen ? ' on' : '')} onClick={() => setStormOpen(v => !v)}>暴雨推演{stormActive ? `(${stormTier.tier}档)` : ''}</button>
              <button type="button" className={'sup-8pill' + (!panelsOpen ? ' on' : '')} onClick={() => setPanelsOpen(v => !v)}>{panelsOpen ? '收起两侧栏' : '展开两侧栏'}</button>
            </div>
          </div>
          <div className="row">
            <label><input type="checkbox" checked={showPipe} onChange={e => setShowPipe(e.target.checked)} />叠加延伸管网</label>
            <span className="sup-lg"><i style={{ background: SUP_C.ok }} />正常</span>
            <span className="sup-lg"><i style={{ background: SUP_C.warn }} />预警</span>
            <span className="sup-lg"><i style={{ background: SUP_C.danger }} />故障</span>
            <span className="sup-mute">大点=联村水站 · 小点=单村水站</span>
          </div>
        </SupFloat>
        {pop && cur && <SupPop icon="drop" title={cur.name} sub={`${cur.kind} · ${cur.town}`} color={ST_COLOR[cur.status] || SUP_C.primary}
          style={{ position: 'relative', right: 'auto', top: 'auto', flex: 'none' }}
          onClose={() => setPop(false)} rows={[
            ['供水方式', cur.sourceType],
            ['覆盖规模', `${cur.villages} 村 · ${cur.households} 户 · ${fmt(cur.designM3d, 0)} m³/d`],
            ['实时水压 / 流量', displayReading(cur.readings?.pressMPa, 3, 'MPa') + ' · ' + displayReading(cur.readings?.flowM3h, 1, 'm³/h')],
            ['余氯 / 浊度', displayReading(cur.readings?.cl, 2, 'mg/L') + ' · ' + displayReading(cur.readings?.turb, 2, 'NTU')],
          ]} foot={<><button className="sup-8pill on" onClick={() => setViewMode('3d')}>🏗️ 水站 3D 透视</button><HudDeepLink to="/biz/work/alarms" params={{ plantId: cur.plantId, kw: cur.name, status: 'all' }}>去业务系统处置异常</HudDeepLink></>} />}
      </div>
    </div>
    </>}
  </HudStage>
    {viewMode === '3d' && <div role="dialog" aria-label="供水三维安全舞台" style={safeStageStyle}><Suspense fallback={<div className="loading">农村水站三维场景加载中…</div>}><RuralSupply3D station={cur} series={ser.data} onClose={() => setViewMode('map')} /></Suspense></div>}
  </>
}
