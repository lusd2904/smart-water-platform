import P5BPanel from './P5BPanel'
import ChainBreadcrumb from '../../components/hud/ChainBreadcrumb'
import { useChainFocus } from '../../components/waterchain/useChainFocus'
// 排水孪生总览（T23 A 范式 + T25 第 2b 批 + T28-54）：
// 三维管网运行态势 + 排水户态势卡 + 悬浮 HUD 通透布局与 6 档暴雨情景隔离推演
import React, { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { fmt } from '../../components/ui'
import { HudStage, HudCols, HudPanel, HudKpis, HudKpi, HudKv, HudBar, HudRankBar, HudAlertList, HudChart, HudTag, HudSeg, Icon } from '../../components/hud'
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
import { addLineLayer, addPointLayer, addExtrusionLayer, startFlow, bindInteraction, linesToFC, setData, setVisible, fc, pointFeature, circlePolygon, EMPTY_FC, NET_COLOR } from '../../components/map3d/layers'
import { DrainageRuleMonitor, DrainageSourcePanel } from './twin-t29/DrainageDataPanels'
import './drainage.css'
import './drainage-hud.css'

const OVER_SIZE = 6
const COL_WIDTH = 376
const minDiaOf = z => z < 11.5 ? 1200 : z < 12.5 ? 800 : z < 13.5 ? 400 : 0
const fullColor = f => f > 0.85 ? '#ff4d4f' : f > 0.7 ? '#ff8a3d' : f >= 0.4 ? '#ffc53d' : '#2ee6a6'
const pump3dColor = p => p.kind === 'storage' ? '#b37feb' : p.status === 'fault' ? '#ff4d4f' : p.status === 'standby' ? '#7a9ab8' : '#2ee6a6'
const numberOrNull = value => value == null || value === '' || typeof value === 'boolean' || !Number.isFinite(Number(value)) ? null : Number(value)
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
  const pipeRatio = numberOrNull(hydraulics?.pipe?.fillRatio)
  const pumpRatio = numberOrNull(hydraulics?.pump?.activePumpRatio)
  const boost = numberOrNull(hydraulics?.dispatch?.plantLoadBoostPct)
  const pipePct = pipeRatio == null ? null : Math.round(pipeRatio * 100)
  const pumpPct = pumpRatio == null ? null : Math.round(pumpRatio * 100)
  const boostPct = boost == null ? null : Math.round(boost)
  const wetwellRiseM = numberOrNull(hydraulics?.pump?.wetwellRiseM)
  const transferOn = typeof hydraulics?.dispatch?.transferActive === 'boolean' ? hydraulics.dispatch.transferActive : null
  const risk = hydraulics?.pipe?.surchargeRisk
  const riskLabel = RISK_LABEL[risk] || risk || '缺测'
  const riskTagColor = RISK_COLOR[risk] || 'gray'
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
          <b className="num" style={{ color: boostPct == null ? '#94a3b8' : boostPct >= 25 ? '#fb923c' : '#7dd3fc' }}>{boostPct == null ? '--' : '+' + boostPct + '%'}</b>
        </div>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', fontSize: 11.5 }}>
          <span style={{ color: '#9ab4cf' }}>管网充盈度</span>
          <b className="num" style={{ color: pipePct == null ? '#94a3b8' : risk === 'critical' || risk === 'high' ? '#f87171' : '#34d399' }}>
            {pipePct == null ? '--' : pipePct + '%'} <small style={{ fontWeight: 400, fontSize: 10 }}>({riskLabel})</small>
          </b>
        </div>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', fontSize: 11.5 }}>
          <span style={{ color: '#9ab4cf' }}>建议开泵</span>
          <b className="num" style={{ color: pumpPct == null ? '#94a3b8' : '#5eead4' }}>{pumpPct == null ? '--' : pumpPct + '%'} <small style={{ fontWeight: 400, fontSize: 10, color: '#9ab4cf' }}>{wetwellRiseM == null ? '--' : '+' + wetwellRiseM.toFixed(1) + ' m'}</small></b>
        </div>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', fontSize: 11.5 }}>
          <span style={{ color: '#9ab4cf' }}>跨厂调水态势</span>
          <HudTag c={transferOn == null ? 'gray' : transferOn ? 'orange' : riskTagColor === 'green' ? 'cyan' : 'yellow'}>{transferOn == null ? '缺测' : transferOn ? '已激活·跨厂分流' : '待命'}</HudTag>
        </div>
      </div>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', fontSize: 10.5, color: '#d6be8a', gap: 6 }}>
        <span>独立推演（历时 {numberOrNull(state.durationH) == null ? '--' : state.durationH.toFixed(1) + 'h'}）· 与真实库监测/预案口径严格隔离</span>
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
  const [layers, setLayers] = useState({ net: true, pump3d: true, overflow: true, hhPermit: false, hhHot: false, zones: false })
  const [layersOpen, setLayersOpen] = useState(false)
  const [balanceOpen, setBalanceOpen] = useState(false)
  const [zone, setZone] = useState(null)
  const [hhPop, setHhPop] = useState(null)
  const [mapPick, setMapPick] = useState(null)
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
        onClick: f => {
          const zone = zonesRef.current.find(item => String(item.id) === String(f.properties.id))
          if (zone) { setHhPop(null); setMapPick(null); setZone(zone) }
        },
      }),
      bindInteraction(map, ml, ['pumps-3d'], {
        onClick: f => {
          const pump = sitRef.current?.pumps3d?.find(item => String(item.id) === String(f.properties.id))
          if (!pump) return
          setZone(null); setHhPop(null); setMapPick({ title: pump.name || '泵站详情', fields: [
            ['泵站编码', pump.code], ['运行状态', PUMP_STATUS[pump.status] || pump.status],
            ['前池液位 / 警戒', pump.level == null || pump.alert == null ? '--' : fmt(pump.level, 2) + ' / ' + fmt(pump.alert, 2) + ' m'],
            ['开机组合', pump.runningPumps == null || pump.pumpCount == null ? '--' : pump.runningPumps + '/' + pump.pumpCount + ' 台'],
            ['前池充满率', pump.fillRate == null ? '--' : fmt(pump.fillRate, 0) + '%'],
          ] })
        },
      }),
      bindInteraction(map, ml, ['cso-overflow'], {
        onClick: f => {
          const overflow = sitRef.current?.overflows?.items?.find(item => String(item.id) === String(f.properties.id))
          if (!overflow) return
          const active = overflow.active === true || overflow.active === 'true'
          const dryFlow = overflow.dryFlow === true || overflow.dryFlow === 'true'
          setZone(null); setHhPop(null); setMapPick({ title: '溢流口 ' + (overflow.code || ''), fields: [
            ['受纳河道', overflow.river], ['当前状态', active ? '溢流中' : dryFlow ? '晴天出流风险' : '常规监控'],
            ['溢流量', active && overflow.volumeM3 != null ? fmt(overflow.volumeM3, 2) + ' m³' : '--'],
            ['持续时间', active && overflow.durationMin != null ? fmt(overflow.durationMin, 0) + ' min' : '--'],
          ] })
        },
      }),
      bindInteraction(map, ml, ['hh-hot'], {
        onClick: f => {
          const hotspot = hhSitRef.current?.illegalHotspots?.items?.find(item => String(item.householdId) === String(f.properties.id))
          if (hotspot) { setZone(null); setMapPick(null); setHhPop({ ...hotspot, id: hotspot.householdId }) }
        },
      }),
      bindInteraction(map, ml, ['hh-permit'], {
        onClick: f => { setZone(null); setMapPick(null); setHhPop(f.properties) },
      }),
    ]
    return () => { stopFlow(); offs.forEach(x => x()); landmarkRef.current?.remove(); landmarkRef.current = null }
  }, [ready, map, ml])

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

  const zoneList = zones.data || []
  const pumps3dList = sit.data?.pumps3d || []
  const overflowList = sit.data?.overflows?.items || []

  useEffect(() => {
    if (!ready || !map || !landmarkRef.current) return
    const pumps = layers.pump3d ? pumps3dList.filter(p => p.lng && p.lat).map(p => ({ ...p, kind: 'pump', state: p.status, color: pump3dColor(p) })) : []
    const hotspots = layers.hhHot ? (hhSit.data?.illegalHotspots?.items || []).filter(x => x.lng && x.lat).map(x => ({ ...x, kind: 'beacon', state: 'alert', name: x.name || '偷排热点' })) : []
    landmarkRef.current.update([...pumps, ...hotspots])
  }, [ready, map, pumps3dList, hhSit.data, layers.pump3d, layers.hhHot])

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
    const ps = pumps3dList.filter(p => p.lng && p.lat)
    setData(map, 'pumps-3d', fc(ps.map(p => circlePolygon(p.lng, p.lat, p.kind === 'storage' ? 95 : 70, {
      id: p.id, code: p.code, name: p.name, kind: p.kind, status: p.status,
      level: p.level, alert: p.alert, fillRate: p.fillRate, pumpCount: p.pumpCount, runningPumps: p.runningPumps,
      h: p.height, c: pump3dColor(p),
    }))))
    const ovs = overflowList.filter(o => o.lng && o.lat)
    setData(map, 'cso-overflow', fc(ovs.map(o => pointFeature(o.lng, o.lat, {
      id: o.id, code: o.code, river: o.river, active: o.active, dryFlow: o.dryFlow,
      dur: o.durationMin, vol: o.volumeM3,
      c: o.active ? '#ff4d4f' : o.dryFlow ? '#ffc53d' : '#ff8a3d',
      r: o.active ? 7.5 : 4.5,
    }))))
  }, [ready, map, sit.data, pumps3dList, overflowList])

  // 片区态势气泡更新（支持按充满度或高风险着色）
  useEffect(() => {
    if (!ready || !map || !zones.data) return
    const maxL = Math.max(...zones.data.map(z => z.lengthKm), 1)
    setData(map, 'zones', fc(zoneList.map(z => {
      const fullness = numberOrNull(zoneFullnessMap.get(String(z.id))?.fullness)
      const riskScore = numberOrNull(z.avgRisk)
      return pointFeature(z.lng, z.lat, {
        id: z.id,
        color: rankTab === 'full' ? (fullness == null ? '#94a3b8' : fullColor(fullness)) : (riskScore == null ? '#94a3b8' : riskColor(riskScore + 15)),
        r: (zone?.id != null && String(z.id) === String(zone.id) ? 14 : 9) + 18 * Math.sqrt(z.lengthKm / maxL),
      })
    })))
    if (!fittedZonesRef.current && zones.data.length > 0) {
      fittedZonesRef.current = true
      m.fitPoints(zones.data.map(z => [z.lng, z.lat]))
    }
    // eslint-disable-next-line
  }, [ready, map, zones.data, zoneList, zoneFullnessMap, rankTab, zone?.id])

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
  const observationCount = observations == null ? null : observations.length
  const sumN = rows => Array.isArray(rows) && rows.every(row => numberOrNull(row?.n) != null) ? rows.reduce((sum, row) => sum + Number(row.n), 0) : null
  const segLen = Array.isArray(o?.segments) && o.segments.every(row => numberOrNull(row?.v) != null) ? o.segments.reduce((sum, row) => sum + Number(row.v), 0) : null
  const ptRate = iotD ? iotD.rate : sd?.onlineRate?.rate ?? null
  const pumpN = k => o?.pumpStatus?.find(x => x.k === k)?.n ?? null
  const ruralN = k => o?.rural?.find(x => x.k === k)?.n ?? null
  const pipeFillPct = numberOrNull(sd?.fullness?.avg) == null ? null : Number(sd.fullness.avg) * 100
  const forebayMargins = (sd?.pumps3d || []).map(p => {
    const level = numberOrNull(p.level), alert = numberOrNull(p.alert)
    return level == null || alert == null ? null : alert - level
  }).filter(value => value != null)
  const tightestForebayMargin = forebayMargins.length ? Math.min(...forebayMargins) : null
  const permitCounts = ['valid', 'expiring', 'expired', 'unlicensed'].map(key => numberOrNull(permit?.[key]))
  const permitTotal = permitCounts.every(value => value != null) ? permitCounts.reduce((sum, value) => sum + value, 0) : null
  const permitRate = permitCounts[0] != null && permitTotal > 0 ? permitCounts[0] / permitTotal * 100 : null
  const measuredRuleStates = observations == null ? null : observations.flatMap(observation =>
    Object.values(observation?.ruleStates || {}).filter(state => state?.source === 'measured' && state?.status === '已监测' && typeof state?.hit === 'boolean')
  )
  const measuredRuleHits = measuredRuleStates == null ? null : measuredRuleStates.filter(state => state.hit).length
  const plantInLoad = numberOrNull(balance.data?.profile?.find(item => item.stage === 'plant_in')?.volume)
  const stormState = storm.state || {}
  const stormHydraulics = storm.hydraulics || {}
  const rainMode = numberOrNull(stormState.rainMmH) != null && Number(stormState.rainMmH) > 0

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
    const rows = zoneList.map(z => {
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
  }, [zoneList, zoneFullnessMap, rankTab])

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
          .filter(z => z.fullness != null)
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
  }, [rankTab, zoneTableRows, sd])

  const focusPoint = (lng, lat, zObj, hhObj, layerKey) => {
    setMapPick(null)
    if (zObj) {
      setHhPop(null); setZone(zObj)
      setLayers(prev => (prev.zones ? prev : { ...prev, zones: true }))
    }
    if (hhObj) {
      setZone(null); setHhPop(hhObj)
      if (layerKey) setLayers(prev => (prev[layerKey] ? prev : { ...prev, [layerKey]: true }))
    }
    if (lng && lat && map) m.flyTo([lng, lat], Math.max(map.getZoom(), 13.5))
  }

  const focusMonitoringPoint = p => {
    if (p?.lng && p?.lat) { focusPoint(p.lng, p.lat, null, null); return }
    const pump = pumps3dList.find(x => x.plantId != null && String(x.plantId) === String(p?.plantId) && x.lng && x.lat)
    const z = zoneList.find(x => x.plantId != null && String(x.plantId) === String(p?.plantId) && x.lng && x.lat)
    const target = pump || z
    if (target) focusPoint(target.lng, target.lat, target === z ? z : null, null)
  }

  const overItems = over.data?.list ? over.data.list.map(p => ({
    id: p.id, lv: p.kind === 'gas' ? 1 : p.kind === 'quality' ? 2 : 3,
    p,
    tag: <HudTag c={p.kind === 'gas' ? 'red' : p.kind === 'quality' ? 'orange' : 'yellow'}>{PT_KIND[p.kind] || p.kind}</HudTag>,
    title: `${p.name} · ${p.last != null ? p.last : '--'} ${p.unit || ''}（限值 ${p.limit != null ? p.limit : '--'}）`,
    time: p.last != null && p.limit ? `×${fmt(p.last / p.limit, 2)}` : '--',
  })) : null

  const overflowAlertItems = sit.data ? overflowList.map(oItem => ({
    id: oItem.id, lv: oItem.active ? 1 : 2,
    tag: <HudTag c={oItem.active ? 'red' : oItem.dryFlow ? 'yellow' : 'orange'}>{oItem.active ? '溢流中' : oItem.dryFlow ? '晴天出流' : '监控'}</HudTag>,
    title: `${oItem.code || '--'} · ${oItem.river || '--'}`,
    time: oItem.volumeM3 != null && oItem.active ? `${fmt(oItem.volumeM3, 0)}m³` : (oItem.durationMin != null && oItem.active ? `${oItem.durationMin}m` : '--'),
    oItem,
  })) : null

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
      ext={<HudSeg items={[{ k: 'illegal', t: '偷排' }, { k: 'over', t: '超排' }, { k: 'permit', t: '许可' }]} value={hhTab} onChange={setHhTab} />} flex={1}>
      {!hs ? <div className="hud-skel" style={{ height: 140 }} /> : <>
        {hhTab === 'illegal' && <>
          <div className="dr2-tabs">
            {[['all', `全部 ${nullableCount(illegalHotspots?.total, illegalHotspots)}`], ['quality_spike', `水质突变 ${nullableCount(illegalHotspots?.byRule?.quality_spike, illegalHotspots)}`],
              ['cond_spike', `电导突变 ${nullableCount(illegalHotspots?.byRule?.cond_spike, illegalHotspots)}`], ['flow_anomaly', `水量异常 ${nullableCount(illegalHotspots?.byRule?.flow_anomaly, illegalHotspots)}`]].map(([k, t]) =>
              <span key={k} className={'dr2-tab' + (ruleFilt === k ? ' on' : '')} onClick={() => setRuleFilt(k)}>{t}</span>)}
          </div>
          {observations?.length ? <DrainageRuleMonitor data={hs} onSelect={x => focusPoint(x.lng, x.lat, null, { ...x, id: x.householdId }, 'hhHot')} /> :
            <HudAlertList items={illegalItems.map(x => ({ id: x.householdId, lv: 1, tag: <HudTag c="red">偷排</HudTag>, title: x.name || x.code || '偷排热点', time: x.score != null ? `评分 ${fmt(x.score, 0)}` : '待核查', x }))}
              onItem={a => focusPoint(a.x.lng, a.x.lat, null, { ...a.x, id: a.x.householdId }, 'hhHot')}
              empty={illegalHotspots ? '暂无偷排热点' : '偷排数据缺测'} />}
        </>}
        {hhTab === 'over' && <>
          <HudKv cols={3} items={[
            { k: '监测户数', v: overDischarge?.monitoredCount ?? observationCount, unit: '户', n: 0 },
            { k: '在线超排', v: nullableCount(overDischarge?.overCount, overDischarge), unit: overDischarge?.overCount == null ? null : '户', n: 0, color: overDischarge?.overCount == null ? undefined : 'var(--hud-danger)' },
            { k: '累计超标', v: nullableCount(overDischarge?.totalOverHours, overDischarge), unit: overDischarge?.totalOverHours == null ? null : 'h', n: 0, color: overDischarge?.totalOverHours == null ? undefined : 'var(--hud-warn)' },
          ]} />
          <div className="drh-scroll" style={{ marginTop: 8 }}>
            <HudAlertList items={overDischarge ? overList.map(x => ({
              id: x.householdId, x, lv: 1,
              tag: <HudTag c="red">超排</HudTag>,
              title: `${x.name} · ${x.overFactors}`,
              time: x.codOverHours != null && x.nh3OverHours != null ? `${Number(x.codOverHours) + Number(x.nh3OverHours)}h` : '--',
            })) : null} onItem={a => focusPoint(a.x.lng, a.x.lat, null, { ...a.x, id: a.x.householdId }, 'hhPermit')}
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
            <HudAlertList items={permit ? permitList.map(x => ({
              id: x.id, x, lv: x.permit === '过期' ? 1 : 2,
              tag: permitTag(x.permit),
              title: `${x.name} · ${x.industry} · 日排 ${fmt(x.dailyFlow, 0)}m³/d`,
              time: x.permit === '未办' ? '待办' : `${x.daysLeft}天`,
            })) : null} onItem={a => focusPoint(a.x.lng, a.x.lat, null, a.x, 'hhPermit')}
              empty={permit ? '暂无临期或异常许可排水户' : '许可数据缺测'} />
          </div>
        </>}
      </>}
    </HudPanel>
  </>

  const right = <>
    <StormSimLinkageCard storm={storm} />
    <HudPanel title="降雨过程（近72小时）" icon="cloudRain" ext={<span>{rain.data?.stations ?? '--'} 站 · 累计 <b className="num t-ok">{fmt(rain.data?.series?.at(-1)?.cum, 1)}</b> mm</span>} style={{ flex: 'none', height: 192 }}>
      {rainO ? <HudChart option={rainO} /> : rain.data ? <div className="hud-empty">暂无降雨数据</div> : <div className="hud-skel" style={{ flex: 1 }} />}
    </HudPanel>
    <HudPanel className="drh-source-panel" title="入渗估算与易涝点水深" icon="drop" style={{ flex: 'none', maxHeight: 178 }}>
      <DrainageSourcePanel infiltration={netAnalysis.data?.infiltration} waterlog={waterlog.data} loading={netAnalysis.loading || waterlog.loading} onSelectPoint={pt => focusPoint(pt.lng, pt.lat, null, null)} />
    </HudPanel>
    <HudPanel className="drh-rank-panel" title={rankTab === 'full' ? '片区充满度' : '片区高风险'} icon="chart"
      ext={<HudSeg items={[{ k: 'full', t: '充满度' }, { k: 'risk', t: '高风险' }]} value={rankTab} onChange={setRankTab} />} flex={1}>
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
              }} empty="暂无片区数据" />
          : !zoneTableRows.length
            ? <div className="hud-empty">暂无片区数据</div>
            : <table className="tb" style={{ fontSize: 11, fontVariantNumeric: 'tabular-nums' }}>
                <thead>
                  <tr>
                    <th style={{ padding: '4px 5px', color: 'var(--hud-t3)', fontWeight: 500 }}>片区</th>
                    <th className="num" style={{ padding: '4px 5px', textAlign: 'right', color: 'var(--hud-t3)', fontWeight: 500, fontVariantNumeric: 'tabular-nums' }}>充满(%)</th>
                    <th className="num" style={{ padding: '4px 5px', textAlign: 'right', color: 'var(--hud-t3)', fontWeight: 500, fontVariantNumeric: 'tabular-nums' }}>高风险</th>
                    <th className="num" style={{ padding: '4px 5px', textAlign: 'right', color: 'var(--hud-t3)', fontWeight: 500, fontVariantNumeric: 'tabular-nums' }}>均险分</th>
                  </tr>
                </thead>
                <tbody>
                  {zoneTableRows.slice(0, 12).map(r => (
                    <tr key={r.id} style={{ cursor: 'pointer' }} onClick={() => focusPoint(r.lng, r.lat, r.raw, null)}>
                      <td style={{ padding: '4px 5px', maxWidth: 120, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }} title={r.name}>{r.name}</td>
                      <td className="num" style={{ padding: '4px 5px', textAlign: 'right', fontVariantNumeric: 'tabular-nums', color: r.fullnessPct != null && r.fullnessPct >= 80 ? 'var(--hud-danger)' : undefined }}>
                        {r.fullnessPct != null ? fmt(r.fullnessPct, 0) : '--'}
                      </td>
                      <td className="num" style={{ padding: '4px 5px', textAlign: 'right', fontVariantNumeric: 'tabular-nums', color: r.highRisk > 0 ? 'var(--hud-orange)' : undefined }}>
                        {r.highRisk != null ? fmt(r.highRisk, 0) : '--'}
                      </td>
                      <td className="num" style={{ padding: '4px 5px', textAlign: 'right', fontVariantNumeric: 'tabular-nums' }}>
                        {r.avgRisk != null ? fmt(r.avgRisk, 1) : '--'}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>}
      </div>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'flex-end', gap: 6, flexWrap: 'wrap', marginTop: 4 }}>
        <span className="hud-chip" style={{ padding: '2px 8px', fontSize: 11 }} onClick={() => go('/drainage/network')}>管网 <Icon n="arrowRight" s={11} /></span>
      </div>
    </HudPanel>
    <HudPanel title={alarmTab === 'level' ? '重点液位监测' : '超限与溢流告警'} icon="alert"
      ext={<HudTag c={alarmTab === 'overflow' ? 'orange' : 'red'}>
          {alarmTab === 'over' ? `${over.data?.list ? over.data.list.length : (over.data?.total ?? '--')} 点` : alarmTab === 'level' ? `${pumps3dList.length} 站` : `${overflowList.length} 口`}
        </HudTag>} flex={1}>
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, flex: 'none', marginBottom: 4 }}>
        <HudSeg items={[{ k: 'over', t: '超限告警' }, { k: 'level', t: '重点液位/调蓄' }, { k: 'overflow', t: '溢流CSO' }]} value={alarmTab} onChange={setAlarmTab} />
      </div>
      <div className="drh-scroll">
        {alarmTab === 'over' && <HudAlertList items={overItems}
          onItem={a => focusMonitoringPoint(a.p)}
          empty="当前无超限监测点" />}
        {alarmTab === 'level' && (!sit.data ? <div className="hud-skel" style={{ height: 90 }} /> : !pumps3dList.length ? <div className="hud-empty">暂无泵站与调蓄液位数据</div> :
          <table className="tb" style={{ fontSize: 11, fontVariantNumeric: 'tabular-nums' }}>
            <thead>
              <tr>
                <th style={{ padding: '4px 5px', color: 'var(--hud-t3)', fontWeight: 500 }}>设施</th>
                <th className="num" style={{ padding: '4px 5px', textAlign: 'right', color: 'var(--hud-t3)', fontWeight: 500, fontVariantNumeric: 'tabular-nums' }}>液位(m)</th>
                <th className="num" style={{ padding: '4px 5px', textAlign: 'right', color: 'var(--hud-t3)', fontWeight: 500, fontVariantNumeric: 'tabular-nums' }}>充满(%)</th>
              </tr>
            </thead>
            <tbody>
              {pumps3dList.map(p => {
                const alertPump = isPumpAnomaly(p)
                return (
                  <tr key={p.id} style={{ cursor: p.lng && p.lat ? 'pointer' : 'default' }} onClick={() => p.lng && p.lat && focusPoint(p.lng, p.lat, null, null)}>
                    <td style={{ padding: '4px 5px', maxWidth: 132, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }} title={`${p.name} (${PUMP_STATUS[p.status] || p.status})`}>
                      <span style={{ color: alertPump ? '#fca5a5' : 'var(--hud-t1)' }}>{p.name}</span>
                    </td>
                    <td className="num" style={{ padding: '4px 5px', textAlign: 'right', fontVariantNumeric: 'tabular-nums' }}>
                      {p.level != null ? fmt(p.level, 2) : '--'}
                    </td>
                    <td className="num" style={{ padding: '4px 5px', textAlign: 'right', fontVariantNumeric: 'tabular-nums', color: p.fillRate != null && p.fillRate >= 80 ? 'var(--hud-danger)' : undefined }}>
                      {p.fillRate != null ? fmt(p.fillRate, 0) : '--'}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>)}
        {alarmTab === 'overflow' && <HudAlertList items={overflowAlertItems}
          onItem={a => a.oItem?.lng && a.oItem?.lat && focusPoint(a.oItem.lng, a.oItem.lat, null, null)}
          empty="当前无 CSO 溢流告警" />}
      </div>
      {alarmTab === 'over' && over.data && over.data.total > OVER_SIZE && <MiniPager page={op} size={OVER_SIZE} total={over.data.total} onChange={setOp} />}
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
    </div>
    {panelsOpen && <aside aria-label="孪生右侧推演与告警面板" style={{ width: 368, flex: 'none', display: 'flex', flexDirection: 'column', gap: 10, minHeight: 0, height: '100%', pointerEvents: 'auto' }}>{right}</aside>}
  </div>

  return <HudStage bg={mapView}>
    <HudCols key={panelsOpen ? 'open' : 'closed'} width={COL_WIDTH}
      left={panelsOpen ? left : null}
      right={panelsOpen ? right : null} />
    <div className="drh-mid drh-layout-responsive" style={{ left: panelsOpen ? COL_WIDTH + 14 : 14, right: panelsOpen ? COL_WIDTH + 14 : 14 }}>
      <HudKpis>
        <HudKpi k="排水管网" icon="pipe" v={segLen} n={0} unit="km" sub={`${fmt(sumN(o?.segments), 0)} 段 · ${o?.zones ?? '--'} 片区`} />
        <HudKpi k="泵站调蓄" icon="pump" v={o ? sumN(o.pumps) : null} n={0} unit="座" sub={`运行 ${fmt(pumpN('running'), 0)} · 故障 ${fmt(pumpN('fault'), 0)}`} glow={pumpN('fault') ? 'danger' : undefined} />
        <HudKpi k="CSO 溢流 / 混接" icon="drop" v={sd?.overflows?.total ?? null} n={0} unit="个" sub={`溢流中 ${sd?.overflows?.activeCount ?? '--'} · 风险 ${sd?.overflows?.riskCount ?? '--'}`} glow={sd?.overflows?.activeCount ? 'danger' : undefined} />
        <HudKpi k="排水户态势" icon="building" v={o?.households} n={0} unit="户" sub={`偷排热点 ${nullableCount(hs?.illegalHotspots?.total, hs?.illegalHotspots)} · 异常许可 ${fmt(o?.permitBad, 0)}`} glow={hs?.illegalHotspots?.total != null && hs.illegalHotspots.total > 0 ? 'warn' : undefined} />
        <HudKpi k="监测点在线率" kind="gauge" v={ptRate} pct={ptRate} unit="%" ringColor="var(--hud-ok)" sub={`超限 ${o?.pointsOver ?? '--'} 点 · 泵组故障 ${fmt(o?.pumpDevFault, 0)}`} />
      </HudKpis>
      <section className="drh-float" aria-label="厂网统筹链条与晴雨工况" style={{ gap: 8 }}>
        <div className="drh-bar" style={{ marginBottom: 0 }}>
          <b style={{ color: 'var(--hud-t1)' }}>厂网统筹链条</b><span className="drh-sp" />
          <HudTag c={rainMode ? 'amber' : 'cyan'}>{rainMode ? `雨天情景 · ${fmt(stormState.rainMmH, 0)} mm/h` : '晴天 / 无雨基线'}</HudTag>
        </div>
        <div className="drh-chain-summary">
          <div className="drh-chain-node"><span>1 · 管网充满度分布</span><strong>{pipeFillPct == null ? '--' : `${fmt(pipeFillPct, 0)}%`}</strong><small>片区均值 · 高充满度片区 {sd?.fullness?.over80Zones ?? '--'}</small></div>
          <div className="drh-chain-node"><span>2 · 泵站前池裕度</span><strong>{tightestForebayMargin == null ? '--' : `${tightestForebayMargin > 0 ? '+' : ''}${fmt(tightestForebayMargin, 2)} m`}</strong><small>{forebayMargins.length ? `已接入液位与警戒线 ${forebayMargins.length} 站 · 取最小余量` : '液位或警戒线缺测'}</small></div>
          <div className="drh-chain-node"><span>3 · 排水户预处理合规</span><strong>{permitRate == null ? '--' : `${fmt(permitRate, 1)}%`}</strong><small>有效许可占比 · 预处理设施运行数据未接入</small><small>实测规则异常 {measuredRuleHits == null ? '--' : measuredRuleHits} / 已评估 {measuredRuleStates?.length ?? '--'}</small></div>
          <div className="drh-chain-node"><span>4 · 末端入厂负荷</span><strong>{plantInLoad == null ? '--' : `${fmt(plantInLoad, 2)} ${balance.data?.window?.unit || '万m³'}`}</strong><small>{balance.data?.window?.hours == null ? '平衡窗口缺测' : `厂网负荷平衡 · ${balance.data.window.hours} h`}</small></div>
        </div>
        {rainMode && <div className="drh-chain-condition"><span>雨天本地推演 · 与实测告警分开</span><span>管网充盈 {numberOrNull(stormHydraulics.pipe?.fillRatio) == null ? '--' : `${fmt(Number(stormHydraulics.pipe.fillRatio) * 100, 0)}%`}</span><span>建议启泵 {numberOrNull(stormHydraulics.pump?.activePumpRatio) == null ? '--' : `${fmt(Number(stormHydraulics.pump.activePumpRatio) * 100, 0)}%`}</span><span>进厂负荷增幅 {numberOrNull(stormHydraulics.dispatch?.plantLoadBoostPct) == null ? '--' : `+${fmt(stormHydraulics.dispatch.plantLoadBoostPct, 0)}%`}</span></div>}
      </section>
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
    {zone && <div className="hud-map-popup drh-pop" role="dialog" aria-label="排水片区详情">
      <div className="drh-pop-h"><span>{zone.name} <span className="t-muted" style={{ fontSize: 12, fontWeight: 400 }}>{zone.district}</span></span>
        <button type="button" className="drh-x" onClick={() => setZone(null)} title="关闭" aria-label="关闭片区详情"><Icon n="x" s={14} /></button></div>
      <HudKv cols={3} items={[
        { k: '管网', v: zone.lengthKm, unit: 'km', n: 1 },
        { k: '高风险', v: zone.highRisk, unit: '段', n: 0, color: 'var(--hud-orange)' },
        { k: '平均风险', v: zone.avgRisk, n: 1, color: riskColor(zone.avgRisk + 15) },
        { k: '排水户', v: zone.households, unit: '户', n: 0 },
        { k: '泵站', v: zone.pumps, unit: '座', n: 0 },
        { k: '排口', v: zone.outfalls, unit: '个', n: 0 },
      ]} />
    </div>}
    {hhPop && <div className="hud-map-popup drh-pop" role="dialog" aria-label="排水户详情">
      <div className="drh-pop-h"><span>{hhPop.name}</span>
        <button type="button" className="drh-x" onClick={() => setHhPop(null)} title="关闭" aria-label="关闭排水户详情"><Icon n="x" s={14} /></button></div>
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
    </div>}
    {mapPick && <div className="hud-map-popup drh-pop" role="dialog" aria-label="排水地图详情">
      <div className="drh-pop-h"><span>{mapPick.title}</span><button type="button" className="drh-x" onClick={() => setMapPick(null)} title="关闭" aria-label="关闭地图详情"><Icon n="x" s={14} /></button></div>
      <div className="drh-selection-grid">{mapPick.fields.map(([label, value]) => <div className="drh-selection-cell" key={label}>{label}<b>{value == null || value === '' ? '--' : value}</b></div>)}</div>
    </div>}
  </HudStage>
}
