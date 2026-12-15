import P5BPanel from './P5BPanel'
import ChainBreadcrumb from '../../components/hud/ChainBreadcrumb'
import { useChainFocus } from '../../components/waterchain/useChainFocus'
// 排水孪生总览（T23 A 范式 + T25 第 2b 批）：
// 三维管网运行态势（充满度/流向/溢流点/三维泵站柱体）+ 排水户态势卡（H01 许可到期、H02 在线超排、H03+X37 三类并存偷排规则）
import React, { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { fmt } from '../../components/ui'
import { HudStage, HudCols, HudPanel, HudKpis, HudKpi, HudKv, HudBar, HudRankBar, HudAlertList, HudChart, HudTag, HudSeg, HudDeepLink, Icon } from '../../components/hud'
import { useApi, http } from '../../api'
import { dapi } from './api'
import { useManholes, MANHOLE_MIN_Z } from './geo3d'
import { fetchIotOnline, iotPick } from '../../lib/iotOnline'
import { MiniPager, riskColor, PT_KIND, PUMP_STATUS, RURAL_STATUS, STATUS_COLOR, PERMIT_COLOR, RULE_LABEL, RULE_TAG_C, CaliberNote, permitTag, grad, tsLabel } from './common'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import PipelineBalance from './pro/PipelineBalance'
import { addLineLayer, addPointLayer, addExtrusionLayer, startFlow, bindInteraction, linesToFC, setData, setVisible, fc, pointFeature, circlePolygon, escapeHtml, EMPTY_FC, NET_COLOR } from '../../components/map3d/layers'
import './drainage.css'
import './drainage-hud.css'

const OVER_SIZE = 6
const minDiaOf = z => z < 11.5 ? 1200 : z < 12.5 ? 800 : z < 13.5 ? 400 : 0
const fullColor = f => f >= 0.8 ? '#ff4d4f' : f >= 0.6 ? '#ff8a3d' : f >= 0.4 ? '#ffc53d' : '#2ee6a6'
const pump3dColor = p => p.kind === 'storage' ? '#b37feb' : p.status === 'fault' ? '#ff4d4f' : p.status === 'standby' ? '#7a9ab8' : '#2ee6a6'
const UndergroundNet3D = lazy(() => import('./net3d/UndergroundNet3D'))

function TwinMapView({ onState, onViewport }) {
  const m = useMap3D({ zoom: 10.2, onViewport })
  useEffect(() => { onState(m) }, [m.map, m.ml, m.ready, m.lowEnd, m.mode, onState])
  return <Map3D m={m} />
}

export default function Twin() {
  const [stageMode, setStageMode] = useState('map')
  const [mapState, setMapState] = useState(null)
  const [viewport, setViewport] = useState(null)
  const onState = useCallback(next => setMapState(next), [])
  const m = stageMode === 'map' ? (mapState || { lowEnd: false, fitPoints() {}, flyTo() {} }) : { lowEnd: false, fitPoints() {}, flyTo() {} }
  return <TwinContent stageMode={stageMode} setStageMode={setStageMode} clearMapState={() => setMapState(null)} m={m} viewport={viewport} mapView={stageMode === 'map' ? <TwinMapView onState={onState} onViewport={setViewport} /> : null} />
}

function TwinContent({ stageMode, setStageMode, clearMapState, m, viewport, mapView }) {
  const go = useNavigate()
  const focus = useChainFocus()
  const ov = useApi(() => dapi.overview(), [])
  const sit = useApi(() => dapi.twinSituation(), [])
  const balance = useApi(() => dapi.dispatchBalance(), [])
  // 监测点在线率统一读 /iot/overview 的排水类设备；无数据时回退 twinSituation 原口径
  const iotD = iotPick(useApi(() => fetchIotOnline(), []).data, 'drainage')
  const zones = useApi(() => dapi.zonesAgg(), [])
  const rain = useApi(() => dapi.rainSeries(72), [])
  const [hhTab, setHhTab] = useState('illegal') // permit | over | illegal
  const [ruleFilt, setRuleFilt] = useState('all')
  const hhSit = useApi(() => dapi.householdSituation({ rule: ruleFilt }), [ruleFilt])
  const [op, setOp] = useState(1)
  const over = useApi(() => dapi.pointsOver({ page: op, size: OVER_SIZE }), [op])

  const [geo, setGeo] = useState(null)
  const { list: mhList, load: loadMh } = useManholes()
  const [hhGeo, setHhGeo] = useState(null)
  const [netMode, setNetMode] = useState('kind') // kind | fullness
  const [rankTab, setRankTab] = useState('full') // full | risk
  const [layers, setLayers] = useState({ net: true, pump3d: true, overflow: true, hhPermit: false, hhHot: false, zones: false })
  const [zone, setZone] = useState(null)
  const [hhPop, setHhPop] = useState(null)
  const appliedFocus = useRef('')

  const geoCtl = useRef(null)
  const hhCtl = useRef(null)
  const loadGeo = useCallback(v => {
    geoCtl.current?.abort()
    const c = new AbortController(); geoCtl.current = c
    const padX = (v.e - v.w) * 0.1, padY = (v.n - v.s) * 0.1
    const box = { w: v.w - padX, s: v.s - padY, e: v.e + padX, n: v.n + padY }
    http.get('/netgeo/lines', { params: { ...box, minDiameter: minDiaOf(v.z) }, signal: c.signal })
      .then(d => { if (geoCtl.current === c) setGeo(d) }).catch(() => {})
    hhCtl.current?.abort()
    const hc = new AbortController(); hhCtl.current = hc
    dapi.householdsGeo({ ...box, limit: 1800 }, hc.signal)
      .then(d => { if (hhCtl.current === hc) setHhGeo(d) }).catch(() => {})
  }, [])
  useEffect(() => () => { geoCtl.current?.abort(); hhCtl.current?.abort() }, [])

  const { map, ml, ready } = m
  useEffect(() => { if (viewport) loadGeo(viewport) }, [viewport, loadGeo])
  useEffect(() => { if (stageMode === '3d' && viewport) loadMh({ ...viewport, z: Math.max(viewport.z || 0, MANHOLE_MIN_Z) }) }, [stageMode, viewport, loadMh])
  const zonesRef = useRef([]); zonesRef.current = zones.data || []
  const sitRef = useRef(null); sitRef.current = sit.data
  const hhSitRef = useRef(null); hhSitRef.current = hhSit.data
  const lowRef = useRef(false); lowRef.current = m.lowEnd
  const landmarkRef = useRef(null)

  // Map3D 图层只建一次（空 GeoJSON），通过 setData 更新
  useEffect(() => {
    if (!ready || !map || !ml) return
    applyCity3DStyle(map, { rivers: true, buildings: true, sky: true, light: true })
    landmarkRef.current = addThreeLandmarkLayer(map, ml, 'drainage-twin-landmarks', { items: [], lowEnd: m.lowEnd })
    const line = addLineLayer(map, 'net', { data: EMPTY_FC, flow: true })
    addPointLayer(map, 'zones', { data: EMPTY_FC, color: ['get', 'color'], radius: ['get', 'r'], opacity: 0.25, strokeColor: ['get', 'color'], strokeWidth: 1.5 })
    addExtrusionLayer(map, 'pumps-3d', { data: EMPTY_FC, heightProp: 'h', scale: 12, color: ['get', 'c'], opacity: 0.88 })
    addPointLayer(map, 'cso-overflow', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: '#ffffff', strokeWidth: 1.4, opacity: 0.95 })
    addPointLayer(map, 'hh-permit', { data: EMPTY_FC, color: ['get', 'c'], radius: 2.8, strokeColor: '#021028', strokeWidth: 0.6, opacity: 0.85 })
    addPointLayer(map, 'hh-hot', { data: EMPTY_FC, color: '#ff4d4f', radius: 6.5, strokeColor: '#ffffff', strokeWidth: 1.5, opacity: 0.95 })

    const stopFlow = startFlow(map, line.flowId, { enabled: () => !lowRef.current })
    const offs = [
      bindInteraction(map, ml, ['zones'], {
        tip: f => {
          const z = zonesRef.current.find(x => x.id === f.properties.id)
          const fz = sitRef.current?.fullness?.zones?.find(x => x.zoneId === f.properties.id)
          return z ? `<b>${escapeHtml(z.name)}</b>（${escapeHtml(z.district)}）<br/>管网 ${fmt(z.lengthKm, 1)} km · 充满度 <b>${fz ? fmt(fz.fullness * 100, 0) + '%' : '--'}</b><br/>高风险 ${z.highRisk} 段 · 排水户 ${z.households} · 泵站 ${z.pumps}` : null
        },
        onClick: f => { const z = zonesRef.current.find(x => x.id === f.properties.id); if (z) { setHhPop(null); setZone(z) } },
      }),
      bindInteraction(map, ml, ['pumps-3d'], {
        tip: f => {
          const p = f.properties
          return `<b>${escapeHtml(p.name)}</b>（${escapeHtml(p.code)}）<br/>前池液位 ${escapeHtml(p.level)} m / 警戒 ${escapeHtml(p.alert)} m<br/>运行泵 ${escapeHtml(p.runningPumps)}/${escapeHtml(p.pumpCount)} 台 · 满负荷率 ${escapeHtml(p.fillRate)}%`
        },
      }),
      bindInteraction(map, ml, ['cso-overflow'], {
        tip: f => {
          const o = f.properties
          return `<b>溢流/CSO ${escapeHtml(o.code)}</b>（${escapeHtml(o.river)}）<br/>${o.active === true || o.active === 'true' ? `<b style="color:#ff4d4f">溢流中</b> · 已溢流 ${escapeHtml(o.dur)} min / ${escapeHtml(o.vol)} m³` : (o.dryFlow === true || o.dryFlow === 'true' ? '<b style="color:#ffc53d">晴天出流·高风险</b>' : '常规监控')}`
        },
      }),
      bindInteraction(map, ml, ['hh-hot'], {
        tip: f => {
          const p = f.properties
          return `<b style="color:#ff8f91">偷排嫌疑 · ${escapeHtml(p.name)}</b><br/>规则：${escapeHtml(p.rules)} · 评分 ${escapeHtml(p.score)}<br/>${escapeHtml(p.evidence)}`
        },
        onClick: f => {
          const it = hhSitRef.current?.illegalHotspots?.items?.find(x => x.householdId === f.properties.id)
          if (it) { setZone(null); setHhPop({ ...it, id: it.householdId }) }
        },
      }),
      bindInteraction(map, ml, ['hh-permit'], {
        tip: f => {
          const p = f.properties
          return `<b>${escapeHtml(p.name)}</b>（${escapeHtml(p.industry)}）<br/>许可：<b style="color:${PERMIT_COLOR[p.permit] || '#ccc'}">${escapeHtml(p.permit)}</b> · 日排 ${escapeHtml(p.dailyFlow)} m³/d`
        },
        onClick: f => { setZone(null); setHhPop(f.properties) },
      }),
    ]
    return () => { stopFlow(); offs.forEach(x => x()); landmarkRef.current?.remove(); landmarkRef.current = null }
  }, [ready, map, ml])

  useEffect(() => {
    if (!ready || !map || !landmarkRef.current) return
    const pumps = layers.pump3d ? (sit.data?.pumps3d || []).filter(p => p.lng && p.lat).map(p => ({ ...p, kind: 'pump', state: p.status, color: pump3dColor(p) })) : []
    const hotspots = layers.hhHot ? (hhSit.data?.illegalHotspots?.items || []).filter(x => x.lng && x.lat).map(x => ({ ...x, kind: 'beacon', state: 'alert', name: x.name || '偷排热点' })) : []
    landmarkRef.current.update([...pumps, ...hotspots])
  }, [ready, map, sit.data, hhSit.data, layers.pump3d, layers.hhHot])

  // 管网底图更新
  useEffect(() => {
    if (!ready || !map || !geo) return
    setData(map, 'net', linesToFC(geo.lines))
  }, [ready, map, geo])

  // 管网着色切换：按类型 / 按充满度(以风险与管径负荷近似映射，并在面板标注口径)
  useEffect(() => {
    if (!ready || !map || !map.getLayer('net-base')) return
    const col = netMode === 'kind'
      ? ['match', ['get', 'kind'], ...Object.entries(NET_COLOR).flat(), '#8aa']
      : ['step', ['get', 'risk'], '#2ee6a6', 45, '#ffc53d', 70, '#ff8a3d', 85, '#ff4d4f']
    map.setPaintProperty('net-base', 'line-color', col)
  }, [ready, map, netMode])

  // 排水户许可图层更新
  useEffect(() => {
    if (!ready || !map || !hhGeo?.list) return
    setData(map, 'hh-permit', fc(hhGeo.list.map(h => pointFeature(h.lng, h.lat, {
      id: h.id, code: h.code, name: h.name, industry: h.industry, level: h.level,
      permit: h.permit, dailyFlow: h.dailyFlow, risk: h.risk, c: h.color || PERMIT_COLOR[h.permit] || '#2ee6a6',
    }))))
  }, [ready, map, hhGeo])

  // 偷排热点图层更新
  useEffect(() => {
    if (!ready || !map || !hhSit.data?.illegalHotspots?.items) return
    setData(map, 'hh-hot', fc(hhSit.data.illegalHotspots.items.filter(x => x.lng && x.lat).map(x => pointFeature(x.lng, x.lat, {
      id: x.householdId, name: x.name, industry: x.industry, permit: x.permit,
      rules: (x.ruleLabels || []).join(' / '), score: x.score, evidence: x.evidence,
    }))))
  }, [ready, map, hhSit.data])

  // 三维泵站柱 + CSO 溢流点更新
  useEffect(() => {
    if (!ready || !map || !sit.data) return
    const ps = (sit.data.pumps3d || []).filter(p => p.lng && p.lat)
    setData(map, 'pumps-3d', fc(ps.map(p => circlePolygon(p.lng, p.lat, p.kind === 'storage' ? 95 : 70, {
      id: p.id, code: p.code, name: p.name, kind: p.kind, status: p.status,
      level: p.level, alert: p.alert, fillRate: p.fillRate, pumpCount: p.pumpCount, runningPumps: p.runningPumps,
      h: p.height, c: pump3dColor(p),
    }))))
    const ovs = (sit.data.overflows?.items || []).filter(o => o.lng && o.lat)
    setData(map, 'cso-overflow', fc(ovs.map(o => pointFeature(o.lng, o.lat, {
      id: o.id, code: o.code, river: o.river, active: o.active, dryFlow: o.dryFlow,
      dur: o.durationMin, vol: o.volumeM3,
      c: o.active ? '#ff4d4f' : o.dryFlow ? '#ffc53d' : '#ff8a3d',
      r: o.active ? 7.5 : 4.5,
    }))))
  }, [ready, map, sit.data])

  // 片区态势气泡更新（支持按充满度或高风险着色）
  useEffect(() => {
    if (!ready || !map || !zones.data) return
    const fMap = Object.fromEntries((sit.data?.fullness?.zones || []).map(z => [z.zoneId, z.fullness]))
    const maxL = Math.max(...zones.data.map(z => z.lengthKm), 1)
    setData(map, 'zones', fc(zones.data.map(z => {
      const f = fMap[z.id] ?? 0.35
      return pointFeature(z.lng, z.lat, {
        id: z.id,
        color: rankTab === 'full' ? fullColor(f) : riskColor(z.avgRisk + 15),
        r: 9 + 18 * Math.sqrt(z.lengthKm / maxL),
      })
    })))
    m.fitPoints(zones.data.map(z => [z.lng, z.lat]))
    // eslint-disable-next-line
  }, [ready, map, zones.data, sit.data, rankTab])

  useEffect(() => {
    if (!ready || !map || (!focus.entityId && !focus.plantId && !focus.hasCoordinates)) return
    const id = focus.entityId || focus.plantId
    const key = [id, focus.lng, focus.lat].join(':')
    if (appliedFocus.current === key) return
    let point = null
    const household = (hhGeo?.list || []).find(item => String(item.id) === id)
    const pump = (sit.data?.pumps3d || []).find(item => String(item.id) === id)
    const overflow = (sit.data?.overflows?.items || []).find(item => String(item.id) === id)
    const targetZone = (zones.data || []).find(item => String(item.id) === id)
    if (household) { point = [household.lng, household.lat]; setHhPop(household) }
    else if (pump) point = [pump.lng, pump.lat]
    else if (overflow) point = [overflow.lng, overflow.lat]
    else if (targetZone) { point = [targetZone.lng, targetZone.lat]; setZone(targetZone); setLayers(value => ({ ...value, zones: true })) }
    if (!point && focus.hasCoordinates) point = [focus.lng, focus.lat]
    if (point?.[0] != null && point?.[1] != null) { m.flyTo(point, 15); appliedFocus.current = key }
  }, [ready, map, focus.entityId, focus.plantId, focus.hasCoordinates, focus.lng, focus.lat, hhGeo, sit.data, zones.data, m])

  // 图层开关控制
  useEffect(() => {
    if (!ready || !map) return
    setVisible(map, ['net-base', 'net-flow'], layers.net)
    setVisible(map, 'pumps-3d', layers.pump3d)
    setVisible(map, 'cso-overflow', layers.overflow)
    setVisible(map, 'hh-permit', layers.hhPermit)
    setVisible(map, 'hh-hot', layers.hhHot)
    setVisible(map, 'zones', layers.zones)
  }, [ready, map, layers])

  const o = ov.data
  const sd = sit.data
  const hs = hhSit.data
  const sumN = a => (a || []).reduce((x, y) => x + y.n, 0)
  const segLen = (o?.segments || []).reduce((x, y) => x + y.v, 0)
  const ptRate = iotD ? iotD.rate : sd?.onlineRate?.rate ?? null
  const pumpN = k => o?.pumpStatus?.find(x => x.k === k)?.n || 0
  const ruralN = k => o?.rural?.find(x => x.k === k)?.n || 0

  const rainO = useMemo(() => {
    const s = rain.data?.series; if (!s) return null
    return {
      grid: { left: 40, right: 44, top: 28, bottom: 24 }, tooltip: { trigger: 'axis' },
      xAxis: { type: 'category', data: s.map(x => tsLabel(x.ts)), axisLabel: { fontSize: 10 } },
      yAxis: [{ type: 'value', name: 'mm/h' }, { type: 'value', name: '累计mm', splitLine: { show: false } }],
      series: [
        { name: '面均雨强', type: 'bar', data: s.map(x => x.avg), barMaxWidth: 6, itemStyle: { color: grad('#38bdf8', 'rgba(56,189,248,.2)') } },
        { name: '最大站雨强', type: 'line', data: s.map(x => x.max), showSymbol: false, lineStyle: { width: 1, color: '#fbbf24' } },
        { name: '面均累计', type: 'line', yAxisIndex: 1, data: s.map(x => x.cum), showSymbol: false, smooth: true, lineStyle: { color: '#34d399' }, areaStyle: { color: grad('rgba(52,211,153,.25)', 'rgba(52,211,153,0)') } },
      ],
    }
  }, [rain.data])

  const topZones = useMemo(() => {
    if (rankTab === 'full' && sd?.fullness?.zones) {
      return sd.fullness.zones.slice(0, 7).map(z => ({ id: z.zoneId, name: z.zoneName, v: +(z.fullness * 100).toFixed(0), c: z.over80 ? 'danger' : 'ok', lng: z.lng, lat: z.lat }))
    }
    return (zones.data || []).slice().sort((a, b) => b.highRisk - a.highRisk).slice(0, 7).map(z => ({ id: z.id, name: z.name, v: z.highRisk, c: 'danger', z }))
  }, [rankTab, sd, zones.data])

  const focusPoint = (lng, lat, zObj, hhObj) => {
    if (zObj) { setHhPop(null); setZone(zObj) }
    if (hhObj) { setZone(null); setHhPop(hhObj) }
    if (lng && lat) m.flyTo([lng, lat], Math.max(map ? map.getZoom() : 13, 13.5))
  }

  const overItems = over.data ? over.data.list.map(p => ({
    id: p.id, lv: p.kind === 'gas' ? 1 : p.kind === 'quality' ? 2 : 3,
    tag: <HudTag c={p.kind === 'gas' ? 'red' : p.kind === 'quality' ? 'orange' : 'yellow'}>{PT_KIND[p.kind] || p.kind}</HudTag>,
    title: `${p.name} · ${p.last} ${p.unit}（限值 ${p.limit}）`,
    time: `×${fmt(p.last / p.limit, 2)}`,
  })) : null

  const left = <>
    <HudPanel title="资产与运行态势" icon="db" ext={<span className="num">{o?.zones ?? '--'} 个片区</span>} style={{ flex: 'none' }}>
      <HudKv cols={3} items={[
        { k: '检查井', v: o?.manholes, unit: '座', n: 0 },
        { k: '高充满度片区', v: sd?.fullness?.over80Zones, unit: '个', n: 0, color: 'var(--hud-orange)' },
        { k: '平均充满度', v: sd?.fullness?.avg != null ? sd.fullness.avg * 100 : null, unit: '%', n: 0 },
        { k: '高风险管段', v: o?.highRisk, unit: '段', n: 0, color: 'var(--hud-orange)' },
        { k: '许可异常', v: o?.permitBad, unit: '户', n: 0, color: 'var(--hud-warn)' },
        { k: '农污达标率', v: o && o.ruralTotal ? o.ruralCompliant / o.ruralTotal * 100 : null, unit: '%', n: 1, color: 'var(--hud-ok)' },
      ]} />
    </HudPanel>
    <HudPanel title="监测点在线率" icon="activity" ext={<span className="num">{iotD ? `物联网 ${fmt(iotD.online, 0)}/${fmt(iotD.devices, 0)} · ${fmt(iotD.rate, 1)}%` : `${fmt(sd?.onlineRate?.total, 0)} 点`}</span>} style={{ flex: 'none' }}>
      {!sd?.onlineRate ? <div className="hud-skel" style={{ height: 95 }} /> : <>
        <div className="hud-bars">{(sd.onlineRate.byKind || []).map(p => {
          const r = p.n ? p.v / p.n * 100 : 0
          return <HudBar key={p.k} name={`${PT_KIND[p.k] || p.k} ${p.v}/${p.n}`} v={r} max={100} unit="%" c={r < 93 ? 'warn' : 'ok'} />
        })}</div>
        <CaliberNote text={iotD ? "分项条仍按 monitor_points.online；总在线率读 /api/iot/overview 的排水类设备（超过 3 个采集周期无报文记离线）" : sd.onlineRate.note} style={{ marginTop: 6 }} />
      </>}
    </HudPanel>
    <HudPanel title="排水户态势（H01·H02·H03·X37）" icon="building"
      ext={<HudSeg items={[{ k: 'illegal', t: '偷排' }, { k: 'over', t: '超排' }, { k: 'permit', t: '许可' }]} value={hhTab} onChange={setHhTab} />} flex={1}>
      {!hs ? <div className="hud-skel" style={{ height: 140 }} /> : <>
        {hhTab === 'illegal' && <>
          <div className="dr2-tabs">
            {[['all', `全部 ${hs.illegalHotspots.total}`], ['quality_spike', `水质突变 ${hs.illegalHotspots.byRule.quality_spike || 0}`],
              ['cond_spike', `电导突变 ${hs.illegalHotspots.byRule.cond_spike || 0}`], ['flow_anomaly', `水量异常 ${hs.illegalHotspots.byRule.flow_anomaly || 0}`]].map(([k, t]) =>
              <span key={k} className={'dr2-tab' + (ruleFilt === k ? ' on' : '')} onClick={() => setRuleFilt(k)}>{t}</span>)}
          </div>
          <div className="drh-scroll">
            <HudAlertList items={hs.illegalHotspots.items.map(x => ({
              id: x.householdId, x, lv: x.score >= 70 ? 1 : 2,
              tag: <HudTag c={RULE_TAG_C[x.rules?.[0]] || 'red'}>{x.ruleLabels?.join('+') || '异常'}</HudTag>,
              title: `${x.name} · ${x.industry} · ${x.evidence}`,
              time: `${fmt(x.score, 0)}分`,
            }))} onItem={a => focusPoint(a.x.lng, a.x.lat, null, { ...a.x, id: a.x.householdId })} empty="暂无命中偷排规则的排水户" />
          </div>
        </>}
        {hhTab === 'over' && <>
          <HudKv cols={3} items={[
            { k: '监测户数', v: hs.overDischarge.monitoredCount, unit: '户', n: 0 },
            { k: '在线超排', v: hs.overDischarge.overCount, unit: '户', n: 0, color: 'var(--hud-danger)' },
            { k: '累计超标', v: hs.overDischarge.totalOverHours, unit: 'h', n: 0, color: 'var(--hud-warn)' },
          ]} />
          <div className="drh-scroll" style={{ marginTop: 8 }}>
            <HudAlertList items={hs.overDischarge.items.map(x => ({
              id: x.householdId, x, lv: 1,
              tag: <HudTag c="red">超排</HudTag>,
              title: `${x.name} · ${x.overFactors}`,
              time: `${x.codOverHours + x.nh3OverHours}h`,
            }))} onItem={a => focusPoint(a.x.lng, a.x.lat, null, { ...a.x, id: a.x.householdId })} empty="当前无在线超排排水户" />
          </div>
        </>}
        {hhTab === 'permit' && <>
          <div className="drh-bar" style={{ marginBottom: 6 }}>
            <HudTag c="green">有效 {hs.permit.valid || 0}</HudTag>
            <HudTag c="yellow">临期 {hs.permit.expiring || 0}</HudTag>
            <HudTag c="red">过期 {hs.permit.expired || 0}</HudTag>
            <HudTag c="orange">未办 {hs.permit.unlicensed || 0}</HudTag>
          </div>
          <div className="drh-scroll">
            <HudAlertList items={hs.permit.due30List.map(x => ({
              id: x.id, x, lv: x.permit === '过期' ? 1 : 2,
              tag: permitTag(x.permit),
              title: `${x.name} · ${x.industry} · 日排 ${fmt(x.dailyFlow, 0)}m³/d`,
              time: x.permit === '未办' ? '待办' : `${x.daysLeft}天`,
            }))} onItem={a => focusPoint(a.x.lng, a.x.lat, null, a.x)} empty="暂无临期或异常许可排水户" />
          </div>
        </>}
        <HudDeepLink to="/biz/archive/household">排水户许可与研判 · 去业务系统办理</HudDeepLink>
      </>}
    </HudPanel>
  </>

  const right = <>
    <HudPanel title="降雨过程（近72小时）" icon="cloudRain" ext={<span>{rain.data?.stations ?? '--'} 站 · 累计 <b className="num t-ok">{fmt(rain.data?.series?.at(-1)?.cum, 1)}</b> mm</span>} style={{ flex: 'none', height: 210 }}>
      {rainO ? <HudChart option={rainO} /> : rain.data ? <div className="hud-empty">暂无降雨数据</div> : <div className="hud-skel" style={{ flex: 1 }} />}
    </HudPanel>
    <HudPanel title={rankTab === 'full' ? '片区充满度排行' : '片区高风险管段排行'} icon="chart"
      ext={<><HudSeg items={[{ k: 'full', t: '充满度' }, { k: 'risk', t: '高风险' }]} value={rankTab} onChange={setRankTab} />
        <span className="hud-chip" onClick={() => go('/drainage/network')}>管网 <Icon n="arrowRight" s={12} /></span></>} flex={1}>
      <HudRankBar items={topZones} unit={rankTab === 'full' ? '%' : '段'} n={0} limit={7}
        onItem={x => {
          const z = x.z || (zones.data || []).find(zz => zz.id === x.id)
          focusPoint(z?.lng ?? x.lng, z?.lat ?? x.lat, z, null)
        }} empty="暂无片区数据" />
    </HudPanel>
    <HudPanel title="监测超限与溢流告警" icon="alert"
      ext={<><HudTag c="orange">溢流中 {sd?.overflows?.activeCount ?? 0}</HudTag><HudTag c="red">{over.data?.total ?? '--'} 点超限</HudTag></>} flex={1.1}>
      <div className="drh-scroll"><HudAlertList items={overItems} empty="当前无超限监测点" /></div>
      {over.data && over.data.total > OVER_SIZE && <MiniPager page={op} size={OVER_SIZE} total={over.data.total} onChange={setOp} />}
      <HudDeepLink to="/biz/work/alarms">预警处置 · 去业务系统办理</HudDeepLink>
    </HudPanel>
  </>

  if (stageMode === '3d') return <div style={{ position: 'fixed', top: 122, left: 16, right: 16, bottom: 68, zIndex: 32, display: 'flex', minHeight: 0, minWidth: 0, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)' }}>
    <Suspense fallback={<div className="loading">地下管网三维剖面加载中…</div>}><UndergroundNet3D lines={geo?.lines} manholes={mhList} colorMode={netMode} onBack={() => { clearMapState(); setStageMode('map') }} /></Suspense>
  </div>

  return <HudStage bg={mapView}>
    <ChainBreadcrumb upstreamTo="/drainage/network" downstreamTo="/wwtp/twin" upstreamLabel="排水管网" downstreamLabel="污水厂孪生" style={{ position: 'absolute', zIndex: 60, top: 8, left: 18 }} />
    <P5BPanel domain="drainage" topic="household" title="排水户态势 · 清掏 / 核定 / 信用" />
    <HudCols left={left} right={right} />
    <div className="drh-mid">
      <HudKpis>
        <HudKpi k="排水管网" icon="pipe" v={segLen || null} n={0} unit="km" sub={`${fmt(sumN(o?.segments), 0)} 段 · ${o?.zones ?? '--'} 片区`} />
        <HudKpi k="泵站调蓄(3D)" icon="pump" v={o ? sumN(o.pumps) : null} n={0} unit="座" sub={`运行 ${pumpN('running')} · 故障 ${pumpN('fault')}`} glow={pumpN('fault') ? 'danger' : undefined} />
        <HudKpi k="CSO 溢流 / 混接" icon="drop" v={sd?.overflows?.total ?? null} n={0} unit="个" sub={`溢流中 ${sd?.overflows?.activeCount ?? 0} · 风险 ${sd?.overflows?.riskCount ?? 0}`} glow={sd?.overflows?.activeCount ? 'danger' : undefined} />
        <HudKpi k="排水户态势" icon="building" v={o?.households} n={0} unit="户" sub={`偷排热点 ${hs?.illegalHotspots?.total ?? '--'} · 异常许可 ${fmt(o?.permitBad, 0)}`} glow={hs?.illegalHotspots?.total ? 'warn' : undefined} />
        <HudKpi k="监测点在线率" kind="gauge" v={ptRate} pct={ptRate} unit="%" ringColor="var(--hud-ok)" sub={`超限 ${o?.pointsOver ?? '--'} 点 · 泵组故障 ${fmt(o?.pumpDevFault, 0)}`} />
      </HudKpis>
      <PipelineBalance balance={balance.data} loading={balance.loading} error={balance.error} zoneCount={o?.zones} pumps={sd?.pumps3d} trunkLoad={sd?.fullness?.avg != null ? sd.fullness.avg * 100 : null} />
      <div className="drh-row">
        <div className="drh-float">
          <button type="button" className="hud-btn" style={{ pointerEvents: 'auto' }} onClick={() => { clearMapState(); setStageMode('3d') }}>🕳️ 地下管网 3D 透视</button>
          <div className="row"><span className="t-muted">管网着色</span><HudSeg items={[{ k: 'kind', t: '按类型' }, { k: 'fullness', t: '充满度/风险' }]} value={netMode} onChange={setNetMode} /></div>
          <div className="row">{[['net', '连贯管网'], ['pump3d', '泵站3D'], ['overflow', '溢流点'], ['hhPermit', '排水户(许可)'], ['hhHot', '偷排热点'], ['zones', '片区态势']].map(([k, n]) =>
            <label key={k} className="drh-chk"><input type="checkbox" checked={layers[k]} onChange={e => setLayers(s => ({ ...s, [k]: e.target.checked }))} />{n}</label>)}</div>
        </div>
        <div className="drh-float">
          <div className="row"><span className="t-muted">农污站</span>{['running', 'offline', 'fault'].map(k => <span key={k} className="drh-lg"><i className="dot" style={{ background: STATUS_COLOR[k] }} />{RURAL_STATUS[k]} <b className="num">{ruralN(k)}</b></span>)}</div>
          <div className="row"><span className="t-muted">泵站　</span>{['running', 'standby', 'fault'].map(k => <span key={k} className="drh-lg"><i className="dot" style={{ background: STATUS_COLOR[k] }} />{PUMP_STATUS[k]} <b className="num">{pumpN(k)}</b></span>)}</div>
        </div>
      </div>
    </div>
    <div className="drh-bl drh-float">
      <div className="row"><span className="t-muted">排水户许可</span>{Object.entries(PERMIT_COLOR).map(([k, c]) => <span key={k} className="drh-lg"><i className="dot" style={{ background: c }} />{k}</span>)}
        <span className="drh-lg"><i className="dot" style={{ background: '#ff4d4f', border: '1.5px solid #fff' }} />偷排热点</span></div>
      <div className="row"><span className="drh-lg"><i style={{ background: '#ffb547' }} />污水</span><span className="drh-lg"><i style={{ background: '#2fb4ff' }} />雨水</span>
        <span className="drh-lg"><i className="dot" style={{ background: '#b37feb' }} />调蓄3D</span><span className="drh-lg"><i className="dot" style={{ background: '#ff4d4f' }} />溢流CSO</span></div>
    </div>
    {zone && <div className="hud-map-popup drh-pop">
      <div className="drh-pop-h"><span>{zone.name} <span className="t-muted" style={{ fontSize: 12, fontWeight: 400 }}>{zone.district}</span></span>
        <span className="drh-x" onClick={() => setZone(null)} title="关闭"><Icon n="x" s={14} /></span></div>
      <HudKv cols={3} items={[
        { k: '管网', v: zone.lengthKm, unit: 'km', n: 1 },
        { k: '高风险', v: zone.highRisk, unit: '段', n: 0, color: 'var(--hud-orange)' },
        { k: '平均风险', v: zone.avgRisk, n: 1, color: riskColor(zone.avgRisk + 15) },
        { k: '排水户', v: zone.households, unit: '户', n: 0 },
        { k: '泵站', v: zone.pumps, unit: '座', n: 0 },
        { k: '排口', v: zone.outfalls, unit: '个', n: 0 },
      ]} />
      <HudDeepLink to="/biz/archive/household" params={{ zoneId: zone.id }}>排水户档案 · 去业务系统办理</HudDeepLink>
    </div>}
    {hhPop && <div className="hud-map-popup drh-pop">
      <div className="drh-pop-h"><span>{hhPop.name}</span>
        <span className="drh-x" onClick={() => setHhPop(null)} title="关闭"><Icon n="x" s={14} /></span></div>
      <div className="drh-bar" style={{ marginBottom: 4 }}>
        <span className="t-muted">{hhPop.industry} · {hhPop.level || '排水户'}</span>
        {hhPop.permit && permitTag(hhPop.permit)}
        {(hhPop.ruleLabels || []).map(lbl => <HudTag key={lbl} c="red">{lbl}</HudTag>)}
      </div>
      {hhPop.evidence && <div className="drh-hint" style={{ color: 'var(--hud-t1)' }}>命中依据：{hhPop.evidence}</div>}
      <HudKv cols={3} items={[
        { k: 'COD', v: hhPop.cod, unit: 'mg/L', n: 0 },
        { k: '电导率', v: hhPop.conductivity, unit: 'μS/cm', n: 0 },
        { k: '瞬时排水', v: hhPop.flow ?? hhPop.dailyFlow, unit: hhPop.flow != null ? 'm³/h' : 'm³/d', n: 1 },
      ]} />
      <HudDeepLink to="/biz/archive/household" params={{ id: hhPop.id }}>排水户档案与核查 · 去业务系统办理</HudDeepLink>
    </div>}
  </HudStage>
}
