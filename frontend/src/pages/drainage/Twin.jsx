import P5BPanel from './P5BPanel'
import ChainBreadcrumb from '../../components/hud/ChainBreadcrumb'
import { useChainFocus } from '../../components/waterchain/useChainFocus'
// 排水孪生总览（T23 A 范式 + T25 第 2b 批 + T28-54）：
// 三维管网运行态势 + 排水户态势卡 + 悬浮 HUD 通透布局与 6 档暴雨情景隔离推演
import React, { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { fmt } from '../../components/ui'
import { HudStage, HudCols, HudPanel, HudKpis, HudKpi, HudKv, HudBar, HudRankBar, HudAlertList, HudChart, HudTag, HudSeg, HudDeepLink, Icon, deepLink } from '../../components/hud'
import { useApi, http } from '../../api'
import { dapi } from './api'
import { useManholes, MANHOLE_MIN_Z } from './geo3d'
import { fetchIotOnline, iotPick } from '../../lib/iotOnline'
import { MiniPager, riskColor, PT_KIND, PUMP_STATUS, RURAL_STATUS, STATUS_COLOR, PERMIT_COLOR, CaliberNote, permitTag, grad, tsLabel } from './common'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { useStormSim } from '../../components/twin3d/stormSim'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import PipelineBalance from './pro/PipelineBalance'
import { addLineLayer, addPointLayer, addExtrusionLayer, startFlow, bindInteraction, linesToFC, setData, setVisible, fc, pointFeature, circlePolygon, escapeHtml, EMPTY_FC, NET_COLOR } from '../../components/map3d/layers'
import { DrainageRuleMonitor, DrainageSourcePanel, exportDrainageCsv, csvNum, csvTime, hasRuleAnomaly, drainageSourceLabel } from './twin-t29/DrainageDataPanels'
import './drainage.css'
import './drainage-hud.css'

const OVER_SIZE = 6
const COL_WIDTH = 376
const minDiaOf = z => z < 11.5 ? 1200 : z < 12.5 ? 800 : z < 13.5 ? 400 : 0
const fullColor = f => f > 0.85 ? '#ff4d4f' : f > 0.7 ? '#ff8a3d' : f >= 0.4 ? '#ffc53d' : '#2ee6a6'
const pump3dColor = p => p.kind === 'storage' ? '#b37feb' : p.status === 'fault' ? '#ff4d4f' : p.status === 'standby' ? '#7a9ab8' : '#2ee6a6'
const nullableCount = (value, meta) => value == null || meta?.source === 'missing' ? '缺测' : fmt(value, 0)
const UndergroundNet3D = lazy(() => import('./net3d/UndergroundNet3D'))
const DEFAULT_NET_VP = { w: 120.52, s: 31.23, e: 120.76, n: 31.38, z: 13 }

const STORM_TIERS = [
  { key: 'clear', label: '晴天基准', rainMmH: 0, durationH: 0, preset: 'clear' },
  { key: 'light', label: '小雨', rainMmH: 8, durationH: 1.0 },
  { key: 'moderate', label: '中雨', rainMmH: 18, durationH: 1.5, preset: 'moderate' },
  { key: 'heavyRain', label: '大雨', rainMmH: 35, durationH: 2.5 },
  { key: 'heavy', label: '大暴雨', rainMmH: 50, durationH: 3.0, preset: 'heavy' },
  { key: 'extreme', label: '特大暴雨', rainMmH: 90, durationH: 4.5, preset: 'extreme' },
]

const RISK_LABEL = { normal: '正常', warn: '警戒', high: '高满管', critical: '满管溢流' }
const RISK_COLOR = { normal: 'green', warn: 'yellow', high: 'orange', critical: 'red' }

function activeStormTier(state) {
  const rain = Number(state?.rainMmH) || 0
  if (rain <= 0 && !state?.playing && (!state?.durationH || state.durationH <= 0)) return STORM_TIERS[0]
  if (rain >= 70) return STORM_TIERS[5]
  if (rain >= 45) return STORM_TIERS[4]
  if (rain >= 25) return STORM_TIERS[3]
  if (rain >= 14) return STORM_TIERS[2]
  if (rain > 0) return STORM_TIERS[1]
  return STORM_TIERS[0]
}

function StormSimLinkageCard({ storm }) {
  const { state, hydraulics, setPreset, setParams, togglePlay } = storm
  const tier = activeStormTier(state)
  const active = Boolean(state.playing || state.rainMmH > 0 || state.durationH > 0 || (state.preset && state.preset !== 'clear'))
  const pipePct = Math.round((hydraulics?.pipe?.fillRatio || 0) * 100)
  const pumpPct = Math.round((hydraulics?.pump?.activePumpRatio || 0) * 100)
  const boostPct = Math.round(hydraulics?.dispatch?.plantLoadBoostPct || 0)
  const transferOn = Boolean(hydraulics?.dispatch?.transferActive)
  const risk = hydraulics?.pipe?.surchargeRisk || 'normal'
  const pickTier = item => (item.preset ? setPreset(item.preset) : setParams({ rainMmH: item.rainMmH, durationH: item.durationH }))

  return <section aria-label="本地暴雨情景推演（非实测/非远控）" style={{
    flex: 'none', borderRadius: 10, padding: '8px 10px',
    border: active ? '1px dashed rgba(251, 191, 36, 0.56)' : '1px dashed rgba(148, 195, 240, 0.28)',
    background: active ? 'linear-gradient(145deg, rgba(18, 38, 68, 0.9), rgba(58, 36, 12, 0.44))' : 'rgba(10, 24, 46, 0.78)',
    backdropFilter: 'blur(14px)', display: 'flex', flexDirection: 'column', gap: 6,
  }}>
    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
      <span style={{ fontSize: 12, fontWeight: 600, color: '#fde68a', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
        本地暴雨情景推演（非实测/非远控）
      </span>
      <div style={{ display: 'flex', alignItems: 'center', gap: 4, flex: 'none' }}>
        <HudTag c={active ? 'amber' : 'gray'}>{active ? `${tier.label} · ${Math.round(state.rainMmH)}mm/h` : '待机'}</HudTag>
        <button type="button" className="hud-btn ghost sm" style={{ height: 22, padding: '0 7px', fontSize: 11 }} onClick={togglePlay} aria-pressed={state.playing}>
          {state.playing ? '暂停' : '演进'}
        </button>
      </div>
    </div>
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(6, minmax(0, 1fr))', gap: 4 }} role="group" aria-label="6 档暴雨情景切换">
      {STORM_TIERS.map(item => {
        const on = tier.key === item.key && (item.key !== 'clear' || !active)
        return <button key={item.key} type="button" onClick={() => pickTier(item)} aria-pressed={on} style={{
          height: 23, padding: '0 2px', borderRadius: 5, fontSize: 11, cursor: 'pointer', whiteSpace: 'nowrap',
          border: on ? '1px solid rgba(251, 191, 36, 0.7)' : '1px solid rgba(148, 195, 240, 0.18)',
          background: on ? 'rgba(217, 119, 6, 0.34)' : 'rgba(15, 34, 62, 0.68)',
          color: on ? '#fef3c7' : '#b7cde3',
        }}>{item.label}</button>
      })}
    </div>
    {active && <>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: '5px 10px', padding: '6px 8px', borderRadius: 7, background: 'rgba(4, 14, 28, 0.68)', border: '1px solid rgba(251, 191, 36, 0.2)' }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', fontSize: 11.5 }}>
          <span style={{ color: '#9ab4cf' }}>厂进水增幅</span>
          <b className="num" style={{ color: boostPct >= 25 ? '#fb923c' : '#7dd3fc' }}>+{boostPct}%</b>
        </div>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', fontSize: 11.5 }}>
          <span style={{ color: '#9ab4cf' }}>管网充盈度</span>
          <b className="num" style={{ color: risk === 'critical' || risk === 'high' ? '#f87171' : '#34d399' }}>
            {pipePct}% <small style={{ fontWeight: 400, fontSize: 10 }}>({RISK_LABEL[risk]})</small>
          </b>
        </div>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', fontSize: 11.5 }}>
          <span style={{ color: '#9ab4cf' }}>建议开泵</span>
          <b className="num" style={{ color: '#5eead4' }}>{pumpPct}% <small style={{ fontWeight: 400, fontSize: 10, color: '#9ab4cf' }}>+{hydraulics.pump.wetwellRiseM.toFixed(1)}m</small></b>
        </div>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', fontSize: 11.5 }}>
          <span style={{ color: '#9ab4cf' }}>跨厂调水态势</span>
          <HudTag c={transferOn ? 'orange' : RISK_COLOR[risk] === 'green' ? 'cyan' : 'yellow'}>{transferOn ? '已激活·跨厂分流' : '待命'}</HudTag>
        </div>
      </div>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', fontSize: 10.5, color: '#d6be8a', gap: 6 }}>
        <span>独立推演（历时 {state.durationH.toFixed(1)}h）· 与真实库监测/预案口径严格隔离</span>
        <button type="button" className="hud-btn ghost sm" style={{ height: 20, padding: '0 6px', fontSize: 10.5 }} onClick={() => setPreset('clear')}>复位</button>
      </div>
    </>}
  </section>
}

function TwinMapView({ onState, onViewport, ctlRight = 396 }) {
  const m = useMap3D({ zoom: 10.2, onViewport })
  useEffect(() => { onState(m) }, [m.map, m.ml, m.ready, m.lowEnd, m.mode, onState])
  return <Map3D m={m} right={ctlRight} bottom={84} className="drh-safe-map" />
}

export default function Twin() {
  const [stageMode, setStageMode] = useState('map')
  const [mapState, setMapState] = useState(null)
  const [viewport, setViewport] = useState(null)
  const [panelsOpen, setPanelsOpen] = useState(true)
  const onState = useCallback(next => setMapState(next), [])
  const m = stageMode === 'map' ? (mapState || { lowEnd: false, fitPoints() {}, flyTo() {} }) : { lowEnd: false, fitPoints() {}, flyTo() {} }
  return <TwinContent stageMode={stageMode} setStageMode={setStageMode} panelsOpen={panelsOpen} setPanelsOpen={setPanelsOpen} clearMapState={() => setMapState(null)} m={m} viewport={viewport} mapView={stageMode === 'map' ? <TwinMapView onState={onState} onViewport={setViewport} ctlRight={panelsOpen ? COL_WIDTH + 18 : 24} /> : null} />
}

function TwinContent({ stageMode, setStageMode, panelsOpen, setPanelsOpen, clearMapState, m, viewport, mapView }) {
  const go = useNavigate()
  const focus = useChainFocus()
  const storm = useStormSim()
  const ov = useApi(() => dapi.overview(), [])
  const sit = useApi(() => dapi.twinSituation(), [])
  const balance = useApi(() => dapi.dispatchBalance(), [])
  // 监测点在线率统一读 /iot/overview 的排水类设备；无数据时回退 twinSituation 原口径
  const iotD = iotPick(useApi(() => fetchIotOnline(), []).data, 'drainage')
  const zones = useApi(() => dapi.zonesAgg(), [])
  const rain = useApi(() => dapi.rainSeries(72), [])
  const netAnalysis = useApi(() => dapi.netAnalysis(), [])
  const waterlog = useApi(() => dapi.floodWaterlog(), [])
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
  const [rankView, setRankView] = useState('bar') // bar | table
  const [alarmTab, setAlarmTab] = useState('over') // over | level | overflow
  const [anomalyOnly, setAnomalyOnly] = useState(false)
  const [zoneFilterId, setZoneFilterId] = useState('')
  const [layers, setLayers] = useState({ net: true, pump3d: true, overflow: true, hhPermit: false, hhHot: false, zones: false })
  const [layersOpen, setLayersOpen] = useState(false)
  const [balanceOpen, setBalanceOpen] = useState(false)
  const [zone, setZone] = useState(null)
  const [hhPop, setHhPop] = useState(null)
  const appliedFocus = useRef('')
  const fittedZonesRef = useRef(false)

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
  useEffect(() => {
    if (stageMode === '3d' && viewport) {
      loadGeo(viewport)
      loadMh({ ...viewport, z: Math.max(viewport.z || 0, MANHOLE_MIN_Z) })
      return
    }
    const vp = stageMode === '3d' ? DEFAULT_NET_VP : viewport
    if (!vp) return
    loadGeo(vp)
    if (stageMode === '3d') loadMh({ ...vp, z: Math.max(vp.z || 0, MANHOLE_MIN_Z) })
  }, [stageMode, viewport, loadGeo, loadMh])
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

  const selectedZone = useMemo(
    () => (zones.data || []).find(z => String(z.id) === String(zoneFilterId)) || null,
    [zones.data, zoneFilterId]
  )
  const zoneFullnessMap = useMemo(
    () => new Map((sit.data?.fullness?.zones || []).map(z => [String(z.zoneId), z])),
    [sit.data?.fullness?.zones]
  )
  const isPumpAnomaly = useCallback(
    p => p?.status === 'fault'
      || (p?.fillRate != null && Number(p.fillRate) >= 80)
      || (p?.alert != null && p?.level != null && Number(p.level) >= Number(p.alert)),
    []
  )
  const isZoneAnomaly = useCallback(z => {
    const f = zoneFullnessMap.get(String(z.id))?.fullness
    return (f != null && f >= 0.7) || (z.highRisk != null && z.highRisk > 0) || (z.avgRisk != null && z.avgRisk >= 70)
  }, [zoneFullnessMap])

  const filteredZones = useMemo(() => {
    const list = zones.data || []
    return list.filter(z => {
      if (zoneFilterId && String(z.id) !== String(zoneFilterId)) return false
      if (anomalyOnly && !isZoneAnomaly(z)) return false
      return true
    })
  }, [zones.data, zoneFilterId, anomalyOnly, isZoneAnomaly])

  const filteredPumps3d = useMemo(() => {
    const list = sit.data?.pumps3d || []
    return list.filter(p => {
      if (selectedZone?.plantId != null && p.plantId != null && String(p.plantId) !== String(selectedZone.plantId)) return false
      if (anomalyOnly && !isPumpAnomaly(p)) return false
      return true
    })
  }, [sit.data?.pumps3d, selectedZone, anomalyOnly, isPumpAnomaly])

  const filteredOverflows = useMemo(() => {
    const list = sit.data?.overflows?.items || []
    return list.filter(o => {
      if (anomalyOnly && !o.active && !o.dryFlow) return false
      return true
    })
  }, [sit.data?.overflows?.items, anomalyOnly])

  useEffect(() => {
    if (!ready || !map || !landmarkRef.current) return
    const pumps = layers.pump3d ? filteredPumps3d.filter(p => p.lng && p.lat).map(p => ({ ...p, kind: 'pump', state: p.status, color: pump3dColor(p) })) : []
    const hotspots = layers.hhHot ? (hhSit.data?.illegalHotspots?.items || []).filter(x => x.lng && x.lat && (!selectedZone?.plantId || x.plantId == null || String(x.plantId) === String(selectedZone.plantId))).map(x => ({ ...x, kind: 'beacon', state: 'alert', name: x.name || '偷排热点' })) : []
    landmarkRef.current.update([...pumps, ...hotspots])
  }, [ready, map, filteredPumps3d, hhSit.data, layers.pump3d, layers.hhHot, selectedZone])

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

  // 三维泵站柱 + CSO 溢流点更新（联动异常/片区筛选）
  useEffect(() => {
    if (!ready || !map || !sit.data) return
    const ps = filteredPumps3d.filter(p => p.lng && p.lat)
    setData(map, 'pumps-3d', fc(ps.map(p => circlePolygon(p.lng, p.lat, p.kind === 'storage' ? 95 : 70, {
      id: p.id, code: p.code, name: p.name, kind: p.kind, status: p.status,
      level: p.level, alert: p.alert, fillRate: p.fillRate, pumpCount: p.pumpCount, runningPumps: p.runningPumps,
      h: p.height, c: pump3dColor(p),
    }))))
    const ovs = filteredOverflows.filter(o => o.lng && o.lat)
    setData(map, 'cso-overflow', fc(ovs.map(o => pointFeature(o.lng, o.lat, {
      id: o.id, code: o.code, river: o.river, active: o.active, dryFlow: o.dryFlow,
      dur: o.durationMin, vol: o.volumeM3,
      c: o.active ? '#ff4d4f' : o.dryFlow ? '#ffc53d' : '#ff8a3d',
      r: o.active ? 7.5 : 4.5,
    }))))
  }, [ready, map, sit.data, filteredPumps3d, filteredOverflows])

  // 片区态势气泡更新（支持按充满度或高风险着色，并与快捷筛选联动）
  useEffect(() => {
    if (!ready || !map || !zones.data) return
    const maxL = Math.max(...zones.data.map(z => z.lengthKm), 1)
    setData(map, 'zones', fc(filteredZones.map(z => {
      const f = zoneFullnessMap.get(String(z.id))?.fullness ?? 0.35
      return pointFeature(z.lng, z.lat, {
        id: z.id,
        color: rankTab === 'full' ? fullColor(f) : riskColor(z.avgRisk + 15),
        r: (zoneFilterId && String(z.id) === String(zoneFilterId) ? 14 : 9) + 18 * Math.sqrt(z.lengthKm / maxL),
      })
    })))
    if (!fittedZonesRef.current && zones.data.length > 0) {
      fittedZonesRef.current = true
      m.fitPoints(zones.data.map(z => [z.lng, z.lat]))
    }
    // eslint-disable-next-line
  }, [ready, map, zones.data, filteredZones, zoneFullnessMap, rankTab, zoneFilterId])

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
  const observations = Array.isArray(hs?.observations) ? hs.observations : null
  const illegalHotspots = hs?.illegalHotspots
  const illegalItems = Array.isArray(illegalHotspots?.items) ? illegalHotspots.items : []
  const overDischarge = hs?.overDischarge
  const overList = Array.isArray(overDischarge?.items) ? overDischarge.items : []
  const permit = hs?.permit
  const permitList = Array.isArray(permit?.due30List) ? permit.due30List : []
  const observationCount = observations?.length || null
  const sumN = a => (a || []).reduce((x, y) => x + y.n, 0)
  const segLen = (o?.segments || []).reduce((x, y) => x + y.v, 0)
  const ptRate = iotD ? iotD.rate : sd?.onlineRate?.rate ?? null
  const pumpN = k => o?.pumpStatus?.find(x => x.k === k)?.n || 0
  const ruralN = k => o?.rural?.find(x => x.k === k)?.n || 0

  const rainO = useMemo(() => {
    const s = rain.data?.series; if (!Array.isArray(s) || !s.length) return null
    return {
      animation: false,
      grid: { left: 40, right: 58, top: 36, bottom: 24 }, tooltip: { trigger: 'axis' },
      legend: { top: 2, left: 8, right: 8, itemGap: 10, itemWidth: 10, itemHeight: 7, textStyle: { color: '#9cc9f0', fontSize: 10 } },
      xAxis: { type: 'category', data: s.map(x => tsLabel(x.ts)), axisLabel: { fontSize: 10 } },
      yAxis: [{ type: 'value', name: 'mm/h', nameGap: 10, nameTextStyle: { fontSize: 10 } }, { type: 'value', name: 'mm', nameGap: 24, nameLocation: 'end', nameTextStyle: { fontSize: 10 }, splitLine: { show: false } }],
      series: [
        { name: '面均雨强', type: 'bar', data: s.map(x => x.avg), barMaxWidth: 6, itemStyle: { color: grad('#38bdf8', 'rgba(56,189,248,.2)') } },
        { name: '最大站雨强', type: 'line', data: s.map(x => x.max), showSymbol: false, lineStyle: { width: 1, color: '#fbbf24' } },
        { name: '累计', type: 'line', yAxisIndex: 1, data: s.map(x => x.cum), showSymbol: false, smooth: true, lineStyle: { color: '#34d399' }, areaStyle: { color: grad('rgba(52,211,153,.25)', 'rgba(52,211,153,0)') } },
      ],
    }
  }, [rain.data])

  const zoneTableRows = useMemo(() => {
    const base = filteredZones.length ? filteredZones : []
    const rows = base.map(z => {
      const fz = zoneFullnessMap.get(String(z.id))
      const fullnessPct = fz?.fullness != null && Number.isFinite(Number(fz.fullness)) ? Number(fz.fullness) * 100 : null
      return {
        id: z.id,
        plantId: z.plantId ?? fz?.plantId,
        code: z.code,
        name: z.name,
        district: z.district,
        plant: fz?.plant || null,
        lengthKm: z.lengthKm,
        fullnessPct,
        highRisk: z.highRisk,
        avgRisk: z.avgRisk,
        avgDiamMm: fz?.avgDiamMm ?? null,
        households: z.households,
        pumps: z.pumps,
        outfalls: z.outfalls,
        lng: z.lng,
        lat: z.lat,
        source: fz?.source ?? 'missing',
        asOf: fz?.asOf ?? null,
        raw: z,
      }
    })
    return rows.sort((a, b) => {
      if (rankTab === 'full') {
        if (a.fullnessPct == null && b.fullnessPct == null) return (b.highRisk ?? -1) - (a.highRisk ?? -1)
        if (a.fullnessPct == null) return 1
        if (b.fullnessPct == null) return -1
        return b.fullnessPct - a.fullnessPct
      }
      return (b.highRisk ?? -1) - (a.highRisk ?? -1)
    })
  }, [filteredZones, zoneFullnessMap, rankTab])

  const topZones = useMemo(() => {
    if (rankTab === 'full') {
      if (zoneTableRows.length) {
        const measured = zoneTableRows.filter(r => r.fullnessPct != null)
        if (measured.length) {
          return measured.slice(0, 7).map(r => ({
            id: r.id, name: r.name, v: +r.fullnessPct.toFixed(0),
            c: r.fullnessPct > 85 ? 'danger' : r.fullnessPct > 70 ? 'warn' : 'ok',
            lng: r.lng, lat: r.lat, z: r.raw,
          }))
        }
      }
      if (sd?.fullness?.zones) {
        return sd.fullness.zones
          .filter(z => z.fullness != null && (!zoneFilterId || String(z.zoneId) === String(zoneFilterId)) && (!anomalyOnly || z.fullness >= 0.7))
          .slice(0, 7)
          .map(z => ({ id: z.zoneId, name: z.zoneName, v: +(z.fullness * 100).toFixed(0), c: z.fullness > 0.85 ? 'danger' : z.fullness > 0.7 ? 'warn' : 'ok', lng: z.lng, lat: z.lat }))
      }
      return []
    }
    return zoneTableRows.slice(0, 7).map(r => ({
      id: r.id, name: r.name, v: r.highRisk,
      c: (r.highRisk != null && r.highRisk > 0) ? 'danger' : 'ok',
      lng: r.lng, lat: r.lat, z: r.raw,
    }))
  }, [rankTab, zoneTableRows, sd, zoneFilterId, anomalyOnly])

  const focusPoint = (lng, lat, zObj, hhObj) => {
    if (zObj) { setHhPop(null); setZone(zObj) }
    if (hhObj) { setZone(null); setHhPop(hhObj) }
    if (lng && lat) m.flyTo([lng, lat], Math.max(map ? map.getZoom() : 13, 13.5))
  }

  const applyZoneFilter = useCallback(nextId => {
    setZoneFilterId(nextId)
    if (!nextId) {
      if (zones.data?.length && m.fitPoints) m.fitPoints(zones.data.map(z => [z.lng, z.lat]))
      return
    }
    const target = (zones.data || []).find(z => String(z.id) === String(nextId))
    if (target?.lng && target?.lat) {
      setLayers(prev => (prev.zones ? prev : { ...prev, zones: true }))
      m.flyTo([target.lng, target.lat], Math.max(map ? map.getZoom() : 13, 13.5))
    }
  }, [zones.data, m, map])

  const activePlantId = selectedZone?.plantId ?? zone?.plantId ?? hhPop?.plantId

  const filteredObservations = useMemo(() => {
    if (!observations) return []
    return observations.filter(item => {
      if (selectedZone?.plantId != null && item?.plantId != null && String(item.plantId) !== String(selectedZone.plantId)) return false
      if (anomalyOnly && !hasRuleAnomaly(item)) return false
      return true
    })
  }, [observations, selectedZone, anomalyOnly])

  const filteredIllegalItems = useMemo(() => illegalItems.filter(x => {
    if (selectedZone?.plantId != null && x.plantId != null && String(x.plantId) !== String(selectedZone.plantId)) return false
    if (anomalyOnly && !(Array.isArray(x.rules) && x.rules.length > 0) && !(x.score != null && Number(x.score) > 0)) return false
    return true
  }), [illegalItems, selectedZone, anomalyOnly])

  const filteredOverListHH = useMemo(() => overList.filter(x => {
    if (selectedZone?.plantId != null && x.plantId != null && String(x.plantId) !== String(selectedZone.plantId)) return false
    return true
  }), [overList, selectedZone])

  const filteredPermitList = useMemo(() => permitList.filter(x => {
    if (selectedZone?.plantId != null && x.plantId != null && String(x.plantId) !== String(selectedZone.plantId)) return false
    if (anomalyOnly && x.permit !== '过期' && x.permit !== '未办') return false
    return true
  }), [permitList, selectedZone, anomalyOnly])

  const filteredOverList = useMemo(() => {
    if (!over.data?.list) return null
    return over.data.list.filter(p => {
      if (selectedZone?.plantId != null && p.plantId != null && String(p.plantId) !== String(selectedZone.plantId)) return false
      return true
    })
  }, [over.data?.list, selectedZone])

  const overItems = filteredOverList ? filteredOverList.map(p => ({
    id: p.id, lv: p.kind === 'gas' ? 1 : p.kind === 'quality' ? 2 : 3,
    plantId: p.plantId, kw: p.name || p.code,
    tag: <HudTag c={p.kind === 'gas' ? 'red' : p.kind === 'quality' ? 'orange' : 'yellow'}>{PT_KIND[p.kind] || p.kind}</HudTag>,
    title: `${p.name} · ${p.last != null ? p.last : '--'} ${p.unit || ''}（限值 ${p.limit != null ? p.limit : '--'}）`,
    time: p.last != null && p.limit ? `×${fmt(p.last / p.limit, 2)}` : '--',
  })) : null

  const overflowAlertItems = sit.data ? filteredOverflows.map(oItem => ({
    id: oItem.id, lv: oItem.active ? 1 : 2,
    plantId: oItem.plantId, kw: oItem.code || oItem.river,
    tag: <HudTag c={oItem.active ? 'red' : oItem.dryFlow ? 'yellow' : 'orange'}>{oItem.active ? '溢流中' : oItem.dryFlow ? '晴天出流' : '监控'}</HudTag>,
    title: `${oItem.code || '--'} · ${oItem.river || '--'}`,
    time: oItem.volumeM3 != null && oItem.active ? `${fmt(oItem.volumeM3, 0)}m³` : (oItem.durationMin != null && oItem.active ? `${oItem.durationMin}m` : '--'),
    oItem,
  })) : null

  const hasHouseholdExportRows = hhTab === 'illegal'
    ? (observations?.length ? filteredObservations.length > 0 : filteredIllegalItems.length > 0)
    : hhTab === 'over'
      ? filteredOverListHH.length > 0
      : filteredPermitList.length > 0

  const exportHouseholdCsv = () => {
    const stamp = new Date().toISOString().slice(0, 10)
    const ruleText = state => {
      if (state?.source === 'measured' && state?.status === '已监测') {
        return state.hit === true ? '命中' : state.hit === false ? '未命中' : '已监测'
      }
      return state?.status || '未监测'
    }
    if (hhTab === 'illegal') {
      const headers = ['排水户名称', '编码', '行业', '许可状态', 'COD(mg/L)', '电导率(μS/cm)', '瞬时流量(m³/h)', '水质突变', '电导突变', '水量异常', '异常评分', '数据来源', '采集时间']
      const rows = observations?.length
        ? filteredObservations.map(x => [
            x.name, x.code, x.industry || x.level, x.permit,
            csvNum(x.cod, 1), csvNum(x.conductivity, 0), csvNum(x.flow, 1),
            ruleText(x.ruleStates?.quality_spike), ruleText(x.ruleStates?.cond_spike), ruleText(x.ruleStates?.flow_anomaly),
            csvNum(x.score, 0), drainageSourceLabel(x.source ?? 'missing'), csvTime(x.asOf),
          ])
        : filteredIllegalItems.map(x => [
            x.name, x.code, x.industry || x.level, x.permit,
            csvNum(x.cod, 1), csvNum(x.conductivity, 0), csvNum(x.flow, 1),
            x.rules?.includes('quality_spike') ? '命中' : '--',
            x.rules?.includes('cond_spike') ? '命中' : '--',
            x.rules?.includes('flow_anomaly') ? '命中' : '--',
            csvNum(x.score, 0), drainageSourceLabel(x.source ?? 'missing'), csvTime(x.asOf),
          ])
      exportDrainageCsv(`排水户偷排与规则研判_${stamp}.csv`, headers, rows)
      return
    }
    if (hhTab === 'over') {
      const headers = ['排水户名称', '超排因子', 'COD超标(h)', '氨氮超标(h)', '累计超标(h)', '数据来源', '采集时间']
      const rows = filteredOverListHH.map(x => {
        const hasTotal = x.codOverHours != null && x.nh3OverHours != null
        return [
          x.name, x.overFactors,
          csvNum(x.codOverHours, 1), csvNum(x.nh3OverHours, 1),
          hasTotal ? csvNum(Number(x.codOverHours) + Number(x.nh3OverHours), 1) : '--',
          drainageSourceLabel(x.source ?? 'missing'), csvTime(x.asOf),
        ]
      })
      exportDrainageCsv(`排水户在线超排明细_${stamp}.csv`, headers, rows)
      return
    }
    const headers = ['排水户名称', '行业', '许可状态', '日排水量(m³/d)', '剩余天数(天)', '数据来源']
    const rows = filteredPermitList.map(x => [
      x.name, x.industry, x.permit, csvNum(x.dailyFlow, 1),
      x.permit === '未办' ? '待办' : csvNum(x.daysLeft, 0),
      drainageSourceLabel(x.source ?? 'measured'),
    ])
    exportDrainageCsv(`排水户许可异常台账_${stamp}.csv`, headers, rows)
  }

  const exportZonesCsv = () => {
    if (!zoneTableRows.length) return
    const stamp = new Date().toISOString().slice(0, 10)
    const headers = ['片区名称', '片区编码', '所属行政区', '关联厂站', '管网长度(km)', '充满度(%)', '高风险管段(段)', '平均风险分', '平均管径(mm)', '排水户(户)', '泵站(座)', '排口(个)', '数据来源', '采集时间']
    const rows = zoneTableRows.map(r => [
      r.name, r.code, r.district, r.plant,
      csvNum(r.lengthKm, 2), csvNum(r.fullnessPct, 1),
      csvNum(r.highRisk, 0), csvNum(r.avgRisk, 1), csvNum(r.avgDiamMm, 0),
      csvNum(r.households, 0), csvNum(r.pumps, 0), csvNum(r.outfalls, 0),
      drainageSourceLabel(r.source), csvTime(r.asOf),
    ])
    exportDrainageCsv(`排水片区运行与充满度_${stamp}.csv`, headers, rows)
  }

  const hasAlarmExportRows = alarmTab === 'over'
    ? Boolean(filteredOverList?.length)
    : alarmTab === 'level'
      ? filteredPumps3d.length > 0
      : filteredOverflows.length > 0

  const exportLevelAlarmCsv = () => {
    const stamp = new Date().toISOString().slice(0, 10)
    if (alarmTab === 'level') {
      const headers = ['站点名称', '站点编码', '设施类型', '运行状态', '所属厂站', '前池液位(m)', '警戒液位(m)', '充满度/负荷(%)', '运行泵数', '总泵数', '数据来源', '采集时间']
      const rows = filteredPumps3d.map(p => [
        p.name, p.code, p.kind === 'storage' ? '调蓄池' : '泵站',
        PUMP_STATUS[p.status] || p.status, p.plant,
        csvNum(p.level, 2), csvNum(p.alert, 2), csvNum(p.fillRate, 1),
        csvNum(p.runningPumps, 0), csvNum(p.pumpCount, 0),
        drainageSourceLabel(p.source ?? 'missing'), csvTime(p.asOf),
      ])
      exportDrainageCsv(`排水重点液位与调蓄监测_${stamp}.csv`, headers, rows)
      return
    }
    if (alarmTab === 'overflow') {
      const headers = ['溢流口编码', '受纳水体', '类型', '溢流状态', '晴天出流', '持续时长(min)', '溢流体积(m³)', '数据来源', '采集时间']
      const rows = filteredOverflows.map(oItem => [
        oItem.code, oItem.river, oItem.kind,
        oItem.active ? '溢流中' : '未溢流', oItem.dryFlow ? '是' : '否',
        oItem.active ? csvNum(oItem.durationMin, 0) : '--',
        oItem.active ? csvNum(oItem.volumeM3, 1) : '--',
        drainageSourceLabel(oItem.source ?? 'missing'), csvTime(oItem.asOf),
      ])
      exportDrainageCsv(`排水CSO溢流监测_${stamp}.csv`, headers, rows)
      return
    }
    const headers = ['测点名称', '测点编码', '监测类型', '实测值', '限值', '单位', '超限倍数', '目标类型', '所属厂站ID']
    const rows = (filteredOverList || []).map(p => [
      p.name, p.code, PT_KIND[p.kind] || p.kind,
      csvNum(p.last, 2), csvNum(p.limit, 2), p.unit,
      p.last != null && p.limit ? csvNum(Number(p.last) / Number(p.limit), 2) : '--',
      p.target, p.plantId != null ? String(p.plantId) : '--',
    ])
    exportDrainageCsv(`排水监测超限告警_${stamp}.csv`, headers, rows)
  }

  const left = <>
    <ChainBreadcrumb upstreamTo="/drainage/network" downstreamTo="/wwtp/twin" upstreamLabel="排水管网" downstreamLabel="污水厂孪生" />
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
    <HudPanel className="drh-online-panel" title="监测点在线率" icon="activity" ext={<span className="num">{iotD ? `物联网 ${fmt(iotD.online, 0)}/${fmt(iotD.devices, 0)} · ${fmt(iotD.rate, 1)}%` : `${fmt(sd?.onlineRate?.total, 0)} 点`}</span>} style={{ flex: 'none' }}>
      {!sd?.onlineRate ? <div className="hud-skel" style={{ height: 95 }} /> : <>
        <div className="hud-bars">{(sd.onlineRate.byKind || []).map(p => {
          const r = p.n ? p.v / p.n * 100 : 0
          return <HudBar key={p.k} name={`${PT_KIND[p.k] || p.k} ${p.v}/${p.n}`} v={r} max={100} unit="%" c={r < 93 ? 'warn' : 'ok'} />
        })}</div>
        <div className="drh-online-note"><CaliberNote text={iotD ? "分项条按 monitor_points.online；总在线率读物联网排水类设备" : sd.onlineRate.note} style={{ marginTop: 6 }} /></div>
      </>}
    </HudPanel>
    <HudPanel className="drh-household-panel" title="排水户态势监控" icon="building"
      ext={<><HudSeg items={[{ k: 'illegal', t: '偷排' }, { k: 'over', t: '超排' }, { k: 'permit', t: '许可' }]} value={hhTab} onChange={setHhTab} />
        <button type="button" className="hud-btn ghost sm" style={{ height: 22, padding: '0 7px', fontSize: 11 }} onClick={exportHouseholdCsv} disabled={!hasHouseholdExportRows} title="导出当前排水户态势 CSV（UTF-8 BOM）"><Icon n="file" s={11} />导出 CSV</button></>} flex={1}>
      {!hs ? <div className="hud-skel" style={{ height: 140 }} /> : <>
        {hhTab === 'illegal' && <>
          <div className="dr2-tabs">
            {[['all', `全部 ${nullableCount(illegalHotspots?.total, illegalHotspots)}`], ['quality_spike', `水质突变 ${nullableCount(illegalHotspots?.byRule?.quality_spike, illegalHotspots)}`],
              ['cond_spike', `电导突变 ${nullableCount(illegalHotspots?.byRule?.cond_spike, illegalHotspots)}`], ['flow_anomaly', `水量异常 ${nullableCount(illegalHotspots?.byRule?.flow_anomaly, illegalHotspots)}`]].map(([k, t]) =>
              <span key={k} className={'dr2-tab' + (ruleFilt === k ? ' on' : '')} onClick={() => setRuleFilt(k)}>{t}</span>)}
          </div>
          {observations?.length ? <DrainageRuleMonitor data={hs} onlyAnomaly={anomalyOnly} plantId={selectedZone?.plantId ? String(selectedZone.plantId) : ''} onSelect={x => focusPoint(x.lng, x.lat, null, { ...x, id: x.householdId })} /> :
            <HudAlertList items={filteredIllegalItems.map(x => ({ id: x.householdId, lv: 1, tag: <HudTag c="red">偷排</HudTag>, title: x.name || x.code || '偷排热点', time: x.score != null ? `评分 ${fmt(x.score, 0)}` : '待核查', x }))}
              onItem={a => focusPoint(a.x.lng, a.x.lat, null, { ...a.x, id: a.x.householdId })}
              act={a => <button type="button" className="hud-btn ghost sm" style={{ height: 19, padding: '0 6px', fontSize: 10 }} onClick={() => go(deepLink('/biz/work/alarms', { sector: 'drainage', plantId: a.x?.plantId, kw: a.x?.name || a.x?.code }, '/drainage/twin'))}>处置</button>}
              empty={illegalHotspots ? (anomalyOnly || zoneFilterId ? '当前筛选暂无偷排热点' : '暂无偷排热点') : '偷排数据缺测'} />}
        </>}
        {hhTab === 'over' && <>
          <HudKv cols={3} items={[
            { k: '监测户数', v: overDischarge?.monitoredCount ?? observationCount, unit: '户', n: 0 },
            { k: '在线超排', v: nullableCount(overDischarge?.overCount, overDischarge), unit: overDischarge?.overCount == null ? null : '户', n: 0, color: overDischarge?.overCount == null ? undefined : 'var(--hud-danger)' },
            { k: '累计超标', v: nullableCount(overDischarge?.totalOverHours, overDischarge), unit: overDischarge?.totalOverHours == null ? null : 'h', n: 0, color: overDischarge?.totalOverHours == null ? undefined : 'var(--hud-warn)' },
          ]} />
          <div className="drh-scroll" style={{ marginTop: 8 }}>
            <HudAlertList items={overDischarge ? filteredOverListHH.map(x => ({
              id: x.householdId, x, lv: 1,
              tag: <HudTag c="red">超排</HudTag>,
              title: `${x.name} · ${x.overFactors}`,
              time: x.codOverHours != null && x.nh3OverHours != null ? `${Number(x.codOverHours) + Number(x.nh3OverHours)}h` : '--',
            })) : null} onItem={a => focusPoint(a.x.lng, a.x.lat, null, { ...a.x, id: a.x.householdId })}
              act={a => <button type="button" className="hud-btn ghost sm" style={{ height: 19, padding: '0 6px', fontSize: 10 }} onClick={() => go(deepLink('/biz/work/alarms', { sector: 'drainage', plantId: a.x?.plantId, kw: a.x?.name }, '/drainage/twin'))}>处置</button>}
              empty={overDischarge ? '当前无在线超排排水户' : '超排数据缺测'} />
          </div>
        </>}
        {hhTab === 'permit' && <>
          <div className="drh-bar" style={{ marginBottom: 6 }}>
            <HudTag c="green">有效 {permit?.valid ?? '缺测'}</HudTag>
            <HudTag c="yellow">临期 {permit?.expiring ?? '缺测'}</HudTag>
            <HudTag c="red">过期 {permit?.expired ?? '缺测'}</HudTag>
            <HudTag c="orange">未办 {permit?.unlicensed ?? '缺测'}</HudTag>
          </div>
          <div className="drh-scroll">
            <HudAlertList items={permit ? filteredPermitList.map(x => ({
              id: x.id, x, lv: x.permit === '过期' ? 1 : 2,
              tag: permitTag(x.permit),
              title: `${x.name} · ${x.industry} · 日排 ${fmt(x.dailyFlow, 0)}m³/d`,
              time: x.permit === '未办' ? '待办' : `${x.daysLeft}天`,
            })) : null} onItem={a => focusPoint(a.x.lng, a.x.lat, null, a.x)}
              act={a => <button type="button" className="hud-btn ghost sm" style={{ height: 19, padding: '0 6px', fontSize: 10 }} onClick={() => go(deepLink('/biz/work/alarms', { sector: 'drainage', plantId: a.x?.plantId, kw: a.x?.name }, '/drainage/twin'))}>处置</button>}
              empty={permit ? (anomalyOnly ? '当前筛选无过期/未办许可排水户' : '暂无临期或异常许可排水户') : '许可数据缺测'} />
          </div>
        </>}
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap' }}>
          <HudDeepLink inline to="/biz/archive/household" params={{ zoneId: selectedZone?.id }}>排水户许可与研判</HudDeepLink>
          <HudDeepLink inline to="/biz/work/alarms" params={{ sector: 'drainage', plantId: activePlantId }}>预警处置</HudDeepLink>
        </div>
      </>}
    </HudPanel>
  </>

  const right = <>
    <StormSimLinkageCard storm={storm} />
    <HudPanel title="降雨过程（近72小时）" icon="cloudRain" ext={<span>{rain.data?.stations ?? '--'} 站 · 累计 <b className="num t-ok">{fmt(rain.data?.series?.at(-1)?.cum, 1)}</b> mm</span>} style={{ flex: 'none', height: 192 }}>
      {rainO ? <HudChart option={rainO} /> : rain.data ? <div className="hud-empty">暂无降雨数据</div> : <div className="hud-skel" style={{ flex: 1 }} />}
    </HudPanel>
    <HudPanel className="drh-source-panel" title="入渗估算与易涝点水深" icon="drop" style={{ flex: 'none', maxHeight: 178 }}>
      <DrainageSourcePanel infiltration={netAnalysis.data?.infiltration} waterlog={waterlog.data} loading={netAnalysis.loading || waterlog.loading} onlyAnomaly={anomalyOnly} plantId={selectedZone?.plantId ? String(selectedZone.plantId) : ''} />
    </HudPanel>
    <HudPanel className="drh-rank-panel" title={rankTab === 'full' ? '片区充满度' : '片区高风险'} icon="chart"
      ext={<><HudSeg items={[{ k: 'full', t: '充满度' }, { k: 'risk', t: '高风险' }]} value={rankTab} onChange={setRankTab} />
        <button type="button" className="hud-btn ghost sm" style={{ height: 22, padding: '0 7px', fontSize: 11 }} onClick={exportZonesCsv} disabled={!zoneTableRows.length} title="导出当前片区运行与充满度 CSV（UTF-8 BOM）"><Icon n="file" s={11} />导出 CSV</button></>} flex={1}>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, flex: 'none', marginBottom: 4 }}>
        <HudSeg items={[{ k: 'bar', t: '排行条' }, { k: 'table', t: '数据表' }]} value={rankView} onChange={setRankView} />
        <span className="num" style={{ fontSize: 11, color: 'var(--hud-t3)' }}>共 {zoneTableRows.length} 个片区</span>
      </div>
      <div className="drh-scroll">
        {rankView === 'bar'
          ? <HudRankBar items={topZones} unit={rankTab === 'full' ? '%' : '段'} n={0} limit={7}
              onItem={x => {
                const z = x.z || (zones.data || []).find(zz => zz.id === x.id)
                focusPoint(z?.lng ?? x.lng, z?.lat ?? x.lat, z, null)
              }} empty={anomalyOnly || zoneFilterId ? '当前筛选暂无匹配片区' : '暂无片区数据'} />
          : !zoneTableRows.length
            ? <div className="hud-empty">{anomalyOnly || zoneFilterId ? '当前筛选暂无匹配片区' : '暂无片区数据'}</div>
            : <table className="tb" style={{ fontSize: 11, fontVariantNumeric: 'tabular-nums' }}>
                <thead>
                  <tr>
                    <th style={{ padding: '4px 5px', color: 'var(--hud-t3)', fontWeight: 500 }}>片区</th>
                    <th className="num" style={{ padding: '4px 5px', textAlign: 'right', color: 'var(--hud-t3)', fontWeight: 500, fontVariantNumeric: 'tabular-nums' }}>充满(%)</th>
                    <th className="num" style={{ padding: '4px 5px', textAlign: 'right', color: 'var(--hud-t3)', fontWeight: 500, fontVariantNumeric: 'tabular-nums' }}>高风险</th>
                    <th className="num" style={{ padding: '4px 5px', textAlign: 'right', color: 'var(--hud-t3)', fontWeight: 500, fontVariantNumeric: 'tabular-nums' }}>均险分</th>
                    <th style={{ padding: '4px 5px', textAlign: 'right', color: 'var(--hud-t3)', fontWeight: 500 }}>操作</th>
                  </tr>
                </thead>
                <tbody>
                  {zoneTableRows.slice(0, 12).map(r => (
                    <tr key={r.id} style={{ cursor: 'pointer' }} onClick={() => focusPoint(r.lng, r.lat, r.raw, null)}>
                      <td style={{ padding: '4px 5px', maxWidth: 108, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }} title={r.name}>{r.name}</td>
                      <td className="num" style={{ padding: '4px 5px', textAlign: 'right', fontVariantNumeric: 'tabular-nums', color: r.fullnessPct != null && r.fullnessPct >= 80 ? 'var(--hud-danger)' : undefined }}>
                        {r.fullnessPct != null ? fmt(r.fullnessPct, 0) : '--'}
                      </td>
                      <td className="num" style={{ padding: '4px 5px', textAlign: 'right', fontVariantNumeric: 'tabular-nums', color: r.highRisk > 0 ? 'var(--hud-orange)' : undefined }}>
                        {r.highRisk != null ? fmt(r.highRisk, 0) : '--'}
                      </td>
                      <td className="num" style={{ padding: '4px 5px', textAlign: 'right', fontVariantNumeric: 'tabular-nums' }}>
                        {r.avgRisk != null ? fmt(r.avgRisk, 1) : '--'}
                      </td>
                      <td style={{ padding: '4px 5px', textAlign: 'right', whiteSpace: 'nowrap' }} onClick={e => e.stopPropagation()}>
                        <button type="button" className="hud-btn ghost sm" style={{ height: 18, padding: '0 5px', fontSize: 10 }}
                          onClick={() => go(deepLink('/biz/work/alarms', { sector: 'drainage', plantId: r.plantId, kw: r.name }, '/drainage/twin'))}>处置</button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>}
      </div>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, flexWrap: 'wrap', marginTop: 4 }}>
        <HudDeepLink inline to="/biz/order/dispatch-plans" params={{ plantId: activePlantId, zoneId: selectedZone?.id }}>调度方案管理</HudDeepLink>
        <span className="hud-chip" style={{ padding: '2px 8px', fontSize: 11 }} onClick={() => go('/drainage/network')}>管网 <Icon n="arrowRight" s={11} /></span>
      </div>
    </HudPanel>
    <HudPanel title={alarmTab === 'level' ? '重点液位监测' : '超限与溢流告警'} icon="alert"
      ext={<><HudTag c={alarmTab === 'overflow' ? 'orange' : 'red'}>
          {alarmTab === 'over' ? `${filteredOverList ? filteredOverList.length : (over.data?.total ?? '--')} 点` : alarmTab === 'level' ? `${filteredPumps3d.length} 站` : `${filteredOverflows.length} 口`}
        </HudTag>
        <button type="button" className="hud-btn ghost sm" style={{ height: 22, padding: '0 7px', fontSize: 11 }} onClick={exportLevelAlarmCsv} disabled={!hasAlarmExportRows} title="导出当前重点液位或告警明细 CSV（UTF-8 BOM）"><Icon n="file" s={11} />导出 CSV</button></>} flex={1}>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, flex: 'none', marginBottom: 4 }}>
        <HudSeg items={[{ k: 'over', t: '超限告警' }, { k: 'level', t: '重点液位/调蓄' }, { k: 'overflow', t: '溢流CSO' }]} value={alarmTab} onChange={setAlarmTab} />
      </div>
      <div className="drh-scroll">
        {alarmTab === 'over' && <HudAlertList items={overItems}
          act={a => <button type="button" className="hud-btn ghost sm" style={{ height: 19, padding: '0 6px', fontSize: 10 }} onClick={() => go(deepLink('/biz/work/alarms', { sector: 'drainage', plantId: a.plantId, kw: a.kw }, '/drainage/twin'))}>处置</button>}
          empty="当前无超限监测点" />}
        {alarmTab === 'level' && (!sit.data ? <div className="hud-skel" style={{ height: 90 }} /> : !filteredPumps3d.length ? <div className="hud-empty">{anomalyOnly || zoneFilterId ? '当前筛选无异常液位泵站/调蓄设施' : '暂无泵站与调蓄液位数据'}</div> :
          <table className="tb" style={{ fontSize: 11, fontVariantNumeric: 'tabular-nums' }}>
            <thead>
              <tr>
                <th style={{ padding: '4px 5px', color: 'var(--hud-t3)', fontWeight: 500 }}>设施</th>
                <th className="num" style={{ padding: '4px 5px', textAlign: 'right', color: 'var(--hud-t3)', fontWeight: 500, fontVariantNumeric: 'tabular-nums' }}>液位(m)</th>
                <th className="num" style={{ padding: '4px 5px', textAlign: 'right', color: 'var(--hud-t3)', fontWeight: 500, fontVariantNumeric: 'tabular-nums' }}>充满(%)</th>
                <th style={{ padding: '4px 5px', textAlign: 'right', color: 'var(--hud-t3)', fontWeight: 500 }}>闭环</th>
              </tr>
            </thead>
            <tbody>
              {filteredPumps3d.map(p => {
                const alertPump = isPumpAnomaly(p)
                return (
                  <tr key={p.id} style={{ cursor: p.lng && p.lat ? 'pointer' : 'default' }} onClick={() => p.lng && p.lat && focusPoint(p.lng, p.lat, null, null)}>
                    <td style={{ padding: '4px 5px', maxWidth: 118, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }} title={`${p.name} (${PUMP_STATUS[p.status] || p.status})`}>
                      <span style={{ color: alertPump ? '#fca5a5' : 'var(--hud-t1)' }}>{p.name}</span>
                    </td>
                    <td className="num" style={{ padding: '4px 5px', textAlign: 'right', fontVariantNumeric: 'tabular-nums' }}>
                      {p.level != null ? fmt(p.level, 2) : '--'}
                    </td>
                    <td className="num" style={{ padding: '4px 5px', textAlign: 'right', fontVariantNumeric: 'tabular-nums', color: p.fillRate != null && p.fillRate >= 80 ? 'var(--hud-danger)' : undefined }}>
                      {p.fillRate != null ? fmt(p.fillRate, 0) : '--'}
                    </td>
                    <td style={{ padding: '4px 5px', textAlign: 'right', whiteSpace: 'nowrap' }} onClick={e => e.stopPropagation()}>
                      <button type="button" className="hud-btn ghost sm" style={{ height: 18, padding: '0 5px', fontSize: 10 }}
                        onClick={() => go(deepLink('/biz/work/alarms', { sector: 'drainage', plantId: p.plantId, kw: p.name }, '/drainage/twin'))}>处置</button>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>)}
        {alarmTab === 'overflow' && <HudAlertList items={overflowAlertItems}
          onItem={a => a.oItem?.lng && a.oItem?.lat && focusPoint(a.oItem.lng, a.oItem.lat, null, null)}
          act={a => <button type="button" className="hud-btn ghost sm" style={{ height: 19, padding: '0 6px', fontSize: 10 }} onClick={() => go(deepLink('/biz/work/alarms', { sector: 'drainage', plantId: a.plantId, kw: a.kw }, '/drainage/twin'))}>处置</button>}
          empty={anomalyOnly ? '当前筛选无溢流或晴天出流点' : '当前无 CSO 溢流告警'} />}
      </div>
      {alarmTab === 'over' && over.data && over.data.total > OVER_SIZE && <MiniPager page={op} size={OVER_SIZE} total={over.data.total} onChange={setOp} />}
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap' }}>
        <HudDeepLink inline to="/biz/work/alarms" params={{ sector: 'drainage', plantId: activePlantId }}>预警处置 · 去业务系统办理</HudDeepLink>
        <HudDeepLink inline to="/biz/order/dispatch-plans" params={{ plantId: activePlantId, zoneId: selectedZone?.id }}>调度方案</HudDeepLink>
      </div>
    </HudPanel>
  </>

  if (stageMode === '3d') return <div className="drh-3d-stage" style={{ position: 'fixed', top: 122, left: 16, right: 16, bottom: 68, zIndex: 32, display: 'flex', gap: 12, minHeight: 0, minWidth: 0, pointerEvents: 'none' }}>
    {panelsOpen && <aside aria-label="孪生左侧运行态势面板" style={{ width: 368, flex: 'none', display: 'flex', flexDirection: 'column', gap: 10, minHeight: 0, height: '100%', pointerEvents: 'auto' }}>{left}</aside>}
    <div style={{ flex: 1, minWidth: 0, minHeight: 0, position: 'relative', display: 'flex', borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)', pointerEvents: 'auto' }}>
      <Suspense fallback={<div className="loading">地下管网三维剖面加载中…</div>}><UndergroundNet3D lines={geo?.lines} manholes={mhList} colorMode={netMode} onBack={() => { clearMapState(); setStageMode('map') }} /></Suspense>
      <button type="button" className="hud-btn ghost sm" onClick={() => setPanelsOpen(v => !v)} aria-pressed={!panelsOpen}
        style={{ position: 'absolute', top: 52, left: 12, zIndex: 10, pointerEvents: 'auto' }}>
        {panelsOpen ? '收起两侧面板' : '展开两侧面板'}
      </button>
      <button type="button" className="hud-btn ghost sm" onClick={() => setAnomalyOnly(v => !v)} aria-pressed={anomalyOnly}
        style={{ position: 'absolute', top: 52, left: 122, zIndex: 10, pointerEvents: 'auto', borderColor: anomalyOnly ? 'rgba(248,113,113,.6)' : undefined, color: anomalyOnly ? '#fca5a5' : undefined }}>
        {anomalyOnly ? '仅看超限/高风险' : '全部节点'}
      </button>
    </div>
    {panelsOpen && <aside aria-label="孪生右侧推演与告警面板" style={{ width: 368, flex: 'none', display: 'flex', flexDirection: 'column', gap: 10, minHeight: 0, height: '100%', pointerEvents: 'auto' }}>{right}</aside>}
  </div>

  return <HudStage bg={mapView}>
    <HudCols key={panelsOpen ? 'open' : 'closed'} width={COL_WIDTH}
      left={panelsOpen ? left : null}
      right={panelsOpen ? right : null} />
    <div className="drh-mid drh-layout-responsive" style={{ left: panelsOpen ? COL_WIDTH + 14 : 14, right: panelsOpen ? COL_WIDTH + 14 : 14 }}>
      <HudKpis>
        <HudKpi k="排水管网" icon="pipe" v={segLen || null} n={0} unit="km" sub={`${fmt(sumN(o?.segments), 0)} 段 · ${o?.zones ?? '--'} 片区`} />
        <HudKpi k="泵站调蓄(3D)" icon="pump" v={o ? sumN(o.pumps) : null} n={0} unit="座" sub={`运行 ${pumpN('running')} · 故障 ${pumpN('fault')}`} glow={pumpN('fault') ? 'danger' : undefined} />
        <HudKpi k="CSO 溢流 / 混接" icon="drop" v={sd?.overflows?.total ?? null} n={0} unit="个" sub={`溢流中 ${sd?.overflows?.activeCount ?? 0} · 风险 ${sd?.overflows?.riskCount ?? 0}`} glow={sd?.overflows?.activeCount ? 'danger' : undefined} />
        <HudKpi k="排水户态势" icon="building" v={o?.households} n={0} unit="户" sub={`偷排热点 ${nullableCount(hs?.illegalHotspots?.total, hs?.illegalHotspots)} · 异常许可 ${fmt(o?.permitBad, 0)}`} glow={hs?.illegalHotspots?.total != null && hs.illegalHotspots.total > 0 ? 'warn' : undefined} />
        <HudKpi k="监测点在线率" kind="gauge" v={ptRate} pct={ptRate} unit="%" ringColor="var(--hud-ok)" sub={`超限 ${o?.pointsOver ?? '--'} 点 · 泵组故障 ${fmt(o?.pumpDevFault, 0)}`} />
      </HudKpis>
      <div className="drh-row">
        <div className="drh-float" style={{ flex: 1, padding: '6px 10px' }}>
          <div className="row" style={{ justifyContent: 'space-between', gap: 8 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <button type="button" className="hud-btn sm" style={{ pointerEvents: 'auto' }} onClick={() => { clearMapState(); setStageMode('3d') }}>🕳️ 地下管网 3D 透视</button>
              <button type="button" className="hud-btn ghost sm" onClick={() => setPanelsOpen(v => !v)} aria-pressed={!panelsOpen}>
                {panelsOpen ? '收起两侧面板' : '展开两侧面板'}
              </button>
              <button type="button" className="hud-btn ghost sm" onClick={() => setBalanceOpen(v => !v)} aria-expanded={balanceOpen}>
                {balanceOpen ? '收起全链平衡 ▴' : '全链负荷平衡 ▾'}
              </button>
              <P5BPanel domain="drainage" topic="household" title="排水户态势 · 清掏 / 核定 / 信用" compact />
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <span className="t-muted">着色</span>
              <HudSeg items={[{ k: 'kind', t: '按类型' }, { k: 'fullness', t: '充满度/风险' }]} value={netMode} onChange={setNetMode} />
              <button type="button" className="hud-btn ghost sm" data-testid="map-legend" onClick={() => setLayersOpen(v => !v)} aria-expanded={layersOpen}>
                {layersOpen ? '收起图层图例 ▴' : '图层与图例 ▾'}
              </button>
            </div>
          </div>
          <div className="row" style={{ justifyContent: 'space-between', gap: 8, paddingTop: 5, borderTop: '1px solid rgba(148,195,240,.12)' }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <span className="t-muted">快筛</span>
              <HudSeg items={[{ k: 'all', t: '全部' }, { k: 'anomaly', t: '仅看超限或高风险' }]} value={anomalyOnly ? 'anomaly' : 'all'} onChange={v => setAnomalyOnly(v === 'anomaly')} />
              <select aria-label="关键片区快筛" className="dr-sel" style={{ height: 24, borderRadius: 6, fontSize: 11.5 }} value={zoneFilterId} onChange={e => applyZoneFilter(e.target.value)}>
                <option value="">全部片区（{zones.data?.length ?? '--'}）</option>
                {(zones.data || []).map(z => {
                  const fz = zoneFullnessMap.get(String(z.id))
                  const fLabel = fz?.fullness != null ? ` · ${fmt(fz.fullness * 100, 0)}%` : ''
                  return <option key={z.id} value={String(z.id)}>{z.name}{fLabel}</option>
                })}
              </select>
              {(anomalyOnly || zoneFilterId) && <button type="button" className="hud-btn ghost sm" style={{ height: 22, padding: '0 7px', fontSize: 11 }} onClick={() => { setAnomalyOnly(false); applyZoneFilter('') }}>重置</button>}
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
              <HudDeepLink inline to="/biz/work/alarms" params={{ sector: 'drainage', plantId: activePlantId }}>预警处置</HudDeepLink>
              <HudDeepLink inline to="/biz/order/dispatch-plans" params={{ plantId: activePlantId, zoneId: selectedZone?.id }}>调度方案</HudDeepLink>
            </div>
          </div>
          {layersOpen && <>
            <div className="row" style={{ paddingTop: 6, borderTop: '1px solid rgba(148,195,240,.12)' }}>
              {[['net', '连贯管网'], ['pump3d', '泵站3D'], ['overflow', '溢流点'], ['hhPermit', '排水户(许可)'], ['hhHot', '偷排热点'], ['zones', '片区态势']].map(([k, n]) =>
                <label key={k} className="drh-chk"><input type="checkbox" checked={layers[k]} onChange={e => setLayers(s => ({ ...s, [k]: e.target.checked }))} />{n}</label>)}
            </div>
            <div className="row">
              <span className="t-muted">农污</span>{['running', 'offline', 'fault'].map(k => <span key={k} className="drh-lg"><i className="dot" style={{ background: STATUS_COLOR[k] }} />{RURAL_STATUS[k]} <b className="num">{ruralN(k)}</b></span>)}
              <span className="t-muted">泵站</span>{['running', 'standby', 'fault'].map(k => <span key={k} className="drh-lg"><i className="dot" style={{ background: STATUS_COLOR[k] }} />{PUMP_STATUS[k]} <b className="num">{pumpN(k)}</b></span>)}
            </div>
            <div className="row">
              <span className="t-muted">许可</span>{Object.entries(PERMIT_COLOR).map(([k, c]) => <span key={k} className="drh-lg"><i className="dot" style={{ background: c }} />{k}</span>)}
              <span className="drh-lg"><i className="dot" style={{ background: '#ff4d4f', border: '1.5px solid #fff' }} />偷排热点</span>
              <span className="drh-lg"><i style={{ background: '#ffb547' }} />污水</span><span className="drh-lg"><i style={{ background: '#2fb4ff' }} />雨水</span>
              <span className="drh-lg"><i className="dot" style={{ background: '#b37feb' }} />调蓄3D</span><span className="drh-lg"><i className="dot" style={{ background: '#ff4d4f' }} />溢流CSO</span>
            </div>
          </>}
        </div>
      </div>
      {balanceOpen && <PipelineBalance balance={balance.data} loading={balance.loading} error={balance.error} zoneCount={o?.zones} pumps={sd?.pumps3d} trunkLoad={sd?.fullness?.avg != null ? sd.fullness.avg * 100 : null} />}
    </div>
    {zone && <div className="hud-map-popup drh-pop" style={{ right: panelsOpen ? COL_WIDTH + 14 : 14 }}>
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
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap' }}>
        <HudDeepLink inline to="/biz/archive/household" params={{ zoneId: zone.id }}>排水户档案</HudDeepLink>
        <HudDeepLink inline to="/biz/work/alarms" params={{ sector: 'drainage', plantId: zone.plantId, kw: zone.name }}>预警处置</HudDeepLink>
        <HudDeepLink inline to="/biz/order/dispatch-plans" params={{ plantId: zone.plantId, zoneId: zone.id }}>调度方案</HudDeepLink>
      </div>
    </div>}
    {hhPop && <div className="hud-map-popup drh-pop" style={{ right: panelsOpen ? COL_WIDTH + 14 : 14 }}>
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
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap' }}>
        <HudDeepLink inline to="/biz/archive/household" params={{ id: hhPop.id }}>排水户档案与核查</HudDeepLink>
        <HudDeepLink inline to="/biz/work/alarms" params={{ sector: 'drainage', plantId: hhPop.plantId, kw: hhPop.name }}>异常预警处置</HudDeepLink>
      </div>
    </div>}
  </HudStage>
}
